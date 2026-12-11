// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

const BOARD_CYCLE_WATCH_LIMIT: std::time::Duration = std::time::Duration::from_secs(300);
pub const BOARD_CYCLE_RETRY_WINDOW: std::time::Duration = std::time::Duration::from_secs(65);

struct BoardCycleChild {
    process: tokio::process::Child,
    deadline: tokio::time::Instant,
}

#[derive(Clone, Copy, Debug)]
pub struct BoardCycleCompletion {
    pub status: std::process::ExitStatus,
    pub observed_at: std::time::Instant,
}

#[derive(Debug)]
pub enum BoardCycleOutcome {
    Completed(BoardCycleCompletion),
    InProgress,
    AcknowledgementTimedOut,
}

impl LibvirtSession {
    pub async fn board_policy_ready(&mut self) -> Result<bool, ActionError> {
        self.request(|reply| SessionRequest::BoardPolicyReady { reply })
            .await
    }

    pub async fn board_cycle(
        &mut self,
        wait: std::time::Duration,
    ) -> Result<BoardCycleOutcome, ActionError> {
        self.request(|reply| SessionRequest::BoardCycle { wait, reply })
            .await?
    }
}

impl LibvirtBackend {
    async fn record_board_completion(&mut self, status: std::process::ExitStatus) {
        if !status.success() && status.code() != Some(7) {
            return;
        }
        // An acknowledgement proves the cold boot even if the host has
        // already been powered off again. Seed the next observation with On
        // so it can't count the same cold boot a second time.
        self.boot_pending = None;
        self.last_observed_power = Some(PowerState::On);
        if let Some(state) = self.bmc_state.upgrade() {
            state.record_power_command_completed(ResourceResetType::FullPowerCycle);
            state.on_event(&BmcEvent::PowerOn);
            state.on_boot_completed(true);
        }
        if let Err(error) = self.restore_boot_after_start().await {
            tracing::error!(domain = %self.config.domain, %error, "could not restore persistent boot order");
        }
    }

    async fn poll_board_completion(&mut self) {
        let Some(child) = self.board_child.as_mut() else {
            return;
        };
        match child.process.try_wait() {
            Ok(Some(status)) => {
                self.board_child = None;
                self.late_board_completion = Some(BoardCycleCompletion {
                    status,
                    observed_at: std::time::Instant::now(),
                });
                self.record_board_completion(status).await;
                if !status.success() {
                    tracing::warn!(%status, "late board cycle reported failure");
                }
            }
            Ok(None) if tokio::time::Instant::now() >= child.deadline => {
                tracing::warn!("board cycle completion watch expired");
                self.board_child = None;
            }
            Ok(None) => {}
            Err(error) => {
                tracing::warn!(%error, "could not observe board cycle completion");
                self.board_child = None;
            }
        }
    }

    async fn board_policy_ready(&mut self) -> bool {
        self.poll_board_completion().await;
        self.board_child.is_none()
    }

    async fn board_cycle(
        &mut self,
        wait: std::time::Duration,
    ) -> Result<BoardCycleOutcome, ActionError> {
        if !self.board_policy_ready().await {
            return Ok(BoardCycleOutcome::InProgress);
        }
        if let Some(completion) = self
            .late_board_completion
            .filter(|result| result.observed_at.elapsed() < BOARD_CYCLE_RETRY_WINDOW)
        {
            return Ok(BoardCycleOutcome::Completed(completion));
        }
        self.reapply_effective_boot_order().await?;
        let process = tokio::process::Command::new(&self.config.virsh_path)
            .args([
                "--connect",
                &self.config.uri,
                "board-full-power-cycle",
                &self.config.domain,
            ])
            .env("VM_BMC_TRACK_BOARD_CYCLE", "1")
            .kill_on_drop(true)
            .spawn()
            .map_err(|error| ActionError::Internal(error.into()))?;
        let deadline = tokio::time::Instant::now() + BOARD_CYCLE_WATCH_LIMIT;
        let child = self
            .board_child
            .insert(BoardCycleChild { process, deadline });
        let Ok(result) =
            tokio::time::timeout(wait.min(BOARD_CYCLE_WATCH_LIMIT), child.process.wait()).await
        else {
            return Ok(BoardCycleOutcome::AcknowledgementTimedOut);
        };
        self.board_child = None;
        let status = result.map_err(|error| ActionError::Internal(error.into()))?;
        let observed_at = std::time::Instant::now();
        self.record_board_completion(status).await;
        self.refresh_power_state().await;
        Ok(BoardCycleOutcome::Completed(BoardCycleCompletion {
            status,
            observed_at,
        }))
    }
}
