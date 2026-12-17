// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//! The simulated GPUs of a host BMC's processor inventory; see `gpu.rs`.

use super::*;

const HPE: [&str; 2] = ["--hardware-profile", "hpe_proliant_dl380a_gen11"];
const SYSTEM: &str = "/redfish/v1/Systems/1";
const PROCESSORS: &str = "/redfish/v1/Systems/1/Processors";

/// The status and exact body of a GET.
async fn raw(bmc: &Fixture, path: &str) -> (StatusCode, String) {
    send(bmc, "GET", path).await
}

async fn send(bmc: &Fixture, method: &str, path: &str) -> (StatusCode, String) {
    let (status, _, body) = send_to(&bmc.bmc.router, method, path, None).await;
    (status, body)
}

async fn send_to(
    router: &axum::Router,
    method: &str,
    path: &str,
    authorization: Option<&str>,
) -> (StatusCode, axum::http::HeaderMap, String) {
    let mut request = Request::builder().method(method).uri(path);
    if let Some(authorization) = authorization {
        request = request.header("authorization", authorization);
    }
    let response = router
        .clone()
        .oneshot(request.body(Body::empty()).unwrap())
        .await
        .unwrap();
    let status = response.status();
    let headers = response.headers().clone();
    let bytes = axum::body::to_bytes(response.into_body(), usize::MAX)
        .await
        .unwrap();
    (status, headers, String::from_utf8(bytes.to_vec()).unwrap())
}

/// The profile's router as bmc-mock builds it, with nothing of the adapter's
/// added, on the backend of a running BMC.
fn profile_router(bmc: &Fixture, options: &[&str]) -> axum::Router {
    let args = args(options, bmc.directory.path());
    let (devices, _) = args.virtual_media();
    let (router, _) = bmc_mock::machine_router_with_extension(
        &args.machine_info().unwrap(),
        bmc.bmc.callbacks.clone(),
        String::default(),
        args.redfish_auth,
        MachineRouterOptions {
            virtual_media_devices: Some(devices),
            ..MachineRouterOptions::default()
        },
        |router, _| router,
    );
    router
}

/// Replaces a file the way the absent file's users should: a finished file
/// renamed over it.
fn replace(path: &std::path::Path, content: &[u8]) {
    let new = path.with_extension("new");
    std::fs::write(&new, content).unwrap();
    std::fs::rename(new, path).unwrap();
}

/// A BMC with `count` GPUs and an absent file, and that file's path.
async fn with_absent_file(count: &str) -> (Fixture, tempfile::TempDir, std::path::PathBuf) {
    let directory = tempfile::tempdir().unwrap();
    let absent = directory.path().join("gpu-absent");
    let bmc = Fixture::start(
        &[
            &HPE[..],
            &[
                "--gpu-count",
                count,
                "--gpu-model",
                "L40S",
                "--gpu-absent-file",
                absent.to_str().unwrap(),
            ],
        ]
        .concat(),
    )
    .await;
    (bmc, directory, absent)
}

/// The `Status` of every GPU, read as the collection with its members.
async fn states(bmc: &Fixture) -> Vec<Value> {
    let (status, collection) = bmc
        .request(
            "GET",
            &format!("{PROCESSORS}?$expand=.($levels=1)"),
            json!({}),
        )
        .await;
    assert_eq!(status, StatusCode::OK);
    collection["Members"]
        .as_array()
        .unwrap()
        .iter()
        .map(|member| member["Status"].clone())
        .collect()
}

fn enabled() -> Value {
    json!({"State": "Enabled", "Health": "OK"})
}

fn missing() -> Value {
    json!({"State": "Absent"})
}

fn gpu(id: &str, status: Value) -> Value {
    json!({
        "@odata.id": format!("{PROCESSORS}/{id}"),
        "@odata.type": "#Processor.v1_20_0.Processor",
        "Id": id,
        "Name": "Processor",
        "ProcessorType": "GPU",
        "Manufacturer": "NVIDIA",
        "Model": "L40S",
        "Status": status,
    })
}

