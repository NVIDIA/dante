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
//!
//! When the settle time is over the BMC powers the host on again, as a server
//! set to power on when AC power returns does, and then answers. The power-on
//! is the BMC's ordinary one, so the event log records it and whatever starts
//! the tray's DPUs with their host does so here too. A client that only waits
//! for the server to come back needs no power-on of its own.

use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;
use std::time::Duration;

use bmc_mock::ActionError;
use tokio::time::Instant;

/// Powers the host on the way a Redfish `On` does.
pub(crate) type PowerOn =
    Arc<dyn Fn() -> Pin<Box<dyn Future<Output = Result<(), ActionError>> + Send>> + Send + Sync>;

/// One cycle: when its settle time ends, and whether the host's power-on has
/// been sent for it.
struct Cycle {
    deadline: Instant,
    power_on_sent: bool,
}

pub(crate) struct TraySettle {
    delay: Duration,
    power_on: PowerOn,
    /// The cycle in progress or the last one. A request that arrives before
    /// its settle time ends joins it: a client that gave up on its request and
    /// sent it again waits only for the rest of the same settle time.
    cycle: tokio::sync::Mutex<Option<Cycle>>,
}

impl TraySettle {
    pub(crate) fn new(delay: Duration, power_on: PowerOn) -> Self {
        Self {
            delay,
            power_on,
            cycle: tokio::sync::Mutex::new(None),
        }
    }

    /// Returns once the host has been off for the settle time and its power-on
    /// has been sent. The backend calls this after it forced the host off, and
    /// holds its other power commands until this returns.
    ///
    /// The first request to reach the end of a cycle sends the power-on, once
    /// per cycle. If every request of a cycle is abandoned before then, the
    /// host stays off and a repeated request runs a new cycle. A power-on that
    /// is refused or fails is logged and leaves the host off: the cycle itself
    /// took place, and the client's own power-on still works.
    pub(crate) async fn cycle(&self) -> Result<(), ActionError> {
        let deadline = {
            let mut cycle = self.cycle.lock().await;
            let now = Instant::now();
            match cycle.as_ref() {
                Some(current) if current.deadline > now => current.deadline,
                _ => {
                    let deadline = now + self.delay;
                    *cycle = Some(Cycle {
                        deadline,
                        power_on_sent: false,
                    });
                    tracing::info!(
                        settle = ?self.delay,
                        "AC power cycle: keeping the host off for the settle time"
                    );
                    deadline
                }
            }
        };
        tokio::time::sleep_until(deadline).await;
        let send = {
            let mut cycle = self.cycle.lock().await;
            match cycle.as_mut() {
                Some(current) if current.deadline == deadline && !current.power_on_sent => {
                    current.power_on_sent = true;
                    true
                }
                _ => false,
            }
        };
        if send {
            match (self.power_on)().await {
                Ok(()) => tracing::info!("AC power cycle: powering the host on"),
                Err(error) => tracing::warn!(
                    %error,
                    "AC power cycle: the host's power-on was not accepted; the host stays off"
                ),
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::{AtomicUsize, Ordering};

    use super::*;

    const SETTLE: Duration = Duration::from_millis(400);

    /// A tray whose power-on is counted, and fails if `fails` is set.
    fn tray(fails: bool) -> (Arc<TraySettle>, Arc<AtomicUsize>) {
        let sent = Arc::new(AtomicUsize::new(0));
        let count = sent.clone();
        let power_on: PowerOn = Arc::new(move || {
            count.fetch_add(1, Ordering::SeqCst);
            Box::pin(async move {
                if fails {
                    Err(ActionError::Internal(eyre::eyre!("start failed")))
                } else {
                    Ok(())
                }
            })
        });
        (Arc::new(TraySettle::new(SETTLE, power_on)), sent)
    }

    #[tokio::test]
    async fn a_cycle_answers_only_after_the_settle_time_and_powers_the_host_on() {
        let (tray, sent) = tray(false);
        let started = Instant::now();
        let cycle = tokio::spawn({
            let tray = tray.clone();
            async move { tray.cycle().await }
        });
        tokio::time::sleep(SETTLE / 2).await;
        assert_eq!(sent.load(Ordering::SeqCst), 0, "no power-on during the settle time");
        cycle.await.unwrap().unwrap();
        assert!(started.elapsed() >= SETTLE, "{:?}", started.elapsed());
        assert_eq!(sent.load(Ordering::SeqCst), 1);
    }

    #[tokio::test]
    async fn a_repeated_request_joins_the_cycle_in_progress_and_the_host_is_powered_on_once() {
        let (tray, sent) = tray(false);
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
        assert_eq!(sent.load(Ordering::SeqCst), 1, "one power-on for one cycle");
    }

    #[tokio::test]
    async fn an_abandoned_request_leaves_the_power_on_to_the_one_that_joined() {
        let (tray, sent) = tray(false);
        let first = tokio::spawn({
            let tray = tray.clone();
            async move { tray.cycle().await }
        });
        tokio::time::sleep(Duration::from_millis(100)).await;
        // The client gave up on its first request.
        first.abort();
        assert!(first.await.unwrap_err().is_cancelled());
        tray.cycle().await.unwrap();
        assert_eq!(sent.load(Ordering::SeqCst), 1);
    }

    #[tokio::test]
    async fn a_cycle_nobody_waited_for_does_not_power_the_host_on() {
        let (tray, sent) = tray(false);
        let only = tokio::spawn({
            let tray = tray.clone();
            async move { tray.cycle().await }
        });
        tokio::time::sleep(Duration::from_millis(100)).await;
        only.abort();
        assert!(only.await.unwrap_err().is_cancelled());
        tokio::time::sleep(SETTLE).await;
        assert_eq!(sent.load(Ordering::SeqCst), 0, "the host stays off for the repeat");
        // The repeat is a new cycle with its own settle time and power-on.
        let started = Instant::now();
        tray.cycle().await.unwrap();
        assert!(started.elapsed() >= SETTLE, "{:?}", started.elapsed());
        assert_eq!(sent.load(Ordering::SeqCst), 1);
    }

    #[tokio::test]
    async fn a_later_cycle_settles_and_powers_on_again() {
        let (tray, sent) = tray(false);
        tray.cycle().await.unwrap();
        tokio::time::sleep(Duration::from_millis(50)).await;
        let started = Instant::now();
        tray.cycle().await.unwrap();
        assert!(started.elapsed() >= SETTLE, "{:?}", started.elapsed());
        assert_eq!(sent.load(Ordering::SeqCst), 2);
    }

    #[tokio::test]
    async fn a_failed_power_on_does_not_fail_the_cycle() {
        let (tray, sent) = tray(true);
        tray.cycle().await.unwrap();
        assert_eq!(sent.load(Ordering::SeqCst), 1);
    }
}
