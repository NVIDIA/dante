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
//! A GPU slot can be reported as empty. `--gpu-absent-file` names a text file
//! of processor ids, for example `GPU_1`; see `AbsentFile` for its format. A
//! GPU named there stays in the collection and reports `Status` `State`
//! `Absent`, as Redfish describes a slot with no device installed. The BMC
//! looks at the file for every processor request, so a change takes effect at
//! once and needs no restart.

use std::collections::{BTreeSet, HashMap};
use std::os::unix::fs::MetadataExt;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};

use axum::Router;
use axum::body::{Body, Bytes};
use axum::extract::{FromRequestParts, Json, MatchedPath, Path, Request};
use axum::http::header::CONTENT_LENGTH;
use axum::http::{Method, StatusCode};
use axum::middleware::Next;
use axum::response::{IntoResponse, Response};
use serde_json::{Value, json};
use tokio::io::AsyncReadExt;
use tower::ServiceExt;

// The routes bmc-mock registers for a system, its processor collection and a
// processor, and the name of its processor parameter. The layer acts only on
// requests bmc-mock matched to these, so if bmc-mock renames one, the GPUs
// stop being listed and the tests of the listing fail.
const SYSTEM_PATH: &str = "/redfish/v1/Systems/{system_id}";
const COLLECTION_PATH: &str = "/redfish/v1/Systems/{system_id}/Processors";
const MEMBER_PATH: &str = "/redfish/v1/Systems/{system_id}/Processors/{processor_id}";
const PROCESSOR_ID: &str = "processor_id";

/// The largest absent file the BMC reads. A list of all 255 ids is under 2 KiB.
const ABSENT_FILE_LIMIT: u64 = 64 * 1024;
/// How many entries of one absent file that are not GPU ids get a log line.
const REJECTED_LOG_LIMIT: usize = 8;

/// The GPUs a host BMC lists.
pub(crate) struct Gpus {
    pub(crate) count: u8,
    pub(crate) manufacturer: String,
    pub(crate) model: String,
    pub(crate) absent: Option<AbsentFile>,
}

/// The file that names the GPUs to report as absent.
///
/// Format: UTF-8 text of processor ids separated by whitespace (spaces, tabs,
/// line ends, also CRLF), optionally after a byte order mark. An id is `GPU_`
/// and the GPU's number as the BMC lists it: `GPU_0`, `GPU_12`; not `gpu_0`,
/// `GPU_01` or `GPU_0,GPU_1`. An entry that is not the id of a GPU this BMC
/// lists is ignored and logged; the other entries count.
///
/// A missing file names no GPU. A file the BMC cannot use keeps the list it
/// read last, which is empty if it never read one, and is logged: one that is
/// larger than 64 KiB, is not UTF-8, cannot be read, or is not a regular file.
/// A symbolic link is followed, and what it leads to must be a regular file.
///
/// The BMC checks the file's identity, size and times for every processor
/// request and reads it only when they changed, so reading a collection with
/// all its members reads the file at most once, and each change is logged
/// once. Replace the file by renaming a finished one over it: a reader may
/// otherwise see it empty or half written.
pub(crate) struct AbsentFile {
    path: PathBuf,
    seen: tokio::sync::Mutex<Seen>,
    /// How many times the file's content was read.
    reads: AtomicUsize,
}

#[derive(Default)]
struct Seen {
    stamp: Option<Stamp>,
    /// The numbers of the absent GPUs, from the last usable file.
    absent: BTreeSet<u8>,
}

/// What the path led to when the BMC last looked.
#[derive(Debug, Eq, PartialEq)]
enum Stamp {
    Missing,
    File {
        device: u64,
        inode: u64,
        size: u64,
        modified: (i64, i64),
        changed: (i64, i64),
    },
    Unusable(String),
}

impl AbsentFile {
    pub(crate) fn new(path: PathBuf) -> Self {
        Self {
            path,
            seen: tokio::sync::Mutex::default(),
            reads: AtomicUsize::new(0),
        }
    }

    async fn stamp(&self) -> Stamp {
        match tokio::fs::metadata(&self.path).await {
            Ok(file) if file.is_file() => Stamp::File {
                device: file.dev(),
                inode: file.ino(),
                size: file.len(),
                modified: (file.mtime(), file.mtime_nsec()),
                changed: (file.ctime(), file.ctime_nsec()),
            },
            Ok(_) => Stamp::Unusable("it is not a regular file".to_owned()),
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => Stamp::Missing,
            Err(error) => Stamp::Unusable(error.to_string()),
        }
    }