/// Without GPUs the BMC answers as the profile does: no `Processors` link on
/// the system and 404 for the collection and its members. Nothing is added to
/// the router, so its answers are those of bmc-mock's own router, byte for
/// byte, and an explicit count of 0 is the same BMC.
#[tokio::test]
async fn no_gpus_leaves_the_profiles_answers_unchanged() {
    for profile in ["hpe_proliant_dl380a_gen11", "supermicro_x13"] {
        let host = ["--hardware-profile", profile];
        let default = Fixture::start(&host).await;
        assert!(args(&host, default.directory.path()).gpus().is_none());
        assert!(
            args(
                &[&host[..], &["--gpu-count", "0"]].concat(),
                default.directory.path()
            )
            .gpus()
            .is_none()
        );
        // bmc-mock's router for the profile. It has a state of its own,
        // which has not learned the host's power state from the backend, so
        // its system is compared without that property.
        let own = profile_router(&default, &host);
        let json = |(status, _, body): (StatusCode, axum::http::HeaderMap, String)| {
            assert_eq!(status, StatusCode::OK, "{profile}");
            serde_json::from_str::<Value>(&body).unwrap()
        };
        let mut running = json(send_to(&default.bmc.router, "GET", SYSTEM, None).await);
        assert_eq!(
            running.as_object_mut().unwrap().remove("PowerState"),
            Some(json!("On")),
            "{profile}"
        );
        assert_eq!(
            running,
            json(send_to(&own, "GET", SYSTEM, None).await),
            "{profile}"
        );
        for method in ["GET", "HEAD"] {
            for path in [
                PROCESSORS,
                &format!("{PROCESSORS}/GPU_0"),
                &format!("{PROCESSORS}?$expand=.($levels=1)"),
            ] {
                assert_eq!(
                    send_to(&default.bmc.router, method, path, None).await,
                    send_to(&own, method, path, None).await,
                    "{profile} {method} {path}"
                );
            }
        }
        let zero = Fixture::start(&[&host[..], &["--gpu-count", "0"]].concat()).await;
        let (status, system) = default.request("GET", SYSTEM, json!({})).await;
        assert_eq!(status, StatusCode::OK, "{profile}");
        assert!(system.get("Processors").is_none(), "{profile}: {system}");
        for path in [PROCESSORS, &format!("{PROCESSORS}/GPU_0")] {
            assert_eq!(
                raw(&default, path).await.0,
                StatusCode::NOT_FOUND,
                "{profile} {path}"
            );
        }
        for path in [
            SYSTEM,
            PROCESSORS,
            &format!("{PROCESSORS}/GPU_0"),
            &format!("{PROCESSORS}?$expand=.($levels=1)"),
        ] {
            assert_eq!(
                raw(&zero, path).await,
                raw(&default, path).await,
                "{profile} {path}"
            );
        }
        default.stop().await;
        zero.stop().await;
    }
}

