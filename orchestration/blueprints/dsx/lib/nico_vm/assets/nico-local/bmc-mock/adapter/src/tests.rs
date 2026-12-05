// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

//! End-to-end tests: the adapter's CLI, upstream's libvirt actor and Redfish
//! router, and `testdata/vm-bmc-virsh` standing in for the shim.

use std::time::Duration;

use axum::body::Body;
use axum::http::{Request, StatusCode};
use serde_json::{Value, json};
use tower::ServiceExt;

use super::*;

const IMAGE: &str = "http://example.com/config.img";
const SHIM: &str = concat!(env!("CARGO_MANIFEST_DIR"), "/testdata/vm-bmc-virsh");

async fn request(
    router: &axum::Router,
    method: &str,
    path: &str,
    body: Value,
) -> (StatusCode, Value) {
    let response = router
        .clone()
        .oneshot(
            Request::builder()
                .method(method)
                .uri(path)
                .header("content-type", "application/json")
                .body(Body::from(body.to_string()))
                .unwrap(),
        )
        .await
        .unwrap();
    let status = response.status();
    let bytes = axum::body::to_bytes(response.into_body(), usize::MAX)
        .await
        .unwrap();
    (
        status,
        serde_json::from_slice(&bytes).unwrap_or(Value::Null),
    )
}

fn args(options: &[&str], directory: &std::path::Path) -> Args {
    let uri = format!("test://{}", directory.display());
    let mut command_line = vec!["vm-bmc-mock"];
    command_line.extend_from_slice(options);
    command_line.extend_from_slice(&[
        "--libvirt-domain",
        "power-target",
        "--libvirt-uri",
        &uri,
        "--virsh-path",
        SHIM,
    ]);
    Args::try_parse_from(command_line).unwrap()
}

/// A VM BMC running against the shim stand-in in a temporary control directory.
struct Fixture {
    directory: tempfile::TempDir,
    bmc: VmBmc,
    stop: CancellationToken,
    tasks: JoinSet<()>,
}

impl Fixture {
    async fn start(options: &[&str]) -> Self {
        let directory = tempfile::tempdir().unwrap();
        Self::start_in(directory, options).await
    }

    async fn start_in(directory: tempfile::TempDir, options: &[&str]) -> Self {
        let control = directory.path();
        std::fs::write(control.join("power"), "running\n").unwrap();
        if !control.join("selection").exists() {
            std::fs::write(
                control.join("selection"),
                r#"{"pending":{"boot_device":"disk"}}"#,
            )
            .unwrap();
        }
        let args = args(options, control);
        let stop = CancellationToken::new();
        let mut tasks = JoinSet::new();
        let bmc = start(&args, &mut tasks, stop.clone()).await.unwrap();
        Self {
            directory,
            bmc,
            stop,
            tasks,
        }
    }

    async fn request(&self, method: &str, path: &str, body: Value) -> (StatusCode, Value) {
        request(&self.bmc.router, method, path, body).await
    }

    async fn system(&self) -> String {
        let (_, systems) = self.request("GET", "/redfish/v1/Systems", json!({})).await;
        systems["Members"][0]["@odata.id"]
            .as_str()
            .unwrap()
            .to_owned()
    }

    /// The shim commands run so far.
    fn log(&self) -> Vec<String> {
        std::fs::read_to_string(self.directory.path().join("log"))
            .unwrap_or_default()
            .lines()
            .map(str::to_owned)
            .collect()
    }

    /// Waits for the backend to run one of `commands` after the first `skip`
    /// shim commands, and returns the one it ran.
    async fn wait_for_command(&self, skip: usize, commands: &[&str]) -> String {
        for _ in 0..500 {
            if let Some(command) = self.log()[skip.min(self.log().len())..]
                .iter()
                .find(|command| commands.contains(&command.as_str()))
            {
                return command.clone();
            }
            tokio::time::sleep(Duration::from_millis(10)).await;
        }
        panic!("none of {commands:?} ran: {:?}", self.log());
    }

    /// Stops the BMC after its final save, and returns its control directory.
    async fn stop(mut self) -> tempfile::TempDir {
        self.bmc.callbacks.finish().await.unwrap();
        drop(self.bmc);
        self.stop.cancel();
        self.tasks.shutdown().await;
        self.directory
    }
}

