// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

use bmc_mock::libvirt::BoardCycleOutcome;

use super::*;

#[tokio::test]
async fn board_full_cycle_routes_only_the_attached_hosts_system() {
    let fixture = Fixture::start(&["--board-power"]).await;
    let path = format!("{}/Actions/ComputerSystem.Reset", fixture.system().await);
    let reset = json!({"ResetType":"FullPowerCycle"});
    assert_eq!(
        fixture
            .request(
                "POST",
                "/redfish/v1/Systems/missing/Actions/ComputerSystem.Reset",
                reset.clone()
            )
            .await
            .0,
        StatusCode::NOT_FOUND
    );
    assert_eq!(
        fixture.request("POST", &path, reset).await.0,
        StatusCode::NO_CONTENT
    );
    assert_eq!(
        fixture
            .log()
            .iter()
            .filter(|c| *c == "board-full-power-cycle")
            .count(),
        1
    );
    fixture.stop().await;
}

#[tokio::test]
async fn hpe_aux_retry_joins_cycle_and_logs_one_completion() {
    let fixture = Fixture::start(&[
        "--board-power",
        "--hardware-profile",
        "hpe_proliant_dl380a_gen11",
    ])
    .await;
    // iLO accepts the cycle only while the host is off (see the tests below).
    let system = force_off(&fixture).await;
    let path = format!("{system}/Actions/Oem/Hpe/HpeComputerSystemExt.SystemReset");
    let hold = fixture.directory.path().join("hold-board");
    std::fs::write(&hold, "").unwrap();
    let aux = || fixture.request("POST", &path, json!({"ResetType":"AuxCycle"}));
    let release = async {
        fixture
            .wait_for_command(0, &["board-full-power-cycle"])
            .await;
        std::fs::remove_file(&hold).unwrap();
    };
    let (first, retry, ()) = tokio::join!(aux(), aux(), release);
    assert_eq!(
        (first.0, retry.0),
        (StatusCode::NO_CONTENT, StatusCode::NO_CONTENT)
    );
    assert_eq!(
        fixture
            .log()
            .iter()
            .filter(|cmd| *cmd == "board-full-power-cycle")
            .count(),
        1
    );
    assert_eq!(aux().await.0, StatusCode::NO_CONTENT);
    assert_eq!(
        fixture
            .log()
            .iter()
            .filter(|cmd| *cmd == "board-full-power-cycle")
            .count(),
        1
    );
    let (_, log) = fixture
        .request(
            "GET",
            "/redfish/v1/Managers/1/LogServices/IEL/Entries",
            json!({}),
        )
        .await;
    assert_eq!(
        log["Members"]
            .as_array()
            .unwrap()
            .iter()
            .filter(|e| e["Message"] == "Server reset.")
            .count(),
        1,
        "{log}"
    );
    // The board device has started the host again.
    host_power_becomes(&fixture, &system, "running", "On").await;
    let before = fixture.log().len();
    let (status, _) = fixture
        .request(
            "POST",
            &format!("{system}/Actions/ComputerSystem.Reset"),
            json!({"ResetType":"ForceRestart"}),
        )
        .await;
    assert!(status.is_success());
    fixture.wait_for_command(before, &["reset"]).await;
    let commands = fixture.log();
    let index = |cmd| commands[before..].iter().position(|c| c == cmd).unwrap();
    assert!(index("board-prepare-host-reset") < index("reset"));
    fixture.stop().await;
}