    /// The file's text, if it is a regular file within the limit and UTF-8.
    async fn read(&self) -> Result<String, String> {
        self.reads.fetch_add(1, Ordering::Relaxed);
        let file = tokio::fs::File::open(&self.path)
            .await
            .map_err(|error| error.to_string())?;
        // What was opened, which may no longer be what the path led to.
        let opened = file.metadata().await.map_err(|error| error.to_string())?;
        if !opened.is_file() {
            return Err("it is not a regular file".to_owned());
        }
        let mut bytes = Vec::new();
        file.take(ABSENT_FILE_LIMIT + 1)
            .read_to_end(&mut bytes)
            .await
            .map_err(|error| error.to_string())?;
        if bytes.len() as u64 > ABSENT_FILE_LIMIT {
            return Err(format!("it is larger than {ABSENT_FILE_LIMIT} bytes"));
        }
        String::from_utf8(bytes).map_err(|_| "it is not UTF-8 text".to_owned())
    }

    /// Whether the file names GPU `index` of `count`.
    async fn names(&self, index: u8, count: u8) -> bool {
        let mut seen = self.seen.lock().await;
        let stamp = self.stamp().await;
        if seen.stamp.as_ref() != Some(&stamp) {
            let path = self.path.display();
            let text = match &stamp {
                Stamp::Missing => Ok(String::new()),
                Stamp::Unusable(reason) => Err(reason.clone()),
                Stamp::File { size, .. } if *size > ABSENT_FILE_LIMIT => {
                    Err(format!("it is larger than {ABSENT_FILE_LIMIT} bytes"))
                }
                Stamp::File { .. } => self.read().await,
            };
            match text {
                Ok(text) => {
                    let (absent, rejected) = parse(&text, count);
                    for entry in rejected.iter().take(REJECTED_LOG_LIMIT) {
                        tracing::warn!(%path, entry, "ignoring an entry of the absent GPU file that is not the id of a listed GPU");
                    }
                    if rejected.len() > REJECTED_LOG_LIMIT {
                        tracing::warn!(%path, entries = rejected.len(), "ignoring further entries of the absent GPU file");
                    }
                    tracing::info!(%path, ?absent, "read the absent GPUs");
                    seen.absent = absent;
                }
                Err(reason) => {
                    tracing::warn!(%path, reason, absent = ?seen.absent, "cannot use the absent GPU file; keeping the last list");
                }
            }
            seen.stamp = Some(stamp);
        }
        seen.absent.contains(&index)
    }
}

/// The number of the GPU that `id` names among `count` GPUs: `GPU_` and the
/// number as the BMC writes it.
fn gpu_index(id: &str, count: u8) -> Option<u8> {
    let number = id.strip_prefix("GPU_")?;
    let index = number.parse::<u8>().ok().filter(|index| *index < count)?;
    (index.to_string() == number).then_some(index)
}

/// The GPUs an absent file's text names, and its entries that name none.
fn parse(text: &str, count: u8) -> (BTreeSet<u8>, Vec<String>) {
    let mut absent = BTreeSet::new();
    let mut rejected = Vec::new();
    for entry in text
        .strip_prefix('\u{feff}')
        .unwrap_or(text)
        .split_whitespace()
    {
        match gpu_index(entry, count) {
            Some(index) => {
                absent.insert(index);
            }
            // Enough of the entry to recognize it in a log line.
            None => rejected.push(entry.chars().take(64).collect()),
        }
    }
    (absent, rejected)
}