#[tokio::test]
async fn serves_media_identity_and_boots_the_exact_medium_once() {
    let directory = tempfile::tempdir().unwrap();
    std::fs::write(
        directory.path().join("selection"),
        r#"{"pending":{"boot_device":"network"}}"#,
    )
    .unwrap();
    let bmc = Fixture::start_in(
        directory,
        &[
            "--machine-role",
            "dpu",
            "--hardware-profile",
            "dell_poweredge_r750",
        ],
    )
    .await;
    let drive = format!("{}/VirtualMedia/ConfigCd", bmc.system().await);
    let drive = drive.as_str();
    let boot = format!("{drive}/Actions/Oem/VM.BootOnce");
    let intent = json!({"Image": IMAGE, "MediaId": "media-1"});

    let (status, body) = bmc.request("GET", drive, json!({})).await;
    assert_eq!(status, StatusCode::OK);
    assert!(body.get("Oem").is_none(), "an empty drive has no identity");
    let (status, _) = bmc.request("POST", &boot, intent.clone()).await;
    assert_eq!(status, StatusCode::BAD_REQUEST, "nothing is inserted");

    for write_protected in [false, true] {
        let (status, _) = bmc
            .request(
                "POST",
                &format!("{drive}/Actions/VirtualMedia.InsertMedia"),
                json!({"Image": IMAGE, "WriteProtected": write_protected}),
            )
            .await;
        assert_eq!(status, StatusCode::NO_CONTENT);
        let (_, body) = bmc.request("GET", drive, json!({})).await;
        if write_protected {
            assert_eq!(body["Oem"]["VM"]["MediaId"], "media-1");
            assert_eq!(body["Actions"]["Oem"]["#VM.BootOnce"]["target"], boot);
            assert_eq!(body["Image"], IMAGE, "bmc-mock's resource is kept");
        } else {
            assert!(body.get("Oem").is_none(), "writable media has no identity");
            let (status, _) = bmc.request("POST", &boot, intent.clone()).await;
            assert_eq!(status, StatusCode::BAD_REQUEST);
        }
    }

    for invalid in [
        json!({"Image": IMAGE, "MediaId": "stale"}),
        json!({"Image": "http://example.com/other.img", "MediaId": "media-1"}),
        json!({"Image": IMAGE, "MediaId": ""}),
        json!({"Image": IMAGE}),
    ] {
        let (status, _) = bmc.request("POST", &boot, invalid.clone()).await;
        assert_eq!(status, StatusCode::BAD_REQUEST, "{invalid}");
    }

    let before = bmc.log().len();
    let (status, body) = bmc.request("POST", &boot, intent.clone()).await;
    assert_eq!(status, StatusCode::OK, "{body}");
    assert_eq!(body, intent);
    let commands: Vec<_> = bmc.log()[before..]
        .iter()
        .filter(|command| *command != "domstate")
        .cloned()
        .collect();
    assert_eq!(
        commands,
        [
            "domblklist",
            "boot-selection",
            "boot-default",
            "boot-once-media",
            "reset"
        ],
        "the boot keeps the shim's selection: no boot order is defined before the reset"
    );
    assert_eq!(
        std::fs::read_to_string(bmc.directory.path().join("selection")).unwrap(),
        r#"{"pending":{"boot_device":"media","media_id":"media-1"}}"#
    );
    bmc.stop().await;
}

