# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise source SSH retries without network access or real delays."""

import contextlib
import importlib.util
import io
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import unittest
from unittest import mock


SCRIPT = Path(__file__).resolve().parents[1] / "source-ssh.py"
SPEC = importlib.util.spec_from_file_location("source_ssh", SCRIPT)
SSH = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(SSH)
COMMAND = ["/usr/bin/ssh", "-F", "/scoped/config", "git@source.example", "git-upload-pack 'project.git'"]
DNS = b"ssh: Could not resolve hostname source.example: No address associated with hostname\r\n"


class SourceSSHTests(unittest.TestCase):
    def invoke(self, outcomes):
        pending = iter(outcomes)

        def run(command, **kwargs):
            self.assertEqual(command, COMMAND)
            # Inherited streams preserve Git's live protocol and SSH options.
            self.assertEqual(set(kwargs), {"stderr", "check"})
            code, diagnostic = next(pending)
            kwargs["stderr"].write(diagnostic)
            return subprocess.CompletedProcess(command, code)

        runner, sleep = mock.Mock(side_effect=run), mock.Mock()
        with contextlib.redirect_stderr(io.StringIO()) as errors:
            status = SSH.run(COMMAND, runner=runner, sleep=sleep)
        return status, runner, sleep, errors.getvalue()

    def test_dns_recovers_without_replaying_a_remote_command(self):
        for reason in (b"No address associated with hostname", b"Temporary failure in name resolution",
                       b"Name or service not known"):
            with self.subTest(reason=reason):
                diagnostic = b"ssh: Could not resolve hostname source.example: " + reason + b"\n"
                status, runner, sleep, errors = self.invoke([(255, diagnostic), (0, b"")])
                self.assertEqual(status, 0)
                self.assertEqual(runner.call_count, 2)
                sleep.assert_called_once_with(2)
                self.assertIn(diagnostic.decode(), errors)

    def test_persistent_dns_is_bounded_and_preserves_failure(self):
        status, runner, sleep, errors = self.invoke([(255, DNS)] * 5)
        self.assertEqual(status, 255)
        self.assertEqual(runner.call_count, 5)
        self.assertEqual(sleep.call_args_list, [mock.call(delay) for delay in (2, 4, 8, 16)])
        self.assertEqual(errors.count(DNS.decode()), 5)

    def test_auth_trust_transfer_remote_exit_and_signals_never_retry(self):
        for code, error in ((255, b"Permission denied (publickey).\n"),
                            (255, b"Host key verification failed.\n"),
                            (255, b"Connection reset by peer\n"),
                            (255, b"Connection timed out\n"),
                            (255, b"remote: " + DNS),
                            (255, DNS + b"additional remote diagnostic\n"),
                            (1, DNS), (-signal.SIGTERM, DNS), (0, DNS)):
            with self.subTest(code=code, error=error):
                status, runner, sleep, _ = self.invoke([(code, error)])
                self.assertEqual(status, code)
                self.assertEqual(runner.call_count, 1)
                sleep.assert_not_called()

    def test_cli_preserves_binary_protocol_and_argument_boundaries(self):
        with tempfile.TemporaryDirectory() as directory:
            child = Path(directory) / "ssh.py"
            child.write_text("import sys\n"
                             "assert sys.argv[1:] == ['-F', 'a config', \"git-upload-pack 'a repo'\"]\n"
                             "sys.stdout.buffer.write(sys.stdin.buffer.read())\n"
                             "sys.stderr.write('remote diagnostic\\n')\n"
                             "sys.exit(17)\n")
            payload = b"\x00\xffpacket\n"
            result = subprocess.run([sys.executable, str(SCRIPT), sys.executable, str(child),
                                     "-F", "a config", "git-upload-pack 'a repo'"],
                                    input=payload, capture_output=True, timeout=10)
            self.assertEqual(result.returncode, 17)
            self.assertEqual(result.stdout, payload)
            self.assertEqual(result.stderr, b"remote diagnostic\n")


if __name__ == "__main__":
    unittest.main()
