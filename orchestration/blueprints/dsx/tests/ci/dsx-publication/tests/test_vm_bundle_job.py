# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise VM-job orchestration and daemon cleanup without building guests."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class VMJobTests(unittest.TestCase):








    def test_private_daemon_is_stopped_on_success_and_failed_build(self):
        for build_status in (0, 23):
            with self.subTest(build_status=build_status), tempfile.TemporaryDirectory(prefix="dsvm-test-", dir="/tmp") as temporary:
                root = Path(temporary)
                source = root / "source"
                (source / "src/dante").mkdir(parents=True)
                run = root / "run"
                (run / "bin").mkdir(parents=True)
                (run / "reports").mkdir()
                vm = run / "bin/vm"
                vm.write_text(f"#!{sys.executable}\n" + '''import os, signal, socket, sys, time
from pathlib import Path
assert sys.argv[1:] == ["daemon", "--command-only"], sys.argv
root = Path(os.environ["XDG_RUNTIME_DIR"]) / "vm"
root.mkdir()
sock = socket.socket(socket.AF_UNIX)
sock.bind(str(root / "daemon.sock"))
sock.listen()
def stop(*_):
    Path(os.environ["STOPPED"]).write_text("stopped")
    sys.exit(0)
signal.signal(signal.SIGTERM, stop)
while True:
    time.sleep(0.1)
''')
                vm.chmod(0o755)
                script = r'''set -euo pipefail
source "$SCRIPT"
python3() {
  if [[ $1 == */prepare-bundle.py ]]; then
    printf '%s\n' https://example.invalid/nico.git aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  elif [[ $1 == */stage-vm-inputs.py ]]; then
    printf 'staged-inputs\n' >> "$EVENTS"
  elif [[ $1 == */publish-vm-runtime.py ]]; then
    printf 'published\n' >> "$EVENTS"
  else
    echo 'Unexpected Python command' >&2; return 99
  fi
}
git() { :; }
go() {
  cat > "$RUN/bin/build-bundle" <<'SH'
#!/usr/bin/env bash
printf 'built\n' >> "$EVENTS"
exit "$BUILD_STATUS"
SH
  chmod +x "$RUN/bin/build-bundle"
}
build_nico_vm_bundle "$SOURCE" "$RUN" nvcr.io/example/team builder tcg bundle.1
'''
                events, stopped = root / "events", root / "stopped"
                result = subprocess.run(["bash", "-c", script], capture_output=True, text=True, timeout=15,
                                        env={**os.environ, "SCRIPT": str(ROOT / "build-nico-vm-bundle.sh"),
                                             "RUN": str(run), "SOURCE": str(source), "RUNNER_TEMP": str(root),
                                             "EVENTS": str(events), "STOPPED": str(stopped),
                                             "BUILD_STATUS": str(build_status), "DOCKER_CONFIG": str(root / "auth")})
                self.assertEqual(result.returncode, build_status, result.stderr)
                self.assertEqual(events.read_text().splitlines(), ["staged-inputs", "built", "published"] if build_status == 0 else ["staged-inputs", "built"])
                self.assertEqual(stopped.read_text(), "stopped")
                self.assertEqual(list(root.glob("dsvm.*")), [])


if __name__ == "__main__":
    unittest.main()