#[tokio::test]
async fn media_boot_leaves_a_pending_redfish_one_time_override_for_the_next_reset() {
    let bmc = Fixture::start(&["--hardware-profile", "dell_poweredge_r750"]).await;
    let system = bmc.system().await;
    let (status, body) = bmc
        .request(
            "PATCH",
            &system,
            json!({"Boot": {"BootSourceOverrideEnabled": "Once", "BootSourceOverrideTarget": "Pxe"}}),
        )
        .await;
    assert!(status.is_success(), "{status} {body}");
    let drive = format!("{system}/VirtualMedia/ConfigCd");
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{drive}/Actions/VirtualMedia.InsertMedia"),
            json!({"Image": IMAGE, "WriteProtected": true}),
        )
        .await;
    assert_eq!(status, StatusCode::NO_CONTENT);

    let before = bmc.log().len();
    let (status, body) = bmc
        .request(
            "POST",
            &format!("{drive}/Actions/Oem/VM.BootOnce"),
            json!({"Image": IMAGE, "MediaId": "media-1"}),
        )
        .await;
    assert_eq!(status, StatusCode::OK, "{body}");
    let media_boot = bmc.log()[before..].to_vec();
    assert!(
        media_boot.iter().any(|command| command == "reset"),
        "{media_boot:?}"
    );
    assert!(
        !media_boot.iter().any(|command| command == "define"),
        "the media boot does not apply the Redfish override: {media_boot:?}"
    );
    let (_, body) = bmc.request("GET", &system, json!({})).await;
    assert_eq!(
        body["Boot"]["BootSourceOverrideEnabled"], "Once",
        "a media boot leaves the Redfish one-time override pending"
    );

    // The next Redfish reset applies the override and consumes it.
    let before = bmc.log().len();
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{system}/Actions/ComputerSystem.Reset"),
            json!({"ResetType": "ForceRestart"}),
        )
        .await;
    assert!(status.is_success(), "{status}");
    bmc.wait_for_command(before, &["reset"]).await;
    let reset = bmc.log()[before..].to_vec();
    let position = reset.iter().position(|command| command == "reset").unwrap();
    assert!(
        reset[..position].iter().any(|command| command == "define"),
        "a Redfish reset applies the boot order first: {reset:?}"
    );
    let mut enabled = Value::Null;
    for _ in 0..500 {
        let (_, body) = bmc.request("GET", &system, json!({})).await;
        enabled = body["Boot"]["BootSourceOverrideEnabled"].clone();
        if enabled == "Disabled" {
            break;
        }
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
    assert_eq!(
        enabled, "Disabled",
        "the Redfish reset consumes the override"
    );
    bmc.stop().await;
}

/// `--hpe-ilo5-legacy-graceful-restart` runs an HPE BMC's `GracefulRestart` as a
/// forced restart, as iLO 5 firmware before 2.90 did. Without it, and for BMCs of
/// other vendors (a Dell host, or a BlueField DPU in an HPE host), a
/// `GracefulRestart` stays a graceful reboot.
#[tokio::test]
async fn hpe_ilo5_legacy_graceful_restart_is_opt_in() {
    const LEGACY: &str = "--hpe-ilo5-legacy-graceful-restart";
    for (options, expected) in [
        (
            &["--hardware-profile", "hpe_proliant_dl380a_gen11", LEGACY][..],
            "reset",
        ),
        (
            &["--hardware-profile", "hpe_proliant_dl380a_gen11"][..],
            "reboot",
        ),
        (
            &["--hardware-profile", "dell_poweredge_r750", LEGACY][..],
            "reboot",
        ),
        (
            &[
                "--hardware-profile",
                "hpe_proliant_dl380a_gen11",
                "--machine-role",
                "dpu",
                LEGACY,
            ][..],
            "reboot",
        ),
    ] {
        let bmc = Fixture::start(options).await;
        let reset = format!("{}/Actions/ComputerSystem.Reset", bmc.system().await);
        let before = bmc.log().len();
        let (status, _) = bmc
            .request("POST", &reset, json!({"ResetType": "GracefulRestart"}))
            .await;
        assert!(status.is_success(), "{options:?}: {status}");
        assert_eq!(
            bmc.wait_for_command(before, &["reset", "reboot"]).await,
            expected,
            "{options:?}"
        );
        if options.contains(&LEGACY) {
            // Other reset types pass through unchanged.
            let before = bmc.log().len();
            let (status, _) = bmc
                .request("POST", &reset, json!({"ResetType": "ForceRestart"}))
                .await;
            assert!(status.is_success(), "{options:?}: {status}");
            assert_eq!(
                bmc.wait_for_command(before, &["reset", "reboot"]).await,
                "reset",
                "{options:?}"
            );
        }
        bmc.stop().await;
    }
}

