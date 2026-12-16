# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
from pathlib import Path
import json
import subprocess
import sys
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "lib/devlab/assets"))
import chassis
import chassis_power
import router
from initialize_hardware import boot_network
from start_host_scout import deferred_boot, install_scout_bootstrap, read_pxe, scout_cmdline, wait_for_host
from stratum_firmware import read_redfish_firmware


class ChassisTests(unittest.TestCase):
    def test_scout_bootstrap_retries_only_the_same_hosts_systemd_reset(self):
        node = {"name": "tray-host-os", "type": "container", "status": "Running", "config": {
            "volatile.uuid": "selected", "volatile.base_image": "image", "user.dsx.chassis": "tray",
            "user.dsx.fleet": "fleet", "user.dsx.role": "host-os"}}
        failure = subprocess.CalledProcessError(1, ["systemctl"], stderr="Reload daemon failed: Connection reset by peer\n")
        operation = Mock(side_effect=[failure, "installed"])
        with patch("start_host_scout.time.sleep"):
            self.assertEqual(install_scout_bootstrap(operation, lambda: node, "fleet", "tray", "image", "selected", "install"), "installed")
        self.assertEqual(operation.call_count, 2)
        operation.reset_mock(side_effect=True)
        operation.side_effect = failure
        with self.assertRaisesRegex(ValueError, "instance changed"):
            install_scout_bootstrap(operation, lambda: node, "fleet", "tray", "image", "different", "install")
        operation.side_effect = subprocess.CalledProcessError(1, ["systemctl"], stderr="Permission denied")
        with self.assertRaises(subprocess.CalledProcessError):
            install_scout_bootstrap(operation, lambda: node, "fleet", "tray", "image", "selected", "install")

    def test_incus_temporary_exit_requires_the_specific_failed_operation(self):
        busy = 'Error: Failed to start device "devlab-hardware-json": remove mount: device or resource busy'
        missing_pid = 'Error: Failed to retrieve PID of executing child process'
        for action, code, diagnostic, retryable in [
            ("start", 1, busy, True), ("exec", 255, missing_pid, True),
            ("exec", 1, missing_pid, False), ("start", 1, "Error: permission denied", False),
            ("start", 1, "Error: device or resource busy", False),
        ]:
            result = subprocess.CompletedProcess(["incus", action], code, "", diagnostic)
            with self.subTest(action=action, diagnostic=diagnostic), patch.object(
                    subprocess, "run", return_value=result), patch.object(sys, "stderr"):
                if retryable:
                    with self.assertRaises(SystemExit) as exc:
                        chassis.incus(action, "host")
                    self.assertEqual(exc.exception.code, 75)
                else:
                    with self.assertRaises(subprocess.CalledProcessError):
                        chassis.incus(action, "host")

    def test_retained_host_follows_live_redfish_power_state(self):
        config = {"volatile.uuid": "host-id", "volatile.base_image": "host-image",
                  chassis.FLEET: "east", chassis.CHASSIS: "a", chassis.ROLE: "host-os"}
        previous = {"status": "Running", "type": "container", "config": config}
        current = dict(previous, status="Stopped", config={**config, "user.dsx.power-receipt": "42"})
        with patch.object(chassis, "incus", return_value=json.dumps(current)) as cli, patch.object(chassis, "inside") as guest:
            self.assertFalse(chassis.boot_instance("a-host-os", retained_host=previous))
            cli.assert_called_once_with("query", "/1.0/instances/a-host-os")
            guest.assert_not_called()

        current["config"]["volatile.uuid"] = "replacement"
        with patch.object(chassis, "incus", return_value=json.dumps(current)) as cli:
            with self.assertRaisesRegex(ValueError, "identity changed"):
                chassis.boot_instance("a-host-os", retained_host=previous)
            cli.assert_called_once()

    def test_replayed_host_fabric_preserves_existing_settings_after_etag_conflict(self):
        pair = {"name": "host-one", "worker": "worker-a", "connectx": "198.19.64.11/24"}
        owner = chassis.tags("east", pair, "host-os")
        current = json.dumps({"config": {**owner, "user.dsx.connectx": pair["connectx"]}})
        conflict = subprocess.CalledProcessError(1, ["incus", "config", "set"],
                                                stderr="Error: ETag doesn't match: old vs new")
        with patch.object(chassis, "attach"), patch.object(chassis, "incus", side_effect=[
            "", json.dumps({"config": owner}), conflict, current,
        ]) as incus:
            chassis.configure_host_fabric("east", pair, "fabric")
            updates = [call for call in incus.call_args_list if call.args[:2] == ("config", "set")]
            self.assertEqual(len(updates), 1)
            self.assertEqual(updates[0].args[2:], ("host-one-host-os", "user.dsx.connectx=198.19.64.11/24"))
        with patch.object(chassis, "attach"), patch.object(chassis, "incus", side_effect=["", current]) as incus:
            chassis.configure_host_fabric("east", pair, "fabric")
            self.assertEqual(incus.call_count, 2)

    def test_stratum_firmware_keeps_reported_versions_and_omits_missing_ones(self):
        managers = "/redfish/v1/Managers"
        inventory = "/redfish/v1/UpdateService/FirmwareInventory"
        data = {managers: {"Members": [{"@odata.id": managers + "/bmc"}]},
                managers + "/bmc": {"FirmwareVersion": "GB200Nvl-25.02-9"},
                inventory: {"Members": [{"@odata.id": inventory + "/FW_BMC_0"}]},
                inventory + "/FW_BMC_0": {"Version": "GB200Nvl-25.02-9"}}
        self.assertEqual(read_redfish_firmware(data.get), {"managers": {"bmc": "GB200Nvl-25.02-9"},
                                                          "inventory": {"FW_BMC_0": "GB200Nvl-25.02-9"}})
        data[managers + "/bmc"] = {}
        data[inventory]["Members"] = []
        self.assertEqual(read_redfish_firmware(data.get), {"managers": {}, "inventory": {}})
        data[inventory]["Members"] = [{"@odata.id": inventory + "/missing"}]
        with self.assertRaisesRegex(ValueError, "disappeared"):
            read_redfish_firmware(data.get)

    def test_scout_uses_equipment_prefix_and_site_gateway(self):
        site = dict(underlay="198.20.15.254/20", dhcp="192.168.51.200", pxe="192.168.51.201",
                    api="192.168.51.221", admin_gateway="192.168.49.1")
        nic = {"mac": "02:0f:54:1a:e2:d4", "assignment": {"type": "static", "address": "192.168.49.198", "prefix": 28}}
        config = boot_network("host-os", nic, site)
        self.assertIn("Address=192.168.49.198/28", config)
        self.assertIn("Destination=192.168.51.201/32\nGateway=192.168.49.1\nGatewayOnLink=yes", config)
        nic["assignment"] = {"type": "dhcp", "requested_address": "198.20.0.1", "vendor_class": "HTTPClient:Arch:00011"}
        self.assertIsNone(boot_network("host-os", nic, site))
        config = boot_network("dpu-os", nic, site)
        self.assertIn("DHCP=ipv4", config)
        self.assertNotIn("Address=198.20.0.1", config)
        self.assertIn("VendorClassIdentifier=HTTPClient:Arch:00011", config)
        nic["assignment"]["requested_address"] = "198.20.15.254"
        with self.assertRaisesRegex(ValueError, "lease"):
            boot_network("dpu-os", nic, site)

    def test_rust_bmc_inventory_keeps_the_single_attached_dpu_and_both_serials(self):
        def device(kind, label, macs):
            return {"type": kind, "label": label, "hardware_identity": [{"kind": "system", "serial_number": label}],
                    "management_interfaces": [{"id": n, "mac": m} for n, m in macs.items()]}
        host = device("gb200-compute-tray", "host-1", {"bmc": "02:58:d3:16:c7:c6"})
        dpu = device("bluefield-dpu", "dpu-1", {"bmc": "02:09:2e:b3:2e:2c", "host": "02:67:f7:d0:2a:05",
                                               "host-pf": "02:0f:54:1a:e2:d4"})
        host.update(attachments=[{"kind": "pcie_card", "equipment": "dpu-1"}],
                    boot_options=[{"interface": {"equipment": "dpu-1", "id": "host-pf"}}])
        pair = {"host": {"hardware": host}, "dpu": {"hardware": dpu}, "host_pf_mac": "02:0f:54:1a:e2:d4"}
        self.assertEqual(chassis.rust_bmc_profile(pair), {
            "host_serial": "host-1", "host_bmc_mac": "02:58:d3:16:c7:c6",
            "dpu_serial": "dpu-1", "dpu_bmc_mac": "02:09:2e:b3:2e:2c",
            "host_pf_mac": "02:0f:54:1a:e2:d4", "dpu_oob_mac": "02:67:f7:d0:2a:05"})
        pair["rack_position"] = 28
        pair["rack_serial"] = "1821220000000"
        self.assertEqual(chassis.rust_bmc_profile(pair)["rack_position"], 28)
        self.assertEqual(chassis.rust_bmc_profile(pair)["rack_serial"], pair["rack_serial"])
        pair["rack_position"] = 27
        with self.assertRaisesRegex(ValueError, "rack position"):
            chassis.rust_bmc_profile(pair)
        del pair["rack_position"]
        del pair["rack_serial"]
        host["attachments"][0]["equipment"] = "dpu-2"
        with self.assertRaisesRegex(ValueError, "matching DPU"):
            chassis.rust_bmc_profile(pair)

    def test_scout_accepts_only_the_selected_nico_boot(self):
        host = {"host": "tray", "mac": "02:00:00:00:01:02", "interface_id": "ee9acbec-a200-4e61-883d-eb4875624f1a"}
        script = ("#!ipxe\nkernel ${base-url}/internal/aarch64/scout.efi console=tty0 mac=" + host["mac"]
                  + " machine_id=" + host["interface_id"] + " cli_cmd=auto-detect server_uri=https://core.forge"
                  + " pxe_uri=http://pxe.forge ds=nocloud;s=${scout-cloudinit-url} ||\nboot ||")
        result = scout_cmdline(script, host)
        self.assertIn("machine_id=" + host["interface_id"], result)
        self.assertNotIn("ds=nocloud", result)
        for other in (script.replace("scout.efi", "carbide.efi"), script + "\n" + script,
                      script.replace(host["mac"], "02:00:00:00:01:03"), script.replace("https://", "http://"),
                      script.replace(host["interface_id"], "not-the-selected-interface"), "#!ipxe\nexit 101"):
            with self.subTest(other=other), self.assertRaises(ValueError):
                scout_cmdline(other, host)

    def test_deferred_pxe_requires_the_same_interface_and_nico_wait_script(self):
        iface = "ee9acbec-a200-4e61-883d-eb4875624f1a"
        state = 'DPUInitializing/DpfStates { state: WaitingForReady { phase_detail: Some("OsInstalling") } }'
        script = (f"#!ipxe\necho Interface ID: {iface}\necho Current state: {state}\n"
                  "echo Could not continue boot due to invalid state ||\nsleep 5 ||\nifclose ||\nexit ||\n")
        for reply in (script, script.replace("ifclose ||\n", "").replace("\n", "\r\n")):
            self.assertEqual(deferred_boot(reply, iface), state)
        for reply in (script.replace(iface, "other"), script.replace("OsInstalling", "Error"),
                      script.replace("ifclose ||", "sanboot --drive 0x80 ||"),
                      "kernel other-image\n" + script):
            self.assertIsNone(deferred_boot(reply, iface))

    @patch("start_host_scout.time.sleep")
    def test_scout_waits_for_the_same_host_to_power_on(self, sleep):
        node = {"name": "tray-host-os", "type": "container", "status": "Stopped",
                "config": {"volatile.uuid": "original", "user.dsx.chassis": "tray", "user.dsx.fleet": "fleet",
                           "user.dsx.role": "host-os", "volatile.base_image": "image"}}
        running = {**node, "status": "Running"}
        wait_for_host(node, Mock(return_value=running), "fleet", "tray", "image", float("inf"))
        sleep.assert_called_once_with(2)
        replacement = {**running, "config": {**node["config"], "volatile.uuid": "new"}}
        with self.assertRaisesRegex(ValueError, "ownership or image changed"):
            wait_for_host(node, Mock(return_value=replacement), "fleet", "tray", "image", float("inf"))

    @patch("start_host_scout.time.sleep")
    def test_pxe_poll_recovers_from_power_cycle_of_same_instance(self, sleep):
        stopped = subprocess.CalledProcessError(1, ["incus"], stderr="Error: Instance is not running\n")
        killed = subprocess.CalledProcessError(137, ["incus", "exec"], stderr="")
        connect_failed = subprocess.CalledProcessError(7, ["curl"], stderr="Couldn't connect to server")
        timed_out = subprocess.CalledProcessError(28, ["curl"], stderr="Operation timed out")
        inside = Mock(side_effect=[killed, stopped, connect_failed, timed_out, "boot selection"])
        lookup = Mock(return_value={"config": {"volatile.uuid": "original"}})
        self.assertEqual(read_pxe(inside, lookup, "original", "http://pxe"), "boot selection")
        self.assertEqual(inside.call_count, 5)
        self.assertEqual(lookup.call_count, 4)
        self.assertEqual(sleep.call_count, 4)

    def test_pxe_poll_rejects_replacement_and_unrelated_exec_error(self):
        lookup = Mock(return_value={"config": {"volatile.uuid": "replacement"}})
        stopped = subprocess.CalledProcessError(1, ["incus"], stderr="Error: Instance is not running\n")
        with self.assertRaisesRegex(ValueError, "Scout instance changed"):
            read_pxe(Mock(side_effect=stopped), lookup, "original", "http://pxe")
        failed_request = subprocess.CalledProcessError(22, ["curl"], stderr="HTTP 403")
        with self.assertRaises(subprocess.CalledProcessError):
            read_pxe(Mock(side_effect=failed_request), lookup, "original", "http://pxe")

    def test_native_dpu_is_bound_before_join_can_start_it(self):
        pair = {"name": "tray", "worker": "worker", "dpu": {"hardware": {"label": "bf"}}}
        calls = []
        def incus(*args):
            calls.append(args)
            return "STOPPED" if args[0] == "list" else ""
        def install(*args):
            calls.append(args)
            return "digest"
        with patch.dict(chassis.os.environ, INCUS_PROJECT="test"), patch.object(chassis, "incus", incus), \
                patch.object(chassis, "install_hardware", install, create=True):
            chassis.prepare_dpu_worker("fleet", pair, "image", {}, "management")
        self.assertEqual(calls[0][:3], ("init", "image", "worker"))
        self.assertEqual(calls[1], ("test", "worker", "dpu-os", {"label": "bf"}))
        self.assertEqual(calls[-1], ("config", "set", "worker", "user.dsx.hardware-sha256=digest"))
        self.assertNotIn("start", [call[0] for call in calls])

    def test_firmware_boot_uses_its_network_service(self):
        with (patch.object(chassis, "incus", return_value='{"status":"Running"}') as incus,
              patch.object(chassis, "inside") as inside):
            chassis.boot_instance("nvl72-r01-host-01-dpu-bmc", local_bmc=True)
        incus.assert_called_once_with("query", "/1.0/instances/nvl72-r01-host-01-dpu-bmc/state")
        script = inside.call_args.args[-1]
        self.assertIn("route show default dev eth0", script)
        self.assertNotIn("install -d", script)

    def test_rack_cleanup_checks_equipment_identity_before_deletion(self):
        shelf = {"type": "container", "config": {chassis.FLEET: "east", chassis.WORKSHOP: "east",
                 chassis.ROLE: "power-shelf", "user.dsx.equipment": "wrong"}}
        foreign = {"config": {chassis.FLEET: "another", chassis.ROLE: "power-shelf"}}
        with patch.object(router, "objects", side_effect=[{"shelf": shelf, "other": foreign}, {}] * 2), \
                patch.object(router, "remove_power") as power, patch.object(router, "incus") as run:
            with self.assertRaisesRegex(ValueError, "foreign rack device"):
                router.destroy({"name": "tor", "workers": []}, "east")
            power.assert_not_called()
            run.assert_not_called()
            shelf["config"]["user.dsx.equipment"] = "shelf"
            router.destroy({"name": "tor", "workers": []}, "east")
            run.assert_called_once_with("delete", "shelf", "--force")

    def test_switch_listener_validation_precedes_container_creation(self):
        item = {"name": "tray-1", "rack": "r", "role": "nvlink-switch-tray",
                "bmc": {"serial": "s", "address": "198.18.0.7", "port": 17004},
                "nvos": "198.18.15.254", "nvos_ports": [25000, 25001, 25002]}
        chassis.validate_rack_devices("east", [item], {}, set(), "image")
        item["nvos_ports"][0] = 17004
        with self.assertRaisesRegex(ValueError, "invalid rack device listeners"):
            chassis.validate_rack_devices("east", [item], {}, set(), "image")

    def test_public_switch_nvos_profile_uses_rack_and_separate_bmc_mac(self):
        tray = {"name": "tray-1", "rack": "rack-1", "nvos": "198.18.0.2",
                "nvos_tray_index": 5,
                "nvos_version": "25.02.2553", "nvos_mac": "02:00:00:00:00:02",
                "bmc": {"serial": "tray-serial", "mac": "02:00:00:00:00:01"}}
        for marker in ("public", ""):
            with self.subTest(runtime=marker), patch.object(chassis, "inside", return_value=marker) as inside, \
                    patch.dict(chassis.os.environ, DEVLAB_NVOS_USER="test-user", DEVLAB_NVOS_PASSWORD="fixture"):
                chassis.start_switch_nvos(tray)
                profile = json.loads(inside.call_args_list[1].kwargs["data"])
                self.assertEqual(profile["mac"], tray["nvos_mac"])
                self.assertEqual(profile["serial"], tray["bmc"]["serial"])
                if marker:
                    self.assertEqual(profile["rack"], tray["rack"])
                    self.assertEqual(profile["bmc_mac"], tray["bmc"]["mac"])
                    self.assertEqual(profile["tray_index"], 5)
                else:
                    self.assertNotIn("rack", profile)
                    self.assertNotIn("bmc_mac", profile)

    def test_rust_power_only_starts_stopped_bound_worker_on_new_on_event(self):
        def node(name, role, status):
            return {"name": name, "type": "container", "status": status, "config": {
                "user.dsx.fleet": "east", "user.dsx.workshop": "east", "user.dsx.chassis": "tray",
                "user.dsx.worker": "worker-a", "user.dsx.role": role, "user.dsx.rust-power-on": "10"}}
        for status, event, start, acknowledge in [
                ("Stopped", "", False, False), ("Stopped", '{"at":11,"state":"Off"}', False, False),
                ("Stopped", '{"at":10,"state":"On"}', False, False),
                ("Running", '{"at":11,"state":"On"}', False, True),
                ("Stopped", '{"at":11,"state":"On"}', True, True)]:
            calls = [json.dumps(node("tray-host-bmc", "host-bmc", "Running")),
                     json.dumps(node("worker-a", "dpu-os", status)), event, "", ""]
            with self.subTest(status=status, event=event), patch.object(chassis_power, "command", side_effect=calls) as run:
                chassis_power.observe_rail("east", "tray", "worker-a")
                actions = [call.args for call in run.call_args_list[3:]]
                expected = [("incus", "start", "worker-a")] if start else []
                if acknowledge:
                    expected.append(("incus", "config", "set", "worker-a", "user.dsx.rust-power-on=11"))
                self.assertEqual(actions, expected)

    def test_power_uses_selected_management_cluster(self):
        cfg = {"namespace": "site", "fleet": "east", "targets": {},
               "management_kubeconfig": "/var/lib/dsx-devlab-management/54dd1abe-2953-4285-a18a-469b712a17af/kubeconfig"}
        pod = {"metadata": {"name": "core"}, "spec": {"containers": [{"name": "devlab"}]}}
        with patch.dict(chassis_power.os.environ), patch.object(chassis_power, "command",
                side_effect=[json.dumps({"items": [pod]}), "{}"]) as run:
            chassis_power.reconcile(cfg)
            for call in run.call_args_list:
                self.assertEqual(call.args[:5], ("/var/lib/dsx-devlab-management/54dd1abe-2953-4285-a18a-469b712a17af/bin/kubectl",
                                 "--kubeconfig", cfg["management_kubeconfig"], "-n", "site"))

    def test_power_rejects_kubectl_outside_management_root(self):
        with patch.object(chassis_power, "command") as run, self.assertRaisesRegex(ValueError, "path"):
            chassis_power.reconcile({"management_kubeconfig": "/tmp/54dd1abe-2953-4285-a18a-469b712a17af/kubeconfig"})
        run.assert_not_called()

    def test_wrong_owner_blocks_os_power_change(self):
        node = {"type": "container", "config": {"user.dsx.fleet": "another"}}
        with patch.object(chassis_power, "command", return_value=json.dumps(node)) as run:
            with self.assertRaisesRegex(ValueError, "identity changed"):
                chassis_power.apply("east", ["a-os", "serial", "host-os", "a"], {"serial": "serial"})
            self.assertEqual(run.call_count, 1)

    def test_duplicate_power_receipt_is_read_only(self):
        node = {"type": "container", "config": {"user.dsx.fleet": "east", "user.dsx.chassis": "a",
                "user.dsx.role": "host-os", "user.dsx.power-receipt": "42"}}
        with patch.object(chassis_power, "command", return_value=json.dumps(node)) as run:
            chassis_power.apply("east", ["a-os", "serial", "host-os", "a"], {"serial": "serial", "at": 42})
            self.assertEqual(run.call_count, 1)

    def test_foreign_host_link_blocks_teardown_before_mutation(self):
        fleet, worker, name = "east", "worker-a", "host-one"
        key = chassis.network(fleet, worker)
        net = {"name": key, "config": chassis.tags(fleet, {"name": name, "worker": worker}, "host-link"),
               "used_by": ["/1.0/instances/foreign"]}
        with patch.object(router, "objects", side_effect=[{}, {key: net}]), patch.object(router, "incus") as incus:
            with self.assertRaisesRegex(ValueError, "foreign attachment"):
                router.destroy({"name": "tor", "workers": [worker]}, fleet)
            incus.assert_not_called()

    def test_connectx_overlap_fails_before_create(self):
        pair = {"worker": "worker-a", "name": "host-one", "connectx": "198.19.64.11/24"}
        nets = {"mgmt": {"name": "mgmt", "config": {"ipv4.address": "198.19.64.1/24"}}}
        with patch.object(chassis, "incus") as incus:
            with self.assertRaisesRegex(ValueError, "overlaps Incus network"):
                chassis.prepare_connectx("east", [pair], {}, nets)
            incus.assert_not_called()

    def test_connectx_cleanup_after_partial_create_checks_attachments(self):
        with patch.object(chassis, "incus"):
            segment = chassis.prepare_connectx("east", [], {}, {})
        cfg = {"name": "tor", "workers": []}
        bridge = {"name": segment, "config": {chassis.FLEET: "east", chassis.ROLE: "connectx-fabric"},
                  "used_by": ["/1.0/instances/foreign"]}
        with patch.object(router, "objects", side_effect=[{}, {segment: bridge}] * 2), \
                patch.object(router, "remove_power") as power, patch.object(router, "incus") as incus:
            with self.assertRaisesRegex(ValueError, "foreign attachment"):
                router.destroy(cfg, "east")
            power.assert_not_called()
            incus.assert_not_called()
            bridge["used_by"] = []
            router.destroy(cfg, "east")
            incus.assert_called_once_with("network", "delete", segment)
