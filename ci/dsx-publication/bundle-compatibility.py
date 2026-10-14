#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reject source changes that invalidate inherited VM bundle components."""

import json
from pathlib import PurePosixPath
import re
import subprocess


NICO_VM = "src/dante/pkg/dsx/nico_vm/"
NICO_DPF = "src/dante/pkg/dsx/nico_dpf/"
REFERENCE = NICO_VM + "assets/reference/"
MANIFEST = REFERENCE + "manifest.json"

# Explicit VM disk selections bypass recipe execution and cache-key calculation.
# Keep their recipes and deployment contract unchanged while inheriting them.
NICO_PATHS = (
    NICO_VM, NICO_DPF,
    "src/dante/tasks/dsx/build_nico_vm_images/",
    "src/dante/tasks/dsx/build_nico_vm_runtime/",
    "src/dante/tasks/dsx/publish_nico_vm_images/",
    "src/dante/pkg/dsx/imagecache/types/",
    "src/vm/internal/imageartifact/", "src/vm/internal/buildinput/",
    "src/vm/internal/domain/image.go",
    "src/vm/internal/image/cache.go", "src/vm/internal/image/build.go",
    "src/vm/internal/image/transfer.go",
)

# These are the prepared snapshot inputs used by build-vmctl.sh and
# build-blank-disks.py. Other NICo recipes may change when only nico is selected.
SNAPSHOT_PATHS = (
    "go.mod", "go.sum", "internal/", "pkg/", "devices/",
    "examples/nico-local-dpf/src/", "examples/nico-local-dpf/host/",
    "examples/nico-local-dpf/dpu-target/", "library/dpu/shims/",
    "library/bmc/shims/", "library/nico/lab/cmd/",
)
VMCTL_PATHS = (
    "src/vm/", "ci/vmctl-artifacts/",
    NICO_VM + "assets/nico-local/blank-host/",
    NICO_VM + "assets/nico-local/dpu-target/",
    NICO_DPF + "assets/host/", NICO_DPF + "assets/dpu-target/",
    *(NICO_VM + "assets/adapter/" + name for name in (
        "helper-cache.sh", "configure-helpers.py", "configure-vm-cache.py",
        "bmc-completion.go.txt", "firmware-completion.go.txt",
        "nico-local-firmware-ack.service")),
)


def matches(path, patterns):
    return any(path.startswith(pattern) if pattern.endswith("/") else path == pattern
               for pattern in patterns)


def production(path):
    """Tests and prose do not establish the supported runtime contract."""
    parsed = PurePosixPath(path)
    name = parsed.name.removesuffix(".txt")
    return not (
        any(part in {"docs", "tests", "testdata", "__pycache__"} for part in parsed.parts)
        or name.endswith(("_test.go", "_test.py", ".md", ".rst"))
        or name.startswith("test_")
        or name in {"README", "CHANGELOG", "CONTRIBUTING"}
    )


def git(source, *arguments):
    result = subprocess.run(["git", "-C", str(source), *arguments],
                            capture_output=True, check=False, timeout=30)
    if result.returncode:
        raise ValueError("Cannot inspect source history for bundle compatibility: "
                         + result.stderr.decode(errors="replace").strip())
    return result.stdout


def snapshot_inputs(source, revision):
    """Ignore snapshot metadata churn, but retain consumed file identities.

    The snapshot manifest can change solely for an unrelated NICo recipe. Its
    relevant entries still bind helper/device source bytes and storage paths.
    """
    if not git(source, "ls-tree", revision, "--", MANIFEST):
        return None
    try:
        manifest = json.loads(git(source, "show", revision + ":" + MANIFEST))
        result = {}
        for entry in manifest["files"]:
            path = entry["path"]
            if not isinstance(path, str) or path in result:
                raise ValueError("duplicate or invalid source path")
            if production(path) and matches(path, SNAPSHOT_PATHS):
                result[path] = (entry["storage"], entry["sha256"])
        return result
    except (KeyError, TypeError, ValueError) as error:
        raise ValueError("Cannot validate inherited vmctl snapshot inputs at " + revision) from error


def vmctl_input(path):
    if matches(path, VMCTL_PATHS):
        return True
    if path.startswith(REFERENCE):
        return matches(path[len(REFERENCE):].removesuffix(".txt"), SNAPSHOT_PATHS)
    return False


def validate(source, base, selected):
    """Check the current source against the immediate base's verified source.

    A previous partial bundle passed this same gate before becoming complete,
    so unchanged inherited inputs remain valid through a chain of partials.
    This checks input compatibility, not the correctness of new implementation
    changes within a component explicitly selected for rebuilding.
    """
    for key in ("build_vm_images", "build_vmctl"):
        if type(selected.get(key)) is not bool:
            raise ValueError("Bundle compatibility requires a boolean " + key + " selection")
    if selected["build_vm_images"] and selected["build_vmctl"]:
        return
    publisher = base.get("publisher_commit", "")
    if not isinstance(publisher, str) or not re.fullmatch(r"[0-9a-f]{40}", publisher):
        raise ValueError("Base bundle has no exact publisher commit for compatibility checks")
    available = subprocess.run(["git", "-C", str(source), "cat-file", "-e", publisher + "^{commit}"],
                               capture_output=True, check=False, timeout=30)
    if available.returncode:
        raise ValueError("Base bundle publisher commit " + publisher
                         + " is unavailable locally; fetch the full source history before publishing")
    head = git(source, "rev-parse", "HEAD").decode().strip()
    if publisher == head:
        return
    changed = [path.decode(errors="surrogateescape") for path in
               git(source, "diff", "--name-only", "--no-renames", "-z", publisher, head, "--").split(b"\0")
               if path]
    protected = [path for path in changed if production(path)]
    blocked = {}
    if not selected["build_vm_images"]:
        blocked["nico"] = [path for path in protected if matches(path, NICO_PATHS)]
    if not selected["build_vmctl"]:
        blocked["vmctl"] = [path for path in protected if vmctl_input(path)]
        if MANIFEST in changed and snapshot_inputs(source, publisher) != snapshot_inputs(source, head):
            blocked["vmctl"].append(MANIFEST)
    blocked = {scope: sorted(set(paths)) for scope, paths in blocked.items() if paths}
    if blocked:
        details = "; ".join(scope + ": " + ", ".join(paths[:3])
                            + (f" (+{len(paths) - 3} more)" if len(paths) > 3 else "")
                            for scope, paths in blocked.items())
        raise ValueError("Source changes invalidate inherited bundle components; select "
                         + ",".join(blocked) + " (or all) to rebuild them. Changed inputs: " + details)
