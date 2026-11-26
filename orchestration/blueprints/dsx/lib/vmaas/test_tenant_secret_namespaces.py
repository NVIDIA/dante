#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Mock Kubernetes tests for scoped tenant mirror credential bootstrap."""
import base64
import contextlib
import copy
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("tenant_namespace_secrets", Path(__file__).parent / "assets/tenant-secret-namespaces.py")
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
SECRET = "dante-runtime-registry"
SOURCE_NS = "tenant-control-plane"
CREDENTIAL = {"auths": {"nvcr.io": {"auth": base64.b64encode(b"$oauthtoken:test-mirror-token").decode()}}}
SOURCE_DATA = {".dockerconfigjson": base64.b64encode(json.dumps(CREDENTIAL).encode()).decode()}
UUID = r"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"


def secret(namespace, owned=False, data=None):
    obj = {"apiVersion": "v1", "kind": "Secret", "metadata": {"name": SECRET, "namespace": namespace, "resourceVersion": "7"},
           "type": "kubernetes.io/dockerconfigjson", "data": copy.deepcopy(SOURCE_DATA if data is None else data)}
    if owned:
        obj["metadata"].update(labels={"app.kubernetes.io/managed-by": "dante"},
                               annotations={module.OWNER: "host-uid/" + SOURCE_NS + "/" + SECRET, "keep": "yes"})
    return obj


