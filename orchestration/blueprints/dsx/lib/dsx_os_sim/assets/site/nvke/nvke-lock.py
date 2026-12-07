#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Read and check the NVKE node image lock (nvke-node-<arch>.lock.json).

  nvke-lock.py LOCK ARCH check      exit 0 when the lock is valid
  nvke-lock.py LOCK ARCH field KEY  print one value: tag, node-name, repository, commit, ref, variant,
                                    ubuntu-release, k8s-versions, cpus, guest-memory-mib, packer-version,
                                    packer-url, packer-sha256
  nvke-lock.py LOCK ARCH tools      print one line per bootstrap tool: name, url, sha256, install (tab-separated)
"""

from __future__ import annotations

import json
import re
import sys

SHA256 = re.compile(r"^[0-9a-f]{64}$")
COMMIT = re.compile(r"^[0-9a-f]{40}$")
HTTPS = re.compile(r"^https://[A-Za-z0-9._~:/?#@!$&'()*+,;=%-]+$")
NAME = re.compile(r"^[a-z][a-z0-9-]*$")
VERSION = re.compile(r"^v?[0-9]+\.[0-9]+\.[0-9]+$")
NODE_NAME = re.compile(r"^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$")
INSTALL = re.compile(r"^(binary|nerdctl-full|tar:[A-Za-z0-9._/-]+)$")


def fail(message: str) -> None:
    raise SystemExit(f"NVKE node image lock: {message}")


def load(path: str, arch: str) -> dict:
    try:
        with open(path, encoding="utf-8") as source:
            data = json.load(source)
    except (OSError, ValueError) as error:
        fail(f"cannot read {path}: {error}")
    if data.get("schema") != "dsx-site-nvke-node-image/v1":
        fail("unknown schema")
    if data.get("architecture") != arch:
        fail(f"architecture is not {arch}")
    if data.get("tag") != f"nvke/node-{arch}":
        fail(f"tag is not nvke/node-{arch}")
    if not NODE_NAME.match(str(data.get("nodeName", ""))):
        fail("invalid nodeName")
    source = data.get("source") or {}
    if not HTTPS.match(str(source.get("repository", ""))):
        fail("source repository must be an HTTPS URL")
    if not COMMIT.match(str(source.get("commit", ""))):
        fail("source commit must be a full 40-character commit SHA")
    if not re.match(r"^[A-Za-z0-9._/-]+$", str(source.get("ref", ""))):
        fail("invalid source ref")
    build = data.get("build") or {}
    if build.get("variant") != "non-fde":
        fail("only the non-fde variant is supported")
    if not re.match(r"^[0-9]+\.[0-9]+\.[0-9]+$", str(build.get("ubuntuRelease", ""))):
        fail("invalid ubuntuRelease")
    if not re.match(r"^v[0-9]+\.[0-9]+\.[0-9]+$", str(build.get("k8sVersions", ""))):
        fail("invalid k8sVersions")
    for key in ("cpus", "guestMemoryMiB"):
        if not isinstance(build.get(key), int) or isinstance(build.get(key), bool) or build[key] <= 0:
            fail(f"invalid build {key}")
    packer = data.get("packer") or {}
    if not VERSION.match(str(packer.get("version", ""))) or not HTTPS.match(str(packer.get("url", ""))):
        fail("invalid packer version or URL")
    if not SHA256.match(str(packer.get("sha256", ""))):
        fail("invalid packer sha256")
    tools = data.get("tools")
    if not isinstance(tools, list) or not tools:
        fail("tools must be a non-empty list")
    seen = set()
    for tool in tools:
        name = str(tool.get("name", ""))
        if not NAME.match(name) or name in seen:
            fail(f"invalid or duplicate tool name {name!r}")
        seen.add(name)
        if not VERSION.match(str(tool.get("version", ""))):
            fail(f"invalid {name} version")
        if not HTTPS.match(str(tool.get("url", ""))) or "\t" in tool["url"]:
            fail(f"invalid {name} URL")
        if not SHA256.match(str(tool.get("sha256", ""))):
            fail(f"invalid {name} sha256")
        install = str(tool.get("install", ""))
        if not INSTALL.match(install) or ".." in install:
            fail(f"invalid {name} install")
    return data


def main(argv: list[str]) -> None:
    if len(argv) < 4:
        fail(__doc__.strip())
    path, arch, command = argv[1:4]
    data = load(path, arch)
    if command == "check":
        return
    if command == "field" and len(argv) == 5:
        source, build, packer = data["source"], data["build"], data["packer"]
        fields = {
            "tag": data["tag"],
            "node-name": data["nodeName"],
            "repository": source["repository"],
            "commit": source["commit"],
            "ref": source["ref"],
            "variant": build["variant"],
            "ubuntu-release": build["ubuntuRelease"],
            "k8s-versions": build["k8sVersions"],
            "cpus": build["cpus"],
            "guest-memory-mib": build["guestMemoryMiB"],
            "packer-version": packer["version"],
            "packer-url": packer["url"],
            "packer-sha256": packer["sha256"],
        }
        if argv[4] not in fields:
            fail(f"unknown field {argv[4]}")
        print(fields[argv[4]])
        return
    if command == "tools":
        for tool in data["tools"]:
            print(tool["name"], tool["url"], tool["sha256"], tool["install"], sep="\t")
        return
    fail(f"unknown command {command}")


if __name__ == "__main__":
    main(sys.argv)
