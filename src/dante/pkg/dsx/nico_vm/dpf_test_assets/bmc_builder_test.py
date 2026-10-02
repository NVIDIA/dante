#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise source isolation/selection and failure before publishing, without a registry."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ASSETS = Path(sys.argv.pop(1)).resolve()
COMMIT = "921fe91f7826bb0947e47c9fda74578c26639e32"

class BuilderTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.builder = self.root/"builder"
        (self.builder/"bmc-mock").mkdir(parents=True)
        shutil.copy2(ASSETS/"build-bmc-mock.sh", self.builder/"build-bmc-mock.sh")
        shutil.copy2(ASSETS/"bmc-mock/source.env", self.builder/"bmc-mock/source.env")
        (self.builder/"bmc-mock/vmctl-bmc-runtime.patch").write_text("--- a/behavior\n+++ b/behavior\n@@ -1 +1 @@\n-old\n+shared\n")
        self.source = self.root/"source with spaces"
        (self.source/"crates/bmc-mock").mkdir(parents=True)
        (self.source/"crates/bmc-mock/Dockerfile").write_text("FROM scratch\n")
        (self.source/"behavior").write_text("old\n")
        self.bin = self.root/"bin"
        self.bin.mkdir()
        self.log = self.root/"calls.jsonl"
        self.env = {k:v for k,v in os.environ.items() if not k.startswith(("NICO_", "BMC_"))}
        self.env.update(PATH=str(self.bin)+os.pathsep+os.environ["PATH"], TEST_LOG=str(self.log), TEST_SOURCE=str(self.source), TEST_COMMIT=COMMIT)
        self.tool("docker", '''import json, os, pathlib, sys
source=pathlib.Path(sys.argv[-1])
assert (source/"behavior").read_text()=="shared\\n"
with open(os.environ["TEST_LOG"],"a") as f: f.write(json.dumps(sys.argv)+"\\n")
''')
        # Fake Git is a source-provider fixture; no repository operation is run.
        self.tool("git", '''import json, os, pathlib, shutil, sys, tarfile
args=sys.argv[1:]
with open(os.environ["TEST_LOG"],"a") as f: f.write(json.dumps(sys.argv)+"\\n")
if "rev-parse" in args: print(os.environ.get("TEST_RESOLVED",os.environ["TEST_COMMIT"]))
elif "checkout" in args: shutil.copytree(os.environ["TEST_SOURCE"],args[1],dirs_exist_ok=True)
elif "archive" in args:
 with tarfile.open(fileobj=sys.stdout.buffer,mode="w|") as tf: tf.add(os.environ["TEST_SOURCE"],arcname=".")
''')

    def tool(self, name, script):
        p = self.bin/name
        p.write_text("#!/usr/bin/env python3\n"+script)
        p.chmod(0o755)

    def run_builder(self, **env):
        result = subprocess.run(["sh",str(self.builder/"build-bmc-mock.sh")],env=self.env|env,text=True,capture_output=True)
        calls = [json.loads(line) for line in self.log.read_text().splitlines()] if self.log.exists() else []
        return result, calls

    def test_local_source_isolated_and_native_platform_selected(self):
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source),NICO_BMC_PLATFORM="linux/arm64",NICO_BMC_OUTPUT="load")
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual((self.source/"behavior").read_text(),"old\n")
        self.assertEqual(len(calls),1)
        self.assertIn("linux/arm64",calls[0]); self.assertIn("--load",calls[0])
        self.assertIn("org.opencontainers.image.revision=local-source",calls[0])
        self.assertFalse(Path(calls[0][-1]).exists())

    def test_default_is_pinned_and_repository_override_uses_exact_commit(self):
        for override in ({}, {"NICO_BMC_SOURCE_REPOSITORY":"https://example.com/fork.git","NICO_BMC_SOURCE_REVISION":COMMIT}):
            self.log.unlink(missing_ok=True)
            result,calls=self.run_builder(**override)
            self.assertEqual(result.returncode,0,result.stderr)
            fetch=next(call for call in calls if "fetch" in call)
            self.assertEqual(fetch[-1],COMMIT)
            self.assertEqual(fetch[-2],override.get("NICO_BMC_SOURCE_REPOSITORY","https://github.com/dsx-ai-factory/infra-controller.git"))
            self.assertIn("org.opencontainers.image.revision="+COMMIT,calls[-1])

    def test_local_revision_materialized_without_checkout_in_original(self):
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source),NICO_BMC_SOURCE_REVISION=COMMIT)
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertTrue(any("archive" in c for c in calls))
        self.assertFalse(any("checkout" in c for c in calls))
        self.assertEqual((self.source/"behavior").read_text(),"old\n")

    def test_wrong_commit_and_incompatible_patch_fail_before_docker(self):
        result,calls=self.run_builder(TEST_RESOLVED="0"*40)
        self.assertNotEqual(result.returncode,0)
        self.assertFalse(any(Path(c[0]).name=="docker" for c in calls))
        self.log.unlink()
        (self.source/"behavior").write_text("incompatible\n")
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source))
        self.assertNotEqual(result.returncode,0)
        self.assertEqual(calls,[])

    def test_cache_hit_denial_and_missing_source_fallback(self):
        helper = self.root/"cache.sh"
        helper.write_text('dante_vm_cache_pull() { return "$TEST_CACHE_STATUS"; }\n'
                          'dante_vm_cache_publish() { echo cache-published; }\n')
        for status in (0, 42, 3):
            self.log.unlink(missing_ok=True)
            result, calls = self.run_builder(DANTE_NICO_IMAGE_CACHE_SCRIPT=str(helper),
                                            TEST_CACHE_STATUS=str(status))
            self.assertEqual(result.returncode, 42 if status == 42 else 0, result.stderr)
            self.assertEqual(bool(calls), status == 3)
            self.assertEqual("cache-published" in result.stdout, status == 3)

    def test_explicit_local_source_bypasses_published_cache(self):
        helper = self.root/"cache.sh"
        helper.write_text('dante_vm_cache_pull() { exit 89; }\n'
                          'dante_vm_cache_publish() { exit 89; }\n')
        result, calls = self.run_builder(DANTE_NICO_IMAGE_CACHE_SCRIPT=str(helper),
                                        NICO_BMC_SOURCE_PATH=str(self.source))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(calls), 1)
        self.assertIn("org.opencontainers.image.revision=local-source", calls[0])

    def test_mutable_revision_rejected(self):
        result,calls=self.run_builder(NICO_BMC_SOURCE_REVISION="main")
        self.assertNotEqual(result.returncode,0); self.assertEqual(calls,[])

if __name__ == "__main__": unittest.main()