#[tokio::test]
async fn slow_board_cycle_consumes_cd_once_even_without_observed_off() {
    let fixture =
        Fixture::start(&["--board-power", "--hardware-profile", "dell_poweredge_r750"]).await;
    let system = fixture.system().await;
    let reset = format!("{system}/Actions/ComputerSystem.Reset");
    let (status, _) = fixture
        .request(
            "PATCH",
            &system,
            json!({
                "Boot":{"BootSourceOverrideEnabled":"Once","BootSourceOverrideTarget":"Cd"}
            }),
        )
        .await;
    assert!(status.is_success());
    let hold = fixture.directory.path().join("hold-board");
    let xml = fixture.directory.path().join("defined-xml");
    std::fs::write(&hold, "").unwrap();
    std::fs::write(&xml, "").unwrap();
    // domstate reports On for the entire test. Only the acknowledged cycle
    // tells the backend that a cold boot occurred.
    let release = async {
        fixture
            .wait_for_command(0, &["board-full-power-cycle"])
            .await;
        assert!(
            std::fs::read_to_string(&xml)
                .unwrap()
                .contains(r#"<boot dev="cdrom""#)
        );
        tokio::time::sleep(Duration::from_secs(32)).await;
        std::fs::remove_file(&hold).unwrap();
    };
    let (response, ()) = tokio::join!(
        fixture.request("POST", &reset, json!({"ResetType":"FullPowerCycle"})),
        release
    );
    assert_eq!(response.0, StatusCode::NO_CONTENT, "{response:?}");
    let (_, body) = fixture.request("GET", &system, json!({})).await;
    assert_eq!(body["Boot"]["BootSourceOverrideEnabled"], "Disabled");
    std::fs::write(&xml, "").unwrap();
    let before = fixture.log().len();
    let (status, _) = fixture
        .request("POST", &reset, json!({"ResetType":"ForceRestart"}))
        .await;
    assert!(status.is_success());
    fixture.wait_for_command(before, &["reset"]).await;
    assert!(
        !std::fs::read_to_string(xml)
            .unwrap()
            .contains(r#"<boot dev="cdrom""#)
    );
    fixture.stop().await;
}

#[tokio::test]
async fn failed_board_cycle_tracks_whether_host_booted() {
    for (failure, expected) in [
        ("board-full-power-cycle-fails", "Once"),
        ("aux-off-failed", "Disabled"),
    ] {
        let fixture =
            Fixture::start(&["--board-power", "--hardware-profile", "dell_poweredge_r750"]).await;
        let system = fixture.system().await;
        let (status, _) = fixture
            .request(
                "PATCH",
                &system,
                json!({
                    "Boot":{"BootSourceOverrideEnabled":"Once","BootSourceOverrideTarget":"Pxe"}
                }),
            )
            .await;
        assert!(status.is_success());
        std::fs::write(fixture.directory.path().join(failure), "").unwrap();
        let (status, _) = fixture
            .request(
                "POST",
                &format!("{system}/Actions/ComputerSystem.Reset"),
                json!({"ResetType":"FullPowerCycle"}),
            )
            .await;
        assert_eq!(status, StatusCode::INTERNAL_SERVER_ERROR);
        let (_, body) = fixture.request("GET", &system, json!({})).await;
        assert_eq!(body["Boot"]["BootSourceOverrideEnabled"], expected);
        fixture.stop().await;
    }
}

#[tokio::test]
async fn restart_waits_for_cycle_before_preparing_rails() {
    let bmc = Fixture::start(&["--board-power"]).await;
    let path = format!("{}/Actions/ComputerSystem.Reset", bmc.system().await);
    let hold = bmc.directory.path().join("hold-board");
    std::fs::write(&hold, "").unwrap();
    let restart = async {
        bmc.wait_for_command(0, &["board-full-power-cycle"]).await;
        let request = bmc.request("POST", &path, json!({"ResetType":"ForceRestart"}));
        tokio::pin!(request);
        assert!(
            tokio::time::timeout(Duration::from_millis(100), &mut request)
                .await
                .is_err()
        );
        assert!(
            !bmc.log()
                .iter()
                .any(|command| command == "board-prepare-host-reset")
        );
        std::fs::remove_file(hold).unwrap();
        request.await
    };
    let (cycle, restart) = tokio::join!(
        bmc.request("POST", &path, json!({"ResetType":"FullPowerCycle"})),
        restart
    );
    assert!(cycle.0.is_success() && restart.0.is_success());
    bmc.wait_for_command(0, &["reset"]).await;
    let before = bmc.log().len();
    let (off, _) = bmc
        .request("POST", &path, json!({"ResetType":"ForceOff"}))
        .await;
    assert!(off.is_success(), "{off}");
    bmc.wait_for_command(before, &["destroy"]).await;
    assert!(
        !bmc.log()[before..]
            .iter()
            .any(|cmd| cmd.starts_with("board-"))
    );
    let system = bmc.system().await;
    tokio::time::timeout(Duration::from_secs(12), async {
        loop {
            if bmc.request("GET", &system, json!({})).await.1["PowerState"] == "Off" {
                break;
            }
            tokio::time::sleep(Duration::from_millis(100)).await;
        }
    })
    .await
    .unwrap();
    let (status, _) = bmc.request("POST", &path, json!({"ResetType":"On"})).await;
    assert!(status.is_success(), "{status}");
    bmc.wait_for_command(before, &["start"]).await;
    let log = bmc.log();
    let commands = &log[before..];
    assert!(
        commands
            .iter()
            .position(|c| c == "board-prepare-host-reset")
            .unwrap()
            < commands.iter().position(|c| c == "start").unwrap()
    );
    bmc.stop().await;
}

const BOARD_CYCLE: &str = "board-full-power-cycle";

/// The pinned bmc-mock serves the HPE reset action itself, and an HPE host BMC
/// with board power starts with that one handler. iLO's precondition stays
/// bmc-mock's: while the host is on the cycle is refused, as without board
/// power, and the board is left alone.
#[tokio::test]
async fn hpe_board_aux_cycle_is_refused_while_the_host_is_on() {
    let options = [HPE_PROFILE[0], HPE_PROFILE[1], "--board-power"];
    let bmc = Fixture::start(&options).await;
    let system = bmc.system().await;
    let (_, body) = bmc.request("GET", &system, json!({})).await;
    assert_eq!(body["PowerState"], "On");
    let before = bmc.log().len();
    let (status, body) = bmc
        .request(
            "POST",
            &format!("{system}/{HPE_AUX_CYCLE}"),
            json!({"ResetType": "AuxCycle"}),
        )
        .await;
    assert_eq!(status, StatusCode::BAD_REQUEST, "{body}");
    assert!(
        body.to_string().contains("powered off"),
        "the refusal is bmc-mock's own: {body}"
    );
    // Another reset type on the action is bmc-mock's to refuse too.
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{system}/{HPE_AUX_CYCLE}"),
            json!({"ResetType": "ColdBoot"}),
        )
        .await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
    let commands = bmc.log()[before..].to_vec();
    assert!(
        !commands.iter().any(|command| {
            [
                BOARD_CYCLE,
                "destroy",
                "shutdown",
                "reset",
                "reboot",
                "start",
            ]
            .contains(&command.as_str())
        }),
        "a refused cycle must not change the board's power: {commands:?}"
    );
    bmc.stop().await;
}

/// The sequence a client of iLO runs: a refused cycle while the host is on, a
/// forced power-off, then the cycle. With board power the BMC cycles the board
/// once, sends the host no power command of its own (the board device starts
/// it), records the reset in the event log and answers. A repeat of the request
/// that arrives while the cycle runs joins it, although the board device has
/// started the host by then.
#[tokio::test]
async fn hpe_board_aux_cycle_cycles_the_board_once_the_host_is_off() {
    let options = [HPE_PROFILE[0], HPE_PROFILE[1], "--board-power"];
    let bmc = Fixture::start(&options).await;
    let system = bmc.system().await;
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::BAD_REQUEST);
    let system = force_off(&bmc).await;
    let resets = count(&event_log_messages(&bmc).await, "Server reset.");
    let before = bmc.log().len();
    let hold = bmc.directory.path().join("hold-board");
    std::fs::write(&hold, "").unwrap();
    let retry = async {
        bmc.wait_for_command(before, &[BOARD_CYCLE]).await;
        std::fs::write(bmc.directory.path().join("power"), "running\n").unwrap();
        let retry = aux_cycle(&bmc, &system);
        tokio::pin!(retry);
        assert!(
            tokio::time::timeout(Duration::from_millis(200), &mut retry)
                .await
                .is_err(),
            "the repeated request waits for the cycle it joined"
        );
        std::fs::remove_file(&hold).unwrap();
        retry.await
    };
    let (first, retry) = tokio::join!(aux_cycle(&bmc, &system), retry);
    assert_eq!(
        (first, retry),
        (StatusCode::NO_CONTENT, StatusCode::NO_CONTENT)
    );
    let commands = bmc.log()[before..].to_vec();
    assert_eq!(count(&commands, BOARD_CYCLE), 1, "{commands:?}");
    assert_eq!(count(&commands, "start"), 0, "{commands:?}");
    assert_eq!(
        count(&event_log_messages(&bmc).await, "Server reset."),
        resets + 1
    );
    bmc.stop().await;
}

