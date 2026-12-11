// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

//! The VM BMC's Redfish OEM extensions on bmc-mock's VirtualMedia resources.
//!
//! An inserted read-only medium reports its opaque identity as `Oem.VM.MediaId`
//! and advertises `#VM.BootOnce`. That action boots the controlled system once
//! from the exact medium the caller names by `Image` and `MediaId`.
//!
//! Optionally, an HPE BMC runs `GracefulRestart` as `ForceRestart`, as HPE iLO 5
//! firmware before 2.90 did; see `legacy_graceful_restart`.
//!
//! A host BMC with a board power attachment (`--board-power`) cycles the whole
//! board, the host with its DPU and the DPU's BMC, for a Redfish
//! `FullPowerCycle` and for HPE iLO's `AuxCycle`; see `reset_layer`.

use std::collections::BTreeMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use axum::Router;
use axum::body::{Body, Bytes};
use axum::extract::{FromRequest, Json, MatchedPath, Path, Request, State};
use axum::http::{Method, StatusCode};
use axum::middleware::Next;
use axum::response::{IntoResponse, Response};
use axum::routing::post;
use bmc_mock::libvirt::{BOARD_CYCLE_RETRY_WINDOW, BoardCycleOutcome, LibvirtCallbacks};
use bmc_mock::{ActionError, BmcState, PowerState, VirtualMediaContents};
use serde_json::json;

use crate::media;

const DEVICE_PATH: &str = "/redfish/v1/Systems/{system_id}/VirtualMedia/{device_id}";
const BOOT_ONCE_ACTION: &str = "Actions/Oem/VM.BootOnce";
const RESET_PATH: &str = "/redfish/v1/Systems/{system_id}/Actions/ComputerSystem.Reset";
/// Larger than any Reset request body; a larger one is rejected.
const RESET_BODY_LIMIT: usize = 64 * 1024;

const HPE_RESET_PATH: &str =
    "/redfish/v1/Systems/{system_id}/Actions/Oem/Hpe/HpeComputerSystemExt.SystemReset";
/// bmc-mock's IPMI stand-in. Its `chassis_power_reset` and `dpu_legacy_boot`
/// actions restart the host without a Redfish reset.
const IPMI_PATH: &str = "/ipmi";

type CycleResult = tokio::sync::watch::Receiver<Option<Result<(), String>>>;

struct Cycle {
    result: CycleResult,
    started: std::time::Instant,
    completed: Option<std::time::Instant>,
}

#[derive(Default)]
struct BoardRequests {
    boot_policy: tokio::sync::Mutex<()>,
    cycle: tokio::sync::Mutex<Option<Cycle>>,
    /// The host power requests other than board cycles that the BMC has
    /// taken up.
    host_power: std::sync::Mutex<HostPower>,
}

#[derive(Default)]
struct HostPower {
    /// Requests the BMC is passing on whose outcome is not known yet.
    pending: usize,
    /// When a request was last known to have reached the host, or to possibly
    /// have.
    last_accepted: Option<std::time::Instant>,
}

/// A host power request the BMC is passing on. Dropping it records the request
/// as accepted at that moment; `refused` records that it never reached the
/// host. A request whose handling is abandoned, by a disconnected client or a
/// panic, therefore counts as accepted: its outcome is unknown.
struct HostPowerNote<'a> {
    requests: &'a BoardRequests,
    refused: bool,
}

impl HostPowerNote<'_> {
    /// The request is known not to have reached the host. It leaves no trace:
    /// a cycle's retries are as they were before it.
    fn refused(mut self) {
        self.refused = true;
    }
}

impl Drop for HostPowerNote<'_> {
    fn drop(&mut self) {
        let mut host_power = self.requests.host_power();
        host_power.pending -= 1;
        if !self.refused {
            host_power.last_accepted = Some(std::time::Instant::now());
        }
    }
}