impl Gpus {
    fn collection(&self, system: &str) -> Value {
        let members = (0..self.count)
            .map(|index| json!({"@odata.id": format!("{system}/Processors/GPU_{index}")}))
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
        let index = gpu_index(id, self.count)?;
        let absent = match &self.absent {
            Some(file) => file.names(index, self.count).await,
            None => false,
        };
        let status = if absent {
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
pub(crate) fn extend<S: Clone + Send + Sync + 'static>(
    router: Router<S>,
    state: &S,
    gpus: Arc<Gpus>,
) -> Router<S> {
    // The routes as they are without the GPUs, to ask for a system as the
    // profile serves it.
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
    let reads = request.method() == Method::GET || request.method() == Method::HEAD;
    match route.as_deref() {
        Some(SYSTEM_PATH) if reads => system(request, next).await,
        Some(COLLECTION_PATH | MEMBER_PATH) if reads => {
            processors(request, next, gpus, profile).await
        }
        _ => next.run(request).await,
    }
}

/// Serves the system with the `Processors` link. A HEAD is served from the
/// GET, so that it reports the length of the body a GET returns.
async fn system(mut request: Request, next: Next) -> Response {
    let head = request.method() == Method::HEAD;
    if head {
        *request.method_mut() = Method::GET;
    }
    let (mut parts, body) = next.run(request).await.into_parts();
    let Ok(bytes) = axum::body::to_bytes(body, usize::MAX).await else {
        return unreadable();
    };
    let bytes = if parts.status == StatusCode::OK {
        match link_processors(&bytes) {
            Some(Some(linked)) => linked,
            // The profile's own processors: its system as it is.
            Some(None) => bytes,
            None => return unreadable(),
        }
    } else {
        bytes
    };
    // The response's length is the body's, which the router fills in for a
    // GET; a HEAD has no body to measure.
    parts.headers.remove(CONTENT_LENGTH);
    if head {
        parts.headers.insert(CONTENT_LENGTH, bytes.len().into());
        return Response::from_parts(parts, Body::empty());
    }
    Response::from_parts(parts, Body::from(bytes))
}

/// The system with a `Processors` link added, `Some(None)` for a system that
/// has one already, and `None` for a body that is not a Redfish resource.
fn link_processors(system: &[u8]) -> Option<Option<Bytes>> {
    let Value::Object(mut resource) = serde_json::from_slice(system).ok()? else {
        return None;
    };
    if resource.contains_key("Processors") {
        return Some(None);
    }
    let processors = format!("{}/Processors", resource.get("@odata.id")?.as_str()?);
    resource.insert("Processors".to_owned(), json!({"@odata.id": processors}));
    serde_json::to_vec(&resource)
        .ok()
        .map(Bytes::from)
        .map(Some)
}

fn unreadable() -> Response {
    (
        StatusCode::INTERNAL_SERVER_ERROR,
        "could not read the system",
    )
        .into_response()
}

/// Serves the collection or a member where the profile has none.
async fn processors(request: Request, next: Next, gpus: Arc<Gpus>, profile: Router) -> Response {
    // The system as the request names it, which may be percent-encoded, and
    // the processor as the router decoded it.
    let named = request
        .uri()
        .path()
        .strip_prefix("/redfish/v1/Systems/")
        .and_then(|path| path.split('/').next())
        .map(|id| format!("/redfish/v1/Systems/{id}"));
    let (mut parts, body) = request.into_parts();
    let processor = Path::<HashMap<String, String>>::from_request_parts(&mut parts, &())
        .await
        .ok()
        .and_then(|Path(mut parameters)| parameters.remove(PROCESSOR_ID));
    let response = next.run(Request::from_parts(parts, body)).await;
    // The profile answers 404 for a system it does not have and for one
    // without processors. Only the second is the GPUs' to answer.
    if response.status() != StatusCode::NOT_FOUND {
        return response;
    }
    let Some(named) = named else {
        return response;
    };
    let Some(system) = system_without_processors(profile, &named).await else {
        return response;
    };
    let body = match processor {
        None => Some(gpus.collection(&system)),
        Some(id) => gpus.member(&system, &id).await,
    };
    match body {
        Some(body) => Json(body).into_response(),
        None => response,
    }
}

/// The `@odata.id` of the system the profile serves at `path`, if it serves
/// one there and that system has no processors of its own.
async fn system_without_processors(profile: Router, path: &str) -> Option<String> {
    let request = Request::get(path).body(Body::empty()).ok()?;
    let response = profile.oneshot(request).await.ok()?;
    if response.status() != StatusCode::OK {
        return None;
    }
    let bytes = axum::body::to_bytes(response.into_body(), usize::MAX)
        .await
        .ok()?;
    let system: Value = serde_json::from_slice(&bytes).ok()?;
    if system.get("Processors").is_some() {
        return None;
    }
    system.get("@odata.id")?.as_str().map(str::to_owned)
}

#[cfg(test)]
mod tests {
    use axum::routing::get;

    use super::*;

    fn gpus(count: u8, absent: Option<AbsentFile>) -> Arc<Gpus> {
        Arc::new(Gpus {
            count,
            manufacturer: "NVIDIA".to_owned(),
            model: "L40S".to_owned(),
            absent,
        })
    }

    /// Replaces the file the way its users should: a finished file renamed
    /// over it.
    fn replace(path: &std::path::Path, content: &[u8]) {
        let new = path.with_extension("new");
        std::fs::write(&new, content).unwrap();
        std::fs::rename(new, path).unwrap();
    }

    async fn absent(file: &AbsentFile, count: u8) -> Vec<u8> {
        let mut absent = vec![];
        for index in 0..count {
            if file.names(index, count).await {
                absent.push(index);
            }
        }
        absent
    }

    #[test]
    fn an_absent_file_names_gpus_by_their_exact_ids() {
        let names = |text: &str| {
            let (absent, rejected) = parse(text, 12);
            (absent.into_iter().collect::<Vec<_>>(), rejected)
        };
        let none = Vec::<String>::new();
        assert_eq!(names(""), (vec![], none.clone()));
        assert_eq!(names("GPU_1"), (vec![1], none.clone()));
        assert_eq!(names("GPU_11\n"), (vec![11], none.clone()));
        // Spaces, tabs and line ends, also CRLF, and a byte order mark.
        assert_eq!(
            names("\u{feff}GPU_1\r\n\tGPU_0  GPU_10\r\n\r\nGPU_1\n"),
            (vec![0, 1, 10], none)
        );
        // Anything else names no GPU; the other entries count.
        for entry in [
            "GPU_0,GPU_1",
            "gpu_1",
            "GPU_01",
            "GPU_+1",
            "GPU_",
            "GPU",
            "1",
            "GPU_12",
            "GPU_256",
            "GPU_1;",
            "\u{feff}GPU_1",
        ] {
            assert_eq!(
                names(&format!("GPU_3 {entry}\nGPU_2")),
                (vec![2, 3], vec![entry.to_owned()]),
                "{entry:?}"
            );
        }
        let (_, rejected) = parse(&"x".repeat(1000), 12);
        assert_eq!(rejected, ["x".repeat(64)]);
    }

    #[tokio::test]
    async fn an_absent_file_is_read_once_per_change() {
        let directory = tempfile::tempdir().unwrap();
        let path = directory.path().join("gpu-absent");
        let file = AbsentFile::new(path.clone());
        let reads = || file.reads.load(Ordering::Relaxed);

        // A missing file names none, and is not read.
        assert_eq!(absent(&file, 4).await, [0u8; 0]);
        assert_eq!(reads(), 0);
        replace(&path, b"GPU_1 GPU_3 GPU_9\n");
        for _ in 0..3 {
            assert_eq!(absent(&file, 4).await, [1, 3]);
        }
        assert_eq!(reads(), 1, "twelve requests, one read");
        replace(&path, b"GPU_0\n");
        assert_eq!(absent(&file, 4).await, [0]);
        assert_eq!(reads(), 2);
        // A link to a regular file is followed.
        std::fs::write(directory.path().join("list"), "GPU_2").unwrap();
        std::fs::remove_file(&path).unwrap();
        std::os::unix::fs::symlink(directory.path().join("list"), &path).unwrap();
        assert_eq!(absent(&file, 4).await, [2]);
        assert_eq!(reads(), 3);
        std::fs::remove_file(&path).unwrap();
        assert_eq!(absent(&file, 4).await, [0u8; 0]);
        assert_eq!(reads(), 3);
    }

    /// A file the BMC cannot use changes nothing: the list it read last
    /// stays, and it reads no more than the limit.
    #[tokio::test]
    async fn an_unusable_absent_file_keeps_the_last_list() {
        let directory = tempfile::tempdir().unwrap();
        let path = directory.path().join("gpu-absent");
        let oversize = [b"GPU_0 ".repeat(11_000), b"GPU_2".to_vec()].concat();
        assert!(oversize.len() as u64 > ABSENT_FILE_LIMIT);
        let not_utf8 = b"GPU_0\n\xff\n".to_vec();

        for last in [None, Some(&b"GPU_1\n"[..])] {
            let expected: &[u8] = if last.is_some() { &[1] } else { &[] };
            let file = AbsentFile::new(path.clone());
            let reset = || match last {
                Some(content) => replace(&path, content),
                None => {
                    std::fs::remove_file(&path).ok();
                }
            };
            let reads = || file.reads.load(Ordering::Relaxed);

            reset();
            assert_eq!(absent(&file, 3).await, expected);
            let read = reads();
            // Too large: refused by its size, without reading it.
            replace(&path, &oversize);
            assert_eq!(absent(&file, 3).await, expected, "oversize");
            assert_eq!(reads(), read, "an oversize file is not read");
            // The largest file is read, and one byte more is not.
            let mut largest = b"GPU_2 ".to_vec();
            largest.resize(ABSENT_FILE_LIMIT as usize, b'\n');
            replace(&path, &largest);
            assert_eq!(absent(&file, 3).await, [2]);
            reset();
            assert_eq!(absent(&file, 3).await, expected);

            replace(&path, &not_utf8);
            assert_eq!(absent(&file, 3).await, expected, "not UTF-8");

            // Not a regular file: a directory, and links to a device that
            // never ends and to a directory.
            reset();
            assert_eq!(absent(&file, 3).await, expected);
            let read = reads();
            std::fs::remove_file(&path).ok();
            std::fs::create_dir(&path).unwrap();
            assert_eq!(absent(&file, 3).await, expected, "directory");
            std::fs::remove_dir(&path).unwrap();
            for target in ["/dev/zero", "/"] {
                std::os::unix::fs::symlink(target, &path).unwrap();
                assert_eq!(absent(&file, 3).await, expected, "{target}");
                std::fs::remove_file(&path).unwrap();
            }
            assert_eq!(reads(), read, "only a regular file is read");

            // A usable file counts again.
            replace(&path, b"GPU_0 GPU_2");
            assert_eq!(absent(&file, 3).await, [0, 2]);
            std::fs::remove_file(&path).ok();
        }
    }

    async fn get_from(router: &Router, method: &str, path: &str) -> (StatusCode, String) {
        let request = Request::builder().method(method).uri(path);
        let response = router
            .clone()
            .oneshot(request.body(Body::empty()).unwrap())
            .await
            .unwrap();
        let status = response.status();
        let bytes = axum::body::to_bytes(response.into_body(), usize::MAX)
            .await
            .unwrap();
        (status, String::from_utf8(bytes.to_vec()).unwrap())
    }

    /// A profile that lists processors of its own keeps them: its system,
    /// collection and members are served as they are.
    #[tokio::test]
    async fn a_profile_with_processors_is_left_alone() {
        const SYSTEM: &str = r#"{ "@odata.id": "/redfish/v1/Systems/1", "Processors": {"@odata.id": "/redfish/v1/Systems/1/Processors"} }"#;
        const COLLECTION: &str =
            r#"{"Members": [{"@odata.id": "/redfish/v1/Systems/1/Processors/CPU_0"}]}"#;
        const MEMBER: &str = r#"{"Id": "CPU_0", "ProcessorType": "CPU"}"#;
        let own = Router::new()
            .route(SYSTEM_PATH, get(|| async { SYSTEM }))
            .route(COLLECTION_PATH, get(|| async { COLLECTION }))
            .route(
                MEMBER_PATH,
                get(|Path((_, id)): Path<(String, String)>| async move {
                    if id == "CPU_0" {
                        MEMBER.into_response()
                    } else {
                        StatusCode::NOT_FOUND.into_response()
                    }
                }),
            );
        let router = extend(own.clone(), &(), gpus(2, None));
        for path in [
            "/redfish/v1/Systems/1",
            "/redfish/v1/Systems/1/Processors",
            "/redfish/v1/Systems/1/Processors/CPU_0",
            "/redfish/v1/Systems/1/Processors/GPU_0",
        ] {
            for method in ["GET", "HEAD"] {
                assert_eq!(
                    get_from(&router, method, path).await,
                    get_from(&own, method, path).await,
                    "{method} {path}"
                );
            }
        }
        assert_eq!(
            get_from(&router, "GET", "/redfish/v1/Systems/1").await,
            (StatusCode::OK, SYSTEM.to_owned())
        );
        assert_eq!(
            get_from(&router, "GET", "/redfish/v1/Systems/1/Processors/GPU_0")
                .await
                .0,
            StatusCode::NOT_FOUND
        );
    }

    /// A system the layer cannot add the link to is an error, not a system
    /// without GPUs; and no GPUs are served for it.
    #[tokio::test]
    async fn a_system_that_is_not_a_resource_is_an_error() {
        for body in ["not JSON", "[1]", r#"{"Id": "1"}"#, r#"{"@odata.id": 1}"#] {
            let profile = Router::new()
                .route(SYSTEM_PATH, get(move || async move { body }))
                .route(COLLECTION_PATH, get(|| async { StatusCode::NOT_FOUND }));
            let router = extend(profile, &(), gpus(2, None));
            for method in ["GET", "HEAD"] {
                assert_eq!(
                    get_from(&router, method, "/redfish/v1/Systems/1").await.0,
                    StatusCode::INTERNAL_SERVER_ERROR,
                    "{method} {body}"
                );
            }
            assert_eq!(
                get_from(&router, "GET", "/redfish/v1/Systems/1/Processors")
                    .await
                    .0,
                StatusCode::NOT_FOUND,
                "{body}"
            );
        }
    }
}
