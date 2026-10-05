#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Test the actual adapted helper packages; no guest, registry or cluster access."""
import importlib.util
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[6]
ASSETS = Path(__file__).resolve().parents[1] / "assets"


class CompletionTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temporary = tempfile.TemporaryDirectory()
        cls.addClassCleanup(cls.temporary.cleanup)
        cls.source = Path(cls.temporary.name) / "source"
        path = ROOT / "ci/vmctl-artifacts/prepare-sources.py"
        spec = importlib.util.spec_from_file_location("prepare_sources", path)
        prepare = importlib.util.module_from_spec(spec)
        exec(compile(path.read_bytes(), str(path), "exec"), prepare.__dict__)
        prepare.prepare(ROOT, cls.source)

    def test_agent_requires_acknowledgment_and_new_recipe_inputs(self):
        dpu = self.source / "examples/nico-local-dpf/dpu"
        unit = (dpu / "nico-local-firmware-ack.service").read_text()
        for expected in ("Requires=nico-local-firmware-status.service", "Before=dpu-agent.service",
                         "After=nico-local-firmware-status.service network-online.target",
                         "RequiredBy=dpu-agent.service", "Type=oneshot", " await-ack",
                         "AssertPathExists=/boot/efi/NICO/INSTALLED"):
            self.assertIn(expected, unit)
        self.assertIn("AF_NETLINK", unit)  # net.Interfaces requires it in the sandbox.
        recipe = (dpu / "Image.pkr.hcl").read_text()
        self.assertIn('source      = "nico-local-firmware-ack.service"', recipe)
        self.assertIn("sudo systemctl enable nico-local-firmware-ack.service", recipe)
        # Existing helper dependency discovery hashes these generated Go files.
        for helper in ("bmc-proxy", "firmware-installer"):
            generated = self.source / "examples/nico-local-dpf/src" / helper / "dante_completion.go"
            self.assertTrue(generated.is_file())
            self.assertEqual(generated.stat().st_mode & 0o777, 0o644)
        # Running the publication adapter again must produce identical inputs.
        before = {p.relative_to(self.source): p.read_bytes() for p in self.source.rglob("*") if p.is_file()}
        path = self.source / "dante/configure-helpers.py"
        spec = importlib.util.spec_from_file_location("helpers", path)
        helpers = importlib.util.module_from_spec(spec)
        exec(compile(path.read_bytes(), str(path), "exec"), helpers.__dict__)
        helpers.configure(self.source)
        after = {p.relative_to(self.source): p.read_bytes() for p in self.source.rglob("*") if p.is_file()}
        self.assertEqual(before, after)

    def test_systemd_enable_installs_required_agent_dependency(self):
        systemctl = shutil.which("systemctl")
        if systemctl is None:
            self.skipTest("systemctl is unavailable")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            units = root / "etc/systemd/system"
            units.mkdir(parents=True)
            name = "nico-local-firmware-ack.service"
            (units / name).write_bytes((self.source / "examples/nico-local-dpf/dpu" / name).read_bytes())
            # The DPF agent package arrives later via cloud-init. Its required
            # dependency must be installed even before the agent unit exists.
            result = subprocess.run([systemctl, "--root", directory, "--no-reload", "enable", name],
                                    text=True, capture_output=True, timeout=15)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            link = units / "dpu-agent.service.requires" / name
            self.assertTrue(link.is_symlink())
            self.assertEqual(Path(os.readlink(link)).name, name)

    def test_compiled_request_scoped_protocol(self):
        for helper, fixture in (("bmc-proxy", "bmc_completion_test.go.txt"),
                                ("firmware-installer", "firmware_completion_test.go.txt")):
            path = self.source / "examples/nico-local-dpf/src" / helper / "dante_completion_test.go"
            path.write_bytes(Path(__file__).with_name(fixture).read_bytes())
        command = ["go", "test", "-count=1", "-race", "-run", "TestDanteCompletion",
                   "./examples/nico-local-dpf/src/bmc-proxy", "./examples/nico-local-dpf/src/firmware-installer"]
        result = subprocess.run(command, cwd=self.source, text=True, capture_output=True, timeout=180,
                                env={**os.environ, "GOWORK": "off"})
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        print(result.stdout, end="")


if __name__ == "__main__":
    unittest.main()
