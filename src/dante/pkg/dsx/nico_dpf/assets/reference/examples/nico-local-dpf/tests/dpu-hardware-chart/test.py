#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import textwrap
import unittest

import yaml

EXAMPLE = Path(__file__).resolve().parents[2]
CHART = EXAMPLE / "src/dpu-hardware-chart"
HELM = os.environ.get("HELM", "helm")


def run(*args, **kwargs):
    return subprocess.run(args, check=True, text=True, capture_output=True, **kwargs)


def render(values, chart=CHART):
    raw = run(HELM, "template", "dpu-cluster-1-sfc-controller", str(chart),
              "--namespace", "dpf-operator-system", "-f", "-", input=json.dumps(values))
    return {f'{d["kind"]}/{d["metadata"]["name"]}': d for d in yaml.safe_load_all(raw.stdout) if d}


class HardwareChartTests(unittest.TestCase):
    def test_native_resources_are_unchanged_except_hardware_mounts(self):
        for component in ("sfc-controller", "sriov-device-plugin"):
            with self.subTest(component=component):
                values = {component: {"enabled": True, "imagePullSecrets": [{"name": "native-secret"}]}}
                if component == "sfc-controller":
                    values[component]["controllerManager"] = {"manager": {"image": {
                        "repository": "nvcr.io/nvidia/doca/dpf-system", "tag": "v26.4.0"}}}
                rendered = render(values)
                ds, = [d for d in rendered.values() if d["kind"] == "DaemonSet"]
                pod = ds["spec"]["template"]["spec"]
                mount = {"name": "nico-host-sys", "mountPath": "/sys", "readOnly": True,
                         "mountPropagation": "HostToContainer"}
                volume = {"name": "nico-host-sys", "hostPath": {"path": "/sys", "type": "Directory"}}
                self.assertIn(mount, pod["containers"][0]["volumeMounts"])
                self.assertIn(volume, pod["volumes"])
                values["global"] = {"labHardware": {"enabled": False}}
                baseline = render(values)
                base_ds, = [d for d in baseline.values() if d["kind"] == "DaemonSet"]
                self.assertNotIn(mount, base_ds["spec"]["template"]["spec"]["containers"][0]["volumeMounts"])
                pod["containers"][0]["volumeMounts"].remove(mount)
                pod["volumes"].remove(volume)
                if component == "sfc-controller":
                    self.assertEqual(len(pod["containers"]), 1)
                    self.assertNotIn("initContainers", pod)
                    self.assertTrue(pod["hostNetwork"])
                    native_mount = {"name": "nico-native-ovs", "mountPath": "/run/nico-native-ovs", "readOnly": True}
                    native_volume = {"name": "nico-native-ovs", "hostPath": {
                        "path": "/var/run/openvswitch", "type": "Directory"}}
                    self.assertIn(native_mount, pod["containers"][0]["volumeMounts"])
                    self.assertIn(native_volume, pod["volumes"])
                    pod["containers"][0]["volumeMounts"].remove(native_mount)
                    pod["volumes"].remove(native_volume)
                    ovs, = [v for v in pod["volumes"] if v["name"] == "ovs"]
                    self.assertEqual(ovs["hostPath"], {"path": "/run/nico-local-ovs", "type": "Directory"})
                    ovs["hostPath"] = {"path": "/var/run/openvswitch"}
                self.assertEqual(rendered, baseline)
                if original := os.environ.get("DPF_UPSTREAM_CHART"):
                    self.assertEqual(render(values, original), baseline)

    def test_disabled_by_default_and_package_matches_source(self):
        self.assertEqual(render({}), {})
        run(HELM, "lint", str(CHART), "--strict", "--set", "sfc-controller.enabled=true",
            "--set", "sriov-device-plugin.enabled=true")
        with tempfile.TemporaryDirectory(prefix="nico-dpu-chart-") as temp:
            run(HELM, "package", str(CHART), "--destination", temp)
            package, = Path(temp).glob("*.tgz")
            for component in ("sfc-controller", "sriov-device-plugin"):
                values = {component: {"enabled": True}}
                self.assertEqual(render(values, package), render(values))

    def test_selection_retries_only_conflicts_with_a_fresh_resource_version(self):
        cases = (("conflict-once", 2, 0), ("conflict-always", 5, 7), ("forbidden", 1, 9))
        for mode, attempts, status in cases:
            with self.subTest(mode=mode), tempfile.TemporaryDirectory(prefix="nico-dpu-chart-retry-") as temp:
                directory = Path(temp)
                state_path = directory / "state.json"
                state_path.write_text(json.dumps({"gets": 0, "patches": []}))
                shim = directory / "kubectl"
                shim.write_text('''#!/usr/bin/env python3
import json, os, sys
from pathlib import Path
p = Path(os.environ["TEST_DIRECTORY"]) / "state.json"
s = json.loads(p.read_text())
args = sys.argv[4:]
mode = os.environ["TEST_FAILURE_MODE"]
if args[0] == "get":
    s["gets"] += 1
    p.write_text(json.dumps(s))
    print(json.dumps({"items": [{"metadata": {
        "name": "owner", "resourceVersion": str(42 + len(s["patches"]))},
        "spec": {"networking": {"highSpeedMTU": 9000}}}]}))
elif args[0] == "patch":
    assert args[1] == "dpfoperatorconfig/owner"
    patch = json.loads(args[-1])
    assert patch["metadata"]["resourceVersion"] == str(42 + len(s["patches"]))
    s["patches"].append(patch)
    p.write_text(json.dumps(s))
    if mode == "forbidden":
        print("Error from server (Forbidden): chart selection denied", file=sys.stderr)
        sys.exit(9)
    if mode == "conflict-always" or len(s["patches"]) == 1:
        print(f'Error from server (Conflict): object modified, patch {len(s["patches"])}', file=sys.stderr)
        sys.exit(7)
    print("dpfoperatorconfig/owner patched")
else:
    sys.exit(99)
''')
                shim.chmod(0o755)
                sleep = directory / "sleep"
                sleep.write_text('#!/bin/sh\nprintf "%s\\n" "$*" >> "$TEST_DIRECTORY/delays"\n')
                sleep.chmod(0o755)
                env = dict(os.environ, NICO_LOCAL_KUBECTL_BIN=str(shim), TEST_DIRECTORY=temp,
                           TEST_FAILURE_MODE=mode, PATH=f'{directory}:{os.environ["PATH"]}')
                result = subprocess.run(["bash", str(CHART / "tools/configure.sh"),
                                         "oci://registry.example:32443/nico"],
                                        env=env, text=True, capture_output=True)
                self.assertEqual(result.returncode, status, result.stderr)
                state = json.loads(state_path.read_text())
                self.assertEqual(state["gets"], attempts)
                self.assertEqual(len(state["patches"]), attempts)
                chart = yaml.safe_load((CHART / "Chart.yaml").read_text())
                reference = f'oci://registry.example:32443/nico/{chart["name"]}:{chart["version"]}'
                for index, patch in enumerate(state["patches"]):
                    self.assertEqual(patch, {"metadata": {"resourceVersion": str(42 + index)}, "spec": {
                        "sfcController": {"helmChart": reference}, "sriovDevicePlugin": {"helmChart": reference}}})
                delays = (directory / "delays").read_text().splitlines() if (directory / "delays").exists() else []
                self.assertEqual(delays, ["1"] * (attempts - 1))
                self.assertEqual("Selected the hardware-adapter chart" in result.stdout, status == 0)
                if mode == "conflict-always":
                    self.assertIn("object modified, patch 5", result.stderr)
                elif mode == "forbidden":
                    self.assertIn("chart selection denied", result.stderr)

    def test_selection_changes_only_operator_chart_fields(self):
        with tempfile.TemporaryDirectory(prefix="nico-dpu-chart-owner-") as temp:
            directory = Path(temp)
            owner = {"metadata": {"name": "owner", "resourceVersion": "42"}, "spec": {
                "sfcController": {"helmChart": "old", "controller": {"image": "native-sfc"}},
                "sriovDevicePlugin": {"helmChart": "old", "deviceplugin": {"image": "native-plugin"}},
                "networking": {"highSpeedMTU": 9000}}}
            (directory / "owner.json").write_text(json.dumps({"items": [owner]}))
            shim = directory / "kubectl"
            shim.write_text('''#!/bin/bash
set -euo pipefail
shift 3
case "$1" in
  get) cat "$TEST_DIRECTORY/owner.json" ;;
  patch)
    [[ "$2" == dpfoperatorconfig/owner ]]
    printf '%s\\n' "${!#}" > "$TEST_DIRECTORY/patch.json" ;;
  *) exit 99 ;;
esac
''')
            shim.chmod(0o755)
            env = dict(os.environ, NICO_LOCAL_KUBECTL_BIN=str(shim), TEST_DIRECTORY=temp)
            chart = yaml.safe_load((CHART / "Chart.yaml").read_text())
            # Exercise the actual build cloud-init environment as well as the
            # explicit CLI path: runtime vm.yaml values do not reach Packer.
            image = (EXAMPLE.parents[1] / "library/nico/lab/Image.pkr.hcl").read_text()
            user_data = re.search(r'"user-data" = <<-CLOUD\n(.*?)^\s*CLOUD$', image, re.M | re.S)
            self.assertIsNotNone(user_data)
            cloud_config = yaml.safe_load(textwrap.dedent(user_data[1]))
            environment, = [f["content"] for f in cloud_config["write_files"]
                            if f["path"] == "/etc/vm/environment"]
            build_env = dict(line.split("=", 1) for line in environment.splitlines() if line)
            env.pop("NICO_DPF_HELM_REPOSITORY", None)
            for label, args, variables, repository in (
                ("explicit", ["oci://registry.example:32443/nico"], env,
                 "oci://registry.example:32443/nico"),
                ("image build", [], dict(env, **build_env), "oci://192.168.49.250:32443/nico"),
            ):
                with self.subTest(configuration=label):
                    run("bash", str(CHART / "tools/configure.sh"), *args, env=variables)
                    patch = json.loads((directory / "patch.json").read_text())
                    reference = f'{repository}/{chart["name"]}:{chart["version"]}'
                    self.assertEqual(patch, {"metadata": {"resourceVersion": "42"}, "spec": {
                        "sfcController": {"helmChart": reference}, "sriovDevicePlugin": {"helmChart": reference}}})


if __name__ == "__main__":
    unittest.main(verbosity=2)
