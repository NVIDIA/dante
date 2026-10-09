# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import json
from pathlib import Path
import subprocess
import sys
import unittest


SCRIPT = Path(__file__).with_name("render-profile.py")
VPC = "00000000-0000-4000-8000-000000000001"


def render(artifact, *args):
    return subprocess.run(
        [sys.executable, str(SCRIPT), artifact, *args],
        capture_output=True,
        text=True,
        check=False,
    )


class ProfileTests(unittest.TestCase):
    def artifact(self, name, *args):
        result = render(name, *args)
        self.assertEqual(result.returncode, 0, result.stderr)
        return json.loads(result.stdout)

    def test_policy_preserves_rules_and_scope_with_mtu_1500(self):
        policy = self.artifact("guest-policy", "--vpc-id", VPC)
        self.assertEqual(policy["metadata"]["name"], "nico-guest-dpu-network")
        self.assertFalse(policy["spec"]["background"])
        rules = policy["spec"]["rules"]
        self.assertEqual([rule["name"] for rule in rules], [
            "guest-uplink-and-mtu", "guest-default-dpu-nad",
        ])
        cudn, pod = rules
        self.assertEqual(cudn["match"]["any"][0]["resources"], {
            "kinds": ["ClusterUserDefinedNetwork"],
            "names": [VPC + "-primary"], "operations": ["CREATE"],
        })
        patch = cudn["mutate"]["patchStrategicMerge"]
        self.assertEqual(patch["spec"], {
            "network": {"layer3": {"mtu": 1500}, "transport": "NoOverlay",
                        "noOverlay": {"outboundSNAT": "Enabled", "routing": "Unmanaged"}},
            "uplinks": ["nico-guest-vpc"],
        })
        self.assertEqual(patch["metadata"]["annotations"], {
            "k8s.v1.cni.cncf.io/resourceName": "nvidia.com/asap2_vf",
        })
        self.assertEqual(pod["match"]["any"][0]["resources"], {
            "kinds": ["Pod"], "namespaces": [VPC], "operations": ["CREATE"],
        })
        self.assertEqual(pod["preconditions"]["all"][0]["value"], "default/cluster-network")
        self.assertEqual(pod["mutate"]["patchStrategicMerge"]["metadata"]["annotations"], {
            "v1.multus-cni.io/default-network": "default/cluster-network-dpu",
        })
        self.assertNotIn("1392", json.dumps(policy))

    def test_device_pools_are_disjoint_and_reserve_final_uplinks(self):
        cm = self.artifact("tenant-sriov")
        self.assertEqual(cm["metadata"], {"name": "nico-tenant-sriov", "namespace": "kube-system"})
        resources = json.loads(cm["data"]["config.json"])["resourceList"]
        pools = {}
        for resource in resources:
            self.assertEqual(resource["resourcePrefix"], "nvidia.com")
            self.assertEqual(resource["selectors"]["vendors"], ["15b3"])
            self.assertEqual(resource["selectors"]["drivers"], ["mlx5_core"])
            selectors = resource["selectors"]["pfNames"]
            self.assertEqual(len(selectors), 1)  # Same-PF entries cannot split the ranges.
            pf, ranges = selectors[0].split("#")
            self.assertEqual(pf, "ens19np0")
            indices = set()
            for part in ranges.split(","):
                bounds = [int(value) for value in part.split("-")]
                indices.update(range(bounds[0], bounds[-1] + 1))
            pools[resource["resourceName"]] = indices
        self.assertEqual(pools["asap2_mport_vf"], {0, 1, 12})
        self.assertEqual(pools["asap2_vf"], set(range(32)) - {0, 1, 4, 12, 13})
        self.assertEqual(len(pools["asap2_vf"]), 27)
        self.assertFalse(pools["asap2_vf"] & pools["asap2_mport_vf"])

    def test_management_patch_only_changes_both_device_counts(self):
        patch = self.artifact("ovn-management-patch")
        self.assertEqual(patch, {"spec": {"template": {"spec": {"containers": [{
            "name": "ovnkube-node", "resources": {
                "requests": {"nvidia.com/asap2_mport_vf": 3},
                "limits": {"nvidia.com/asap2_mport_vf": 3},
            },
        }]}}}})
        values = self.artifact("ovn-management-values")
        self.assertEqual(values, {"ovnkube-node-dpu-host": {
            "mgmtPortVFResourceName": "nvidia.com/asap2_mport_vf", "mgmtPortVFsCount": 3,
        }})

    def test_explicit_site_inputs(self):
        policy = self.artifact("guest-policy", "--vpc-id", VPC, "--uplink", "existing-uplink")
        self.assertEqual(policy["spec"]["rules"][0]["mutate"]["patchStrategicMerge"]["spec"]["uplinks"], ["existing-uplink"])
        cm = self.artifact("tenant-sriov", "--pf-name", "ens1f0np0")
        for resource in json.loads(cm["data"]["config.json"])["resourceList"]:
            self.assertTrue(resource["selectors"]["pfNames"][0].startswith("ens1f0np0#"))

    def test_refuses_missing_or_broad_policy_scope_and_invalid_pf(self):
        for args in [
            ("guest-policy",), ("guest-policy", "--vpc-id", "*"),
            ("guest-policy", "--vpc-id", VPC, "--uplink", "*"),
            ("tenant-sriov", "--pf-name", "ens19np0#0-31"),
        ]:
            with self.subTest(args=args):
                result = render(*args)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