impl BoardRequests {
    fn host_power(&self) -> std::sync::MutexGuard<'_, HostPower> {
        // The state stays consistent if a holder panics: each update is one
        // assignment.
        self.host_power
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
    }

    /// Notes a host power request that is not a board cycle, right before the
    /// BMC passes it on. While its outcome is open the request counts, so it
    /// cannot reach the host while a cycle request still joins an earlier
    /// cycle. It is recorded as accepted when the outcome is known, not when
    /// it is noted: the backend runs an accepted request after a cycle that
    /// started in between, and that cycle's result must not answer later
    /// requests either.
    fn note_host_power(&self) -> HostPowerNote<'_> {
        self.host_power().pending += 1;
        HostPowerNote {
            requests: self,
            refused: false,
        }
    }

    /// Whether a host power request was accepted at or after `at`, or one is
    /// still being passed on.
    fn host_power_since(&self, at: std::time::Instant) -> bool {
        let host_power = self.host_power();
        host_power.pending > 0
            || host_power
                .last_accepted
                .is_some_and(|accepted| accepted >= at)
    }

    /// Whether a cycle still takes requests: its request is waiting, or it
    /// ended within the retry window and the BMC has accepted no other host
    /// power request since it started. Such a request changes the host's power
    /// after the cycle, also when it arrived while the cycle ran, because the
    /// backend carries it out after the cycle. A cycle request that follows it
    /// is a new one.
    fn takes_requests(&self, cycle: &Cycle) -> bool {
        cycle.completed.is_none_or(|at| {
            at.elapsed() < BOARD_CYCLE_RETRY_WINDOW && !self.host_power_since(cycle.started)
        })
    }

    /// Whether a request that arrives now joins a cycle: one whose request is
    /// still waiting, or one that ended within the retry window with no other
    /// host power request since it started.
    async fn joins(&self) -> bool {
        self.cycle
            .lock()
            .await
            .as_ref()
            .is_some_and(|c| self.takes_requests(c))
    }

    async fn cycle(
        self: &Arc<Self>,
        run: impl Future<Output = (Option<std::time::Instant>, Result<(), String>)> + Send + 'static,
    ) -> Result<(), String> {
        let mut slot = self.cycle.lock().await;
        let mut completion = if let Some(active) = slot.as_ref().filter(|c| self.takes_requests(c))
        {
            active.result.clone()
        } else {
            let (finished, waiting) = tokio::sync::watch::channel(None);
            *slot = Some(Cycle {
                result: waiting.clone(),
                started: std::time::Instant::now(),
                completed: None,
            });
            let requests = self.clone();
            // A disconnected Redfish client must not cancel power restoration or logging.
            tokio::spawn(async move {
                let (completed_at, result) = match tokio::spawn(run).await {
                    Ok(result) => result,
                    Err(error) => {
                        tracing::warn!(%error, "board power cycle task ended unexpectedly");
                        (
                            Some(std::time::Instant::now()),
                            Err("board power cycle task ended unexpectedly".to_owned()),
                        )
                    }
                };
                let mut slot = requests.cycle.lock().await;
                finished.send_replace(Some(result));
                if let Some(at) = completed_at {
                    if let Some(cycle) = slot.as_mut() {
                        cycle.completed = Some(at);
                    }
                } else {
                    // A pending response is provisional. The next request
                    // should ask the actor for the actual cycle result.
                    *slot = None;
                }
            });
            waiting
        };
        drop(slot);
        completion
            .wait_for(Option::is_some)
            .await
            .map_err(|e| e.to_string())?
            .clone()
            .expect("completion has a result")
    }
}

#[cfg(test)]
mod board_request_tests {
    use super::*;
    use std::time::{Duration, Instant};

    #[tokio::test]
    async fn panicked_board_cycle_wakes_waiters_and_expires() {
        let requests = Arc::new(BoardRequests::default());
        let failed = tokio::time::timeout(
            Duration::from_secs(2),
            requests.cycle(async { panic!("simulated board cycle panic") }),
        )
        .await
        .expect("the board cycle must report its panic to the caller");
        assert_eq!(
            failed,
            Err("board power cycle task ended unexpectedly".to_owned())
        );
        let retry = requests
            .cycle(async { (Some(Instant::now()), Ok(())) })
            .await;
        assert_eq!(retry, failed);

        {
            let mut slot = requests.cycle.lock().await;
            slot.as_mut().unwrap().completed = Some(Instant::now() - BOARD_CYCLE_RETRY_WINDOW);
        }
        assert!(
            requests
                .cycle(async { (Some(Instant::now()), Ok(())) })
                .await
                .is_ok()
        );
    }

