#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Render the modeled-DPU lab's scoped desired state; never contact a cluster."""

import argparse
import json
import re
import uuid


MANAGEMENT_RESOURCE = "nvidia.com/asap2_mport_vf"


def guest_policy(vpc_id, uplink):
    """Preserve the lab policy's two rules, with corrected guest CUDN MTU."""
    return {
        "apiVersion": "kyverno.io/v1",
        "kind": "ClusterPolicy",
        "metadata": {
            "name": "nico-guest-dpu-network",
            "annotations": {"pod-policies.kyverno.io/autogen-controllers": "none"},
        },
        "spec": {
            "admission": True,
            "background": False,
            "emitWarning": False,
            "validationFailureAction": "Audit",
            "rules": [
                {
                    "name": "guest-uplink-and-mtu",
                    "match": {"any": [{"resources": {
                        "kinds": ["ClusterUserDefinedNetwork"],
                        "names": [vpc_id + "-primary"],
                        "operations": ["CREATE"],
                    }}]},
                    "mutate": {"patchStrategicMerge": {
                        "metadata": {"annotations": {
                            "k8s.v1.cni.cncf.io/resourceName": "nvidia.com/asap2_vf",
                        }},
                        "spec": {
                            "network": {
                                "layer3": {"mtu": 1500},
                                "noOverlay": {"outboundSNAT": "Enabled", "routing": "Unmanaged"},
                                "transport": "NoOverlay",
                            },
                            "uplinks": [uplink],
                        },
                    }},
                    "skipBackgroundRequests": True,
                },
                {
                    "name": "guest-default-dpu-nad",
                    "match": {"any": [{"resources": {
                        "kinds": ["Pod"], "namespaces": [vpc_id], "operations": ["CREATE"],
                    }}]},
                    "preconditions": {"all": [{
                        "key": '{{ request.object.metadata.annotations."v1.multus-cni.io/default-network" || \'\' }}',
                        "operator": "Equals", "value": "default/cluster-network",
                    }]},
                    "mutate": {"patchStrategicMerge": {"metadata": {"annotations": {
                        "v1.multus-cni.io/default-network": "default/cluster-network-dpu",
                    }}}},
                    "skipBackgroundRequests": True,
                },
            ],
        },
    }


def tenant_sriov(pf_name):
    resources = []
    for name, indices in (("asap2_mport_vf", "0-1,12"), ("asap2_vf", "2-3,5-11,14-31")):
        resources.append({
            "resourceName": name,
            "resourcePrefix": "nvidia.com",
            "selectors": {
                "vendors": ["15b3"], "drivers": ["mlx5_core"],
                "pfNames": [pf_name + "#" + indices],
            },
        })
    return {
        "apiVersion": "v1", "kind": "ConfigMap",
        "metadata": {"name": "nico-tenant-sriov", "namespace": "kube-system"},
        "data": {"config.json": json.dumps({"resourceList": resources})},
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("artifact", choices=[
        "guest-policy", "tenant-sriov", "ovn-management-values", "ovn-management-patch",
    ])
    parser.add_argument("--vpc-id", help="Exact VPC UUID; required for guest-policy")
    parser.add_argument("--pf-name", default="ens19np0", help="32-VF worker PF (default: ens19np0)")
    parser.add_argument("--uplink", default="nico-guest-vpc", help="Existing guest uplink name")
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9_.-]{1,15}", args.pf_name):
        parser.error("--pf-name must be one interface name, without VF range syntax")
    if len(args.uplink) > 63 or not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]*[a-z0-9])?", args.uplink):
        parser.error("--uplink must be a DNS label")
    if args.artifact == "guest-policy":
        try:
            vpc_id = str(uuid.UUID(args.vpc_id or ""))
        except ValueError:
            parser.error("guest-policy requires an exact --vpc-id UUID, not a wildcard")
        artifact = guest_policy(vpc_id, args.uplink)
    elif args.artifact == "tenant-sriov":
        artifact = tenant_sriov(args.pf_name)
    elif args.artifact == "ovn-management-values":
        artifact = {"ovnkube-node-dpu-host": {
            "mgmtPortVFResourceName": MANAGEMENT_RESOURCE, "mgmtPortVFsCount": 3,
        }}
    else:
        artifact = {"spec": {"template": {"spec": {"containers": [{
            "name": "ovnkube-node", "resources": {
                "requests": {MANAGEMENT_RESOURCE: 3}, "limits": {MANAGEMENT_RESOURCE: 3},
            },
        }]}}}}
    print(json.dumps(artifact, indent=2))


if __name__ == "__main__":
    main()
