// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

//! The AC power cycle of the compute tray, for a host BMC whose DPUs are separate VMs.
//!
//! The vm-bmc-virsh shim reaches only this BMC's own power target, so the BMC
//! can neither power off the DPUs that share its tray nor see their power
//! state. Where something outside the BMC powers a tray's DPUs off when their
//! host stops, the BMC can serve the cycle by keeping the host off long enough
//! for that to happen: it answers the request a settle time after the host is
//! off. The settle time is an assumption about that other party, not a check.

use std::time::Duration;

use bmc_mock::ActionError;
use tokio::time::Instant;

pub(crate) struct TraySettle {
    delay: Duration,
    /// When the cycle in progress ends. A request that arrives before then
    /// joins it: a client that gave up on its request and sent it again waits
    /// only for the rest of the same settle time.
    until: tokio::sync::Mutex<Option<Instant>>,
}

impl TraySettle {
    pub(crate) fn new(delay: Duration) -> Self {
        Self {
            delay,
            until: tokio::sync::Mutex::new(None),
        }
    }

    /// Returns once the host has been off for the settle time. The backend
    /// calls this after it forced the host off.
    pub(crate) async fn cycle(&self) -> Result<(), ActionError> {
        let deadline = {
            let mut until = self.until.lock().await;
            let now = Instant::now();
            match *until {
                Some(deadline) if deadline > now => deadline,
                _ => {
                    let deadline = now + self.delay;
                    *until = Some(deadline);
                    tracing::info!(
                        settle = ?self.delay,
                        "AC power cycle: keeping the host off for the settle time"
                    );
                    deadline
                }
            }
        };
        tokio::time::sleep_until(deadline).await;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;

    use super::*;

    const SETTLE: Duration = Duration::from_millis(400);

    #[tokio::test]
    async fn a_cycle_answers_only_after_the_settle_time() {
        let tray = TraySettle::new(SETTLE);
        let started = Instant::now();
        tray.cycle().await.unwrap();
        assert!(started.elapsed() >= SETTLE, "{:?}", started.elapsed());
    }

    #[tokio::test]
    async fn a_repeated_request_joins_the_cycle_in_progress() {
        let tray = Arc::new(TraySettle::new(SETTLE));
        let started = Instant::now();
        let first = tokio::spawn({
            let tray = tray.clone();
            async move { tray.cycle().await }
        });
        tokio::time::sleep(Duration::from_millis(250)).await;
        // The client's second attempt, well into the first: it ends with the
        // first, not a full settle time after its own start.
        tray.cycle().await.unwrap();
        let elapsed = started.elapsed();
        assert!(elapsed >= SETTLE, "{elapsed:?}");
        assert!(elapsed < Duration::from_millis(600), "{elapsed:?}");
        first.await.unwrap().unwrap();
    }

    #[tokio::test]
    async fn a_later_cycle_settles_again() {
        let tray = TraySettle::new(SETTLE);
        tray.cycle().await.unwrap();
        tokio::time::sleep(Duration::from_millis(50)).await;
        let started = Instant::now();
        tray.cycle().await.unwrap();
        assert!(started.elapsed() >= SETTLE, "{:?}", started.elapsed());
    }
}