/// A board cycle the shim rejects fails the request. A repeat within the
/// retry window gets that outcome too, without another cycle.
#[tokio::test]
async fn hpe_board_aux_cycle_that_fails_is_reported() {
    let options = [HPE_PROFILE[0], HPE_PROFILE[1], "--board-power"];
    let bmc = Fixture::start(&options).await;
    let system = force_off(&bmc).await;
    let fails = bmc.directory.path().join(format!("{BOARD_CYCLE}-fails"));
    std::fs::write(&fails, "").unwrap();
    assert_eq!(
        aux_cycle(&bmc, &system).await,
        StatusCode::INTERNAL_SERVER_ERROR
    );
    std::fs::remove_file(&fails).unwrap();
    assert_eq!(
        aux_cycle(&bmc, &system).await,
        StatusCode::INTERNAL_SERVER_ERROR
    );
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1);
    bmc.stop().await;
}

/// A repeat of a cycle request within the retry window joins the cycle that
/// ended, although the board device has started the host by then, and a
/// request the BMC refuses in between changes nothing. A host power request the
/// BMC accepts in between ends that: the host's power is no longer what the
/// cycle left, so the next cycle request is a new cycle, under iLO's
/// precondition again.
#[tokio::test]
async fn hpe_board_aux_cycle_after_a_host_power_request_is_a_new_cycle() {
    let options = [HPE_PROFILE[0], HPE_PROFILE[1], "--board-power"];
    let bmc = Fixture::start(&options).await;
    let system = force_off(&bmc).await;
    let before = bmc.log().len();
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::NO_CONTENT);
    host_power_becomes(&bmc, &system, "running", "On").await;
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{system}/{HPE_AUX_CYCLE}"),
            json!({"ResetType": "ColdBoot"}),
        )
        .await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log()[before..], BOARD_CYCLE), 1);

    let system = force_off(&bmc).await;
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log()[before..], BOARD_CYCLE), 2);
    // That cycle has its own retries.
    host_power_becomes(&bmc, &system, "running", "On").await;
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log()[before..], BOARD_CYCLE), 2);

    // A power-on the BMC refuses, because the host is on, is no such request.
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{system}/Actions/ComputerSystem.Reset"),
            json!({"ResetType": "On"}),
        )
        .await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log()[before..], BOARD_CYCLE), 2);
    // A restart it accepts is one. The host is on, so the cycle that follows
    // is bmc-mock's to refuse.
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{system}/Actions/ComputerSystem.Reset"),
            json!({"ResetType": "ForceRestart"}),
        )
        .await;
    assert!(status.is_success(), "{status}");
    assert_eq!(aux_cycle(&bmc, &system).await, StatusCode::BAD_REQUEST);
    assert_eq!(count(&bmc.log()[before..], BOARD_CYCLE), 2);
    bmc.stop().await;
}

