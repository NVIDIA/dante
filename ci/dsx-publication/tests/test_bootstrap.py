# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise bootstrap safety boundaries without installing packages or a runner."""

import os
from pathlib import Path
import shlex
import subprocess
import unittest


ROOT = Path(__file__).resolve().parents[1]


class BootstrapTests(unittest.TestCase):
    def shell(self, script, body, cwd=None, env=None):
        return subprocess.run(
            ["bash", "-c", f"source {shlex.quote(str(ROOT / script))}\n{body}"],
            cwd=cwd,
            env={**os.environ, **(env or {})},
            text=True,
            capture_output=True,
            check=False,
        )

    def test_installer_supports_standard_input(self):
        result = subprocess.run(
            ["bash", "-s", "--", "invalid-mode"],
            input=(ROOT / "install-prerequisites.sh").read_text(),
            text=True, capture_output=True, check=False,
        )
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertIn("Usage: install-prerequisites.sh", result.stderr)
        self.assertNotIn("unbound variable", result.stderr)

    def test_installed_packages_do_not_run_apt(self):
        result = self.shell("install-prerequisites.sh", """
dpkg-query() { printf 'install ok installed'; }
as_root() { echo 'unexpected package mutation' >&2; return 99; }
install_packages git curl
""")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "")

    def test_only_missing_packages_are_installed_without_upgrades(self):
        result = self.shell("install-prerequisites.sh", """
dpkg-query() { [[ "$*" == *git ]] && printf 'install ok installed'; }
as_root() { printf '%s\\n' "$*"; }
install_packages git curl
""")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("--no-upgrade --no-install-recommends curl", result.stdout)
        self.assertNotIn(" curl git", result.stdout)
        self.assertNotIn("install --yes --no-upgrade --no-install-recommends git", result.stdout)

    def test_vmctl_cross_compilers_include_both_target_libc_development_packages(self):
        for architecture in ("amd64", "arm64"):
            with self.subTest(architecture=architecture):
                result = self.shell("install-prerequisites.sh", """
install_packages() { printf '%s\\n' "$@"; }
install_packer() { printf 'pinned-packer\\n'; }
install_vmctl_tools
""", env={"host_arch": architecture})
                self.assertEqual(result.returncode, 0, result.stderr)
                packages = set(result.stdout.splitlines())
                self.assertTrue({"gcc-aarch64-linux-gnu", "gcc-x86-64-linux-gnu",
                                 "libc6-dev-arm64-cross", "libc6-dev-amd64-cross"} <= packages)
                self.assertEqual("pinned-packer" in packages, architecture == "amd64")

    def test_working_docker_is_not_reinstalled_or_restarted(self):
        result = self.shell("install-prerequisites.sh", """
runner_user=builder
docker() { return 0; }
as_root() { printf '%s\\n' "$*"; }
install_packages() { echo 'unexpected package installation' >&2; return 99; }
download() { echo 'unexpected download' >&2; return 99; }
install_docker
""")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn("systemctl", result.stdout)
        self.assertIn("usermod -aG docker builder", result.stdout)
        self.assertIn("setfacl -m u:builder:rw /var/run/docker.sock", result.stdout)

    def test_conflicting_runtime_fails_before_mutation(self):
        result = self.shell("install-prerequisites.sh", """
command() { [[ "$*" == '-v docker' ]] && return 1; builtin command "$@"; }
dpkg-query() { [[ "$*" == *containerd ]] && printf 'install ok installed'; }
as_root() { echo 'unexpected root mutation' >&2; return 99; }
download() { echo 'unexpected download' >&2; return 99; }
install_docker
""")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("containerd is installed but docker is unavailable", result.stderr)
        self.assertNotIn("unexpected", result.stderr)

    def test_checksum_failure_prevents_helm_install(self):
        result = self.shell("install-prerequisites.sh", """
host_arch=arm64
download_dir=/unused
command() { [[ "$*" == '-v helm' ]] && return 1; builtin command "$@"; }
download() { return 0; }
sha256sum() { return 1; }
tar() { echo 'unexpected extraction' >&2; return 99; }
as_root() { echo 'unexpected installation' >&2; return 99; }
install_helm
""")
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("unexpected", result.stderr)

if __name__ == "__main__":
    unittest.main()