    #[tokio::test]
    async fn a_host_power_request_ends_a_board_cycles_retries() {
        let requests = Arc::new(BoardRequests::default());
        let failing = || async { (Some(Instant::now()), Err("cycle failed".to_owned())) };
        let passing = || async { (Some(Instant::now()), Ok(())) };
        // A power request accepted before the cycle leaves its retries alone.
        drop(requests.note_host_power());
        assert!(requests.cycle(failing()).await.is_err());
        assert!(requests.cycle(passing()).await.is_err(), "a retry joins");
        drop(requests.note_host_power());
        assert!(requests.cycle(passing()).await.is_ok(), "a new cycle runs");

        // Refused power requests leave the retries alone, also when they
        // overlap and whatever order their outcomes arrive in.
        let (first, second) = (requests.note_host_power(), requests.note_host_power());
        first.refused();
        second.refused();
        assert!(requests.cycle(failing()).await.is_ok(), "a retry joins");
        let (first, second) = (requests.note_host_power(), requests.note_host_power());
        second.refused();
        first.refused();
        assert!(requests.cycle(failing()).await.is_ok(), "a retry joins");
        // An accepted request among them ends the retries.
        let (refused, accepted) = (requests.note_host_power(), requests.note_host_power());
        drop(accepted);
        refused.refused();
        assert!(requests.cycle(failing()).await.is_err(), "a new cycle runs");

        // A request counts while its outcome is open, and it is accepted when
        // the outcome is known: a cycle that started in between has no
        // retries afterwards, because the backend runs the request after it.
        let open = requests.note_host_power();
        assert!(requests.cycle(passing()).await.is_ok(), "a new cycle runs");
        assert!(requests.cycle(failing()).await.is_err(), "a new cycle runs");
        drop(open);
        assert!(requests.cycle(passing()).await.is_ok(), "a new cycle runs");
        assert!(requests.cycle(failing()).await.is_ok(), "a retry joins");

        // A request whose handling is abandoned counts as accepted, and does
        // not stay open.
        {
            let _abandoned = requests.note_host_power();
        }
        assert!(requests.cycle(failing()).await.is_err(), "a new cycle runs");
        assert!(requests.cycle(passing()).await.is_err(), "a retry joins");
        let abandoned = tokio::spawn({
            let requests = requests.clone();
            async move {
                let _note = requests.note_host_power();
                panic!("simulated panic while a host power request is passed on");
            }
        });
        assert!(abandoned.await.is_err());
        assert!(requests.cycle(passing()).await.is_ok(), "a new cycle runs");
        assert!(requests.cycle(failing()).await.is_ok(), "a retry joins");
        drop(requests.note_host_power());
        assert!(requests.cycle(passing()).await.is_ok(), "a new cycle runs");

        // A power request accepted while a cycle runs: requests join the cycle
        // until it ends, and none after that.
        {
            let mut slot = requests.cycle.lock().await;
            slot.as_mut().unwrap().completed = Some(Instant::now() - BOARD_CYCLE_RETRY_WINDOW);
        }
        let (release, held) = tokio::sync::oneshot::channel::<()>();
        let running = tokio::spawn({
            let requests = requests.clone();
            async move {
                requests
                    .cycle(async {
                        held.await.ok();
                        (Some(Instant::now()), Err("cycle failed".to_owned()))
                    })
                    .await
            }
        });
        while requests
            .cycle
            .lock()
            .await
            .as_ref()
            .is_none_or(|cycle| cycle.completed.is_some())
        {
            tokio::task::yield_now().await;
        }
        drop(requests.note_host_power());
        let joined = tokio::spawn({
            let requests = requests.clone();
            async move {
                requests
                    .cycle(async { (Some(Instant::now()), Ok(())) })
                    .await
            }
        });
        tokio::time::sleep(Duration::from_millis(50)).await;
        release.send(()).unwrap();
        assert!(running.await.unwrap().is_err());
        assert!(
            joined.await.unwrap().is_err(),
            "a retry joins while it runs"
        );
        assert!(requests.cycle(passing()).await.is_ok(), "a new cycle runs");
    }
}