/// The same for a Redfish `FullPowerCycle`: a forced power-off after a cycle
/// makes the next request a second cycle, not the first one's answer.
#[tokio::test]
async fn board_full_cycle_after_a_host_power_request_is_a_new_cycle() {
    let bmc = Fixture::start(&["--board-power"]).await;
    let reset = format!("{}/Actions/ComputerSystem.Reset", bmc.system().await);
    let cycle = || bmc.request("POST", &reset, json!({"ResetType": "FullPowerCycle"}));
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1);
    let (status, _) = bmc
        .request("POST", &reset, json!({"ResetType": "ForceOff"}))
        .await;
    assert!(status.is_success(), "{status}");
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 2);
    bmc.stop().await;
}

/// A forced power-off that arrives while a cycle runs does not disturb it:
/// the BMC accepts it at once, the backend powers the host off once the cycle
/// has ended, and the cycle's request succeeds. That cycle then has no
/// retries: the next cycle request is a new cycle.
#[tokio::test]
async fn a_host_power_request_during_a_board_cycle_follows_it_and_ends_its_retries() {
    let bmc = Fixture::start(&["--board-power"]).await;
    let reset = format!("{}/Actions/ComputerSystem.Reset", bmc.system().await);
    let cycle = || bmc.request("POST", &reset, json!({"ResetType": "FullPowerCycle"}));
    let hold = bmc.directory.path().join("hold-board");
    std::fs::write(&hold, "").unwrap();
    let off = async {
        bmc.wait_for_command(0, &[BOARD_CYCLE]).await;
        let off = bmc
            .request("POST", &reset, json!({"ResetType": "ForceOff"}))
            .await;
        tokio::time::sleep(Duration::from_millis(200)).await;
        assert_eq!(count(&bmc.log(), "destroy"), 0, "the cycle still runs");
        std::fs::remove_file(&hold).unwrap();
        off
    };
    let (first, off) = tokio::join!(cycle(), off);
    assert_eq!(first.0, StatusCode::NO_CONTENT);
    assert!(off.0.is_success(), "{}", off.0);
    bmc.wait_for_command(0, &["destroy"]).await;
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 2);
    bmc.stop().await;
}