#[tokio::test]
async fn nvswitch_tray_profiles_run_as_switch_bmcs() {
    let directory = tempfile::tempdir().unwrap();
    for profile in ["nvidia_switch_nd5200_ld", "nvidia_switch_n5700_ld"] {
        let MachineInfo::Host(tray) = args(&["--hardware-profile", profile], directory.path())
            .machine_info()
            .unwrap()
        else {
            panic!("{profile}: an NVSwitch tray runs as a host-role BMC");
        };
        assert_eq!(tray.nvos_mac_addresses.len(), 1, "{profile}");
        assert!(
            tray.switch_serial_number
                .as_deref()
                .is_some_and(|serial| serial.starts_with("MT")),
            "{profile}: {:?}",
            tray.switch_serial_number
        );
        assert!(tray.dpus.is_empty(), "{profile}");
        assert!(
            args(
                &["--hardware-profile", profile, "--dpu-count", "1"],
                directory.path()
            )
            .validate()
            .is_err(),
            "{profile}: a switch tray has no DPUs"
        );

        let bmc = Fixture::start(&["--hardware-profile", profile]).await;
        let (status, system) = bmc
            .request("GET", "/redfish/v1/Systems/System_0", json!({}))
            .await;
        assert_eq!(status, StatusCode::OK, "{profile}");
        assert_eq!(system["PowerState"], "On", "{profile}");
        let before = bmc.log().len();
        let (status, _) = bmc
            .request(
                "POST",
                "/redfish/v1/Systems/System_0/Actions/ComputerSystem.Reset",
                json!({"ResetType": "ForceRestart"}),
            )
            .await;
        assert!(status.is_success(), "{profile}: {status}");
        bmc.wait_for_command(before, &["reset"]).await;
        bmc.stop().await;
    }
    let shelf = Args::try_parse_from([
        "vm-bmc-mock",
        "--hardware-profile",
        "liteon_power_shelf",
        "--libvirt-domain",
        "power-target",
    ])
    .unwrap_err()
    .to_string();
    assert!(
        shelf.contains("hardware profile is not a host, DPU or NVSwitch tray"),
        "{shelf}"
    );
}

#[tokio::test]
async fn dpu_firmware_and_media_follow_the_machine_role() {
    let firmware = [
        "--hardware-profile",
        "hpe_proliant_dl380a_gen11",
        "--dpu-count",
        "1",
        "--dpu-bmc-firmware",
        "test-bmc",
        "--dpu-uefi-firmware",
        "test-uefi",
        "--dpu-bsp-firmware",
        "test-bsp",
        "--dpu-cec-firmware",
        "test-cec",
        "--dpu-nic-firmware",
        "test-nic",
    ];
    for (role, drives) in [
        ("host", &["Cd", "ConfigCd"][..]),
        ("dpu", &["ConfigCd"][..]),
    ] {
        let mut options = firmware.to_vec();
        options.extend_from_slice(&["--machine-role", role]);
        let bmc = Fixture::start(&options).await;
        for (id, expected) in [
            ("BMC_Firmware", "test-bmc"),
            ("DPU_UEFI", "test-uefi"),
            ("DPU_BSP", "test-bsp"),
            ("Bluefield_FW_ERoT", "test-cec"),
            ("DPU_NIC", "test-nic"),
        ] {
            let version = bmc
                .bmc
                .state
                .update_service_state
                .firmware_version(id)
                .unwrap();
            assert_eq!(version, expected, "{role} {id}");
        }
        let (status, media) = bmc
            .request(
                "GET",
                &format!("{}/VirtualMedia", bmc.system().await),
                json!({}),
            )
            .await;
        assert_eq!(status, StatusCode::OK, "{role}");
        let members: Vec<_> = media["Members"]
            .as_array()
            .unwrap()
            .iter()
            .map(|member| {
                member["@odata.id"]
                    .as_str()
                    .unwrap()
                    .rsplit('/')
                    .next()
                    .unwrap()
                    .to_owned()
            })
            .collect();
        assert_eq!(members, drives, "{role}");
        bmc.stop().await;
    }

    let directory = tempfile::tempdir().unwrap();
    assert!(
        args(&["--dpu-bmc-firmware", "test-bmc"], directory.path())
            .validate()
            .is_err(),
        "DPU firmware requires a DPU"
    );
    assert!(
        args(&["--dpu-index", "0"], directory.path())
            .validate()
            .is_err(),
        "a DPU index requires the DPU role"
    );
}