/// Where the extensions find the medium behind each drive.
pub(crate) struct VmMedia {
    pub(crate) callbacks: Arc<LibvirtCallbacks>,
    pub(crate) domain: String,
    pub(crate) virsh_path: std::path::PathBuf,
    pub(crate) uri: String,
    /// Redfish virtual-media device ID to libvirt target, as configured for the backend.
    pub(crate) targets: BTreeMap<String, String>,
}

impl VmMedia {
    /// Whether the backend observes the host powered off right now. A state
    /// that cannot be read counts as not off.
    async fn host_is_off(&self) -> bool {
        match self.callbacks.session().await {
            Ok(mut session) => {
                matches!(session.power_state().await, Ok(Some(PowerState::Off)))
            }
            Err(_) => false,
        }
    }

    /// Whether the backend still watches a board cycle whose request timed
    /// out. A state that cannot be read counts as not watching.
    async fn board_cycle_pending(&self) -> bool {
        match self.callbacks.session().await {
            Ok(mut session) => matches!(session.board_policy_ready().await, Ok(false)),
            Err(_) => false,
        }
    }

    async fn board_command(&self, command: &str) -> Result<(), String> {
        let output = tokio::process::Command::new(&self.virsh_path)
            .args(["--connect", &self.uri, command, &self.domain])
            .output()
            .await
            .map_err(|e| e.to_string())?;
        if output.status.success() {
            Ok(())
        } else {
            Err(format!(
                "{command} failed ({}): {}",
                output.status,
                String::from_utf8_lossy(&output.stderr)
            ))
        }
    }

    fn target(&self, device_id: &str) -> Result<&str, ActionError> {
        self.targets
            .get(device_id)
            .map(String::as_str)
            .ok_or_else(|| {
                ActionError::BadRequest(eyre::eyre!(
                    "virtual media device {device_id} has no libvirt target"
                ))
            })
    }

    async fn identity(&self, device_id: &str) -> Result<Option<String>, ActionError> {
        let target = self.target(device_id)?;
        let mut session = self.callbacks.session().await?;
        media::inserted_identity(&mut session, &self.domain, target).await
    }

    async fn boot_once(
        &self,
        device_id: &str,
        media_id: &str,
        requests: &BoardRequests,
    ) -> Result<(), ActionError> {
        let target = self.target(device_id)?;
        let mut session = self.callbacks.session().await?;
        // The boot's start or reset is a host power request like a Redfish
        // reset. A repeated request for an accepted boot sends none, and one
        // the shim refused did not reach the host.
        media::boot_media_once(
            &mut session,
            &self.domain,
            target,
            media_id,
            || requests.note_host_power(),
            HostPowerNote::refused,
        )
        .await
    }
}

/// Adds the extensions to a bmc-mock machine router.
///
/// `legacy_graceful_restart` turns on the HPE iLO 5 restart emulation; it is
/// read per request, so it can be set once the BMC's vendor is known.
pub(crate) fn extend(
    router: Router<BmcState<LibvirtCallbacks>>,
    state: &BmcState<LibvirtCallbacks>,
    vm: Arc<VmMedia>,
    legacy_graceful_restart: Arc<AtomicBool>,
    board_attached: bool,
) -> Router<BmcState<LibvirtCallbacks>> {
    let requests = Arc::new(BoardRequests::default());
    let action_vm = vm.clone();
    let action_requests = requests.clone();
    let board_vm = vm.clone();
    let board_state = state.clone();
    router
        .route(
            &format!("{DEVICE_PATH}/{BOOT_ONCE_ACTION}"),
            post(
                move |state: State<BmcState<LibvirtCallbacks>>,
                      path: Path<(String, String)>,
                      request: Json<serde_json::Value>| {
                    boot_once(
                        state,
                        path,
                        request,
                        action_vm.clone(),
                        action_requests.clone(),
                    )
                },
            ),
        )
        .layer(axum::middleware::from_fn_with_state(
            state.clone(),
            move |state: State<BmcState<LibvirtCallbacks>>, request: Request, next: Next| {
                report_identity(state, request, next, vm.clone())
            },
        ))
        .layer(axum::middleware::from_fn(
            move |request: Request, next: Next| {
                reset_layer(
                    request,
                    next,
                    legacy_graceful_restart.clone(),
                    board_attached,
                    board_state.clone(),
                    board_vm.clone(),
                    requests.clone(),
                )
            },
        ))
}

