# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise manual private-image publishing without builds or registry writes."""

import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


class PublishPrivateImagesTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="private-images-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.scripts = self.root / "tool scripts"
        self.scripts.mkdir()
        shutil.copyfile(ROOT / "publish-private-images.sh", self.scripts / "publish-private-images.sh")
        self.source = self.root / "publisher source"
        command = self.source / "src/dante/scripts/publish_dsx_images/main.go"
        command.parent.mkdir(parents=True)
        command.write_text("package main\n")
        self.capture = self.root / "publication.json"
        self.mock_bin = self.root / "bin"
        self.mock_bin.mkdir()
        uname = self.mock_bin / "uname"
        uname.write_text('#!/usr/bin/env bash\ncase "$1" in -s) echo "$TEST_KERNEL";; -m) echo "$TEST_MACHINE";; *) exit 97;; esac\n')
        uname.chmod(0o755)
        (self.scripts / "run-publication.sh").write_text(
            "#!/usr/bin/env bash\n" + shlex.quote(sys.executable) + " - \"$@\" <<'PY'\n" + '''
import json, os, sys
from pathlib import Path
keys = ["RUNNER_TEMP", "GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT", "DSX_REPOSITORY",
        "DSX_WORKFLOW", "DSX_IMAGE_GROUPS", "DSX_IMAGE_PLATFORM", "DSX_MULTIARCH",
        "DSX_BUILD_NATIVE", "DSX_BUILD_VM_IMAGES", "DSX_BUNDLE_TAG", "DSX_NVCR_KEY",
        "DSX_BUILD_SSH_KEY", "DSX_BUILD_KNOWN_HOSTS"]
values = {key: os.environ.get(key) for key in keys}
values["arguments"] = sys.argv[1:]
root = Path(values["RUNNER_TEMP"])
reports = root / ("dante-publication-" + values["GITHUB_RUN_ID"] + "-" +
                  values["GITHUB_RUN_ATTEMPT"] + "-private-images-" +
                  values["DSX_IMAGE_PLATFORM"].split("/")[1]) / "reports"
reports.mkdir(parents=True)
(reports / "image-publication.json").write_text("{}\\n")
values["reports"] = str(reports)
Path(os.environ["TEST_CAPTURE"]).write_text(json.dumps(values))
sys.exit(int(os.environ.get("TEST_PUBLISH_STATUS", "0")))
PY
''')

    def publish(self, machine="aarch64", *, env=None, arguments=None):
        values = {**os.environ, "PATH": str(self.mock_bin) + os.pathsep + os.environ["PATH"],
                  "RUNNER_TEMP": str(self.root), "TEST_CAPTURE": str(self.capture),
                  "TEST_KERNEL": "Linux", "TEST_MACHINE": machine,
                  "DSX_NVCR_KEY": "test-only-ngc-key", "DSX_BUILD_SSH_KEY": "test-only-ssh-key",
                  "DSX_BUILD_KNOWN_HOSTS": "test-only-host-trust",
                  "GITHUB_RUN_ID": "inherited-run", "GITHUB_RUN_ATTEMPT": "inherited-attempt",
                  "DSX_BUNDLE_TAG": "bundle-inherited", "DSX_IMAGE_PLATFORM": "linux/wrong",
                  **(env or {})}
        args = [str(self.source), "nvcr.io/example/team"] if arguments is None else arguments
        return subprocess.run(["bash", str(self.scripts / "publish-private-images.sh"), *args],
                              env=values, capture_output=True, text=True, timeout=10)

    def test_native_host_selects_manual_mode_and_fixed_scope(self):
        for machine, architecture in (("aarch64", "arm64"), ("x86_64", "amd64")):
            with self.subTest(machine=machine):
                result = self.publish(machine)
                self.assertEqual(result.returncode, 0, result.stderr)
                data = json.loads(self.capture.read_text())
                self.assertEqual(data["arguments"][0], "private-images")
                self.assertEqual(Path(data["arguments"][1]).resolve(), self.source.resolve())
                self.assertEqual(len(data["arguments"]), 2)
                self.assertEqual(data["DSX_IMAGE_PLATFORM"], "linux/" + architecture)
                self.assertEqual(data["DSX_IMAGE_GROUPS"], "launch-layer,simulators,rms-tests")
                self.assertEqual(data["DSX_REPOSITORY"], "nvcr.io/example/team")
                self.assertEqual(data["DSX_WORKFLOW"], "images-publish-all")
                self.assertEqual(data["DSX_MULTIARCH"], "true")
                self.assertEqual(data["DSX_BUILD_NATIVE"], "false")
                self.assertEqual(data["DSX_BUILD_VM_IMAGES"], "false")
                self.assertEqual(data["DSX_BUNDLE_TAG"], "private-images")
                self.assertTrue(data["GITHUB_RUN_ID"].isdigit())
                self.assertEqual(data["GITHUB_RUN_ATTEMPT"], "1")
                self.assertEqual(data["DSX_BUILD_SSH_KEY"], "test-only-ssh-key")
                self.assertEqual(data["DSX_BUILD_KNOWN_HOSTS"], "test-only-host-trust")
                self.assertNotIn("test-only", result.stdout + result.stderr)

    def test_each_invocation_has_its_own_retained_reports(self):
        roots = []
        for _ in range(2):
            result = self.publish()
            self.assertEqual(result.returncode, 0, result.stderr)
            data = json.loads(self.capture.read_text())
            roots.append(Path(data["RUNNER_TEMP"]))
            self.assertEqual(roots[-1].parent, self.root)
            self.assertTrue((Path(data["reports"]) / "image-publication.json").is_file())
            self.assertIn(data["reports"], result.stdout)
        self.assertNotEqual(*roots)
        self.assertTrue(all(path.is_dir() for path in roots))

    def test_publication_failure_keeps_status_and_report_location(self):
        result = self.publish(env={"TEST_PUBLISH_STATUS": "29"})
        self.assertEqual(result.returncode, 29, result.stderr)
        data = json.loads(self.capture.read_text())
        self.assertIn(data["reports"], result.stdout)
        self.assertTrue(Path(data["reports"]).is_dir())

    def test_missing_registry_key_stops_before_publication(self):
        result = self.publish(env={"DSX_NVCR_KEY": ""})
        self.assertEqual(result.returncode, 2)
        self.assertIn("DSX_NVCR_KEY", result.stderr)
        self.assertFalse(self.capture.exists())
        self.assertEqual(list(self.root.glob("dante-private-images.*")), [])

    def test_unsupported_hosts_stop_before_publication(self):
        for kernel, machine in (("Darwin", "arm64"), ("Linux", "ppc64le")):
            with self.subTest(kernel=kernel, machine=machine):
                result = self.publish(machine, env={"TEST_KERNEL": kernel})
                self.assertEqual(result.returncode, 2)
                self.assertIn("native Linux", result.stderr)
                self.assertFalse(self.capture.exists())

    def test_invalid_arguments_do_not_start_publication(self):
        for arguments in ([], [str(self.source)], [str(self.source), "docker.io/example/team"],
                          [str(self.source), "nvcr.io/example/team/extra"],
                          [str(self.source), "nvcr.io//team"],
                          [str(self.source), "nvcr.io/example/team", "extra"],
                          [str(self.root / "missing"), "nvcr.io/example/team"]):
            with self.subTest(arguments=arguments):
                result = self.publish(arguments=arguments)
                self.assertEqual(result.returncode, 2)
                self.assertFalse(self.capture.exists())


if __name__ == "__main__":
    unittest.main()