#[tokio::test]
async fn lists_the_configured_gpus_as_processors() {
    for profile in ["hpe_proliant_dl380a_gen11", "supermicro_x13"] {
        let host = ["--hardware-profile", profile];
        let default = Fixture::start(&host).await;
        let bmc =
            Fixture::start(&[&host[..], &["--gpu-count", "2", "--gpu-model", "L40S"]].concat())
                .await;

        // The system gains the link and is otherwise the profile's.
        let (_, expected) = default.request("GET", SYSTEM, json!({})).await;
        let (status, mut system) = bmc.request("GET", SYSTEM, json!({})).await;
        assert_eq!(status, StatusCode::OK, "{profile}");
        assert_eq!(
            system
                .as_object_mut()
                .unwrap()
                .remove("Processors")
                .unwrap(),
            json!({"@odata.id": PROCESSORS}),
            "{profile}"
        );
        assert_eq!(system, expected, "{profile}");

        let (status, collection) = bmc.request("GET", PROCESSORS, json!({})).await;
        assert_eq!(status, StatusCode::OK, "{profile}");
        assert_eq!(
            collection,
            json!({
                "@odata.id": PROCESSORS,
                "@odata.type": "#ProcessorCollection.ProcessorCollection",
                "Name": "Processors Collection",
                "Members@odata.count": 2,
                "Members": [
                    {"@odata.id": format!("{PROCESSORS}/GPU_0")},
                    {"@odata.id": format!("{PROCESSORS}/GPU_1")},
                ],
            }),
            "{profile}"
        );
        let enabled = json!({"State": "Enabled", "Health": "OK"});
        for id in ["GPU_0", "GPU_1"] {
            let (status, member) = bmc
                .request("GET", &format!("{PROCESSORS}/{id}"), json!({}))
                .await;
            assert_eq!(status, StatusCode::OK, "{profile} {id}");
            assert_eq!(member, gpu(id, enabled.clone()), "{profile} {id}");
        }
        // A reader that asks for the members with the collection gets them.
        let (status, expanded) = bmc
            .request(
                "GET",
                &format!("{PROCESSORS}?$expand=.($levels=1)"),
                json!({}),
            )
            .await;
        assert_eq!(status, StatusCode::OK, "{profile}");
        assert_eq!(
            expanded["Members"],
            json!([gpu("GPU_0", enabled.clone()), gpu("GPU_1", enabled)]),
            "{profile}"
        );

        // A HEAD answers like the profile's for a collection of its own.
        let own = send(&bmc, "HEAD", "/redfish/v1/Systems").await;
        assert_eq!(own, (StatusCode::OK, String::new()), "{profile}");
        for path in [PROCESSORS, &format!("{PROCESSORS}/GPU_1")] {
            assert_eq!(send(&bmc, "HEAD", path).await, own, "{profile} {path}");
            assert_eq!(
                send(&default, "HEAD", path).await.0,
                StatusCode::NOT_FOUND,
                "{profile} {path}"
            );
        }
        // A HEAD reports what its GET returns, also for the system, whose
        // body is longer than the profile's by the link.
        for path in [SYSTEM, PROCESSORS, &format!("{PROCESSORS}/GPU_1")] {
            let (status, got, body) = send_to(&bmc.bmc.router, "GET", path, None).await;
            assert_eq!(status, StatusCode::OK, "{profile} {path}");
            assert_eq!(
                got["content-length"],
                body.len().to_string().as_str(),
                "{profile} {path}"
            );
            assert_eq!(
                send_to(&bmc.bmc.router, "HEAD", path, None).await,
                (status, got, String::new()),
                "{profile} {path}"
            );
        }

        // A percent-encoded id names the same system and the same GPU, and
        // the resources name themselves as the profile names the system.
        for (encoded, plain) in [
            ("/redfish/v1/Systems/%31", SYSTEM.to_owned()),
            ("/redfish/v1/Systems/%31/Processors", PROCESSORS.to_owned()),
            (
                "/redfish/v1/Systems/%31/Processors/GPU%5F1",
                format!("{PROCESSORS}/GPU_1"),
            ),
        ] {
            assert_eq!(
                raw(&bmc, encoded).await,
                raw(&bmc, &plain).await,
                "{profile} {encoded}"
            );
            assert_eq!(raw(&bmc, encoded).await.0, StatusCode::OK, "{encoded}");
        }
        assert_eq!(
            send(&bmc, "HEAD", &format!("{PROCESSORS}/GPU_2")).await.0,
            StatusCode::NOT_FOUND,
            "{profile}"
        );

        // Only the listed GPUs of the BMC's own system exist.
        for path in [
            &format!("{PROCESSORS}/GPU_2"),
            &format!("{PROCESSORS}/CPU_0"),
            "/redfish/v1/Systems/missing/Processors",
            "/redfish/v1/Systems/missing/Processors/GPU_0",
        ] {
            assert_eq!(
                raw(&bmc, path).await,
                raw(&default, path).await,
                "{profile} {path}"
            );
            assert_eq!(
                raw(&bmc, path).await.0,
                StatusCode::NOT_FOUND,
                "{profile} {path}"
            );
        }
        default.stop().await;
        bmc.stop().await;
    }
}

#[tokio::test]
async fn reports_the_configured_manufacturer() {
    let bmc = Fixture::start(
        &[
            &HPE[..],
            &[
                "--gpu-count",
                "1",
                "--gpu-model",
                "Example GPU 1",
                "--gpu-manufacturer",
                "Example Corp.",
            ],
        ]
        .concat(),
    )
    .await;
    let (_, member) = bmc
        .request("GET", &format!("{PROCESSORS}/GPU_0"), json!({}))
        .await;
    assert_eq!(member["Manufacturer"], "Example Corp.");
    assert_eq!(member["Model"], "Example GPU 1");
    bmc.stop().await;
}