#[tokio::test]
async fn state_file_loads_a_legacy_account_snapshot() {
    let directory = tempfile::tempdir().unwrap();
    let path = directory.path().join("accounts.json");
    // Literal version-1 document written by the retired persistent-accounts patch.
    let legacy = json!({"version":1,"accounts":[{"id":"2","username":"previously-renamed","password":"test-only-rotated","factory_default_password":"factory_password","role_id":"Administrator"}]});
    std::fs::write(&path, legacy.to_string()).unwrap();
    let bmc = Fixture::start_in(directory, &["--state-file", path.to_str().unwrap()]).await;
    // Upstream also persists system and manager state; the legacy accounts must
    // load unchanged and survive its save.
    let loaded = serde_json::to_value(bmc.bmc.state.persisted()).unwrap();
    assert_eq!(loaded["version"], legacy["version"], "{loaded}");
    assert_eq!(loaded["accounts"], legacy["accounts"], "{loaded}");
    let _directory = bmc.stop().await;
    let saved = serde_json::from_slice::<Value>(&std::fs::read(&path).unwrap()).unwrap();
    assert_eq!(saved["accounts"], legacy["accounts"], "{saved}");
}

const HPE_PROFILE: [&str; 2] = ["--hardware-profile", "hpe_proliant_dl380a_gen11"];
const HPE_AUX_CYCLE: &str = "Actions/Oem/Hpe/HpeComputerSystemExt.SystemReset";

/// Forces the host off, as iLO's clients do before an `AuxCycle`, and returns
/// the system's path.
async fn force_off(bmc: &Fixture) -> String {
    let system = bmc.system().await;
    std::fs::write(bmc.directory.path().join("power"), "shut off\n").unwrap();
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{system}/Actions/ComputerSystem.Reset"),
            json!({"ResetType": "ForceOff"}),
        )
        .await;
    assert!(status.is_success(), "{status}");
    for _ in 0..500 {
        let (_, body) = bmc.request("GET", &system, json!({})).await;
        if body["PowerState"] == "Off" {
            return system;
        }
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
    panic!("the host did not power off");
}

async fn aux_cycle(bmc: &Fixture, system: &str) -> StatusCode {
    bmc.request(
        "POST",
        &format!("{system}/{HPE_AUX_CYCLE}"),
        json!({"ResetType": "AuxCycle"}),
    )
    .await
    .0
}

/// Without a settle time an HPE host BMC rejects iLO's AC power cycle: the
/// shim reaches only the host, and powering it off alone is not that cycle.
#[tokio::test]
async fn hpe_aux_cycle_is_rejected_without_a_settle_time() {
    let bmc = Fixture::start(&HPE_PROFILE).await;
    let system = force_off(&bmc).await;
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::BAD_REQUEST);
    bmc.stop().await;
}

/// iLO refuses an AC power cycle while the system is on. The BMC then sends
/// the host no power command and answers at once, not after the settle time.
#[tokio::test]
async fn hpe_aux_cycle_is_refused_while_the_host_is_on() {
    let options = [HPE_PROFILE[0], HPE_PROFILE[1], "--tray-power-settle-seconds", "5"];
    let bmc = Fixture::start(&options).await;
    let system = bmc.system().await;
    let (_, body) = bmc.request("GET", &system, json!({})).await;
    assert_eq!(body["PowerState"], "On");
    let before = bmc.log().len();
    let started = std::time::Instant::now();
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::BAD_REQUEST);
    assert!(started.elapsed() < Duration::from_secs(4), "{:?}", started.elapsed());
    let commands = bmc.log()[before..].to_vec();
    assert!(
        !commands
            .iter()
            .any(|command| ["destroy", "shutdown", "reset", "reboot", "start"]
                .contains(&command.as_str())),
        "a refused cycle must not change the host's power: {commands:?}"
    );
    let (_, body) = bmc.request("GET", &system, json!({})).await;
    assert_eq!(body["PowerState"], "On");
    bmc.stop().await;
}