/// The `Vendor` the BMC's Redfish service root reports, if any.
pub(crate) async fn service_root_vendor(router: &axum::Router) -> Option<String> {
    use tower::ServiceExt;
    let request = Request::get("/redfish/v1").body(Body::empty()).ok()?;
    let response = router.clone().oneshot(request).await.ok()?;
    if response.status() != StatusCode::OK {
        return None;
    }
    let bytes = axum::body::to_bytes(response.into_body(), usize::MAX)
        .await
        .ok()?;
    let root: serde_json::Value = serde_json::from_slice(&bytes).ok()?;
    root.get("Vendor")?.as_str().map(str::to_owned)
}

/// Runs a `GracefulRestart` reset request as `ForceRestart` while `enabled`.
///
/// HPE iLO 5 firmware before 2.90 forced a restart for a Redfish
/// `GracefulRestart`; HPE documents that as a defect fixed in 2.90 (advisory
/// a00133982en_us), and current firmware restarts gracefully, which a host
/// without a running OS may never complete. Some controllers still send
/// `GracefulRestart` to HPE BMCs expecting the old behavior. Every other request
/// and reset type passes through unchanged.
async fn reset_layer(
    request: Request,
    next: Next,
    enabled: Arc<AtomicBool>,
    board_attached: bool,
    state: BmcState<LibvirtCallbacks>,
    vm: Arc<VmMedia>,
    requests: Arc<BoardRequests>,
) -> Response {
    if board_attached
        && request.method() == Method::PATCH
        && request
            .extensions()
            .get::<MatchedPath>()
            .is_some_and(|path| path.as_str() == "/redfish/v1/Systems/{system_id}")
    {
        let (parts, body) = request.into_parts();
        let bytes = match Bytes::from_request(Request::from_parts(parts.clone(), body), &()).await {
            Ok(bytes) => bytes,
            Err(error) => return error.into_response(),
        };
        let has_boot_settings = serde_json::from_slice::<serde_json::Value>(&bytes)
            .is_ok_and(|patch| patch.get("Boot").is_some());
        let request = Request::from_parts(parts, Body::from(bytes));
        if !has_boot_settings {
            return next.run(request).await;
        }
        let _policy = requests.boot_policy.lock().await;
        match async { vm.callbacks.session().await?.board_policy_ready().await }.await {
            Ok(true) => {}
            Ok(false) => {
                return redfish_error(StatusCode::CONFLICT, "board cycle awaits completion");
            }
            Err(error) => return backend_error(error, "checking board cycle completion"),
        }
        return next.run(request).await;
    }
    if board_attached
        && request.method() == Method::POST
        && request
            .extensions()
            .get::<MatchedPath>()
            .is_some_and(|path| path.as_str() == IPMI_PATH)
    {
        let (parts, body) = request.into_parts();
        let Ok(bytes) = axum::body::to_bytes(body, RESET_BODY_LIMIT).await else {
            return redfish_error(StatusCode::BAD_REQUEST, "could not read the IPMI request");
        };
        let restarts = serde_json::from_slice::<serde_json::Value>(&bytes).is_ok_and(|ipmi| {
            matches!(
                ipmi.get("action").and_then(serde_json::Value::as_str),
                Some("chassis_power_reset" | "dpu_legacy_boot")
            )
        });
        let request = Request::from_parts(parts, Body::from(bytes));
        if !restarts {
            return next.run(request).await;
        }
        let note = requests.note_host_power();
        let (parts, body) = next.run(request).await.into_parts();
        // bmc-mock replies 200 with `"success": false` when the backend does
        // not take the restart, and with a client error status when the
        // request itself is unusable. Neither reached the host. Any other
        // reply, a server error or one that cannot be read, may follow a
        // restart that did, and counts as accepted like `"success": true`.
        let Ok(bytes) = axum::body::to_bytes(body, RESET_BODY_LIMIT).await else {
            return redfish_error(
                StatusCode::INTERNAL_SERVER_ERROR,
                "could not read the IPMI reply",
            );
        };
        let refused = parts.status.is_client_error()
            || (parts.status.is_success()
                && !serde_json::from_slice::<serde_json::Value>(&bytes)
                    .is_ok_and(|reply| reply.get("success") == Some(&json!(true))));
        if refused {
            note.refused();
        } else {
            drop(note);
        }
        return Response::from_parts(parts, Body::from(bytes));
    }
    let is_reset = request.method() == Method::POST
        && request
            .extensions()
            .get::<MatchedPath>()
            .is_some_and(|path| matches!(path.as_str(), RESET_PATH | HPE_RESET_PATH));
    if !is_reset || (!board_attached && !enabled.load(Ordering::Relaxed)) {
        return next.run(request).await;
    }
    let (mut parts, body) = request.into_parts();
    let Ok(mut bytes) = axum::body::to_bytes(body, RESET_BODY_LIMIT).await else {
        return redfish_error(StatusCode::BAD_REQUEST, "could not read the reset request");
    };
    let payload = serde_json::from_slice::<serde_json::Value>(&bytes);
    let kind = payload
        .as_ref()
        .ok()
        .and_then(|r| r.get("ResetType"))
        .and_then(|v| v.as_str());
    let hpe_aux = parts
        .extensions
        .get::<MatchedPath>()
        .is_some_and(|p| p.as_str() == HPE_RESET_PATH);
    let cycle = if hpe_aux {
        kind == Some("AuxCycle")
    } else {
        kind == Some("FullPowerCycle")
    };
    let restart = !hpe_aux
        && (matches!(kind, Some("ForceRestart" | "On" | "ForceOn"))
            || (enabled.load(Ordering::Relaxed) && kind == Some("GracefulRestart")));
    if board_attached && (cycle || restart) {
        let system = parts
            .uri
            .path()
            .strip_prefix("/redfish/v1/Systems/")
            .and_then(|s| s.split_once("/Actions/"))
            .map(|(id, _)| id);
        if system
            .and_then(|id| state.virtual_media_drive(id, "Cd"))
            .is_none()
        {
            return redfish_error(StatusCode::NOT_FOUND, "unknown host system");
        }
        // iLO accepts an `AuxCycle` only while the system is off, and bmc-mock
        // refuses it otherwise. That refusal stays bmc-mock's: a request for a
        // host that is not off goes on to its handler unchanged. A request that
        // joins a cycle, or arrives while the backend still watches one whose
        // request timed out, is that cycle's retry, whatever the host's power
        // is by then: the board device has started the host again.
        if cycle
            && hpe_aux
            && !requests.joins().await
            && !vm.board_cycle_pending().await
            && !vm.host_is_off().await
        {
            return next
                .run(Request::from_parts(parts, Body::from(bytes)))
                .await;
        }
        if cycle {
            let policy = requests.clone();
            let result = requests
                .cycle(async move {
                    let _policy = policy.boot_policy.lock().await;
                    let asked = std::time::Instant::now();
                    let completion = async {
                        vm.callbacks
                            .session()
                            .await?
                            .board_cycle(std::time::Duration::from_secs(180))
                            .await
                    }
                    .await;
                    match completion {
                        // The backend remembers a cycle that ended after its
                        // request timed out and answers the next request with
                        // it. After another host power request that result
                        // says nothing about the board any more, and the
                        // backend keeps it for the rest of its retry window:
                        // fail the request instead of reporting a cycle that
                        // did not run.
                        Ok(BoardCycleOutcome::Completed(completion))
                            if completion.observed_at < asked
                                && policy.host_power_since(completion.observed_at) =>
                        {
                            (
                                None,
                                Err("a host power request followed the last board cycle; \
                                     send the cycle again later"
                                    .to_owned()),
                            )
                        }
                        Ok(BoardCycleOutcome::Completed(completion))
                            if completion.status.success() =>
                        {
                            (Some(completion.observed_at), Ok(()))
                        }
                        Ok(BoardCycleOutcome::Completed(completion)) => (
                            Some(completion.observed_at),
                            Err(format!("board cycle failed ({})", completion.status)),
                        ),
                        Ok(BoardCycleOutcome::InProgress) => (
                            None,
                            Err("previous board cycle awaits completion".to_owned()),
                        ),
                        Ok(BoardCycleOutcome::AcknowledgementTimedOut) => (
                            None,
                            Err("board cycle acknowledgement timed out".to_owned()),
                        ),
                        Err(error) => (Some(std::time::Instant::now()), Err(error.to_string())),
                    }
                })
                .await;
            return match result {
                Ok(()) => StatusCode::NO_CONTENT.into_response(),
                Err(error) => redfish_error(StatusCode::INTERNAL_SERVER_ERROR, &error),
            };
        }
        // The cycle uses the same libvirt actor. Wait for exclusive access
        // before touching the BAR so a reset cannot race a cycle in progress.
        let _session = match vm.callbacks.session().await {
            Ok(session) => session,
            Err(error) => return backend_error(error, "acquiring board for host power"),
        };
        if let Err(error) = vm.board_command("board-prepare-host-reset").await {
            return redfish_error(StatusCode::INTERNAL_SERVER_ERROR, &error);
        }
    }
    if let Ok(mut reset) = payload
        && enabled.load(Ordering::Relaxed)
        && reset.get("ResetType").and_then(serde_json::Value::as_str) == Some("GracefulRestart")
    {
        tracing::info!("running GracefulRestart as ForceRestart (HPE iLO 5 before 2.90)");
        reset["ResetType"] = json!("ForceRestart");
        bytes = reset.to_string().into();
        parts.headers.remove(axum::http::header::CONTENT_LENGTH);
    }
    // Any other host power request the BMC accepts ends the retries of a board
    // cycle: the host's power is no longer what that cycle left. A cycle that
    // still runs is not disturbed and its waiting requests get its result. The
    // backend carries the power request out after it, so that cycle has no
    // retries once it has ended. bmc-mock answers a reset it refuses
    // with a client error status, before it sends anything to the backend, and
    // that request leaves the retries alone. A server error is not a refusal:
    // the request may have reached the host, so it counts as accepted.
    let note = (board_attached && !cycle).then(|| requests.note_host_power());
    let response = next
        .run(Request::from_parts(parts, Body::from(bytes)))
        .await;
    match note {
        Some(note) if response.status().is_client_error() => note.refused(),
        accepted => drop(accepted),
    }
    response
}

