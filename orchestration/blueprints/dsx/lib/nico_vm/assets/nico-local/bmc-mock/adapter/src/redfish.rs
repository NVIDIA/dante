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
use axum::body::Body;
use axum::extract::{Json, MatchedPath, Path, Request, State};
use axum::http::{Method, StatusCode};
use axum::middleware::Next;
use axum::response::{IntoResponse, Response};
use axum::routing::post;
use bmc_mock::libvirt::LibvirtCallbacks;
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

// NICo retries after a 60-second HTTP deadline. Remember the outcome for
// one retry interval after completion, including a small scheduling margin.
const RETRY_WINDOW: std::time::Duration = std::time::Duration::from_secs(65);
type CycleResult = tokio::sync::watch::Receiver<Option<Result<(), String>>>;

struct Cycle {
    result: CycleResult,
    completed: Option<std::time::Instant>,
}

#[derive(Default)]
struct BoardRequests {
    cycle: tokio::sync::Mutex<Option<Cycle>>,
}

impl BoardRequests {
    /// Whether a request that arrives now joins a cycle: one that is running,
    /// or one that ended within the retry window.
    async fn joins(&self) -> bool {
        self.cycle
            .lock()
            .await
            .as_ref()
            .is_some_and(|c| c.completed.is_none_or(|at| at.elapsed() < RETRY_WINDOW))
    }

    async fn cycle(self: &Arc<Self>, vm: Arc<VmMedia>) -> Result<(), String> {
        let mut slot = self.cycle.lock().await;
        let mut completion = if let Some(active) = slot
            .as_ref()
            .filter(|c| c.completed.is_none_or(|at| at.elapsed() < RETRY_WINDOW))
        {
            active.result.clone()
        } else {
            let (finished, waiting) = tokio::sync::watch::channel(None);
            *slot = Some(Cycle {
                result: waiting.clone(),
                completed: None,
            });
            let requests = self.clone();
            // A disconnected Redfish client must not cancel power restoration or logging.
            tokio::spawn(async move {
                let result = async { vm.callbacks.session().await?.board_cycle().await }
                    .await
                    .map_err(|error| error.to_string());
                let mut slot = requests.cycle.lock().await;
                finished.send_replace(Some(result));
                if let Some(cycle) = slot.as_mut() {
                    cycle.completed = Some(std::time::Instant::now());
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

    async fn boot_once(&self, device_id: &str, media_id: &str) -> Result<(), ActionError> {
        let target = self.target(device_id)?;
        let mut session = self.callbacks.session().await?;
        media::boot_media_once(&mut session, &self.domain, target, media_id).await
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
    let board_vm = vm.clone();
    let board_state = state.clone();
    router
        .route(
            &format!("{DEVICE_PATH}/{BOOT_ONCE_ACTION}"),
            post(
                move |state: State<BmcState<LibvirtCallbacks>>,
                      path: Path<(String, String)>,
                      request: Json<serde_json::Value>| {
                    boot_once(state, path, request, action_vm.clone())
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
        // joins a cycle is that cycle's retry, whatever the host's power is by
        // then: the board device has started the host again.
        if cycle && hpe_aux && !requests.joins().await && !vm.host_is_off().await {
            return next
                .run(Request::from_parts(parts, Body::from(bytes)))
                .await;
        }
        if cycle {
            return match requests.cycle(vm).await {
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
    next.run(Request::from_parts(parts, Body::from(bytes)))
        .await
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
    let result = vm.boot_once(&device_id, media_id).await;
    drop(guard);
    match result {
        Ok(()) => Json(json!({"Image": image, "MediaId": media_id})).into_response(),
        Err(error) => backend_error(error, "virtual media boot failed"),
    }
}
