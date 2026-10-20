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
    def run_native_cache_case(self, root, *, restore=0, store=0, preflight=0, publish=0, tag="bundle.1", architecture="arm64"):
        source, run = root / "source", root / "run"
        (source / "src/dante").mkdir(parents=True)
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
with open(os.environ["EVENTS"], "a") as events:
    events.write("daemon\\n")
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
  case $1 in
    */prepare-bundle.py)
      [[ ${@: -2:1} == --architecture && ${@: -1} == "$DSX_VM_ARCH" ]] || return 99
      printf 'prepared\n' >> "$EVENTS"
      printf '%s\n' https://example.invalid/nico.git aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
      ;;
    */vm-component-cache.py)
      [[ $3 == "$SOURCE" && $4 == "$RUN" && $5 == nvcr.io/example/team && $6 == "$BUNDLE_TAG" && $7 == "$DOCKER_CONFIG/config.json" ]] || return 99
      printf '%s\n' "$2" >> "$EVENTS"
      if [[ $2 == restore ]]; then return "$RESTORE_STATUS"; fi
      [[ $2 == store ]] || return 99
      return "$STORE_STATUS"
      ;;
    */stage-vm-inputs.py) printf 'staged-inputs\n' >> "$EVENTS" ;;
    */publish-vm-runtime.py)
      printf 'published\n' >> "$EVENTS"
      return "$PUBLISH_STATUS"
      ;;
    *) echo 'Unexpected Python command' >&2; return 99 ;;
  esac
}
git() { printf 'git\n' >> "$EVENTS"; }
go() {
  [[ $1 == build && $2 == -overlay && $3 == "$RUN/publisher-overlay.json" ]] || return 99
  printf 'compiled\n' >> "$EVENTS"
  cat > "$RUN/bin/build-bundle" <<'SH'
#!/usr/bin/env bash
printf 'built\n' >> "$EVENTS"
SH
  chmod +x "$RUN/bin/build-bundle"
}
preflight_native_vm_container() {
  [[ $1 == "sha256:$BUILDER_HASH" ]] || return 99
  printf 'preflight\n' >> "$EVENTS"
  return "$PREFLIGHT_STATUS"
}
cleanup_nico_native_containers() { printf 'cleanup\n' >> "$EVENTS"; }
build_nico_vm_bundle "$SOURCE" "$RUN" nvcr.io/example/team builder tcg "$BUNDLE_TAG" "sha256:$BUILDER_HASH"
'''
        events, stopped = root / "events", root / "stopped"
        result = subprocess.run(["bash", "-c", script], capture_output=True, text=True, timeout=15,
                                env={**os.environ, "SCRIPT": str(ROOT / "build-nico-vm-bundle.sh"),
                                     "RUN": str(run), "SOURCE": str(source), "RUNNER_TEMP": str(root),
                                     "EVENTS": str(events), "STOPPED": str(stopped), "BUNDLE_TAG": tag,
                                     "RESTORE_STATUS": str(restore), "STORE_STATUS": str(store),
                                     "PREFLIGHT_STATUS": str(preflight), "PUBLISH_STATUS": str(publish),
                                     "DSX_VM_ARCH": architecture,
                                     "BUILDER_HASH": "a" * 64, "DOCKER_CONFIG": str(root / "auth")})
        return result, events.read_text().splitlines(), stopped

    def test_amd_vm_job_passes_host_architecture_into_preparation_before_cache_lookup(self):
        with tempfile.TemporaryDirectory(prefix="dsvm-amd-hit-", dir="/tmp") as temporary:
            result, events, stopped = self.run_native_cache_case(Path(temporary), architecture="amd64")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(events, ["prepared", "restore"])
            self.assertFalse(stopped.exists())

    def test_verified_component_hit_skips_checkout_build_mount_probe_and_daemon(self):
        with tempfile.TemporaryDirectory(prefix="dsvm-hit-", dir="/tmp") as temporary:
            root = Path(temporary)
            result, events, stopped = self.run_native_cache_case(root)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(events, ["prepared", "restore"])
            self.assertFalse(stopped.exists())
            self.assertFalse((root / "run/build/bundle/source").exists())
            self.assertEqual(list(root.glob("dsvm.*")), [])

    def test_component_restore_errors_never_fall_back_to_a_build(self):
        for status in (1, 23, 130):
            with self.subTest(status=status), tempfile.TemporaryDirectory(prefix="dsvm-error-", dir="/tmp") as temporary:
                result, events, stopped = self.run_native_cache_case(Path(temporary), restore=status)
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertEqual(events, ["prepared", "restore"])
                self.assertFalse(stopped.exists())

    def test_confirmed_component_miss_builds_and_stores_only_after_publication(self):
        with tempfile.TemporaryDirectory(prefix="dsvm-miss-", dir="/tmp") as temporary:
            root = Path(temporary)
            result, events, stopped = self.run_native_cache_case(root, restore=3)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(events, ["prepared", "restore", *("git" for _ in range(5)), "staged-inputs",
                                      "compiled", "preflight", "daemon", "built", "published", "store", "cleanup"])
            self.assertEqual(stopped.read_text(), "stopped")
            self.assertEqual(list(root.glob("dsvm.*")), [])

    def test_failed_publication_or_cache_store_stops_daemon_and_keeps_error(self):
        for publish, store in ((29, 0), (0, 37)):
            with self.subTest(publish=publish, store=store), tempfile.TemporaryDirectory(prefix="dsvm-push-", dir="/tmp") as temporary:
                root = Path(temporary)
                result, events, stopped = self.run_native_cache_case(root, restore=3, publish=publish, store=store)
                self.assertEqual(result.returncode, publish or store, result.stderr)
                self.assertEqual(events[-2:] if publish else events[-3:], ["published", "cleanup"] if publish else ["published", "store", "cleanup"])
                self.assertEqual(stopped.read_text(), "stopped")
                self.assertEqual(list(root.glob("dsvm.*")), [])

    def test_cold_native_preflight_failure_cleans_up_without_starting_daemon(self):
        with tempfile.TemporaryDirectory(prefix="dsvm-probe-", dir="/tmp") as temporary:
            result, events, stopped = self.run_native_cache_case(Path(temporary), restore=3, preflight=17)
            self.assertEqual(result.returncode, 17, result.stderr)
            self.assertEqual(events[-2:], ["preflight", "cleanup"])
            self.assertNotIn("daemon", events)
            self.assertNotIn("store", events)
            self.assertFalse(stopped.exists())

    def test_untagged_native_standalone_still_probes_and_builds_without_component_cache(self):
        with tempfile.TemporaryDirectory(prefix="dsvm-standalone-", dir="/tmp") as temporary:
            result, events, stopped = self.run_native_cache_case(Path(temporary), tag="")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(events, ["prepared", *("git" for _ in range(5)), "compiled", "preflight", "daemon", "built", "cleanup"])
            self.assertEqual(stopped.read_text(), "stopped")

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