/// The backend remembers a cycle that ended after its request timed out, and
/// answers the next cycle request with it for its retry window. After a host
/// power request the BMC does not pass that result on: the request fails, and
/// no cycle is reported that did not run. A restart through bmc-mock's IPMI
/// stand-in is such a request too.
#[tokio::test]
async fn a_late_board_cycle_result_is_not_reported_after_a_host_power_request() {
    late_board_cycle_result_is_not_reported_after(None, json!({"ResetType": "ForceOff"})).await;
    late_board_cycle_result_is_not_reported_after(
        Some("/ipmi"),
        json!({"action": "chassis_power_reset"}),
    )
    .await;
}

/// `path` is where the host power request goes; `None` is the system's Reset
/// action.
async fn late_board_cycle_result_is_not_reported_after(path: Option<&str>, power: Value) {
    let bmc = Fixture::start(&["--board-power"]).await;
    let system = bmc.system().await;
    let reset = format!("{system}/Actions/ComputerSystem.Reset");
    let hold = bmc.directory.path().join("hold-board");
    std::fs::write(&hold, "").unwrap();
    let outcome = bmc
        .bmc
        .callbacks
        .session()
        .await
        .unwrap()
        .board_cycle(Duration::from_millis(50))
        .await
        .unwrap();
    assert!(matches!(
        outcome,
        BoardCycleOutcome::AcknowledgementTimedOut
    ));
    std::fs::remove_file(&hold).unwrap();
    // The backend has seen the cycle end once it lets the boot settings change.
    let policy = json!({"Boot":{"BootSourceOverrideEnabled":"Disabled"}});
    tokio::time::timeout(Duration::from_secs(10), async {
        while bmc.request("PATCH", &system, policy.clone()).await.0 == StatusCode::CONFLICT {
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
    })
    .await
    .expect("the backend must see the late cycle end");
    // A power-on the BMC refuses, because the host is on, leaves no trace:
    // the late result still answers the next cycle request.
    let (status, _) = bmc
        .request("POST", &reset, json!({"ResetType": "On"}))
        .await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
    let (status, body) = bmc
        .request("POST", &reset, json!({"ResetType": "FullPowerCycle"}))
        .await;
    assert_eq!(status, StatusCode::NO_CONTENT, "{body}");
    let (status, _) = bmc.request("POST", path.unwrap_or(&reset), power).await;
    assert!(status.is_success(), "{status}");
    let (status, body) = bmc
        .request("POST", &reset, json!({"ResetType": "FullPowerCycle"}))
        .await;
    assert_eq!(status, StatusCode::INTERNAL_SERVER_ERROR, "{body}");
    assert!(body.to_string().contains("host power request"), "{body}");
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1);
    bmc.stop().await;
}

/// A media boot's start or reset is a host power request too, so it ends the
/// retry window. Inserting the medium sends none and leaves the window open.
#[tokio::test]
async fn a_media_boot_ends_the_board_cycle_retry_window() {
    let bmc = Fixture::start(&["--board-power", "--hardware-profile", "dell_poweredge_r750"]).await;
    let system = bmc.system().await;
    let reset = format!("{system}/Actions/ComputerSystem.Reset");
    let drive = format!("{system}/VirtualMedia/ConfigCd");
    let cycle = || bmc.request("POST", &reset, json!({"ResetType": "FullPowerCycle"}));
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{drive}/Actions/VirtualMedia.InsertMedia"),
            json!({"Image": IMAGE, "WriteProtected": true}),
        )
        .await;
    assert_eq!(status, StatusCode::NO_CONTENT);
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1, "a retry joins");
    let (status, body) = bmc
        .request(
            "POST",
            &format!("{drive}/Actions/Oem/VM.BootOnce"),
            json!({"Image": IMAGE, "MediaId": "media-1"}),
        )
        .await;
    assert_eq!(status, StatusCode::OK, "{body}");
    assert_eq!(count(&bmc.log(), "reset"), 1);
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 2);
    bmc.stop().await;
}

