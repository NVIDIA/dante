# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("qwen_lifecycle", Path(__file__).parents[1] / "lifecycle.py")
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class FakeLifecycle(module.Lifecycle):
    def __init__(self, state):
        super().__init__({"state_dir": str(state), "instance": "dante-qwen", "namespace": "dante-nvcf-models",
                          "timeout_seconds": 1200, "confirm": True, "model_name": "qwen3.8-27b",
                          "backend_address": "10.0.0.2", "backend_port": 8000,
                          "gpu_uuid": "GPU-abcd", "gpu_device": "/dev/nvidia0", "max_model_len": 1000000})
        self.commands = []
        self.objects = []
        self.existing = {}
        self.docker = None
        self.namespace_exists = True
        self.uid = "cluster-a"
        self.built = {"version": 1, "instance": self.name, "image": "vllm@sha256:abc",
                      "image_id": "image-id", "model": "Qwen/model", "revision": "a" * 40, "cache_dir": "/cache"}
        module.write_json(state / "build.json", self.built)

    def run(self, *args, data=None, **kwargs):
        args = tuple(str(a) for a in args)
        self.commands.append(args)
        if args[:3] == ("docker", "container", "ls"):
            return "container-id" if self.docker else ""
        if args[:2] == ("docker", "inspect"):
            return json.dumps([self.docker])
        if args[:3] == ("docker", "image", "inspect"):
            return json.dumps([{"Id": "image-id"}])
        if args[0] == "nvidia-smi":
            return "0, NVIDIA RTX PRO 6000 Blackwell Workstation Edition"
        if args[:3] == ("microk8s", "kubectl", "get"):
            if args[3:5] == ("namespace", "kube-system"):
                return self.uid
            return "exists" if self.namespace_exists else ""
        if args[:2] == ("microk8s", "kubectl") and "get" in args:
            kind, name = args[5:7]
            return json.dumps(self.existing[(kind, name)]) if (kind, name) in self.existing else ""
        if args[:3] == ("microk8s", "kubectl", "apply"):
            self.objects.extend(json.loads(data)["items"])
        return ""

    def owned(self):
        module.write_json(self.state / "cluster.json", {"uid": self.uid, "namespace": self.namespace})
        for kind, name in (("service", self.name), ("endpointslice", self.name + "-external"), ("inferenceendpoint", self.name)):
            self.existing[(kind, name)] = {"metadata": {"labels": self.labels()}}
        self.docker = {"Config": {"Labels": self.labels()}, "State": {"Running": True}}

    def mutations(self):
        return [cmd for cmd in self.commands if any(arg in cmd for arg in ("delete", "rm", "stop", "apply")) or cmd[:2] == ("docker", "run")]


class LifecycleTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.life = FakeLifecycle(Path(temporary.name))

    def test_build_reuses_cache_and_downloads_only_pinned_revision(self):
        cache = self.life.state / "existing-cache"
        cache.mkdir()
        (cache / "existing-weight").write_text("cached")
        self.life.req.update(image="runtime@sha256:abc", model="Qwen/model",
                             revision="b" * 40, cache_dir=str(cache))
        commands = []
        def run(*args, **kwargs):
            commands.append(args)
            if args[:3] == ("docker", "image", "inspect"):
                return json.dumps([{"Id": "prepared-image", "Architecture": "arm64", "Os": "linux"}])
            return ""
        with patch.object(self.life, "run", side_effect=run), patch.object(module.platform, "machine", return_value="aarch64"):
            self.life.build()
        download = next(cmd for cmd in commands if cmd[:2] == ("docker", "run"))
        self.assertEqual(download[-2:], ("Qwen/model", "b" * 40))
        self.assertIn(str(cache) + ":/root/.cache/huggingface", download)
        self.assertNotIn("--gpus", download)
        self.assertTrue((cache / "existing-weight").exists())
        manifest = json.loads((self.life.state / "build.json").read_text())
        self.assertEqual(manifest["image_id"], "prepared-image")
        self.assertEqual(manifest["revision"], "b" * 40)

    def test_deploy_pins_model_gpu_and_million_context(self):
        with patch.object(self.life, "ready"):
            self.life.deploy()
        command = next(cmd for cmd in self.life.commands if cmd[:2] == ("docker", "run"))
        self.assertIn("CUDA_VISIBLE_DEVICES=GPU-abcd", command)
        self.assertIn("HF_HUB_OFFLINE=1", command)
        self.assertEqual(command[command.index("--max-model-len") + 1], "1000000")
        self.assertEqual(command[command.index("--revision") + 1], "a" * 40)
        by_kind = {obj["kind"]: obj for obj in self.life.objects}
        self.assertNotIn("selector", by_kind["Service"]["spec"])
        self.assertEqual(by_kind["EndpointSlice"]["endpoints"][0]["addresses"], ["10.0.0.2"])
        self.assertEqual(by_kind["InferenceEndpoint"]["spec"]["modelName"], "qwen3.8-27b")
        self.assertEqual(len([cmd for cmd in self.life.commands if "wait" in cmd]), 3)

    def test_resource_replaced_during_startup_is_not_overwritten(self):
        def replaced():
            self.life.existing[("service", self.life.name)] = {"metadata": {"labels": {}}}
        with patch.object(self.life, "ready", side_effect=replaced):
            with self.assertRaisesRegex(RuntimeError, "ownership"):
                self.life.deploy()
        self.assertFalse(self.life.objects)

    def test_unhealthy_model_is_never_registered(self):
        with patch.object(self.life, "ready", side_effect=RuntimeError("unhealthy")):
            with self.assertRaisesRegex(RuntimeError, "unhealthy"):
                self.life.deploy()
        self.assertFalse(self.life.objects)
        self.assertTrue((self.life.state / "cluster.json").exists())
        self.assertFalse((self.life.state / "deployment.json").exists())

    def test_deploy_reuses_identical_container(self):
        with patch.object(self.life, "ready"):
            self.life.deploy()
            command = next(cmd for cmd in self.life.commands if cmd[:2] == ("docker", "run"))
            fingerprint = next(arg.split("=", 1)[1] for arg in command if arg.startswith("dante.nvidia.com/qwen-spec="))
            self.life.docker = {"Config": {"Labels": {**self.life.labels(), "dante.nvidia.com/qwen-spec": fingerprint}}, "State": {"Running": True}}
            self.life.commands.clear()
            self.life.deploy()
        self.assertFalse(any(cmd[:2] in (("docker", "run"), ("docker", "rm")) for cmd in self.life.commands))

    def test_foreign_container_blocks_destroy_before_any_mutation(self):
        self.life.owned()
        self.life.docker["Config"]["Labels"] = {}
        with self.assertRaisesRegex(RuntimeError, "ownership"):
            self.life.destroy()
        self.assertFalse(self.life.mutations())

    def test_foreign_service_blocks_deploy_before_any_mutation(self):
        self.life.owned()
        self.life.existing[("service", self.life.name)]["metadata"]["labels"] = {}
        with self.assertRaisesRegex(RuntimeError, "ownership"):
            self.life.deploy()
        self.assertFalse(self.life.mutations())

    def test_wrong_cluster_blocks_destroy(self):
        self.life.owned()
        self.life.uid = "other-cluster"
        with self.assertRaisesRegex(RuntimeError, "different cluster"):
            self.life.destroy()
        self.assertFalse(self.life.mutations())

    def test_destroy_removes_registration_before_container_and_retains_cache(self):
        self.life.owned()
        cache = self.life.state / "huggingface"
        cache.mkdir()
        (cache / "weights").write_text("model")
        self.life.destroy()
        mutations = self.life.mutations()
        self.assertIn("inferenceendpoint", mutations[0])
        self.assertEqual(mutations[-2][:2], ("docker", "stop"))
        self.assertEqual(mutations[-1][:2], ("docker", "rm"))
        self.assertTrue((cache / "weights").exists())
        self.assertTrue(all("namespace" not in cmd and "helm" not in cmd for cmd in mutations))

    def test_destroy_after_nvcf_namespace_removed_still_removes_qwen(self):
        self.life.owned()
        self.life.namespace_exists = False
        self.life.destroy()
        self.assertEqual([cmd[:2] for cmd in self.life.mutations()], [("docker", "stop"), ("docker", "rm")])

    def test_destroy_already_absent_is_idempotent(self):
        self.life.destroy()
        self.assertFalse(self.life.mutations())

    def test_gpu_mismatch_blocks_container_start(self):
        self.life.req["gpu_device"] = "/dev/nvidia1"
        with self.assertRaisesRegex(RuntimeError, "does not correspond"):
            self.life.deploy()
        self.assertFalse(self.life.mutations())


if __name__ == "__main__":
    unittest.main()
