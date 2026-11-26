#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Append the route credential only to the selected DH controller manifest."""
import sys
import yaml


def render(documents, secret, image):
    selected = []
    for item in documents:
        if not isinstance(item, dict) or item.get("kind") != "Deployment":
            continue
        metadata = item.get("metadata", {})
        # This renderer is invoked only by the inventory release with
        # --namespace launchlayer-dh. Helm supplies that namespace when the
        # selected chart leaves metadata.namespace implicit.
        if metadata.get("namespace", "launchlayer-dh") != "launchlayer-dh" or metadata.get("labels", {}).get("app.kubernetes.io/instance") != "inventory":
            continue
        pod = item.get("spec", {}).get("template", {}).get("spec", {})
        if any(c.get("name") == "tenant-route" and c.get("image") == image for c in pod.get("initContainers", [])):
            selected.append(pod)
    if len(selected) != 1:
        raise ValueError("expected exactly one DH tenant-route controller")
    pulls = selected[0].setdefault("imagePullSecrets", [])
    if not isinstance(pulls, list) or any(not isinstance(v, dict) or not isinstance(v.get("name"), str) for v in pulls):
        raise ValueError("invalid controller image pull secrets")
    if not any(v["name"] == secret for v in pulls):
        pulls.append({"name": secret})
    return documents


if __name__ == "__main__":
    try:
        # Helm templates can leave empty documents between separators. PyYAML
        # emits those as "--- null", which Kubernetes' YAML stream reader
        # rejects. Empty documents contain no resource to preserve.
        documents = [item for item in yaml.safe_load_all(sys.stdin) if item is not None]
        yaml.safe_dump_all(render(documents, sys.argv[1], sys.argv[2]), sys.stdout, sort_keys=False)
    except Exception:
        # The Helm stream can contain Secrets: never echo it or parser errors.
        raise SystemExit("cannot attach the selected route pull secret to the DH controller")