/// A repeated request for a media boot the shim already accepted sends no
/// power command, so a cycle request after it is still the cycle's retry.
#[tokio::test]
async fn a_repeated_media_boot_leaves_the_board_cycle_retry_window_open() {
    let bmc = Fixture::start(&["--board-power", "--hardware-profile", "dell_poweredge_r750"]).await;
    let system = bmc.system().await;
    let reset = format!("{system}/Actions/ComputerSystem.Reset");
    let drive = format!("{system}/VirtualMedia/ConfigCd");
    let cycle = || bmc.request("POST", &reset, json!({"ResetType": "FullPowerCycle"}));
    let (status, _) = bmc
        .request(
            "POST",
            &format!("{drive}/Actions/VirtualMedia.InsertMedia"),
            json!({"Image": IMAGE, "WriteProtected": true}),
        )
        .await;
    assert_eq!(status, StatusCode::NO_CONTENT);
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    std::fs::write(
        bmc.directory.path().join("selection"),
        r#"{"attempt":{"media_id":"media-1","state":"started"}}"#,
    )
    .unwrap();
    let before = bmc.log().len();
    let (status, body) = bmc
        .request(
            "POST",
            &format!("{drive}/Actions/Oem/VM.BootOnce"),
            json!({"Image": IMAGE, "MediaId": "media-1"}),
        )
        .await;
    assert_eq!(status, StatusCode::OK, "{body}");
    let commands = bmc.log()[before..].to_vec();
    assert!(
        !commands.iter().any(|c| c == "reset" || c == "start"),
        "{commands:?}"
    );
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1, "a retry joins");
    bmc.stop().await;
}

/// bmc-mock's IPMI stand-in restarts the host without a Redfish reset. That
/// ends the retry window as well.
#[tokio::test]
async fn an_ipmi_chassis_reset_ends_the_board_cycle_retry_window() {
    let bmc = Fixture::start(&["--board-power"]).await;
    let reset = format!("{}/Actions/ComputerSystem.Reset", bmc.system().await);
    let cycle = || bmc.request("POST", &reset, json!({"ResetType": "FullPowerCycle"}));
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    let (status, body) = bmc
        .request("POST", "/ipmi", json!({"action": "bmc_cold_reset"}))
        .await;
    assert_eq!((status, &body["success"]), (StatusCode::OK, &json!(true)));
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1, "a retry joins");
    let before = bmc.log().len();
    let (status, body) = bmc
        .request("POST", "/ipmi", json!({"action": "chassis_power_reset"}))
        .await;
    assert_eq!((status, &body["success"]), (StatusCode::OK, &json!(true)));
    bmc.wait_for_command(before, &["reset"]).await;
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 2);
    bmc.stop().await;
}

/// A restart that bmc-mock's IPMI stand-in does not take, or that the backend
/// refuses, did not reach the host: a cycle request after it is still the
/// cycle's retry. The client gets bmc-mock's reply unchanged.
#[tokio::test]
async fn a_refused_ipmi_chassis_reset_leaves_the_board_cycle_retry_window_open() {
    let bmc = Fixture::start(&["--board-power"]).await;
    let system = bmc.system().await;
    let reset = format!("{system}/Actions/ComputerSystem.Reset");
    let cycle = || bmc.request("POST", &reset, json!({"ResetType": "FullPowerCycle"}));
    let restart = json!({"action": "chassis_power_reset"});
    // The host is off, so the backend refuses a restart.
    let (status, _) = bmc
        .request("POST", &reset, json!({"ResetType": "ForceOff"}))
        .await;
    assert!(status.is_success(), "{status}");
    tokio::time::timeout(Duration::from_secs(12), async {
        while bmc.request("GET", &system, json!({})).await.1["PowerState"] != "Off" {
            tokio::time::sleep(Duration::from_millis(100)).await;
        }
    })
    .await
    .unwrap();
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    let before = bmc.log().len();

    let unsupported = bmc
        .bmc
        .router
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri("/ipmi")
                .header("content-type", "text/plain")
                .body(Body::from(restart.to_string()))
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(unsupported.status(), StatusCode::UNSUPPORTED_MEDIA_TYPE);
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1, "a retry joins");

    let (status, body) = bmc.request("POST", "/ipmi", restart).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["success"], false, "{body}");
    assert!(body["error"].is_string(), "{body}");
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1, "a retry joins");
    assert_eq!(count(&bmc.log()[before..], "reset"), 0);

    // A Redfish reset that bmc-mock refuses is the same.
    let (status, _) = bmc
        .request("POST", &reset, json!({"ResetType": "ForceOff"}))
        .await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1, "a retry joins");
    bmc.stop().await;
}

