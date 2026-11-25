#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("golden", Path(__file__).with_name("golden-artifact.py"))
golden = importlib.util.module_from_spec(spec)
spec.loader.exec_module(golden)
DISK = b"pristine cloud-image test bytes\x00" * 700
DIGEST = hashlib.sha256(DISK).hexdigest()

VM = r'''
import base64,json,os,pathlib,sys
root=pathlib.Path(os.environ["GOLDEN_TEST_ROOT"])
state=pathlib.Path(sys.argv[sys.argv.index("--state-dir")+1])
auth=pathlib.Path(os.environ["DOCKER_CONFIG"])
config=json.loads((state/".vm.cfg").read_text())
credentials=json.loads((auth/"config.json").read_text())
observed={"state":str(state),"auth":str(auth),"config":config,"state_mode":state.stat().st_mode&511,"auth_mode":auth.stat().st_mode&511,"config_mode":(auth/"config.json").stat().st_mode&511,"has_scoped_key":credentials["auths"].get("nvcr.io",{}).get("auth")==base64.b64encode(b"$oauthtoken:test-key").decode(),"xdg_private":os.environ["XDG_CONFIG_HOME"].startswith(str(state.parent)),"ambient_auth_removed":"DOCKER_AUTH_CONFIG" not in os.environ,"args":sys.argv[1:]}
(root/"vm-observed.json").write_text(json.dumps(observed))
mode=os.environ["GOLDEN_TEST_MODE"]
if mode=="missing":sys.exit(3)
if mode=="denied":print("secret server detail test-key",file=sys.stderr);sys.exit(2)
out=pathlib.Path(sys.argv[sys.argv.index("--directory")+1])/"disk.qcow2"
if mode=="symlink":out.symlink_to(root/"source-disk")
elif mode=="corrupt":out.write_bytes(b"wrong bytes")
else:out.write_bytes((root/"source-disk").read_bytes())
'''

KUBECTL = r'''
import json,os,pathlib,subprocess,sys
root=pathlib.Path(os.environ["GOLDEN_TEST_ROOT"])
a=sys.argv[1:]
mode=os.environ["GOLDEN_TEST_MODE"]
with (root/"commands.jsonl").open("a") as stream:stream.write(json.dumps(a)+"\n")
if "get" in a:
 resource=a[a.index("get")+1]
 deployment={"metadata":{"uid":"deployment-uid","generation":1},"spec":{"replicas":2,"selector":{"matchLabels":{"app":"nico-pxe"}}},"status":{"observedGeneration":1,"replicas":2,"readyReplicas":2,"updatedReplicas":2,"availableReplicas":2}}
 if resource.startswith("deployment/"):
  if mode=="not-ready":deployment["status"]["readyReplicas"]=1
  print(json.dumps(deployment))
 elif resource=="replicasets":print(json.dumps({"items":[{"metadata":{"uid":"rs-uid","ownerReferences":[{"kind":"Deployment","uid":"deployment-uid","controller":True}]}}]}))
 elif resource=="pods":
  pods=[]
  for name in ("pxe-one","pxe-two"):
   owner="foreign" if mode=="foreign-owner" and name=="pxe-two" else "rs-uid"
   pods.append({"metadata":{"name":name,"uid":name+"-uid","ownerReferences":[{"kind":"ReplicaSet","uid":owner,"controller":True}]},"spec":{"containers":[{"name":"nico-pxe","volumeMounts":[{"name":"artifacts","mountPath":"/forge-boot-artifacts"}]}],"volumes":[{"name":"artifacts","emptyDir":{}}]},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}]}})
  print(json.dumps({"items":pods}))
 else:sys.exit(90)
elif "exec" in a:
 at=a.index("exec")+1
 if a[at]=="-i":at+=1
 pod=a[at];script=a[a.index("--")+3]
 if mode=="second-pod-failed" and pod=="pxe-two" and "-i" in a:sys.exit(77)
 script=script.replace("/forge-boot-artifacts",str(root/pod))
 result=subprocess.run(["/bin/sh","-c",script,"sh",a[-1]],stdin=sys.stdin.buffer)
 sys.exit(result.returncode)
else:sys.exit(91)
'''


class GoldenTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        for name, script in (("vm", VM), ("kubectl", KUBECTL)):
            file = self.bin / name
            file.write_text("#!" + sys.executable + "\n" + script)
            file.chmod(0o755)
        for name in ("pxe-one", "pxe-two"):
            (self.root / name).mkdir()
        (self.root / "source-disk").write_bytes(DISK)
        (self.root / ".vm.cfg").write_text("artifact-registry: untrusted.invalid/ambient\nartifact-publish: true\n")
        self.config = dict(repository="nvcr.io/org/team", kind="golden-image", key="a"*64, file="disk.qcow2", sha256=DIGEST, vm_binary=str(self.bin/"vm"), registry_config_file="", http_origin="http://192.0.2.10:8080", pxe_namespace="nico-system", pxe_deployment="nico-pxe", pxe_container="nico-pxe", timeout_seconds=30)
        self.env = dict(os.environ, PATH=str(self.bin)+os.pathsep+os.environ["PATH"], GOLDEN_TEST_ROOT=str(self.root), GOLDEN_TEST_MODE="success", DOCKER_CONFIG=str(self.root/"untrusted-docker"), DOCKER_AUTH_CONFIG="invalid ambient credentials must not reach restore", XDG_CONFIG_HOME=str(self.root/"untrusted-xdg"))

    def run_stager(self, mode="success"):
        with patch.dict(os.environ, self.env | {"GOLDEN_TEST_MODE":mode}), patch.object(golden.shutil, "which", return_value=None):
            def response(url, timeout):
                self.assertIn("/"+DIGEST+"/disk.qcow2",url)
                payload=(self.root/"pxe-one/blobs/internal/vmaas-images"/DIGEST/"disk.qcow2").read_bytes()
                return io.BytesIO(b"bad HTTP body" if mode=="bad-http" else payload)
            with patch.object(golden.urllib.request,"build_opener") as opener:
                opener.return_value.open.side_effect=response
                return golden.Stager(self.config,"test-key").run()

    def assert_private_cleaned(self):
        observed=json.loads((self.root/"vm-observed.json").read_text())
        self.assertFalse(Path(observed["state"]).exists())
        self.assertFalse(Path(observed["auth"]).exists())
        self.assertEqual(observed["config"],{"artifact-registry":"nvcr.io/org/team","artifact-publish":False})
        self.assertEqual([observed["state_mode"],observed["auth_mode"],observed["config_mode"]],[0o700,0o700,0o600])
        self.assertTrue(observed["has_scoped_key"])
        self.assertTrue(observed["xdg_private"])
        self.assertTrue(observed["ambient_auth_removed"])
        self.assertIn("untrusted.invalid",(self.root/".vm.cfg").read_text())

    def test_verified_restore_stages_all_owned_replicas(self):
        source,reference=self.run_stager()
        self.assertEqual(reference,"nvcr.io/org/team/vmctl-golden-image:inputs-"+"a"*64)
        self.assertEqual(source,self.config["http_origin"]+"/public/blobs/internal/vmaas-images/"+DIGEST+"/disk.qcow2")
        for name in ("pxe-one","pxe-two"):
            disk=self.root/name/"blobs/internal/vmaas-images"/DIGEST/"disk.qcow2"
            self.assertEqual(disk.read_bytes(),DISK)
            self.assertEqual(disk.stat().st_mode&0o777,0o644)
            self.assertEqual(list(disk.parent.glob(".disk.*")),[])
        self.assert_private_cleaned()
        (self.root/"commands.jsonl").write_text("")
        self.run_stager()
        commands=[json.loads(s) for s in (self.root/"commands.jsonl").read_text().splitlines()]
        self.assertFalse(any("-i" in c for c in commands),"verified existing files were uploaded again")

    def test_missing_denied_corrupt_and_symlink_never_stage(self):
        for mode in ("missing","denied","corrupt","symlink"):
            with self.subTest(mode=mode):
                (self.root/"commands.jsonl").write_text("")
                with self.assertRaises(golden.ArtifactError) as failure:self.run_stager(mode)
                self.assertNotIn("test-key",str(failure.exception))
                commands=[json.loads(s) for s in (self.root/"commands.jsonl").read_text().splitlines()]
                self.assertFalse(any("exec" in c for c in commands))
                self.assert_private_cleaned()

    def test_foreign_or_unready_replicas_stop_before_registry_read(self):
        for mode in ("foreign-owner","not-ready"):
            with self.subTest(mode=mode):
                with self.assertRaises(golden.ArtifactError):self.run_stager(mode)
                self.assertFalse((self.root/"vm-observed.json").exists())

    def test_staging_and_http_failures_do_not_report_success(self):
        for mode in ("second-pod-failed","bad-http"):
            with self.subTest(mode=mode):
                with self.assertRaises(golden.ArtifactError):self.run_stager(mode)
                self.assert_private_cleaned()

    def test_existing_wrong_content_is_not_replaced(self):
        disk=self.root/"pxe-one/blobs/internal/vmaas-images"/DIGEST/"disk.qcow2"
        disk.parent.mkdir(parents=True)
        disk.write_bytes(b"wrong existing bytes")
        with self.assertRaises(golden.ArtifactError):self.run_stager()
        self.assertEqual(disk.read_bytes(),b"wrong existing bytes")
        self.assert_private_cleaned()


if __name__=="__main__":
    unittest.main()
