# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Evaluate the module's real access variables/locals without an AWS provider."""

import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


@unittest.skipUnless(shutil.which("terraform"), "Terraform is needed to evaluate host access")
class HostAccessTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name)
        module = Path(__file__).resolve().parents[1]
        shutil.copyfile(module / "variables.tf", self.directory / "variables.tf")
        # This extracts the complete, unchanged first locals block. Cloud
        # resources are excluded so tests cannot initialize or contact AWS.
        locals_block = (module / "main.tf").read_text().split("\n}\n", 1)[0] + "\n}\n"
        (self.directory / "main.tf").write_text(locals_block)
        operator_key = self.directory / "operator.pub"
        operator_key.write_text("ssh-ed25519 b3BlcmF0b3I= operator\n")
        developer_key = self.directory / "developer.pub"
        developer_key.write_text("ssh-ed25519 ZGV2ZWxvcGVy developer\n")
        self.variables = {
            "region": "us-west-2", "expected_account_id": "123456789012",
            "ssh_public_key_paths": [str(operator_key)],
            "ssh_allowed_cidrs": ["192.0.2.10/32"],
            "instances": {
                "lab-01": {"availability_zone": "us-west-2a"},
                "lab-02": {"availability_zone": "us-west-2a", "ssh_public_key_paths": [str(developer_key)],
                           "ssh_allowed_cidrs": ["192.0.2.25/32"]},
                "lab-03": {"availability_zone": "us-west-2b"},
            },
        }

    def evaluate(self):
        (self.directory / "terraform.tfvars.json").write_text(json.dumps(self.variables))
        return subprocess.run(
            ["terraform", "console", "-no-color"], input="jsonencode(local.host_public_keys)\n",
            text=True, capture_output=True, cwd=self.directory,
        )

    def test_developer_key_is_only_installed_on_assigned_host(self):
        result = self.evaluate()
        self.assertEqual(result.returncode, 0, result.stderr)
        keys = json.loads(json.loads(result.stdout))
        operator = "ssh-ed25519 b3BlcmF0b3I= operator"
        developer = "ssh-ed25519 ZGV2ZWxvcGVy developer"
        self.assertEqual(keys, {"lab-01": [operator], "lab-02": [operator, developer], "lab-03": [operator]})

    def test_unrestricted_per_host_ingress_is_rejected(self):
        self.variables["instances"]["lab-02"]["ssh_allowed_cidrs"] = ["192.0.2.25/0"]
        result = self.evaluate()
        self.assertIn("Per-host SSH CIDRs must be restricted", result.stderr)

    def test_per_host_ingress_without_developer_keys_is_rejected(self):
        self.variables["instances"]["lab-02"]["ssh_public_key_paths"] = []
        result = self.evaluate()
        self.assertIn("Additional per-host SSH ingress requires", result.stderr)


if __name__ == "__main__":
    unittest.main()