/// A media boot whose reset the shim refuses did not reach the host and leaves
/// the retry window open. One whose outcome is unknown ends it: the host may
/// have been reset.
#[tokio::test]
async fn a_failed_media_boot_ends_the_board_cycle_retry_window_only_if_it_may_have_run() {
    for (failure, cycles) in [("reset-fails", 1), ("reset-uncertain", 2)] {
        let bmc =
            Fixture::start(&["--board-power", "--hardware-profile", "dell_poweredge_r750"]).await;
        let system = bmc.system().await;
        let reset = format!("{system}/Actions/ComputerSystem.Reset");
        let drive = format!("{system}/VirtualMedia/ConfigCd");
        let cycle = || bmc.request("POST", &reset, json!({"ResetType": "FullPowerCycle"}));
        assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
        let (status, _) = bmc
            .request(
                "POST",
                &format!("{drive}/Actions/VirtualMedia.InsertMedia"),
                json!({"Image": IMAGE, "WriteProtected": true}),
            )
            .await;
        assert_eq!(status, StatusCode::NO_CONTENT);
        std::fs::write(bmc.directory.path().join(failure), "").unwrap();
        let (status, body) = bmc
            .request(
                "POST",
                &format!("{drive}/Actions/Oem/VM.BootOnce"),
                json!({"Image": IMAGE, "MediaId": "media-1"}),
            )
            .await;
        assert_eq!(
            status,
            StatusCode::INTERNAL_SERVER_ERROR,
            "{failure}: {body}"
        );
        assert_eq!(count(&bmc.log(), "reset"), 1, "{failure}");
        assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
        assert_eq!(count(&bmc.log(), BOARD_CYCLE), cycles, "{failure}");
        bmc.stop().await;
    }
}

/// A reset the BMC answers with a server error is not a refusal: it may have
/// reached the host, so the next cycle request is not answered from the
/// earlier cycle. Here the backend has stopped, and the new cycle fails too.
#[tokio::test]
async fn a_reset_answered_with_a_server_error_ends_the_board_cycle_retry_window() {
    let mut bmc = Fixture::start(&["--board-power"]).await;
    let reset = format!("{}/Actions/ComputerSystem.Reset", bmc.system().await);
    let cycle = || bmc.request("POST", &reset, json!({"ResetType": "FullPowerCycle"}));
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    assert_eq!(cycle().await.0, StatusCode::NO_CONTENT);
    bmc.bmc.callbacks.finish().await.unwrap();
    let (status, _) = bmc
        .request("POST", &reset, json!({"ResetType": "ForceOff"}))
        .await;
    assert_eq!(status, StatusCode::INTERNAL_SERVER_ERROR);
    let (status, body) = cycle().await;
    assert_eq!(
        status,
        StatusCode::INTERNAL_SERVER_ERROR,
        "the earlier cycle's result is not reused"
    );
    // The error is the new cycle's own, not DANTE's answer to a late result
    // the backend still remembers.
    assert!(!body.to_string().contains("host power request"), "{body}");
    assert_eq!(count(&bmc.log(), BOARD_CYCLE), 1);
    bmc.stop.cancel();
    bmc.tasks.shutdown().await;
}

#[test]
fn board_power_is_for_host_bmcs_and_replaces_the_tray_settle_time() {
    let directory = tempfile::tempdir().unwrap();
    let parse = |options: &[&str]| args(options, directory.path()).validate();
    parse(&["--board-power"]).unwrap();
    let error = parse(&["--machine-role", "dpu", "--board-power"]).unwrap_err();
    assert!(error.to_string().contains("host machine role"), "{error}");
    let error = parse(&["--board-power", "--tray-power-settle-seconds", "30"]).unwrap_err();
    assert!(error.to_string().contains("specify one"), "{error}");
}