/// With a settle time, an accepted AC power cycle is answered only after the
/// host has been off that long, and leaves the host off for the client's
/// power-on. Sent again, it gives the same result.
#[tokio::test]
async fn hpe_aux_cycle_keeps_the_host_off_for_the_settle_time_and_can_be_repeated() {
    let options = [HPE_PROFILE[0], HPE_PROFILE[1], "--tray-power-settle-seconds", "1"];
    let bmc = Fixture::start(&options).await;
    let system = force_off(&bmc).await;
    let before = bmc.log().len();
    for attempt in 1..=2 {
        let started = std::time::Instant::now();
        assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::OK, "attempt {attempt}");
        assert!(
            started.elapsed() >= Duration::from_secs(1),
            "attempt {attempt} answered after {:?}",
            started.elapsed()
        );
        let (_, body) = bmc.request("GET", &system, json!({})).await;
        assert_eq!(body["PowerState"], "Off", "attempt {attempt}");
    }
    let commands = bmc.log()[before..].to_vec();
    assert!(
        !commands
            .iter()
            .any(|command| ["start", "reset", "reboot"].contains(&command.as_str())),
        "the BMC must leave the power-on to its client: {commands:?}"
    );
    bmc.stop().await;
}

#[test]
fn a_tray_power_settle_time_is_for_host_bmcs_and_stays_below_a_client_timeout() {
    let directory = tempfile::tempdir().unwrap();
    let parse = |options: &[&str]| args(options, directory.path()).validate();
    assert!(parse(&["--tray-power-settle-seconds", "30"]).is_ok());
    assert!(parse(&["--tray-power-settle-seconds", "45"]).is_ok());
    assert!(parse(&["--tray-power-settle-seconds", "0"]).is_err());
    assert!(parse(&["--tray-power-settle-seconds", "46"]).is_err());
    assert!(
        parse(&["--machine-role", "dpu", "--tray-power-settle-seconds", "30"]).is_err(),
        "a DPU BMC has no tray to cycle"
    );
}

/// iLO's factory reset action has the effect of the standard one on a VM BMC:
/// the rotated account is back at its factory password, and the saved state's
/// factory reset count rises by one. A BMC guest can read that count from the
/// state file to tell a factory reset from an ordinary restart.
#[tokio::test]
async fn hpe_factory_reset_restores_the_account_and_raises_the_saved_reset_count() {
    let directory = tempfile::tempdir().unwrap();
    let path = directory.path().join("state.json");
    let rotated = json!({"version":1,"accounts":[{"id":"2","username":"previously-renamed","password":"test-only-rotated","factory_default_password":"factory_password","role_id":"Administrator"}]});
    std::fs::write(&path, rotated.to_string()).unwrap();
    let options = [
        HPE_PROFILE[0],
        HPE_PROFILE[1],
        "--state-file",
        path.to_str().unwrap(),
    ];
    let bmc = Fixture::start_in(directory, &options).await;
    let before = serde_json::to_value(bmc.bmc.state.persisted()).unwrap();
    assert_eq!(before["accounts"][0]["password"], "test-only-rotated");
    let count = before["factory_reset_generation"].as_u64().unwrap();
    let (_, managers) = bmc.request("GET", "/redfish/v1/Managers", json!({})).await;
    let manager = managers["Members"][0]["@odata.id"].as_str().unwrap();
    let (_, advertised) = bmc.request("GET", manager, json!({})).await;
    let target = advertised["Oem"]["Hpe"]["Actions"]["#HpeiLO.ResetToFactoryDefaults"]["target"]
        .as_str()
        .expect("the HPE manager advertises its factory reset action")
        .to_owned();
    assert_eq!(
        target,
        format!("{manager}/Actions/Oem/Hpe/HpeiLO.ResetToFactoryDefaults")
    );
    // The body libredfish sends.
    let (status, _) = bmc
        .request(
            "POST",
            &target,
            json!({"Action": "HpeiLO.ResetToFactoryDefaults", "ResetType": "Default"}),
        )
        .await;
    assert!(status.is_success(), "{status}");
    let after = serde_json::to_value(bmc.bmc.state.persisted()).unwrap();
    assert_eq!(after["factory_reset_generation"], count + 1, "{after}");
    let account = &after["accounts"][0];
    assert_eq!(
        account["password"], account["factory_default_password"],
        "the account is back at its factory password: {after}"
    );
    assert_ne!(account["password"], "test-only-rotated");
    let _directory = bmc.stop().await;
    let saved = serde_json::from_slice::<Value>(&std::fs::read(&path).unwrap()).unwrap();
    assert_eq!(
        saved["factory_reset_generation"],
        count + 1,
        "the reset count must reach the state file: {saved}"
    );
}