fn redfish_error(status: StatusCode, message: &str) -> Response {
    (
        status,
        Json(json!({"error": {"code": "Base.1.0.GeneralError", "message": message}})),
    )
        .into_response()
}

fn backend_error(error: ActionError, summary: &str) -> Response {
    match error {
        ActionError::BadRequest(error) => {
            redfish_error(StatusCode::BAD_REQUEST, &error.to_string())
        }
        ActionError::Internal(error) => {
            tracing::warn!(error = ?error, "{summary}");
            redfish_error(StatusCode::INTERNAL_SERVER_ERROR, summary)
        }
    }
}

fn boot_once_target(drive: &str) -> String {
    format!("{drive}/{BOOT_ONCE_ACTION}")
}

/// Adds the medium's identity to a VirtualMedia GET.
///
/// The drive's lock is held from before bmc-mock reads the contents until the
/// identity lookup ends, so no insert or eject can change the medium in
/// between. A drive with an operation in progress reports no identity instead
/// of delaying the GET until that operation, which may be a long download, ends.
async fn report_identity(
    State(state): State<BmcState<LibvirtCallbacks>>,
    request: Request,
    next: Next,
    vm: Arc<VmMedia>,
) -> Response {
    let is_drive = request
        .extensions()
        .get::<MatchedPath>()
        .is_some_and(|path| path.as_str() == DEVICE_PATH);
    if !is_drive || request.method() != Method::GET {
        return next.run(request).await;
    }
    let drive_path = request.uri().path().trim_end_matches('/').to_owned();
    let mut ids = drive_path
        .strip_prefix("/redfish/v1/Systems/")
        .unwrap_or_default()
        .split('/');
    let (Some(system_id), Some("VirtualMedia"), Some(device_id)) =
        (ids.next(), ids.next(), ids.next())
    else {
        return next.run(request).await;
    };
    let guard = state
        .virtual_media_drive(system_id, device_id)
        .and_then(|drive| drive.try_lock());
    let device_id = device_id.to_owned();
    let response = next.run(request).await;
    let Some(guard) = guard else {
        return response;
    };
    if response.status() != StatusCode::OK
        || !matches!(
            guard.contents(),
            VirtualMediaContents::Inserted {
                write_protected: true,
                ..
            }
        )
    {
        return response;
    }
    let media_id = match vm.identity(&device_id).await {
        Ok(Some(media_id)) => media_id,
        Ok(None) => return response,
        Err(error) => return backend_error(error, "virtual media identity failed"),
    };
    drop(guard);
    let (parts, body) = response.into_parts();
    let Ok(bytes) = axum::body::to_bytes(body, usize::MAX).await else {
        return redfish_error(
            StatusCode::INTERNAL_SERVER_ERROR,
            "could not read the drive",
        );
    };
    let Ok(mut body) = serde_json::from_slice::<serde_json::Value>(&bytes) else {
        return redfish_error(
            StatusCode::INTERNAL_SERVER_ERROR,
            "could not read the drive",
        );
    };
    body["Oem"]["VM"]["MediaId"] = json!(media_id);
    body["Actions"]["Oem"]["#VM.BootOnce"] = json!({"target": boot_once_target(&drive_path)});
    let mut response = (parts.status, Json(body)).into_response();
    for (name, value) in parts.headers.iter() {
        if name != axum::http::header::CONTENT_LENGTH {
            response.headers_mut().insert(name, value.clone());
        }
    }
    response
}

