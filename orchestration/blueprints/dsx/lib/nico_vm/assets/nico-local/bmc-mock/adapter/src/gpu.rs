// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//! Simulated GPUs in a host BMC's Redfish processor inventory.
//!
//! A server BMC lists the GPUs installed in its host as `Processor` resources
//! with `ProcessorType` `GPU`, and inventory readers count them there. The
//! server profiles a VM BMC runs have no processor inventory: their system has
//! no `Processors` link and the collection answers 404. With `--gpu-count` the
//! BMC lists that many GPUs: the system gains the link, the collection lists
//! `GPU_0` onward, and each member reports the configured manufacturer and
//! model and `Status` `Enabled`/`OK`. Nothing else about the BMC changes, and
//! the GPUs are an inventory only: the BMC does not give the host any device.
//!
//! A GPU slot can be reported as empty. `--gpu-absent-file` names a file of
//! processor ids separated by whitespace, for example `GPU_1`; the BMC reads it
//! for every processor request, so a change takes effect at once and needs no
//! restart. A GPU named there stays in the collection and reports `Status`
//! `State` `Absent`, as Redfish describes a slot with no device installed.
//! Ids the BMC does not list are ignored, and a missing file names none.

use std::path::PathBuf;
use std::sync::Arc;

use axum::Router;
use axum::body::Body;
use axum::extract::{Json, MatchedPath, Request};
use axum::http::{Method, StatusCode};
use axum::middleware::Next;
use axum::response::{IntoResponse, Response};
use bmc_mock::BmcState;
use bmc_mock::libvirt::LibvirtCallbacks;
use serde_json::{Value, json};
use tower::ServiceExt;

const SYSTEM_PATH: &str = "/redfish/v1/Systems/{system_id}";
const COLLECTION_PATH: &str = "/redfish/v1/Systems/{system_id}/Processors";
const MEMBER_PATH: &str = "/redfish/v1/Systems/{system_id}/Processors/{processor_id}";

/// The GPUs a host BMC lists.
#[derive(Debug)]
pub(crate) struct Gpus {
    pub(crate) count: u8,
    pub(crate) manufacturer: String,
    pub(crate) model: String,
    pub(crate) absent_file: Option<PathBuf>,
}

impl Gpus {
    fn ids(&self) -> impl Iterator<Item = String> {
        (0..self.count).map(|index| format!("GPU_{index}"))
    }

    /// Whether the absent file names `id`. A file that cannot be read names
    /// nothing, so a GPU is absent only when the file says so.
    async fn is_absent(&self, id: &str) -> bool {
        let Some(path) = &self.absent_file else {
            return false;
        };
        match tokio::fs::read_to_string(path).await {
            Ok(ids) => ids.split_whitespace().any(|absent| absent == id),
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => false,
            Err(error) => {
                tracing::warn!(path = %path.display(), %error, "could not read the absent GPUs");
                false
            }
        }
    }

    fn collection(&self, system: &str) -> Value {
        let members = self
            .ids()
            .map(|id| json!({"@odata.id": format!("{system}/Processors/{id}")}))
            .collect::<Vec<_>>();
        json!({
            "@odata.id": format!("{system}/Processors"),
            "@odata.type": "#ProcessorCollection.ProcessorCollection",
            "Name": "Processors Collection",
            "Members@odata.count": members.len(),
            "Members": members,
        })
    }

    async fn member(&self, system: &str, id: &str) -> Option<Value> {
        if !self.ids().any(|listed| listed == id) {
            return None;
        }
        let status = if self.is_absent(id).await {
            json!({"State": "Absent"})
        } else {
            json!({"State": "Enabled", "Health": "OK"})
        };
        Some(json!({
            "@odata.id": format!("{system}/Processors/{id}"),
            "@odata.type": "#Processor.v1_20_0.Processor",
            "Id": id,
            "Name": "Processor",
            "ProcessorType": "GPU",
            "Manufacturer": self.manufacturer,
            "Model": self.model,
            "Status": status,
        }))
    }
}