class Server:
    def __init__(self):
        self.objects = {}
        self.calls = []
        self.servers = {"host": "https://host.invalid", "tenant": "https://tenant.invalid"}
        self.race = False
        for cluster in self.servers:
            self.put(cluster, {"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "kube-system", "uid": cluster + "-uid"}})
        source = secret(SOURCE_NS)
        source["data"]["do-not-copy"] = "dW5yZWxhdGVk"
        self.put("host", source)

    def put(self, cluster, obj):
        meta = obj["metadata"]
        self.objects[(cluster, obj["kind"].lower(), meta.get("namespace"), meta["name"])] = copy.deepcopy(obj)

    def namespace(self, value):
        self.put("tenant", {"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": value}})

    @property
    def writes(self):
        return [call for call in self.calls if call[1][0] in ("create", "replace")]

    def call(self, command, args, payload=None):
        cluster = command[0]
        self.calls.append((cluster, copy.deepcopy(args), copy.deepcopy(payload)))
        ns = None
        if args[0] == "-n": ns, args = args[1], args[2:]
        if args[0] == "config": return {"clusters": [{"cluster": {"server": self.servers[cluster]}}]}
        if args[0] == "get": return copy.deepcopy(self.objects.get((cluster, args[1], ns, args[2])))
        if args[0] in ("create", "replace"):
            self.assert_request(cluster, args, payload)
            self.put(cluster, payload)
            return copy.deepcopy(payload)
        raise AssertionError(args)

    def assert_request(self, cluster, args, payload):
        assert cluster == "tenant", "host credentials must never be modified"
        assert args == [args[0], "-f", "-", "-o", "json"]
        if args[0] == "replace":
            meta = payload["metadata"]
            previous = self.objects[(cluster, payload["kind"].lower(), meta.get("namespace"), meta["name"])]
            if self.race: previous["metadata"]["resourceVersion"] = "8"
            if previous["metadata"]["resourceVersion"] != meta["resourceVersion"]:
                raise RuntimeError("resource version conflict")


class NamespaceBootstrapTests(unittest.TestCase):
    def setUp(self): self.server = Server()

    def bootstrap(self, namespaces):
        with patch.object(module, "request", self.server.call), contextlib.redirect_stdout(io.StringIO()) as output:
            module.bootstrap(["host"], ["tenant"], SOURCE_NS, SECRET, namespaces, "launchlayer", UUID)
            self.assertNotIn("test-mirror-token", output.getvalue())

    def test_explicit_namespaces_and_uuid_only_reflection(self):
        self.bootstrap(["cdi", "default", "launchlayer", "reflector", "cdi"])
        actual = {key[2] for key in self.server.objects if key[0] == "tenant" and key[1] == "secret"}
        self.assertEqual(actual, {"kube-system", "cdi", "default", "launchlayer", "reflector"})
        for namespace in actual:
            obj = self.server.objects[("tenant", "secret", namespace, SECRET)]
            self.assertEqual(obj["data"], SOURCE_DATA)
            refs = {k: v for k, v in obj["metadata"]["annotations"].items() if k.startswith(module.REFLECTOR)}
            if namespace == "launchlayer":
                self.assertEqual(refs[module.REFLECTOR + "reflection-allowed-namespaces"], UUID)
                self.assertEqual(refs[module.REFLECTOR + "reflection-auto-namespaces"], UUID)
            else: self.assertEqual(refs, {})
        before = len(self.server.writes)
        self.bootstrap(["cdi", "default", "launchlayer", "reflector"])
        self.assertEqual(len(self.server.writes), before)

    def test_same_cluster_server_rejected(self):
        self.server.servers["tenant"] = self.server.servers["host"]
        with self.assertRaisesRegex(RuntimeError, "host cluster"): self.bootstrap(["cdi"])
        self.assertEqual(self.server.writes, [])

    def test_same_cluster_uid_rejected_even_with_alias(self):
        self.server.objects[("tenant", "namespace", None, "kube-system")]["metadata"]["uid"] = "host-uid"
        with self.assertRaisesRegex(RuntimeError, "host cluster"): self.bootstrap(["cdi"])
        self.assertEqual(self.server.writes, [])

    def test_invalid_source_secret_rejected(self):
        self.server.objects[("host", "secret", SOURCE_NS, SECRET)]["type"] = "Opaque"
        with self.assertRaisesRegex(RuntimeError, "Docker registry"): self.bootstrap(["cdi"])
        self.assertEqual(self.server.writes, [])

    def test_all_destinations_preflighted_before_any_write(self):
        self.server.namespace("z-conflict")
        self.server.put("tenant", secret("z-conflict", data={".dockerconfigjson": "e30="}))
        with self.assertRaisesRegex(RuntimeError, "unmanaged"): self.bootstrap(["cdi", "z-conflict"])
        self.assertEqual(self.server.writes, [])

    def test_matching_unmanaged_secret_retained_without_adoption(self):
        existing = secret("kube-system")
        self.server.put("tenant", existing)
        self.bootstrap(["cdi"])
        self.assertEqual(self.server.objects[("tenant", "secret", "kube-system", SECRET)], existing)

    def test_owned_rotation_preserves_metadata_and_resource_version(self):
        self.server.namespace("cdi")
        self.server.put("tenant", secret("cdi", owned=True, data={".dockerconfigjson": "e30="}))
        self.bootstrap(["cdi"])
        obj = self.server.objects[("tenant", "secret", "cdi", SECRET)]
        self.assertEqual(obj["data"], SOURCE_DATA)
        self.assertEqual(obj["metadata"]["annotations"]["keep"], "yes")
        self.assertEqual(obj["metadata"]["resourceVersion"], "7")

    def test_concurrent_updates_fail_without_force(self):
        self.server.namespace("cdi")
        previous = secret("cdi", owned=True, data={".dockerconfigjson": "e30="})
        self.server.put("tenant", previous)
        self.server.race = True
        with self.assertRaisesRegex(RuntimeError, "resource version"): self.bootstrap(["cdi"])
        self.assertEqual(self.server.objects[("tenant", "secret", "cdi", SECRET)]["data"], previous["data"])

    def test_secret_payload_only_in_stdin_and_api_errors_redacted(self):
        payload = secret("cdi")
        def run(command, **kwargs):
            self.assertNotIn("test-mirror-token", str(command))
            self.assertEqual(json.loads(kwargs["input"]), payload)
            return subprocess.CompletedProcess(command, 1, json.dumps(payload), "test-mirror-token")
        with patch.object(module.subprocess, "run", run), self.assertRaisesRegex(RuntimeError, "Kubernetes request failed") as error:
            module.request(["microk8s", "kubectl"], ["create", "-f", "-"], payload)
        self.assertNotIn("test-mirror-token", str(error.exception))


if __name__ == "__main__":
    unittest.main()