/// The absent file names the GPUs whose slots are empty. The BMC looks at it
/// for each request: the GPU stays listed and reports `Absent` while it is
/// named.
#[tokio::test]
async fn the_absent_file_marks_a_gpu_absent_without_a_restart() {
    let (bmc, _directory, absent) = with_absent_file("3").await;

    // No file yet: every GPU is present.
    assert_eq!(states(&bmc).await, vec![enabled(); 3]);

    replace(&absent, b"GPU_1\n");
    assert_eq!(states(&bmc).await, [enabled(), missing(), enabled()]);
    let (status, member) = bmc
        .request("GET", &format!("{PROCESSORS}/GPU_1"), json!({}))
        .await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(member, gpu("GPU_1", missing()));
    let (_, collection) = bmc.request("GET", PROCESSORS, json!({})).await;
    assert_eq!(collection["Members@odata.count"], 3);

    // Several ids, and entries that are not ids of its GPUs, which it ignores.
    replace(&absent, b"GPU_0 GPU_7\r\n\n\tGPU_2\nGPU\n");
    assert_eq!(states(&bmc).await, [missing(), enabled(), missing()]);

    replace(&absent, b"");
    assert_eq!(states(&bmc).await, vec![enabled(); 3]);
    // Written in place, as a shell redirect does.
    std::fs::write(&absent, "GPU_2").unwrap();
    assert_eq!(states(&bmc).await, [enabled(), enabled(), missing()]);
    std::fs::remove_file(&absent).unwrap();
    assert_eq!(states(&bmc).await, vec![enabled(); 3]);
    bmc.stop().await;
}

/// Only exact ids name a GPU. A byte order mark before the first is not part
/// of it.
#[tokio::test]
async fn the_absent_file_names_gpus_by_their_exact_ids() {
    let (bmc, _directory, absent) = with_absent_file("3").await;
    for entry in ["GPU_0,GPU_1", "gpu_1", "GPU_01", "GPU_3", "1"] {
        replace(&absent, format!("{entry}\nGPU_2\n").as_bytes());
        assert_eq!(
            states(&bmc).await,
            [enabled(), enabled(), missing()],
            "{entry}"
        );
    }
    replace(&absent, "\u{feff}GPU_1\r\n".as_bytes());
    assert_eq!(states(&bmc).await, [enabled(), missing(), enabled()]);
    bmc.stop().await;
}

/// A file the BMC cannot use does not make an absent GPU present again: the
/// list it read last stays until a usable file replaces it.
#[tokio::test]
async fn an_unusable_absent_file_keeps_the_last_list() {
    let (bmc, _directory, absent) = with_absent_file("3").await;
    let last = [enabled(), missing(), enabled()];
    let oversize = b"GPU_0 GPU_1 GPU_2\n".repeat(64 * 1024 / 18 + 1);
    for unusable in [&b"GPU_0\n\xff"[..], &oversize] {
        replace(&absent, b"GPU_1");
        assert_eq!(states(&bmc).await, last);
        replace(&absent, unusable);
        assert_eq!(states(&bmc).await, last, "{} bytes", unusable.len());
    }
    replace(&absent, b"GPU_1");
    assert_eq!(states(&bmc).await, last);
    std::fs::remove_file(&absent).unwrap();
    std::fs::create_dir(&absent).unwrap();
    assert_eq!(states(&bmc).await, last, "a directory");
    std::fs::remove_dir(&absent).unwrap();
    std::os::unix::fs::symlink("/dev/zero", &absent).unwrap();
    assert_eq!(states(&bmc).await, last, "a link to a device");
    std::fs::remove_file(&absent).unwrap();
    assert_eq!(states(&bmc).await, vec![enabled(); 3], "no file");
    bmc.stop().await;

    // A BMC that never read a usable file reports every GPU present.
    let (bmc, _directory, absent) = with_absent_file("3").await;
    replace(&absent, &oversize);
    assert_eq!(states(&bmc).await, vec![enabled(); 3]);
    bmc.stop().await;
}

/// Reading the largest collection with all its members while the absent file
/// is far over the limit reads none of it and answers.
#[tokio::test]
async fn an_oversize_absent_file_is_not_read_for_any_member() {
    let (bmc, _directory, absent) = with_absent_file("255").await;
    replace(&absent, b"GPU_200\n");
    let mut expected = vec![enabled(); 255];
    expected[200] = missing();
    assert_eq!(states(&bmc).await, expected);
    replace(&absent, &b"GPU_0 GPU_1\n".repeat(2 * 1024 * 1024));
    assert_eq!(states(&bmc).await, expected);
    bmc.stop().await;
}

