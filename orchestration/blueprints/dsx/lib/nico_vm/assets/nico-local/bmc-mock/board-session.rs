// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

impl LibvirtSession {
    pub async fn board_cycle(&mut self) -> Result<(), ActionError> {
        self.request(|reply| SessionRequest::BoardCycle { reply })
            .await?
    }
}

impl LibvirtBackend {
    async fn board_cycle(&mut self) -> Result<(), ActionError> {
        self.reapply_effective_boot_order().await?;
        // Allow the shim its three-minute acknowledgement window plus startup
        // and exit time. The board device owns restoration after submission.
        let output = tokio::time::timeout(
            std::time::Duration::from_secs(195),
            tokio::process::Command::new(&self.config.virsh_path)
                .arg("--connect")
                .arg(&self.config.uri)
                .arg("board-full-power-cycle")
                .arg(&self.config.domain)
                .kill_on_drop(true)
                .output(),
        )
        .await
        .map_err(|_| ActionError::Internal(eyre::eyre!("board cycle acknowledgement timed out")))?
        .map_err(|error| ActionError::Internal(error.into()))?;
        if !output.status.success() {
            return Err(ActionError::Internal(eyre::eyre!(
                "board cycle failed ({}): {}",
                output.status,
                String::from_utf8_lossy(&output.stderr)
            )));
        }
        self.boot_pending = Some(BootKind::Cold);
        if let Some(state) = self.bmc_state.upgrade() {
            state.record_power_command_completed(ResourceResetType::FullPowerCycle);
        }
        self.refresh_power_state().await;
        Ok(())
    }
}
