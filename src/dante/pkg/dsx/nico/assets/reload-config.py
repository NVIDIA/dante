# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Roll out release-owned Deployments when their mounted ConfigMaps change."""
import hashlib
import json
import subprocess
import sys

ANNOTATION = "dante.nvidia.com/config-sha256"


def refresh(namespace, release, run=subprocess.check_output):
    def kubectl(*args):
        return run(["kubectl", "-n", namespace, *args], text=True)

    deployments = json.loads(kubectl("get", "deployments", "-o", "json"))
    owned = []
    # Start every changed rollout before waiting, so that they run together.
    for deployment in deployments["items"]:
        metadata = deployment["metadata"]
        if metadata.get("annotations", {}).get("meta.helm.sh/release-name") != release:
            continue
        template = deployment["spec"]["template"]
        names = set()
        for volume in template["spec"].get("volumes", []):
            if "configMap" in volume:
                names.add(volume["configMap"]["name"])
            for source in volume.get("projected", {}).get("sources", []):
                if "configMap" in source:
                    names.add(source["configMap"]["name"])
        if not names:
            continue
        configs = {}
        for name in sorted(names):
            config = json.loads(kubectl("get", "configmap", name, "-o", "json"))
            configs[name] = {key: config.get(key, {}) for key in ("data", "binaryData")}
        digest = hashlib.sha256(json.dumps(configs, sort_keys=True).encode()).hexdigest()
        annotations = template.get("metadata", {}).get("annotations", {})
        target = "deployment/" + metadata["name"]
        labels = deployment["spec"]["selector"]["matchLabels"]
        selector = ",".join(key + "=" + value for key, value in sorted(labels.items()))
        if not selector:
            raise ValueError("configuration reload requires a deployment pod selector")
        if annotations.get(ANNOTATION) != digest:
            patch = {"spec": {"template": {"metadata": {"annotations": {ANNOTATION: digest}}}}}
            kubectl("patch", target, "--type=merge", "-p", json.dumps(patch))
        owned.append((target, selector))
    for target, selector in owned:
        # A prior run may have applied the patch but stopped before readiness.
        kubectl("rollout", "status", target, "--timeout=300s")
        pods = json.loads(kubectl("get", "pods", "-l", selector, "-o", "json"))
        for pod in pods["items"]:
            if pod["metadata"].get("deletionTimestamp"):
                timeout = pod["spec"].get("terminationGracePeriodSeconds", 30) + 60
                kubectl("wait", "--for=delete", "pod/" + pod["metadata"]["name"], f"--timeout={timeout}s")


if __name__ == "__main__":
    refresh(*sys.argv[1:])
