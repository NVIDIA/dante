# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Render real cloud-init inputs, without providers, state, or AWS credentials."""

import base64
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


class CloudInitRepairTest(unittest.TestCase):
    def wait_for_cloud_init(self, exit_code, status):
        template = Path(__file__).resolve().parents[1] / "user_data.sh.tftpl"
        function = "wait_for_cloud_init_completion() {" + template.read_text().split(
            "wait_for_cloud_init_completion() {", 1
        )[1].split("\n}\n", 1)[0] + "\n}\n"
        # Exercise the production gate and JSON parser, mocking only the
        # external wait so neither root access nor a real 15-minute wait is needed.
        script = '''set -euo pipefail
timeout() {
  [ "$*" = '900 cloud-init status --wait --format=json' ] || return 125
  printf '%s\\n' "$TEST_CLOUD_INIT_STATUS"
  return "$TEST_CLOUD_INIT_EXIT"
}
''' + function + '\nwait_for_cloud_init_completion\nprintf "repair permitted\\n"\n'
        return subprocess.run(
            ["bash", "-c", script], text=True, capture_output=True,
            env={**os.environ, "TEST_CLOUD_INIT_STATUS": status, "TEST_CLOUD_INIT_EXIT": str(exit_code)},
        )

    def test_completed_boot_allows_repair_including_prior_errors(self):
        for code, status in ((0, "done"), (1, "error - done"), (2, "degraded done")):
            with self.subTest(code=code):
                result = self.wait_for_cloud_init(code, json.dumps({"extended_status": status, "stage": None}))
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn("repair permitted", result.stdout)
                if code:
                    self.assertIn("Continuing repair after completed cloud-init errors", result.stderr)

    def test_timeout_or_command_failure_never_allows_repair(self):
        for code in (124, 125, 127):
            with self.subTest(code=code):
                result = self.wait_for_cloud_init(code, '{"extended_status":"done","stage":null}')
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("repair permitted", result.stdout)

    def test_running_disabled_or_unrecognized_status_never_allows_repair(self):
        for status in (
            '{"extended_status":"error - running","stage":"modules-final"}',
            '{"extended_status":"disabled","stage":null}',
            '{"extended_status":"done","stage":"modules-final"}',
            '{"status":"error"}', 'usage: unsupported option --format', 'null',
        ):
            with self.subTest(status=status):
                result = self.wait_for_cloud_init(1, status)
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("repair permitted", result.stdout)


@unittest.skipUnless(shutil.which("terraform"), "Terraform is needed to render cloud-init")
class BootstrapTest(unittest.TestCase):
    def test_both_ssm_modes_produce_valid_shell_within_ec2_limit(self):
        template = Path(__file__).resolve().parents[1] / "user_data.sh.tftpl"
        for enable_ssm in (False, True):
            with self.subTest(enable_ssm=enable_ssm), tempfile.TemporaryDirectory() as directory:
                arguments = '{public_keys=["ssh-ed25519 dGVzdA== test"], enable_ssm=' + str(enable_ssm).lower() + '}'
                expression = f"base64encode(templatefile({json.dumps(str(template))}, {arguments}))\n"
                result = subprocess.run(
                    ["terraform", "console"], input=expression, text=True,
                    capture_output=True, check=True, cwd=directory,
                )
                script = base64.b64decode(json.loads(result.stdout), validate=True)
                self.assertLessEqual(len(script), 16384, "EC2 limits uncompressed user data to 16 KiB")
                path = Path(directory) / "bootstrap.sh"
                path.write_bytes(script)
                subprocess.run(["bash", "-n", str(path)], check=True, capture_output=True)
                # Parsing includes the branch with no SSM commands and every
                # embedded Python/heredoc; no installation is executed locally.
                if shutil.which("shellcheck"):
                    subprocess.run(
                        ["shellcheck", "--exclude=SC1091", str(path)], check=True, capture_output=True,
                    )


if __name__ == "__main__":
    unittest.main()
