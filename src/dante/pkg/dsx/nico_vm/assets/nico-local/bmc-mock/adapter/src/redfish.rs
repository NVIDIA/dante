// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//! The VM BMC's Redfish OEM extensions on bmc-mock's VirtualMedia resources.
//!
//! An inserted read-only medium reports its opaque identity as `Oem.VM.MediaId`
//! and advertises `#VM.BootOnce`. That action boots the controlled system once
//! from the exact medium the caller names by `Image` and `MediaId`.

use std::collections::BTreeMap;
use std::sync::Arc;

use axum::Router;
use axum::extract::{Json, MatchedPath, Path, Request, State};
use axum::http::{Method, StatusCode};
use axum::middleware::Next;
use axum::response::{IntoResponse, Response};
use axum::routing::post;
use bmc_mock::libvirt::LibvirtCallbacks;
use bmc_mock::{ActionError, BmcState, VirtualMediaContents};
use serde_json::json;

use crate::media;

const DEVICE_PATH: &str = "/redfish/v1/Systems/{system_id}/VirtualMedia/{device_id}";
const BOOT_ONCE_ACTION: &str = "Actions/Oem/VM.BootOnce";

/// Where the extensions find the medium behind each drive.
pub(crate) struct VmMedia {
    pub(crate) callbacks: Arc<LibvirtCallbacks>,
    pub(crate) domain: String,
    /// Redfish virtual-media device ID to libvirt target, as configured for the backend.
    pub(crate) targets: BTreeMap<String, String>,
}

impl VmMedia {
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
pub(crate) fn extend(
    router: Router<BmcState<LibvirtCallbacks>>,
    state: &BmcState<LibvirtCallbacks>,
    vm: Arc<VmMedia>,
) -> Router<BmcState<LibvirtCallbacks>> {
    let action_vm = vm.clone();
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
