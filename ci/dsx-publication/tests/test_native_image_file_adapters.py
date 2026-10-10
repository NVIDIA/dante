# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Offline nested provisioners preserve boot configuration without starting services."""
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[3]
SPEC = importlib.util.spec_from_file_location("native_image_files", ROOT / "src/dante/pkg/dsx/nico_vm/assets/adapter/native-image-builder.py")
BUILDER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUILDER)
ASSETS = ROOT / "src/dante/pkg/dsx/nico_dpf/assets/dpu"
RECIPE = "examples/nico-local-dpf/dpu"
PROBE = "modprobe fwctl\ntest -d /sys/class/fwctl"
SERVICE_COMMANDS = {
    "install-kubernetes.sh": ("systemctl enable --now containerd.service",
                              "systemctl disable --now kubelet.service"),
    "remove-software-stack.sh": (
        "systemctl disable --now mlx5-backend.service mlx5-ovs.service mlx5-ovsdb.service "
        "nico-hardware-shim.service vm-nico-dpu-agent.service vm-nico-dhcp-server.service",),
}


class NativeFileAdapterTests(unittest.TestCase):
    def test_only_exact_reviewed_nested_probe_changes_and_boot_configuration_remains(self):
        original = (ASSETS / "install-kubernetes.sh").read_text()
        transformed = BUILDER.prepare_file_source(original, RECIPE, "install-kubernetes.sh")
        # Revert only the reviewed service adaptations before comparing the
        # unchanged surrounding source of the existing module probe.
        probe_only = transformed
        for command in SERVICE_COMMANDS["install-kubernetes.sh"]:
            offline = command.replace(" --now", "")
            self.assertIn(offline + "\n", transformed)
            self.assertNotIn(command, transformed)
            probe_only = probe_only.replace(offline, command, 1)
        before, after = original.split(PROBE)
        self.assertTrue(probe_only.startswith(before))
        self.assertTrue(probe_only.endswith(after))
        self.assertNotIn("modprobe fwctl", transformed)
        self.assertNotIn("test -d /sys/class/fwctl", transformed)
        self.assertIn('modinfo -k "$native_kernel" fwctl', transformed)
        self.assertIn("/etc/modules-load.d/kubernetes.conf", transformed)
        self.assertIn("\nfwctl\nmlx5_fwctl\n", (ASSETS / "nico-local-dpf.modules.conf").read_text())
        for recipe, filename in (("other", "install-kubernetes.sh"), (RECIPE, "first-boot.sh")):
            self.assertEqual(BUILDER.prepare_file_source(original, recipe, filename), original)

    def test_removal_preserves_all_persistent_service_and_dkms_operations(self):
        original = (ASSETS / "remove-software-stack.sh").read_text()
        command, = SERVICE_COMMANDS["remove-software-stack.sh"]
        transformed = BUILDER.prepare_file_source(original, RECIPE, "remove-software-stack.sh")
        self.assertEqual(transformed, original.replace(command, command.replace(" --now", "")))
        self.assertIn("systemctl daemon-reload", transformed)
        self.assertIn("dkms remove", transformed)
        self.assertEqual(BUILDER.prepare_file_source(original, "other", "remove-software-stack.sh"), original)
        self.assertEqual(BUILDER.prepare_file_source(original, RECIPE, "other.sh"), original)

    def test_changed_or_duplicate_service_contract_fails_closed(self):
        for filename, commands in SERVICE_COMMANDS.items():
            original = (ASSETS / filename).read_text()
            for command in commands:
                for value in (original.replace(command, command.replace(" --now", "")),
                              original.replace(command, command + " additional.service"),
                              original + "\n" + command + "\n"):
                    with self.subTest(filename=filename, command=command), self.assertRaisesRegex(ValueError, "contract changed"):
                        BUILDER.prepare_file_source(value, RECIPE, filename)

    def test_changed_probe_contract_fails_closed(self):
        original = (ASSETS / "install-kubernetes.sh").read_text()
        for value in (original.replace(PROBE, "modprobe different"), original + "\n" + PROBE):
            with self.assertRaisesRegex(ValueError, "contract changed"):
                BUILDER.prepare_file_source(value, RECIPE, "install-kubernetes.sh")

    def test_probe_executes_for_receipt_kernel_and_rejects_missing_module_or_receipt(self):
        transformed = BUILDER.prepare_file_source((ASSETS / "install-kubernetes.sh").read_text(), RECIPE, "install-kubernetes.sh")
        start = transformed.index("native_kernel=")
        probe = "set -eu\n" + "\n".join(transformed[start:].splitlines()[:3]) + "\n"
        with tempfile.TemporaryDirectory(prefix="dante-native-fwctl-") as temporary:
            root = Path(temporary)
            receipt, recorded = root / "receipt", root / "modinfo.json"
            command = root / "modinfo"
            command.write_text("#!" + sys.executable + "\nimport json,os,sys\nfrom pathlib import Path\n"
                               "Path(os.environ['TEST_RECORDED']).write_text(json.dumps(sys.argv[1:]))\n"
                               "sys.exit(int(os.environ['TEST_MODINFO_STATUS']))\n")
            command.chmod(0o755)
            probe = probe.replace("/usr/share/vm/dpu-driver", str(receipt))
            for kernel, status, expected in (("6.8.0-146-generic", 0, 0), ("6.8.0-146-generic", 47, 47), ("", 0, 1)):
                with self.subTest(kernel=kernel, status=status):
                    receipt.write_text("kernel=" + kernel + "\n")
                    recorded.unlink(missing_ok=True)
                    result = subprocess.run(["/bin/sh", "-c", probe], capture_output=True, text=True,
                        env=dict(os.environ, PATH=str(root) + os.pathsep + os.environ["PATH"], TEST_RECORDED=str(recorded), TEST_MODINFO_STATUS=str(status)))
                    self.assertEqual(result.returncode, expected, result.stdout + result.stderr)
                    if kernel:
                        self.assertEqual(json.loads(recorded.read_text()), ["-k", kernel, "fwctl"])
                    else:
                        self.assertFalse(recorded.exists())


if __name__ == "__main__":
    unittest.main()
