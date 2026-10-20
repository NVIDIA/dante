# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run native CNI orchestration with fake engines and verify executable bytes."""

import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[3]
ADAPTER = ROOT / "src/dante/pkg/dsx/nico_vm/assets/adapter"
REFERENCE = ROOT / "src/dante/pkg/dsx/nico_vm/assets/reference"
REVISION = "8551df0d3ac4ed51a67d4a5148a7646493a30e10"


class NativeCNITests(unittest.TestCase):
    def run_build(self, architecture, corrupt=""):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        output, binaries = root / "output", root / "bin"
        output.mkdir()
        binaries.mkdir()
        git = binaries / "git"
        git.write_text("""#!/usr/bin/env python3
import json, os, pathlib, sys
args = sys.argv[1:]
with open(os.environ['COMMANDS'], 'a') as stream: stream.write(json.dumps(['git', *args]) + '\\n')
if args[:2] == ['init', '-q']:
    target = pathlib.Path(args[2]) / 'third_party/forked/ovs-cni/hack'
    target.mkdir(parents=True)
    (target / 'get_version.sh').write_text('echo "$OVS_CNI_GIT_VERSION"\\n')
if 'rev-parse' in args: print('8551df0d3ac4ed51a67d4a5148a7646493a30e10')
""")
        docker = binaries / "docker"
        docker.write_text("""#!/usr/bin/env python3
import hashlib, io, json, os, pathlib, struct, sys, tarfile
args = sys.argv[1:]
with open(os.environ['COMMANDS'], 'a') as stream: stream.write(json.dumps(['docker', *args]) + '\\n')
if args[:1] == ['--config']: args = args[2:]
arch = os.environ['DANTE_DPF_CNI_ARCH']
if args[:2] == ['image', 'inspect']: print('linux/' + ('other' if os.environ['CORRUPT'] == 'config' else arch))
elif args[:1] == ['create']: print('test-container')
elif args[:1] == ['cp']:
    machine = 62 if arch == 'amd64' else 183
    if os.environ['CORRUPT'] == 'binary': machine = 183 if machine == 62 else 62
    header = bytearray(20); header[:6] = b'\\x7fELF\\x02\\x01'; struct.pack_into('<H', header, 18, machine)
    pathlib.Path(args[2]).write_bytes(header)
elif args[:2] == ['image', 'save']:
    config = json.dumps({'os': 'linux', 'architecture': arch}).encode()
    name = hashlib.sha256(config).hexdigest() + '.json'
    manifest = json.dumps([{'Config': name}]).encode()
    with tarfile.open(fileobj=sys.stdout.buffer, mode='w|') as archive:
        for path, data in [(name, config), ('manifest.json', manifest)]:
            info = tarfile.TarInfo(path); info.size = len(data); archive.addfile(info, io.BytesIO(data))
""")
        git.chmod(0o755)
        docker.chmod(0o755)
        environment = dict(os.environ, PATH=str(binaries) + os.pathsep + os.environ["PATH"],
                           DANTE_DPF_SOURCE=str(REFERENCE), DANTE_DPF_CNI_ARCH=architecture,
                           COMMANDS=str(root / "commands.jsonl"), CORRUPT=corrupt)
        result = subprocess.run(["bash", str(ADAPTER / "build-native-cni.sh"), str(output)],
                                env=environment, text=True, capture_output=True)
        commands = [json.loads(line) for line in (root / "commands.jsonl").read_text().splitlines()]
        return result, commands, output

    def test_builds_and_exports_both_native_architectures_from_one_exact_source(self):
        for arch in ("amd64", "arm64"):
            with self.subTest(architecture=arch):
                result, commands, output = self.run_build(arch)
                self.assertEqual(result.returncode, 0, result.stderr)
                fetch = next(command for command in commands if command[0] == "git" and "fetch" in command)
                self.assertEqual(fetch[-2:], ["https://github.com/NVIDIA/doca-platform.git", REVISION])
                build = next(command for command in commands if "buildx" in command)
                self.assertEqual(build[1], "--config")
                self.assertIn("linux/" + arch, build)
                self.assertIn("goarch=" + arch, build)
                self.assertIn("--provenance=false", build)
                self.assertTrue((output / "cni-image.tar.gz").is_file())
                self.assertRegex((output / "cni-image.id").read_text(), r"^sha256:[0-9a-f]{64}\n$")

    def test_mislabeled_configs_and_wrong_executable_bytes_never_export(self):
        for corrupt in ("config", "binary"):
            with self.subTest(corrupt=corrupt):
                result, commands, output = self.run_build("amd64", corrupt)
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse((output / "cni-image.tar.gz").exists())
                self.assertFalse(any(command[1:3] == ["image", "save"] for command in commands))


if __name__ == "__main__":
    unittest.main()
