# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise preflight's runtime boundary without host or cluster changes."""
import os
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

PREFLIGHT = Path(sys.argv.pop(1)).resolve()


class PreflightTests(unittest.TestCase):
    def check_runtime(self, doctor_status):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            # Keep the actual runtime-check prefix, stopping before independent
            # DPF networking setup. Replace only the KVM device's fixture path.
            source = PREFLIGHT.read_text()
            boundary = 'nodes=$("$KUBECTL_BIN"'
            self.assertEqual(source.count(boundary), 1)
            prefix = source.split(boundary, 1)[0]
            (root / "kvm").touch()
            (root / "firmware.fd").touch()
            (root / "examples/nico-local-dpf").mkdir(parents=True)
            (root / "examples/nico-local-dpf/vm.yaml").write_text(json.dumps({
                "vms": {"dpu": {"firmware": str(root / "firmware.fd")},
                        "host": {"firmware": str(root / "host-firmware.fd")}}}))
            (root / "scout").write_text("fixture")
            (root / "pxe/mkosi/bin").mkdir(parents=True)
            (root / "pxe/mkosi/bin/mkosi").write_text("#!/bin/sh\nexit 0\n")
            (root / "pxe/mkosi/bin/mkosi").chmod(0o755)
            (root / "resolve-mft.sh").write_text(
                'resolve_mft_package() { printf "%s\\n" "$TEST_ROOT/mft.deb"; }\n')
            (root / "vm").write_text('''#!/bin/sh
printf 'vm %s\n' "$*" >>"$TEST_ROOT/calls"
case "$*" in
  "--state-dir $TEST_ROOT/state ps -q") exit 0 ;;
  "--state-dir $TEST_ROOT/state doctor") exit "$TEST_DOCTOR_STATUS" ;;
  *) echo 'unexpected VM runtime operation' >&2; exit 89 ;;
esac
''')
            (root / "vm").chmod(0o755)
            fixtures = r'''uname() { printf 'Linux\n'; }
id() { printf '1000\n'; }
sudo() {
  printf 'sudo %s\n' "$*" >>"$TEST_ROOT/calls"
  [[ $* == '-n true' ]] || return 89
}
systemctl() {
  printf 'systemctl %s\n' "$*" >>"$TEST_ROOT/calls"
  [[ $* == '--user is-active --quiet vm-daemon.service' ]] || return 89
}
docker() { [[ $* == info ]]; }
python3() { "$TEST_PYTHON" "$@"; }
for name in go jq packer helm curl ip iptables openssl rg flock skopeo aarch64-linux-gnu-gcc; do
  eval "$name() { return 89; }"
done
'''
            script = root / "preflight.sh"
            script.write_text(fixtures + prefix.replace("/dev/kvm", str(root / "kvm")) +
                              'printf "runtime checks complete\\n"\n')
            result = subprocess.run(["bash", str(script)], capture_output=True,
                text=True, timeout=10, env={**os.environ,
                    "TEST_PYTHON": sys.executable, "DANTE_DPF_SOURCE": str(root),
                    "TEST_ROOT": str(root), "TEST_DOCTOR_STATUS": str(doctor_status),
                    "VM_BIN": str(root / "vm"), "VM_STATE_DIR": str(root / "state"),
                    "DANTE_DPF_SCOUT": str(root / "scout"),
                    "DANTE_DPF_NICO_SOURCE": str(root)})
            self.assertEqual(result.returncode, doctor_status, result.stdout + result.stderr)
            self.assertEqual((root / "calls").read_text().splitlines(), [
                "sudo -n true", "systemctl --user is-active --quiet vm-daemon.service",
                f"vm --state-dir {root}/state ps -q", f"vm --state-dir {root}/state doctor"])
            self.assertEqual("runtime checks complete" in result.stdout, doctor_status == 0)

    def test_existing_runtime_is_checked_without_mutation(self):
        self.check_runtime(0)

    def test_doctor_failure_stops_preparation(self):
        self.check_runtime(42)


if __name__ == "__main__":
    unittest.main()
