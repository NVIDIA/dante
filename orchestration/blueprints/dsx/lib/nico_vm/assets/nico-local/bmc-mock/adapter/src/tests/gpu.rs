// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//! The simulated GPUs of a host BMC's processor inventory; see `gpu.rs`.

use super::*;

const HPE: [&str; 2] = ["--hardware-profile", "hpe_proliant_dl380a_gen11"];
const SYSTEM: &str = "/redfish/v1/Systems/1";
const PROCESSORS: &str = "/redfish/v1/Systems/1/Processors";

/// The status and exact body of a GET.
async fn raw(bmc: &Fixture, path: &str) -> (StatusCode, Vec<u8>) {
    send(bmc, "GET", path).await
}

async fn send(bmc: &Fixture, method: &str, path: &str) -> (StatusCode, Vec<u8>) {
    let request = Request::builder().method(method).uri(path);
    let response = bmc
        .bmc
        .router
        .clone()
        .oneshot(request.body(Body::empty()).unwrap())
        .await
        .unwrap();
    let status = response.status();
    let bytes = axum::body::to_bytes(response.into_body(), usize::MAX)
        .await
        .unwrap();
    (status, bytes.to_vec())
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
/// the system and 404 for the collection and its members. An explicit count
/// of 0 is the same BMC, byte for byte.
#[tokio::test]
async fn no_gpus_leaves_the_profiles_answers_unchanged() {
    for profile in ["hpe_proliant_dl380a_gen11", "supermicro_x13"] {
        let host = ["--hardware-profile", profile];
        let default = Fixture::start(&host).await;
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
        assert_eq!(own, (StatusCode::OK, vec![]), "{profile}");
        for path in [PROCESSORS, &format!("{PROCESSORS}/GPU_1")] {
            assert_eq!(send(&bmc, "HEAD", path).await, own, "{profile} {path}");
            assert_eq!(
                send(&default, "HEAD", path).await.0,
                StatusCode::NOT_FOUND,
                "{profile} {path}"
            );
        }
        assert_eq!(
            send(&bmc, "HEAD", SYSTEM).await,
            send(&default, "HEAD", SYSTEM).await,
            "{profile}"
        );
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

/// The absent file names the GPUs whose slots are empty. The BMC reads it for
/// each request: the GPU stays listed and reports `Absent` while it is named.
#[tokio::test]
async fn the_absent_file_marks_a_gpu_absent_without_a_restart() {
    let directory = tempfile::tempdir().unwrap();
    let absent = directory.path().join("gpu-absent");
    let bmc = Fixture::start(
        &[
            &HPE[..],
            &[
                "--gpu-count",
                "3",
                "--gpu-model",
                "L40S",
                "--gpu-absent-file",
                absent.to_str().unwrap(),
            ],
        ]
        .concat(),
    )
    .await;
    let states = || async {
        let (status, collection) = bmc
            .request(
                "GET",
                &format!("{PROCESSORS}?$expand=.($levels=1)"),
                json!({}),
            )
            .await;
        assert_eq!(status, StatusCode::OK);
        assert_eq!(collection["Members@odata.count"], 3);
        collection["Members"]
            .as_array()
            .unwrap()
            .iter()
            .map(|member| member["Status"].clone())
            .collect::<Vec<_>>()
    };
    let enabled = json!({"State": "Enabled", "Health": "OK"});
    let missing = json!({"State": "Absent"});

    // No file yet: every GPU is present.
    assert_eq!(states().await, vec![enabled.clone(); 3]);

    std::fs::write(&absent, "GPU_1\n").unwrap();
    assert_eq!(
        states().await,
        [enabled.clone(), missing.clone(), enabled.clone()]
    );
    let (status, member) = bmc
        .request("GET", &format!("{PROCESSORS}/GPU_1"), json!({}))
        .await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(member, gpu("GPU_1", missing.clone()));

    // Several ids, and ids the BMC does not list, which it ignores.
    std::fs::write(&absent, "GPU_0 GPU_7\n\nGPU_2\nGPU\n").unwrap();
    assert_eq!(
        states().await,
        [missing.clone(), enabled.clone(), missing.clone()]
    );

    std::fs::write(&absent, "").unwrap();
    assert_eq!(states().await, vec![enabled.clone(); 3]);
    std::fs::write(&absent, "GPU_2").unwrap();
    assert_eq!(states().await, [enabled.clone(), enabled.clone(), missing]);
    std::fs::remove_file(&absent).unwrap();
    assert_eq!(states().await, vec![enabled; 3]);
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
    for path in [PROCESSORS, &format!("{PROCESSORS}/GPU_0")] {
        assert_eq!(raw(&bmc, path).await.0, StatusCode::UNAUTHORIZED, "{path}");
    }
    bmc.stop().await;
}

#[test]
fn gpu_options_are_validated_before_the_bmc_starts() {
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