/// Boots the controlled system once from this drive's exact read-only medium.
///
/// The request names the image and the `MediaId` the drive reported. The drive's
/// lock is held until the backend replies, so an insert or eject cannot change
/// the medium between this check and the backend's own identity check.
async fn boot_once(
    State(state): State<BmcState<LibvirtCallbacks>>,
    Path((system_id, device_id)): Path<(String, String)>,
    Json(request): Json<serde_json::Value>,
    vm: Arc<VmMedia>,
    requests: Arc<BoardRequests>,
) -> Response {
    let Some(drive) = state.virtual_media_drive(&system_id, &device_id) else {
        return redfish_error(StatusCode::NOT_FOUND, "no such virtual media device");
    };
    let (Some(image), Some(media_id)) = (
        request.get("Image").and_then(serde_json::Value::as_str),
        request.get("MediaId").and_then(serde_json::Value::as_str),
    ) else {
        return redfish_error(StatusCode::BAD_REQUEST, "Image and MediaId must be strings");
    };
    if media_id.is_empty() {
        return redfish_error(StatusCode::BAD_REQUEST, "MediaId must not be empty");
    }
    let guard = drive.lock().await;
    let inserted = matches!(
        guard.contents(),
        VirtualMediaContents::Inserted { image: current, write_protected: true } if current == image
    );
    if !inserted {
        return redfish_error(
            StatusCode::BAD_REQUEST,
            "boot requires the exact inserted read-only image",
        );
    }
    let result = vm.boot_once(&device_id, media_id, &requests).await;
    drop(guard);
    match result {
        Ok(()) => Json(json!({"Image": image, "MediaId": media_id})).into_response(),
        Err(error) => backend_error(error, "virtual media boot failed"),
    }
}
