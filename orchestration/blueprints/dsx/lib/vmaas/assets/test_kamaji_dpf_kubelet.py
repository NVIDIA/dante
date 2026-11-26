# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import base64
import copy
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("compat", Path(__file__).with_name("kamaji-dpf-kubelet.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


def schema_fixture():
    selected = {"kind": "CustomResourceDefinition", "metadata": {"name": module.CRD, "uid": "crd-uid", "resourceVersion": "7"}, "spec": {"group": "kamaji.clastix.io", "conversion": {"strategy": "None"}, "versions": [{"name": "v1alpha1", "served": True, "storage": True, "schema": {"openAPIV3Schema": {"properties": {"spec": {"properties": {"kubernetes": {"properties": {"kubelet": {"properties": {module.PATCH_FIELD: {"type": "array", "items": {"type": "object", "properties": {"op": {"type": "string"}, "path": {"type": "string"}}}}}}}}}}}}}}]}}
    old = copy.deepcopy(selected)
    del fields(old)[module.PATCH_FIELD]
    return old, selected


def fields(crd):
    return crd["spec"]["versions"][0]["schema"]["openAPIV3Schema"]["properties"]["spec"]["properties"]["kubernetes"]["properties"]["kubelet"]["properties"]


def objects():
    cluster = {"apiVersion": module.DPF_API, "kind": "DPUCluster", "metadata": {"name": module.CLUSTER, "namespace": "dpf-operator-system", "uid": "cluster-uid"}}
    tcp = {"apiVersion": module.TCP_API, "kind": "TenantControlPlane", "metadata": {"name": module.CLUSTER, "namespace": "dpf-operator-system", "uid": "tcp-uid", "resourceVersion": "9", "labels": {"dpu.nvidia.com/cluster": module.CLUSTER}, "ownerReferences": [{"apiVersion": module.DPF_API, "kind": "DPUCluster", "name": module.CLUSTER, "uid": "cluster-uid"}]}, "spec": {"kubernetes": {"version": "v1.34.12", "kubelet": {"cgroupfs": "systemd"}}, "networkProfile": {"address": "192.0.2.10", "port": 30123}}}
    return cluster, tcp


def configmap(value=None):
    value = value or {"apiVersion": "kubelet.config.k8s.io/v1beta1", "kind": "KubeletConfiguration", "crashLoopBackOff": {"maxContainerRestartPeriod": "5m0s"}, "imagePullCredentialsVerificationPolicy": "NeverVerifyPreloadedImages"}
    return {"kind": "ConfigMap", "metadata": {"name": "kubelet-config", "namespace": "kube-system", "uid": "cm-uid", "resourceVersion": "12"}, "data": {"kubelet": json.dumps(value)}}


def apply_ops(value, ops):
    out = copy.deepcopy(value)
    for op in ops:
        keys = op["path"].split("/")[1:]
        dest = out
        for key in keys[:-1]:
            dest = dest[int(key)] if isinstance(dest, list) else dest[key]
        if op["op"] == "test":
            if dest[keys[-1]] != op["value"]:
                raise ValueError("guard rejected")
        else:
            dest[keys[-1]] = copy.deepcopy(op["value"])
    return out


class SchemaTests(unittest.TestCase):
    def test_only_selected_property_added_with_uid_and_rv(self):
        old, selected = schema_fixture()
        before = copy.deepcopy(old)
        capable, ops = module.schema_plan(selected, old)
        self.assertTrue(capable)
        self.assertEqual(ops[:2], module.guards(old))
        self.assertEqual(len(ops), 3)
        self.assertTrue(ops[2]["path"].endswith("/properties/kubelet/properties/configurationJSONPatches"))
        self.assertEqual(apply_ops(old, ops), selected)
        self.assertEqual(old, before)

    def test_older_idempotent_and_fresh_charts(self):
        old, selected = schema_fixture()
        self.assertEqual(module.schema_plan(old, old), (False, []))
        self.assertEqual(module.schema_plan(selected, selected), (True, []))
        self.assertEqual(module.schema_plan(selected, None), (True, []))

    def test_schema_conflicts_and_versions_fail(self):
        old, selected = schema_fixture()
        fields(old)[module.PATCH_FIELD] = {"type": "string"}
        with self.assertRaisesRegex(ValueError, "conflicts"):
            module.schema_plan(selected, old)
        old, selected = schema_fixture()
        old["spec"]["versions"][0]["storage"] = False
        with self.assertRaisesRegex(ValueError, "storage version"):
            module.schema_plan(selected, old)


class OwnershipTests(unittest.TestCase):
    def test_normal_non_controller_owner_is_supported(self):
        cluster, tcp = objects()
        self.assertTrue(module.owned_tcp(cluster, tcp, "dpf-operator-system"))

    def test_replaced_foreign_deleted_and_wrong_namespace_fail(self):
        for mutate in (
            lambda c, t: t["metadata"]["ownerReferences"][0].update(uid="foreign"),
            lambda c, t: t["metadata"]["ownerReferences"][0].update(apiVersion="foreign/v1"),
            lambda c, t: t["metadata"].update(namespace="other"),
            lambda c, t: c["metadata"].update(name="other"),
            lambda c, t: t["metadata"].update(deletionTimestamp="now"),
            lambda c, t: t["metadata"]["labels"].update({"dpu.nvidia.com/cluster": "other"}),
        ):
            cluster, tcp = objects()
            mutate(cluster, tcp)
            with self.assertRaises(ValueError):
                module.owned_tcp(cluster, tcp, "dpf-operator-system")

    def test_other_kubernetes_versions_are_not_targets(self):
        for version in ("v1.36.0", "v1.35.1", "v1.134.12", "v1.34"):
            cluster, tcp = objects()
            tcp["spec"]["kubernetes"]["version"] = version
            self.assertFalse(module.owned_tcp(cluster, tcp, "dpf-operator-system"))


class PatchTests(unittest.TestCase):
    def test_official_empty_default_and_idempotence(self):
        expected = [{"op": "remove", "path": "/crashLoopBackOff"}, {"op": "remove", "path": "/imagePullCredentialsVerificationPolicy"}, {"op": "add", "path": "/featureGates", "value": {gate: False for gate in module.GATES}}]
        self.assertEqual(module.merge_patches([], {}), expected)
        self.assertEqual(module.merge_patches(expected, expected[-1]["value"]), expected)

    def test_unrelated_operations_and_actual_custom_gates_preserved(self):
        existing = [{"op": "replace", "path": "/maxPods", "value": 250}, {"op": "add", "path": "/featureGates", "value": {"UserNamespacesSupport": True}}]
        original = copy.deepcopy(existing)
        result = module.merge_patches(existing, {"RotateKubeletServerCertificate": True})
        self.assertEqual(result[0], existing[0])
        self.assertEqual(result[1]["value"], {"UserNamespacesSupport": True, "RotateKubeletServerCertificate": True, **{gate: False for gate in module.GATES}})
        self.assertEqual(existing, original)
        self.assertEqual(module.merge_patches(result, result[1]["value"]), result)

    def test_conflicting_or_ambiguous_operations_fail_closed(self):
        cases = [
            [{"op": "add", "path": "/featureGates", "value": {module.GATES[0]: True}}],
            [{"op": "replace", "path": "/featureGates", "value": {}}],
            [{"op": "add", "path": "/featureGates/Custom", "value": True}],
            [{"op": "remove", "path": "/crashLoopBackOff/maxContainerRestartPeriod"}],
            [{"op": "add", "path": "/imagePullCredentialsVerificationPolicy", "value": "NeverVerify"}],
            [{"op": "copy", "from": "/featureGates", "path": "/other"}],
            [{"op": "replace", "path": "", "value": {}}],
            [{"op": "add", "path": "not-a-pointer", "value": 1}],
            [{"op": "add", "path": "/bad~2escape", "value": 1}],
            [{"op": "copy", "path": "/maxPods", "from": "not-a-pointer"}],
            [{"op": "add", "path": "/maxPods"}],
            [{"op": "move", "path": "/maxPods"}],
            [{"op": "remove", "path": "/crashLoopBackOff"}] * 2,
        ]
        for case in cases:
            with self.subTest(case=case), self.assertRaises(ValueError):
                module.merge_patches(case, {})


class ApplyTests(unittest.TestCase):
    def test_dry_run_backup_apply_exact_spec(self):
        old, selected = schema_fixture()
        _, ops = module.schema_plan(selected, old)
        calls = []
        def fake(args, payload):
            calls.append(args)
            return apply_ops(old, json.loads(payload))
        with tempfile.TemporaryDirectory() as tmp, patch.object(module, "kube", fake), patch.object(module.Path, "home", return_value=Path(tmp)):
            self.assertEqual(module.apply_guarded("crd", module.CRD, old, ops), selected)
            backups = list(Path(tmp).rglob("*.json"))
            self.assertEqual(len(backups), 1)
            self.assertEqual(json.loads(backups[0].read_text()), old)
            self.assertEqual(backups[0].stat().st_mode & 0o777, 0o600)
        self.assertIn("--dry-run=server", calls[0])
        self.assertNotIn("--dry-run=server", calls[1])

    def test_pruning_and_unrelated_admission_changes_prevent_apply(self):
        for change in (lambda x: x, lambda x: dict(x, spec={"foreign": "mutation"})):
            old, selected = schema_fixture()
            _, ops = module.schema_plan(selected, old)
            calls = []
            with patch.object(module, "kube", side_effect=lambda args, payload: (calls.append(args), change(copy.deepcopy(old)))[1]):
                with self.assertRaisesRegex(ValueError, "pruned|unrelated"):
                    module.apply_guarded("crd", module.CRD, old, ops)
            self.assertEqual(len(calls), 1)

    def test_prepare_conflicting_custom_patch_causes_no_write(self):
        old, selected = schema_fixture()
        cluster, tcp = objects()
        tcp["spec"]["kubernetes"]["kubelet"][module.PATCH_FIELD] = [{"op": "replace", "path": "/featureGates", "value": {}}]
        def get(kind, name, namespace=None):
            return {"crd": old, "dpucluster": cluster, "tenantcontrolplane": tcp}[kind]
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            (directory / "kamaji.clastix.io_tenantcontrolplanes.yaml").write_text(json.dumps(selected))
            with patch.object(module, "get", get), patch.object(module, "tenant_configuration", return_value=configmap()), patch.object(module, "apply_guarded") as apply:
                with self.assertRaisesRegex(ValueError, "explicit review"):
                    module.prepare(directory, "dpf-operator-system", directory / "state.json")
                apply.assert_not_called()

    def test_standalone_absent_dpf_is_noop_and_state_is_private(self):
        old, selected = schema_fixture()
        def get(kind, name, namespace=None):
            return selected if name == module.CRD else None
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            (directory / "kamaji.clastix.io_tenantcontrolplanes.yaml").write_text(json.dumps(selected))
            with patch.object(module, "get", get), patch.object(module, "kube") as kube:
                module.prepare(directory, "dpf-operator-system", directory / "state.json")
                kube.assert_not_called()
            self.assertFalse(json.loads((directory / "state.json").read_text())["required"])
            self.assertEqual((directory / "state.json").stat().st_mode & 0o777, 0o600)


class VerifyTests(unittest.TestCase):
    def test_owned_kubeconfig_targets_distinct_tenant_and_never_uses_argv_credentials(self):
        _, tcp = objects()
        configuration = {"current-context": "tenant", "contexts": [{"name": "tenant", "context": {"cluster": "tenant"}}], "clusters": [{"name": "tenant", "cluster": {"server": "https://192.0.2.10:30123"}}]}
        raw = json.dumps(configuration)
        secret = {"metadata": {"ownerReferences": [{"apiVersion": module.TCP_API, "kind": "TenantControlPlane", "name": module.CLUSTER, "uid": "tcp-uid"}]}, "data": {"super-admin.conf": base64.b64encode(raw.encode()).decode()}}
        def get(kind, name, namespace=None):
            return secret if kind == "secret" else {"metadata": {"uid": "host-uid"}}
        calls = []
        def kube(args, payload):
            calls.append((args, payload))
            return {"metadata": {"uid": "tenant-uid"}} if "namespace" in args else configmap()
        with patch.object(module, "get", get), patch.object(module, "kube", kube):
            self.assertEqual(module.tenant_configuration(tcp, "dpf-operator-system"), configmap())
        self.assertTrue(all(args[0] == "--kubeconfig=/dev/stdin" and payload == raw and raw not in args for args, payload in calls))
        secret["metadata"]["ownerReferences"][0]["uid"] = "foreign"
        with patch.object(module, "get", get), patch.object(module, "kube") as run:
            with self.assertRaisesRegex(ValueError, "not owned"):
                module.tenant_configuration(tcp, "dpf-operator-system")
            run.assert_not_called()

    def test_host_cluster_kubeconfig_is_rejected(self):
        _, tcp = objects()
        configuration = {"current-context": "tenant", "contexts": [{"name": "tenant", "context": {"cluster": "tenant"}}], "clusters": [{"name": "tenant", "cluster": {"server": "https://192.0.2.10:30123"}}]}
        secret = {"metadata": {"ownerReferences": [{"apiVersion": module.TCP_API, "kind": "TenantControlPlane", "name": module.CLUSTER, "uid": "tcp-uid"}]}, "data": {"super-admin.conf": base64.b64encode(json.dumps(configuration).encode()).decode()}}
        with patch.object(module, "get", side_effect=lambda kind, name, namespace=None: secret if kind == "secret" else {"metadata": {"uid": "same"}}), patch.object(module, "kube", return_value={"metadata": {"uid": "same"}}):
            with self.assertRaisesRegex(ValueError, "host cluster"):
                module.tenant_configuration(tcp, "dpf-operator-system")

    def test_actual_generated_fields_and_gates_required(self):
        gates = {**{gate: False for gate in module.GATES}, "Custom": True}
        value = module.generated_configuration(configmap())
        self.assertFalse(module.verify_generated(configmap(), gates))
        for name in module.REMOVED:
            del value[name]
        self.assertFalse(module.verify_generated(configmap(value), gates))
        value["featureGates"] = gates
        self.assertTrue(module.verify_generated(configmap(value), gates))
        value["featureGates"] = {**gates, "Custom": False}
        self.assertFalse(module.verify_generated(configmap(value), gates))

    def test_only_validated_zero_serialized_defaults_are_accepted(self):
        gates = {gate: False for gate in module.GATES}
        for crash in (None, {}):
            value = {"apiVersion": "kubelet.config.k8s.io/v1beta1", "kind": "KubeletConfiguration", "crashLoopBackOff": crash, "imagePullCredentialsVerificationPolicy": "", "featureGates": gates}
            self.assertTrue(module.verify_generated(configmap(value), gates))
        for crash, policy in (({"maxContainerRestartPeriod": "5m0s"}, ""), ({"maxContainerRestartPeriod": None}, ""), ({}, "NeverVerifyPreloadedImages"), ({}, None)):
            value = {"apiVersion": "kubelet.config.k8s.io/v1beta1", "kind": "KubeletConfiguration", "crashLoopBackOff": crash, "imagePullCredentialsVerificationPolicy": policy, "featureGates": gates}
            self.assertFalse(module.verify_generated(configmap(value), gates))

    def test_accepted_tcp_without_generated_change_times_out(self):
        cluster, tcp = objects()
        patches = module.merge_patches([], {})
        tcp["spec"]["kubernetes"]["kubelet"][module.PATCH_FIELD] = patches
        state = {"required": True, "namespace": "dpf-operator-system", "cluster_uid": "cluster-uid", "tcp_uid": "tcp-uid", "patches": patches, "expected_gates": patches[-1]["value"]}
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "state.json"
            path.write_text(json.dumps(state))
            with patch.object(module, "get", side_effect=lambda kind, name, namespace: cluster if kind == "dpucluster" else tcp), patch.object(module, "tenant_configuration", return_value=configmap()):
                with self.assertRaisesRegex(RuntimeError, "accepted TCP patches alone"):
                    module.verify(path, timeout=0)

    def test_replaced_owner_fails_even_with_correct_generated_output(self):
        cluster, tcp = objects()
        state = {"required": True, "namespace": "dpf-operator-system", "cluster_uid": "old-cluster", "tcp_uid": "tcp-uid"}
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "state.json"
            path.write_text(json.dumps(state))
            with patch.object(module, "get", side_effect=lambda kind, name, namespace: cluster if kind == "dpucluster" else tcp), patch.object(module, "tenant_configuration") as generated:
                with self.assertRaisesRegex(ValueError, "ownership/version"):
                    module.verify(path, timeout=0)
                generated.assert_not_called()


class RefreshTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.path = Path(self.directory.name) / "state.json"
        self.cluster, self.tcp = objects()
        self.patches = module.merge_patches([], {})
        self.tcp["spec"]["kubernetes"]["kubelet"][module.PATCH_FIELD] = self.patches
        self.deployment = {"apiVersion": "apps/v1", "kind": "Deployment", "metadata": {"name": "kamaji", "namespace": "dpf-operator-system", "uid": "operator-uid", "resourceVersion": "31", "annotations": {"meta.helm.sh/release-name": "kamaji", "meta.helm.sh/release-namespace": "dpf-operator-system"}, "labels": {"app.kubernetes.io/managed-by": "Helm"}}, "spec": {"replicas": 1, "strategy": {"type": "RollingUpdate"}, "template": {"metadata": {"labels": {"app": "kamaji"}, "annotations": {"custom": "preserve"}}, "spec": {"containers": [{"name": "kamaji", "image": "selected/kamaji:1.36"}]}}}}
        self.state = {"required": True, "namespace": "dpf-operator-system", "cluster_uid": "cluster-uid", "tcp_uid": "tcp-uid", "patches": self.patches, "expected_gates": self.patches[-1]["value"], "operator": module.operator_snapshot(self.deployment, "dpf-operator-system")}
        self.path.write_text(json.dumps(self.state))
        self.calls = []

    def get(self, kind, name, namespace):
        return {"dpucluster": self.cluster, "tenantcontrolplane": self.tcp, "deployment": self.deployment}[kind]

    def apply(self, kind, name, before, operations, namespace):
        self.calls.append((kind, name, before, operations, namespace))
        self.deployment = apply_ops(before, operations)
        self.deployment["metadata"]["resourceVersion"] = "32"
        return self.deployment

    def test_interrupted_schema_repair_refreshes_only_unchanged_owned_operator_once(self):
        before = copy.deepcopy(self.deployment)
        with patch.object(module, "get", self.get), patch.object(module, "tenant_configuration", return_value=configmap()), patch.object(module, "apply_guarded", self.apply):
            # The schema/TCP patch may already exist from an interrupted run.
            # Refresh depends on actual stale output, not a schema-added flag.
            module.refresh(self.path)
            module.refresh(self.path)
        self.assertEqual(len(self.calls), 1)
        self.assertEqual(self.calls[0][0:2], ("deployment", "kamaji"))
        self.assertEqual(self.calls[0][3][:2], module.guards(before))
        self.assertEqual(self.deployment["spec"]["template"]["metadata"]["annotations"]["custom"], "preserve")
        actual = copy.deepcopy(self.deployment)
        del actual["spec"]["template"]["metadata"]["annotations"]["dante.nvidia.com/kamaji-dpf-kubelet-refresh"]
        actual["metadata"]["resourceVersion"] = before["metadata"]["resourceVersion"]
        self.assertEqual(actual, before)

    def test_healthy_second_run_never_refreshes(self):
        value = {"kind": "KubeletConfiguration", "apiVersion": "kubelet.config.k8s.io/v1beta1", "crashLoopBackOff": {}, "featureGates": self.state["expected_gates"]}
        with patch.object(module, "get", self.get), patch.object(module, "tenant_configuration", return_value=configmap(value)), patch.object(module, "apply_guarded", self.apply):
            module.refresh(self.path)
        self.assertEqual(self.calls, [])

    def test_normal_helm_rollout_does_not_add_another_refresh(self):
        self.deployment["spec"]["template"]["spec"]["containers"][0]["image"] = "selected/kamaji:upgraded"
        with patch.object(module, "get", self.get), patch.object(module, "tenant_configuration") as readback, patch.object(module, "apply_guarded", self.apply):
            module.refresh(self.path)
            readback.assert_not_called()
        self.assertEqual(self.calls, [])

    def test_fresh_operator_install_does_not_add_refresh(self):
        self.state["operator"] = None
        self.path.write_text(json.dumps(self.state))
        with patch.object(module, "get", self.get), patch.object(module, "tenant_configuration") as readback, patch.object(module, "apply_guarded", self.apply):
            module.refresh(self.path)
            readback.assert_not_called()
        self.assertEqual(self.calls, [])

    def test_replaced_uid_foreign_release_or_foreign_tcp_blocks_refresh(self):
        original_deployment, original_tcp = copy.deepcopy(self.deployment), copy.deepcopy(self.tcp)
        for mutation in (lambda: self.deployment["metadata"].update(uid="replaced"), lambda: self.deployment["metadata"]["annotations"].update({"meta.helm.sh/release-name": "other"}), lambda: self.tcp["metadata"].update(uid="replaced")):
            self.deployment, self.tcp = copy.deepcopy(original_deployment), copy.deepcopy(original_tcp)
            mutation()
            with patch.object(module, "get", self.get), patch.object(module, "tenant_configuration") as readback, patch.object(module, "apply_guarded", self.apply), self.assertRaises(ValueError):
                module.refresh(self.path)
            readback.assert_not_called()
        self.assertEqual(self.calls, [])


if __name__ == "__main__":
    unittest.main()
