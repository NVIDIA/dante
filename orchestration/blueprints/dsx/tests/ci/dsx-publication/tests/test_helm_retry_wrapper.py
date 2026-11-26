# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise the installed Helm interceptor with the actual retry helper."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


SCRIPTS = Path(__file__).resolve().parents[1]


class HelmRetryWrapperTests(unittest.TestCase):
    def test_ngc_login_replays_stdin_without_retrying_helm_deployments(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            installed, real = root / "bin", root / "real"
            installed.mkdir()
            real.mkdir()
            shutil.copyfile(SCRIPTS / "helm-ngc-retry.sh", installed / "helm")
            shutil.copyfile(SCRIPTS / "registry-retry.py", installed / "registry-retry.py")
            (installed / "helm").chmod(0o700)
            tool = real / "helm"
            tool.write_text(f"#!{sys.executable}\n" + '''import json, os, pathlib, sys
path = pathlib.Path(os.environ["CALLS"])
calls = json.loads(path.read_text()) if path.exists() else []
entry = {"args": sys.argv[1:]}
if sys.argv[1:3] == ["registry", "login"]:
    entry["stdin"] = sys.stdin.read()
calls.append(entry)
path.write_text(json.dumps(calls))
if sys.argv[1:3] == ["registry", "login"] and len(calls) == 2:
    print("Login Succeeded")
    sys.exit(0)
print("unexpected status from POST request to https://nvcr.io/proxy_auth: 503 Service Unavailable", file=sys.stderr)
sys.exit(7)
''')
            tool.chmod(0o700)
            calls = root / "calls.json"
            env = dict(os.environ, DSX_REAL_HELM=str(tool), CALLS=str(calls))
            secret = "test-login-input-never-log\n"
            result = subprocess.run([str(installed / "helm"), "registry", "login", "nvcr.io",
                                     "--username", "$oauthtoken", "--password-stdin"],
                                    input=secret, capture_output=True, text=True, env=env, timeout=15)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual([entry["stdin"] for entry in json.loads(calls.read_text())], [secret, secret])
            self.assertIn("Login Succeeded", result.stdout)
            self.assertNotIn(secret.strip(), result.stdout + result.stderr)

            calls.unlink()
            arguments = ["upgrade", "release", "oci://nvcr.io/example/team/chart", "--set", "value=$(literal)"]
            result = subprocess.run([str(installed / "helm"), *arguments], capture_output=True,
                                    text=True, env=env, timeout=10)
            self.assertEqual(result.returncode, 7, result.stderr)
            self.assertEqual(json.loads(calls.read_text()), [{"args": arguments}])


if __name__ == "__main__":
    unittest.main()