#[tokio::test]
async fn a_boot_override_written_during_a_cycle_survives_completion() {
    let bmc = Fixture::start(&["--board-power", "--hardware-profile", "dell_poweredge_r750"]).await;
    let system = bmc.system().await;
    let reset = format!("{system}/Actions/ComputerSystem.Reset");
    let policy = |target| json!({"Boot":{"BootSourceOverrideEnabled":"Once","BootSourceOverrideTarget":target}});
    assert!(
        bmc.request("PATCH", &system, policy("Cd"))
            .await
            .0
            .is_success()
    );
    let hold = bmc.directory.path().join("hold-board");
    std::fs::write(&hold, "").unwrap();
    let update = async {
        bmc.wait_for_command(0, &["board-full-power-cycle"]).await;
        let unrelated_patch = bmc.request("PATCH", &system, json!({"AssetTag": "test"}));
        assert!(
            tokio::time::timeout(Duration::from_secs(2), unrelated_patch)
                .await
                .expect("a PATCH without boot settings must not wait for a cycle")
                .0
                .is_success()
        );
        let patch = bmc.request("PATCH", &system, policy("Pxe"));
        tokio::pin!(patch);
        assert!(
            tokio::time::timeout(Duration::from_millis(100), &mut patch)
                .await
                .is_err()
        );
        std::fs::remove_file(hold).unwrap();
        patch.await
    };
    let (cycle, patch) = tokio::join!(
        bmc.request("POST", &reset, json!({"ResetType":"FullPowerCycle"})),
        update
    );
    assert!(cycle.0.is_success() && patch.0.is_success());
    let (_, system) = bmc.request("GET", &system, json!({})).await;
    assert_eq!(system["Boot"]["BootSourceOverrideTarget"], "Pxe");
    assert_eq!(system["Boot"]["BootSourceOverrideEnabled"], "Once");
    bmc.stop().await;
}

#[tokio::test]
async fn a_timed_out_cycle_consumes_its_once_override_on_late_completion() {
    check_late_board_completion("running\n", "On").await;
}

#[tokio::test]
async fn a_late_cold_boot_releases_boot_policy_even_if_the_host_is_off() {
    check_late_board_completion("shut off\n", "Off").await;
}

async fn check_late_board_completion(domain_state: &str, power_state: &str) {
    let bmc = Fixture::start(&["--board-power", "--hardware-profile", "dell_poweredge_r750"]).await;
    let system = bmc.system().await;
    let reset = format!("{system}/Actions/ComputerSystem.Reset");
    let policy = |target| json!({"Boot":{"BootSourceOverrideEnabled":"Once","BootSourceOverrideTarget":target}});
    assert!(
        bmc.request("PATCH", &system, policy("Cd"))
            .await
            .0
            .is_success()
    );
    let hold = bmc.directory.path().join("hold-board");
    std::fs::write(&hold, "").unwrap();
    let outcome = bmc
        .bmc
        .callbacks
        .session()
        .await
        .unwrap()
        .board_cycle(Duration::from_millis(50))
        .await
        .unwrap();
    assert!(matches!(
        outcome,
        BoardCycleOutcome::AcknowledgementTimedOut
    ));
    let (status, _) = bmc
        .request("POST", &reset, json!({"ResetType": "FullPowerCycle"}))
        .await;
    assert_eq!(status, StatusCode::INTERNAL_SERVER_ERROR);
    assert_eq!(
        bmc.request("PATCH", &system, policy("Pxe")).await.0,
        StatusCode::CONFLICT
    );
    assert!(
        bmc.request("PATCH", &system, json!({"AssetTag": "test"}))
            .await
            .0
            .is_success()
    );
    // The shim confirms the cold boot on exit. The next domain observation
    // may already reflect a ForceOff that followed that boot.
    std::fs::write(bmc.directory.path().join("power"), domain_state).unwrap();
    std::fs::remove_file(hold).unwrap();
    tokio::time::timeout(Duration::from_secs(10), async {
        loop {
            let (_, state) = bmc.request("GET", &system, json!({})).await;
            if state["Boot"]["BootSourceOverrideEnabled"] == "Disabled"
                && state["PowerState"] == power_state
            {
                break;
            }
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
    })
    .await
    .expect("late cold boot must consume the applied override");
    assert!(
        bmc.request("PATCH", &system, policy("Pxe"))
            .await
            .0
            .is_success()
    );
    let (_, state) = bmc.request("GET", &system, json!({})).await;
    assert_eq!(state["Boot"]["BootSourceOverrideTarget"], "Pxe");
    assert_eq!(state["Boot"]["BootSourceOverrideEnabled"], "Once");
    // The provisional HTTP error must not hide the late result or cause a
    // second board cycle.
    let (status, _) = bmc
        .request("POST", &reset, json!({"ResetType": "FullPowerCycle"}))
        .await;
    assert_eq!(status, StatusCode::NO_CONTENT);
    let (_, state) = bmc.request("GET", &system, json!({})).await;
    assert_eq!(state["Boot"]["BootSourceOverrideEnabled"], "Once");
    assert_eq!(
        bmc.log()
            .iter()
            .filter(|cmd| *cmd == "board-full-power-cycle")
            .count(),
        1
    );
    bmc.stop().await;
}
