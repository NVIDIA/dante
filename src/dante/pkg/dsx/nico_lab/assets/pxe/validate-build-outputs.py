#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Remove only verified upstream build outputs from the source checkout guard.

This validator does not modify the checkout, submodule, index, or build outputs.
Unknown state stays in porcelain output and therefore fails the caller's guard.
"""

from pathlib import Path
import stat
import subprocess
import sys

root = Path(sys.argv[1]).resolve()
status_lines = sys.argv[2].splitlines()


def git(directory, *args):
    return subprocess.check_output(
        ["git", "-C", str(directory), *args], stderr=subprocess.DEVNULL
    )


def regular_path(relative, directory=False):
    current = root
    for component in Path(relative).parts:
        current /= component
        if current.is_symlink():
            return False
    return current.is_dir() if directory else current.is_file()


def known_runner_output():
    relative = "crates/machine-validation/images/machine-validation-runner.tar"
    # The official target always regenerates this archive with docker save.
    makefile = git(root, "show", "HEAD:Makefile")
    return (
        b"docker save --output " + relative.encode() + b" machine-validation-runner:"
        in makefile
        and regular_path(relative)
    )


def known_loader_output(architecture):
    relative = f"pxe/mkosi.profiles/scout-loader-{architecture}/mkosi.extra/opt"
    helper = "forge/forge-scout-network.sh"
    if not regular_path(relative, directory=True):
        return False
    paths = list((root / relative).rglob("*"))
    if any(path.is_symlink() for path in paths):
        return False
    entries = sorted(str(path.relative_to(root / relative)) for path in paths)
    return entries == ["forge", helper] and regular_path(relative + "/" + helper) and (root / relative / helper).read_bytes() == git(
        root, "show", "HEAD:pxe/common_files/forge-scout-network.sh"
    )


def known_mkosi_patch():
    if not regular_path("pxe/mkosi", directory=True):
        return False
    submodule = root / "pxe/mkosi"
    tree = git(root, "ls-tree", "HEAD", "--", "pxe/mkosi").split()
    if len(tree) != 4 or tree[:2] != [b"160000", b"commit"]:
        return False
    if git(submodule, "rev-parse", "HEAD").strip() != tree[2]:
        return False
    if git(root, "diff", "--cached", "--", "pxe/mkosi"):
        return False

    # Match the exact selected file and byte transformation in the pinned
    # source's mkosi-remove-zypper-from-debian-tools task, including its fallback.
    makefile = git(root, "show", "HEAD:pxe/Makefile.toml")
    if b"[tasks.mkosi-remove-zypper-from-debian-tools]" not in makefile:
        return False
    for variant in ("10-debian-kali-ubuntu", "10-debian-ubuntu"):
        relative = f"mkosi/resources/mkosi-tools/mkosi.conf.d/{variant}/mkosi.conf"
        try:
            original = git(submodule, "show", "HEAD:" + relative)
        except subprocess.CalledProcessError:
            continue
        if b"sed -i '/zypper/d' ${REPO_ROOT}/pxe/mkosi/" + relative.encode() not in makefile:
            return False
        if git(submodule, "status", "--porcelain", "--untracked-files=all") != (
            " M " + relative + "\n"
        ).encode():
            return False
        if not regular_path("pxe/mkosi/" + relative):
            return False
        original_mode = git(submodule, "ls-tree", "HEAD", "--", relative).split()[0]
        executable = bool((submodule / relative).stat().st_mode & stat.S_IXUSR)
        if executable != (original_mode == b"100755"):
            return False
        expected = b"".join(line for line in original.splitlines(keepends=True) if b"zypper" not in line)
        return expected != original and (submodule / relative).read_bytes() == expected
    return False


for line in status_lines:
    allowed = False
    try:
        if line == " M pxe/mkosi":
            allowed = known_mkosi_patch()
        elif line == "?? crates/machine-validation/images/machine-validation-runner.tar":
            allowed = known_runner_output()
        else:
            for architecture in ("aarch64", "x86_64"):
                if line == f"?? pxe/mkosi.profiles/scout-loader-{architecture}/mkosi.extra/opt/":
                    allowed = known_loader_output(architecture)
                    break
    except (OSError, subprocess.CalledProcessError, IndexError):
        allowed = False
    if not allowed:
        print(line)
