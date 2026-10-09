# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise host cleanup when vmctl kills the executor before its finally runs."""
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest

ROOT = Path(__file__).resolve().parents[1]


class NativeCleanupTests(unittest.TestCase):
    def test_sigkill_executor_does_not_leave_owned_work_or_kill_another_run(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            processes = []
            try:
                for name in ("owned", "other", "executor"):
                    ready = root / name
                    process = subprocess.Popen([sys.executable, "-c",
                        "import signal,time,pathlib,sys; signal.signal(signal.SIGTERM,signal.SIG_IGN); "
                        "pathlib.Path(sys.argv[1]).touch(); time.sleep(60)", str(ready)], start_new_session=True)
                    processes.append(process)
                expires = time.monotonic() + 5
                while not all((root / name).exists() for name in ("owned", "other", "executor")):
                    if time.monotonic() > expires:
                        self.fail("Test workers did not start")
                    time.sleep(0.01)
                owned, other, executor = processes
                # Like a daemon-owned Docker container, work survives loss of
                # the CLI/Packer process. The host must remove it independently.
                os.kill(executor.pid, signal.SIGKILL)
                self.assertEqual(executor.wait(timeout=5), -signal.SIGKILL)
                self.assertIsNone(owned.poll())
                docker = root / "docker"
                docker.write_text(f"#!{sys.executable}\n" + '''import json,os,signal,sys
from pathlib import Path
args = sys.argv[1:]
with Path(os.environ["EVENTS"]).open("a") as stream:
    stream.write(json.dumps(args) + "\\n")
if args[:4] == ["ps", "--all", "--quiet", "--filter"]:
    assert args[4:] == ["label=io.dante.native-owner=attempt-123"]
    print("a" * 12)
elif args[:3] == ["stop", "--time", "1"]:
    assert args[3:] == ["a" * 12]
    os.kill(int(os.environ["OWNED_PID"]), signal.SIGTERM)
elif args[:2] == ["rm", "--force"]:
    assert args[2:] == ["a" * 12]
    os.kill(int(os.environ["OWNED_PID"]), signal.SIGKILL)
else:
    raise SystemExit("Unexpected Docker operation")
''')
                docker.chmod(0o755)
                events = root / "events"
                result = subprocess.run(["bash", "-c", 'source "$SCRIPT"; cleanup_nico_native_containers'],
                    env={**os.environ, "PATH": str(root) + os.pathsep + os.environ["PATH"],
                         "SCRIPT": str(ROOT / "build-nico-vm-bundle.sh"), "EVENTS": str(events),
                         "DANTE_VM_NATIVE_OWNER": "attempt-123", "OWNED_PID": str(owned.pid)},
                    text=True, capture_output=True, timeout=10)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(owned.wait(timeout=5), -signal.SIGKILL)
                self.assertIsNone(other.poll(), "Cleanup affected another run")
                self.assertEqual([json.loads(line)[0] for line in events.read_text().splitlines()],
                                 ["ps", "stop", "rm"])
            finally:
                for process in processes:
                    if process.poll() is None:
                        process.kill()
                    process.wait(timeout=5)

    def test_missing_owner_never_calls_docker(self):
        result = subprocess.run(["bash", "-c", 'source "$SCRIPT"; unset DANTE_VM_NATIVE_OWNER; '
                                 'docker() { return 99; }; cleanup_nico_native_containers'],
                                env={**os.environ, "SCRIPT": str(ROOT / "build-nico-vm-bundle.sh")},
                                text=True, capture_output=True, timeout=5)
        self.assertEqual(result.returncode, 0, result.stderr)


if __name__ == "__main__":
    unittest.main()
