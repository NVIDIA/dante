# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import json
import io
import hashlib
import tarfile
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("lifecycle", Path(__file__).parents[1] / "lifecycle.py")
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class FakeLifecycle(module.Lifecycle):
    def __init__(self, state):
        super().__init__({"instance": "demo", "state_dir": str(state), "timeout_seconds": 60,
                          "backend_address": "", "backend_port": 8000, "model_name": "", "gpu_product": "", "confirm": True})
        self.commands = []
        self.objects = []
        self.namespace_items = {}
        self.uid = "cluster-a"
        self.releases = []

    def run(self, *args, data=None, **kwargs):
        args = tuple(str(a) for a in args)
        self.commands.append(args)
        if args[:3] == ("microk8s", "kubectl", "apply"):
            self.objects.extend(json.loads(data)["items"])
        if args[:3] == ("microk8s", "kubectl", "get"):
            if args[3] == "nodes":
                return json.dumps({"items": [{}]})
            if args[3:5] == ("namespace", "kube-system"):
                return self.uid
            if args[3] == "namespace":
                return json.dumps(self.namespace_items[args[4]]) if args[4] in self.namespace_items else ""
            if args[3] == "crd":
                return "inferenceendpoints.pylon.nvidia.com"
        if args[:2] == ("microk8s", "config"):
            return "cluster-credential-material"
        if args[0] == "helm" and "list" in args:
            return json.dumps(self.releases)
        if "configmap" in args:
            return json.dumps({"data": {"ca.crt": "certificate"}})
        return ""

    def owned(self):
        self.namespace_items = {ns: {"metadata": {"labels": self.labels()}} for ns in self.namespaces.values()}

    def built(self):
        directory = self.state / "build-test"
        directory.mkdir()
        module.write_json(self.state / "build.json", {"version": 1, "instance": "demo", "cluster_uid": self.uid,
                          "directory": str(directory), "images": {k: f"docker.io/test/{k}:immutable" for k in [*module.COMPONENTS, "sample"]}})


class LifecycleTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.life = FakeLifecycle(Path(self.tmp.name))
        self.helm_patch = patch.object(module.shutil, "which", return_value="/usr/bin/tool")
        self.helm_patch.start()
        self.addCleanup(self.helm_patch.stop)

    def archive(self, name):
        archive = self.life.state / "source.tar.gz"
        with tarfile.open(archive, "w:gz") as out:
            member = tarfile.TarInfo(name)
            member.size = 5
            out.addfile(member, io.BytesIO(b"9.1.1"))
        self.life.req.update(source_commit="a" * 40, source_archive=str(archive),
                             source_sha256=hashlib.sha256(archive.read_bytes()).hexdigest())
        return archive

    def test_source_is_verified_and_extracted_without_checkout(self):
        self.archive("repository/.bazelversion")
        source = self.life.prepare_source()
        self.assertEqual((source / ".bazelversion").read_text(), "9.1.1")
        self.assertEqual(source.name, "a" * 40)
        self.assertEqual(self.life.prepare_source(), source)

    def test_source_checksum_failure_prevents_extraction(self):
        self.archive("repository/.bazelversion")
        self.life.req["source_sha256"] = "0" * 64
        with self.assertRaisesRegex(RuntimeError, "checksum"):
            self.life.prepare_source()
        self.assertFalse((self.life.state / "sources").exists())

    def test_checksums_work_without_python_311_file_digest(self):
        # Ubuntu 22.04's Python 3.10 has no hashlib.file_digest.
        with patch.dict(hashlib.__dict__):
            hashlib.__dict__.pop("file_digest", None)
            for payload in (b"", b"source payload" * 100000):
                with self.subTest(size=len(payload)):
                    self.assertEqual(module.sha256_stream(io.BytesIO(payload)), hashlib.sha256(payload).hexdigest())
            self.archive("repository/.bazelversion")
            self.assertEqual((self.life.prepare_source() / ".bazelversion").read_text(), "9.1.1")
            source = self.life.state / "bazel-source"
            source.mkdir()
            (source / ".bazelversion").write_text("9.1.1")
            binary = b"test bazel executable"
            def download(url, target):
                target.write_bytes((hashlib.sha256(binary).hexdigest() + "  bazel").encode() if url.endswith(".sha256") else binary)
            with patch.object(self.life, "download", side_effect=download), patch.object(module.platform, "machine", return_value="aarch64"):
                executable = self.life.ensure_build_tools(source)
                # A second call verifies the cached binary.
                self.assertEqual(self.life.ensure_build_tools(source), executable)
            self.assertEqual(executable.read_bytes(), binary)

    def test_source_archive_cannot_escape_state(self):
        self.archive("../../escape")
        with self.assertRaises(tarfile.TarError):
            self.life.prepare_source()

    def test_missing_tools_are_installed_and_pinned_bazel_verified(self):
        source = self.life.state / "source"
        source.mkdir()
        (source / ".bazelversion").write_text("9.1.1")
        binary = b"test bazel executable"
        digest = hashlib.sha256(binary).hexdigest()
        def download(url, target):
            target.write_bytes((digest + "  bazel").encode() if url.endswith(".sha256") else binary)
        def which(command):
            return None if command == "capnp" else "/usr/bin/" + command
        with patch.object(module.shutil, "which", side_effect=which), patch.object(self.life, "download", side_effect=download), patch.object(module.platform, "machine", return_value="aarch64"):
            executable = self.life.ensure_build_tools(source)
        self.assertEqual(executable.name, "bazel-9.1.1-linux-arm64")
        self.assertEqual(executable.read_bytes(), binary)
        self.assertTrue(any("capnproto" in command for command in self.life.commands))
        self.assertFalse(any("upgrade" in command for command in self.life.commands))

    def test_bad_bazel_download_is_never_installed(self):
        source = self.life.state / "source"
        source.mkdir()
        (source / ".bazelversion").write_text("9.1.1")
        def download(url, target):
            target.write_bytes(b"0" * 64 if url.endswith(".sha256") else b"wrong")
        with patch.object(self.life, "download", side_effect=download):
            with self.assertRaisesRegex(RuntimeError, "checksum"):
                self.life.ensure_build_tools(source)
        self.assertFalse(any(p.is_file() and p.stat().st_mode & 0o111 for p in (self.life.state / "tools").iterdir()))

    def test_build_preserves_protobuf_registry_sections(self):
        source = self.life.state / "source"
        for name in ("llm-gateway-stack", "pylon-operator", "llm-api-gateway", "llm-request-router"):
            chart = source / "deploy/helm" / name / name
            chart.mkdir(parents=True)
            (chart / "Chart.yaml").write_text("name: " + name)
        (source / ".bazelversion").write_text("9.1.1")
        sample = source / "examples/function-samples/openai-compatible-sample"
        sample.mkdir(parents=True)
        (sample / "Dockerfile").write_text("FROM scratch")
        self.life.req["source_path"] = str(source)
        with patch.object(self.life, "ensure_build_tools", return_value="/tools/bazel"), patch.object(self.life, "import_image", return_value="image:tag"):
            self.life.build()
        commands = [cmd for cmd in self.life.commands if cmd[0] == "/tools/bazel"]
        self.assertEqual(len(commands), 4)
        for command in commands:
            self.assertIn("--host_linkopt=-Wl,--no-gc-sections", command)
            self.assertIn("--linkopt=-Wl,--no-gc-sections", command)

    def test_external_backend_has_ready_slice_matching_model(self):
        self.life.req.update(backend_address="10.0.0.9", model_name="qwen3.8-27b", gpu_product="RTX PRO 6000")
        self.life.backend("sample:image")
        by_kind = {o["kind"]: o for o in self.life.objects}
        self.assertNotIn("Deployment", by_kind)
        self.assertIsNone(by_kind["Service"]["spec"]["selector"])
        endpoint = by_kind["EndpointSlice"]
        self.assertEqual(endpoint["endpoints"][0]["addresses"], ["10.0.0.9"])
        self.assertTrue(endpoint["endpoints"][0]["conditions"]["ready"])
        self.assertEqual(endpoint["metadata"]["labels"]["kubernetes.io/service-name"], "model")
        self.assertEqual(by_kind["InferenceEndpoint"]["spec"]["modelName"], "qwen3.8-27b")
        self.assertEqual(by_kind["InferenceEndpoint"]["spec"]["maxEngineConcurrency"], 1)

    def test_builtin_backend_selects_only_its_pods(self):
        self.life.backend("sample:immutable")
        objects = {o["kind"]: o for o in self.life.objects}
        self.assertNotIn("EndpointSlice", objects)
        pod = objects["Deployment"]["spec"]["template"]
        self.assertEqual(objects["Service"]["spec"]["selector"], pod["metadata"]["labels"])
        self.assertEqual(pod["spec"]["containers"][0]["image"], "sample:immutable")
        self.assertEqual(objects["InferenceEndpoint"]["spec"]["modelName"], "test-model")

    def test_foreign_namespace_aborts_before_any_mutation(self):
        self.life.owned()
        self.life.namespace_items["demo-models"]["metadata"]["labels"] = {}
        with self.assertRaisesRegex(RuntimeError, "ownership"):
            self.life.destroy()
        self.assertTrue(all("delete" not in cmd and "uninstall" not in cmd for cmd in self.life.commands))

    def test_cluster_identity_blocks_destroy(self):
        self.life.owned()
        module.write_json(self.life.state / "cluster.json", {"uid": "other"})
        with self.assertRaisesRegex(RuntimeError, "identity"):
            self.life.destroy()
        self.assertTrue(all("delete" not in cmd and "uninstall" not in cmd for cmd in self.life.commands))

    def test_partial_deploy_cleanup_retains_cluster_and_crd(self):
        self.life.owned()
        module.write_json(self.life.state / "cluster.json", {"uid": self.life.uid})
        self.life.releases = [{"name": "pylon-operator"}, {"name": "llm-gateway-stack"}]
        self.life.destroy()
        destructive = [cmd for cmd in self.life.commands if "delete" in cmd or "uninstall" in cmd]
        self.assertEqual(len(destructive), 4)
        self.assertTrue(all("crd" not in cmd and "reset" not in cmd for cmd in destructive))
        self.assertEqual(destructive[-1][3:7], ("namespace", "demo-stack", "demo-operator", "demo-models"))
        self.assertFalse((self.life.state / "kubeconfig").exists())

    def test_multinode_deploy_rejected_before_mutation(self):
        with patch.object(self.life, "kube", return_value=json.dumps({"items": [{}, {}]})):
            with self.assertRaisesRegex(RuntimeError, "single-node"):
                self.life.deploy()
        self.assertFalse(self.life.objects)

    def test_image_architecture_checked_before_import(self):
        with patch.object(self.life, "run", return_value=json.dumps([{"Architecture": "wrong", "Os": "linux", "Id": "sha256:" + "a" * 64}])) as run:
            with self.assertRaisesRegex(RuntimeError, "architecture"):
                self.life.import_image("source:latest", "router", self.life.state)
            self.assertEqual(run.call_count, 1)

    def test_image_content_tag_and_local_import(self):
        calls = []
        def run(*args, **kwargs):
            calls.append(args)
            if args[:3] == ("docker", "image", "inspect"):
                return json.dumps([{"Architecture": "arm64", "Os": "linux", "Id": "sha256:" + "a" * 64}])
            return ""
        with patch.object(self.life, "run", side_effect=run), patch.object(module.platform, "machine", return_value="aarch64"):
            image = self.life.import_image("source:latest", "router", self.life.state)
        self.assertEqual(image, "docker.io/dante-nvcf-sample/router:" + "a" * 64)
        self.assertEqual(calls[-1][:4], ("microk8s", "ctr", "image", "import"))
        self.assertTrue(all("push" not in command for command in calls))

    def test_destroy_is_idempotent_when_namespaces_absent(self):
        (self.life.state / "credentials.json").write_text("old credentials")
        self.life.destroy()
        self.assertEqual(len(self.life.commands), 3)
        self.assertFalse((self.life.state / "credentials.json").exists())

    def test_deploy_preserves_credentials_and_waits_all_conditions(self):
        self.life.built()
        self.life.deploy()
        before = (self.life.state / "credentials.json").read_bytes()
        self.life.deploy()
        self.assertEqual(before, (self.life.state / "credentials.json").read_bytes())
        self.assertEqual((self.life.state / "credentials.json").stat().st_mode & 0o777, 0o600)
        waits = [cmd for cmd in self.life.commands if "wait" in cmd]
        self.assertEqual(len(waits), 6)
        for condition in ("Ready", "TransportReady", "Registered"):
            self.assertTrue(any("--for=condition=" + condition in cmd for cmd in waits))
        self.assertTrue(all("cluster-credential-material" not in " ".join(cmd) for cmd in self.life.commands))

    def test_build_from_other_cluster_rejected_before_deploy(self):
        self.life.built()
        self.life.uid = "cluster-b"
        with self.assertRaisesRegex(RuntimeError, "changed since build"):
            self.life.deploy()
        self.assertFalse(self.life.objects)


if __name__ == "__main__":
    unittest.main()