/// The GPUs are behind the BMC's Redfish authentication like the profile's
/// own resources.
#[tokio::test]
async fn gpus_require_redfish_authentication() {
    let bmc = Fixture::start(
        &[
            &HPE[..],
            &["--gpu-count", "1", "--gpu-model", "L40S", "--redfish-auth"],
        ]
        .concat(),
    )
    .await;
    // HPE iLO serves every resource with its factory credentials.
    let credentials = format!(
        "{}:{}",
        bmc_mock::DUMMY_FACTORY_USERNAME,
        bmc_mock::DUMMY_FACTORY_PASSWORD
    );
    let authorization = format!("Basic {}", base64(credentials.as_bytes()));
    let wrong = format!("Basic {}", base64(b"root:wrong"));
    for path in [PROCESSORS, &format!("{PROCESSORS}/GPU_0")] {
        assert_eq!(raw(&bmc, path).await.0, StatusCode::UNAUTHORIZED, "{path}");
        let (status, _, _) = send_to(&bmc.bmc.router, "GET", path, Some(&wrong)).await;
        assert_eq!(status, StatusCode::UNAUTHORIZED, "{path}");
    }
    let get = |path: String| {
        let router = bmc.bmc.router.clone();
        let authorization = authorization.clone();
        async move {
            let (status, _, body) = send_to(&router, "GET", &path, Some(&authorization)).await;
            assert_eq!(status, StatusCode::OK, "{path}");
            serde_json::from_str::<Value>(&body).unwrap()
        }
    };
    assert_eq!(
        get(SYSTEM.to_owned()).await["Processors"],
        json!({"@odata.id": PROCESSORS})
    );
    assert_eq!(get(PROCESSORS.to_owned()).await["Members@odata.count"], 1);
    assert_eq!(
        get(format!("{PROCESSORS}/GPU_0")).await,
        gpu("GPU_0", enabled())
    );
    assert_eq!(
        get(format!("{PROCESSORS}?$expand=.($levels=1)")).await["Members"],
        json!([gpu("GPU_0", enabled())])
    );
    bmc.stop().await;
}

/// Base64, for an HTTP Basic `Authorization` header.
fn base64(bytes: &[u8]) -> String {
    const ALPHABET: &[u8] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut encoded = String::new();
    for chunk in bytes.chunks(3) {
        let group = chunk
            .iter()
            .fold(0u32, |group, byte| group << 8 | u32::from(*byte))
            << (8 * (3 - chunk.len()));
        for position in 0..4 {
            encoded.push(if position <= chunk.len() {
                ALPHABET[(group >> (18 - 6 * position) & 63) as usize] as char
            } else {
                '='
            });
        }
    }
    encoded
}

#[test]
fn gpu_options_are_validated_before_the_bmc_starts() {
    assert_eq!(
        base64(b"root:factory_password"),
        "cm9vdDpmYWN0b3J5X3Bhc3N3b3Jk"
    );
    assert_eq!(base64(b"ab"), "YWI=");
    assert_eq!(base64(b"a"), "YQ==");

    let directory = tempfile::tempdir().unwrap();
    let valid = |options: &[&str]| args(options, directory.path()).machine_info().is_ok();
    let gpus = ["--gpu-count", "2", "--gpu-model", "L40S"];
    for profile in ["hpe_proliant_dl380a_gen11", "supermicro_x13"] {
        let host = ["--hardware-profile", profile];
        assert!(valid(&[&host[..], &gpus[..]].concat()), "{profile}");
        // A count needs a model, and the other options need a count.
        assert!(!valid(&[&host[..], &["--gpu-count", "2"]].concat()));
        for option in [
            &["--gpu-model", "L40S"][..],
            &["--gpu-manufacturer", "NVIDIA"][..],
            &["--gpu-absent-file", "/run/gpu-absent"][..],
            &["--gpu-count", "0", "--gpu-model", "L40S"][..],
        ] {
            assert!(!valid(&[&host[..], option].concat()), "{option:?}");
        }
    }
    // A DPU BMC and the profiles that are not these servers refuse GPUs.
    for options in [
        &[
            "--machine-role",
            "dpu",
            "--hardware-profile",
            "hpe_proliant_dl380a_gen11",
        ][..],
        &["--hardware-profile", "generic_ami"][..],
        &["--hardware-profile", "nvidia_switch_n5700_ld"][..],
    ] {
        assert!(valid(options), "{options:?}");
        assert!(!valid(&[options, &gpus[..]].concat()), "{options:?}");
    }
    for invalid in ["", " L40S", "L40S ", "L40S\n", "L40\u{e9}"] {
        for option in ["--gpu-model", "--gpu-manufacturer"] {
            assert!(
                Args::try_parse_from([
                    "vm-bmc-mock",
                    option,
                    invalid,
                    "--libvirt-domain",
                    "power-target",
                ])
                .is_err(),
                "{option} {invalid:?}"
            );
        }
    }
    assert!(
        Args::try_parse_from([
            "vm-bmc-mock",
            "--gpu-count",
            "256",
            "--libvirt-domain",
            "power-target",
        ])
        .is_err()
    );
}