/// Adds the GPU inventory to a bmc-mock machine router whose profile has no
/// processor inventory. It is a layer on the profile's own system and
/// processor routes, which a router cannot register twice.
pub(crate) fn extend(
    router: Router<BmcState<LibvirtCallbacks>>,
    state: &BmcState<LibvirtCallbacks>,
    gpus: Arc<Gpus>,
) -> Router<BmcState<LibvirtCallbacks>> {
    // The routes as they are without the GPUs, to ask which systems exist.
    let profile = router.clone().with_state(state.clone());
    router.layer(axum::middleware::from_fn(
        move |request: Request, next: Next| serve(request, next, gpus.clone(), profile.clone()),
    ))
}

async fn serve(request: Request, next: Next, gpus: Arc<Gpus>, profile: Router) -> Response {
    let route = request
        .extensions()
        .get::<MatchedPath>()
        .map(|path| path.as_str().to_owned());
    // A HEAD of the collection or a member is answered like its GET, as the
    // profile answers one for its own resources; the body is dropped on the
    // way out. A HEAD of the system has no body to add the link to.
    let method = request.method();
    let route = match route.as_deref() {
        Some(SYSTEM_PATH) if method == Method::GET => SYSTEM_PATH,
        Some(route @ (COLLECTION_PATH | MEMBER_PATH))
            if method == Method::GET || method == Method::HEAD =>
        {
            route
        }
        _ => return next.run(request).await,
    }
    .to_owned();
    let path = request.uri().path().trim_end_matches('/').to_owned();
    let response = next.run(request).await;
    let mut ids = path
        .strip_prefix("/redfish/v1/Systems/")
        .unwrap_or_default()
        .split('/');
    let Some(system) = ids.next().map(|id| format!("/redfish/v1/Systems/{id}")) else {
        return response;
    };
    if route == SYSTEM_PATH {
        return link_processors(response, &system).await;
    }
    // The profile answers 404 for a system it does not have and for one
    // without processors. Only the second is the GPUs' to answer.
    if response.status() != StatusCode::NOT_FOUND || !system_exists(profile, &system).await {
        return response;
    }
    let body = match (ids.next(), ids.next()) {
        (Some("Processors"), None) => Some(gpus.collection(&system)),
        (Some("Processors"), Some(id)) => gpus.member(&system, id).await,
        _ => None,
    };
    match body {
        Some(body) => Json(body).into_response(),
        None => response,
    }
}

async fn system_exists(profile: Router, system: &str) -> bool {
    let Ok(request) = Request::get(system).body(Body::empty()) else {
        return false;
    };
    profile
        .oneshot(request)
        .await
        .is_ok_and(|response| response.status() == StatusCode::OK)
}

/// Adds the `Processors` link to a system the profile serves without one.
async fn link_processors(response: Response, system: &str) -> Response {
    if response.status() != StatusCode::OK {
        return response;
    }
    let (parts, body) = response.into_parts();
    let unreadable = || {
        (
            StatusCode::INTERNAL_SERVER_ERROR,
            "could not read the system",
        )
            .into_response()
    };
    let Ok(bytes) = axum::body::to_bytes(body, usize::MAX).await else {
        return unreadable();
    };
    let Ok(mut body) = serde_json::from_slice::<Value>(&bytes) else {
        return unreadable();
    };
    let Some(resource) = body.as_object_mut() else {
        return unreadable();
    };
    resource
        .entry("Processors")
        .or_insert_with(|| json!({"@odata.id": format!("{system}/Processors")}));
    let mut response = (parts.status, Json(body)).into_response();
    for (name, value) in parts.headers.iter() {
        if name != axum::http::header::CONTENT_LENGTH {
            response.headers_mut().insert(name, value.clone());
        }
    }
    response
}
