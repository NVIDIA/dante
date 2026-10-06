#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publish native AMD64 NICo inputs without publishing a partial final manifest."""

import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import platform
import re
import shutil
import socket
import subprocess
import sys
import time
import urllib.request

import yaml


SCRIPT_DIR = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("docker_native_cache", SCRIPT_DIR / "docker-native-cache.py")
CACHE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CACHE)


def write_json(path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_suffix(path.suffix + ".tmp")
    temporary.write_text(json.dumps(data, indent=2) + "\n")
    temporary.replace(path)


def inventory(run_dir, workflow):
    config = yaml.safe_load((run_dir / "dante.yaml").read_text())
    if not workflow.startswith("images-publish") or workflow not in config.get("workflows", {}):
        raise ValueError("Select an existing images-publish workflow")
    original = config["workflows"][workflow]
    steps = []
    for entry in original:
        step = {"name": entry} if isinstance(entry, str) else copy.deepcopy(entry)
        if step.get("name") != "publish-dsx-images":
            raise ValueError("Native inventory may contain only publish-dsx-images tasks")
        step.setdefault("config", {})["inventory_only"] = True
        steps.append(step)
    config["workflows"][workflow] = steps
    config["tasks"]["publish-dsx-images"]["inventory_only"] = True
    (run_dir / "native-inventory.yaml").write_text(yaml.safe_dump(config, sort_keys=False))
    report = run_dir / "reports/native-inventory.json"
    subprocess.run([str(run_dir / "bin/publish"), "--workspace", str(run_dir), "--config",
                    "native-inventory.yaml", "--workflow", workflow, "--report", str(report)], check=True)
    aggregate = json.loads(report.read_text())
    if aggregate.get("failures") or not aggregate.get("planned"):
        raise RuntimeError("Native image inventory did not finish successfully")
    profiles = []
    for index, step in enumerate(steps, 1):
        profile_report = report if len(steps) == 1 else report.with_name(f"native-inventory-{index:02}.json")
        result = json.loads(profile_report.read_text())
        task = dict(config["tasks"]["publish-dsx-images"])
        task.update(step["config"])
        profile = select_profile(result, task)
        if profile and profile not in profiles:
            profiles.append(profile)
    return profiles


def select_profile(result, task):
    if result.get("failures") or not result.get("planned"):
        raise RuntimeError("Native profile inventory is incomplete")
    images = {item["key"]: item for item in result.get("images", []) if item.get("group") == "nico"}
    if "nico" not in images:
        return None
    # Native-only/ARM-only scopes do not require an AMD64 core seed.
    if task.get("nico_target", "images-all") != "images-all":
        return None
    source = images["nico"]["source"]
    # Go's Source struct currently has YAML tags but no JSON tags.
    revision = source.get("revision", source.get("Revision", ""))
    source_repository = source.get("repository", source.get("Repository", ""))
    if not source_repository:
        raise ValueError("Native inventory has no NICo source repository")
    if not re.fullmatch(r"[0-9a-f]{40}", revision):
        raise ValueError("Native publication requires immutable NICo source commit pins")
    tag = task.get("nico_tag") or revision
    if not CACHE.TAG.fullmatch(tag + "-amd64"):
        raise ValueError("NICo source tag cannot represent an AMD64 leaf")
    if task.get("staging_registry", CACHE.STAGING) != CACHE.STAGING:
        raise ValueError("Native publication requires the default loopback staging registry")
    selected = []
    for key, name in (("nico-buildcontainer-amd64", "nico-buildcontainer"),
                      ("nico-runtime-container-amd64", "nico-runtime-container"), ("nico", "nico")):
        image = images.get(key)
        if not image or image.get("source") != source:
            raise ValueError(f"Native profile lacks matching inventory entry {key}")
        if key != "nico" and image.get("platform") != "linux/amd64":
            raise ValueError("Base image inventory selected an unexpected architecture")
        reference = image["reference"]
        destination = reference + "-amd64" if key == "nico" else reference
        if not CACHE.TAG.fullmatch(destination.rsplit(":", 1)[1]):
            raise ValueError("Native destination tag is too long or invalid")
        selected.append({"key": key, "local_tag": f"{CACHE.STAGING}/{name}:{tag}-amd64",
                         "destination": destination, "final": reference if key == "nico" else ""})
    return {"repository": source_repository, "revision": revision, "tag": tag, "images": selected}


def resolve_existing(registry, image):
    # The final tag is usable only if both architectures are already present.
    # A single-platform final tag is a collision, never permission to overwrite.
    if image["final"]:
        final = registry.pin(image["final"], multi=True)
        if final:
            return final
    return registry.pin(image["destination"])


def validate_destinations(profiles, repository):
    if not re.fullmatch(r"nvcr\.io/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repository):
        raise ValueError("Native publication requires an NGC organization/team repository")
    for profile in profiles:
        for image in profile["images"]:
            suffix = image["destination"].removeprefix(repository + "/")
            if not image["destination"].startswith(repository + "/") or "/" in suffix:
                raise ValueError("Native destination overrides must stay in the selected repository")


def build_profile(source_dir, run_dir, profile, known, metadata, registry, real_docker):
    identity = profile["repository"] + "\n" + profile["tag"]
    checkout = run_dir / "build/native" / (profile["revision"] + "-" + hashlib.sha256(identity.encode()).hexdigest()[:8])
    checkout.parent.mkdir(parents=True, exist_ok=True)
    # Keep ancestry/tags for upstream VERSION=git-describe, but avoid fetching
    # historical source blobs. A shallow main checkout changes build metadata.
    subprocess.run(["git", "clone", "--filter=blob:none", "--no-checkout", profile["repository"], str(checkout)], check=True)
    subprocess.run(["git", "-C", str(checkout), "checkout", "--detach", profile["revision"]], check=True)
    subprocess.run(["git", "-C", str(checkout), "submodule", "update", "--init", "--recursive", "--depth", "1"], check=True)
    # Reuse Dante's pinned public-base authentication isolation verbatim.
    auth_helper = source_dir / "src/dante/pkg/dsx/nico_lab/assets/pxe/public-nvcr-auth.sh"
    if not auth_helper.is_file():
        raise ValueError("Publisher source lacks the public NVCR authentication helper")
    cache_path = run_dir / "build/native/cache.json"
    write_json(cache_path, dict(metadata, complete=True, images=known))
    wrapper_dir = run_dir / "build/native/docker-bin"
    wrapper_dir.mkdir(exist_ok=True)
    wrapper = wrapper_dir / "docker"
    if not wrapper.exists():
        shutil.copyfile(SCRIPT_DIR / "docker-native-cache.py", wrapper)
        wrapper.chmod(0o700)
    environment = dict(os.environ, DSX_REAL_DOCKER=real_docker, DSX_NATIVE_IMAGES=str(cache_path),
                       DSX_NATIVE_AUTHFILE=registry.authfile,
                       PATH=str(wrapper_dir) + os.pathsep + os.environ["PATH"])
    have = {item["local_tag"] for item in known}
    core = next(item for item in profile["images"] if item["key"] == "nico")
    target = "images-base" if core["local_tag"] in have else "images-core"
    subprocess.run(["bash", "-c", 'source "$1"; shift; dante_nico_with_public_nvcr_auth 127.0.0.1:5000 "$@"',
                    "native-build", str(auth_helper), "make", target, "NICO_ARCHES=amd64",
                    "IMAGE_ARCHES=amd64", "IMAGE_REGISTRY=" + CACHE.STAGING,
                    "IMAGE_TAG=" + profile["tag"]], cwd=checkout, env=environment, check=True)


def mapping(image, source, revision):
    return {"local_tag": image["local_tag"], "source": source, "platform": "linux/amd64",
            "key": image["key"], "source_revision": revision}


def start_registry(real_docker, name):
    with socket.socket() as probe:
        if probe.connect_ex(("127.0.0.1", 5000)) == 0:
            raise RuntimeError("Native staging registry port 5000 is already occupied")
    subprocess.run([real_docker, "run", "--detach", "--rm", "--name", name,
                    "--publish", "127.0.0.1:5000:5000", "registry:2"], check=True)


def wait_registry():
    for _ in range(60):
        try:
            with urllib.request.urlopen("http://127.0.0.1:5000/v2/", timeout=1) as response:
                if response.status == 200:
                    return
        except OSError:
            pass
        time.sleep(0.5)
    raise RuntimeError("Native staging registry did not become ready")


def main(source_dir, run_dir, repository, workflow):
    if platform.system() != "Linux" or platform.machine() not in ("x86_64", "amd64"):
        raise RuntimeError("Native image preparation requires a Linux AMD64 runner")
    source_dir, run_dir = Path(source_dir).resolve(), Path(run_dir).resolve()
    report = run_dir / "reports/native-images.json"
    metadata = {"version": 1, "complete": False, "workflow": workflow, "repository": repository,
                "bundle_tag": os.environ.get("DSX_BUNDLE_TAG", ""),
                "publisher_commit": subprocess.check_output(["git", "-C", str(source_dir), "rev-parse", "HEAD"],
                                                            text=True).strip(), "images": []}
    write_json(report, metadata)
    registry_name = "dante-native-" + hashlib.sha256(str(run_dir).encode()).hexdigest()[:16]
    real_docker = os.environ.get("DSX_REAL_DOCKER") or shutil.which("docker")
    started = False
    try:
        profiles = inventory(run_dir, workflow)
        validate_destinations(profiles, repository)
        registry = CACHE.Registry(Path(os.environ["DOCKER_CONFIG"]) / "config.json")
        for profile in profiles:
            known, missing = [], []
            for image in profile["images"]:
                existing = resolve_existing(registry, image)
                if existing:
                    known.append(mapping(image, existing, profile["revision"]))
                else:
                    missing.append(image)
            if missing:
                if not started:
                    start_registry(real_docker, registry_name)
                    started = True
                    wait_registry()
                build_profile(source_dir, run_dir, profile, known, metadata, registry, real_docker)
                for image in missing:
                    # A completed final manifest may appear while this native
                    # build runs; retain it instead of adding an auxiliary tag.
                    existing = resolve_existing(registry, image)
                    source = existing or registry.publish_missing(image["local_tag"], image["destination"])
                    known.append(mapping(image, source, profile["revision"]))
            metadata["images"].extend(known)
            write_json(report, metadata)
        metadata["complete"] = True
        write_json(report, metadata)
        CACHE.load_metadata(report, metadata["publisher_commit"], workflow, repository, metadata["bundle_tag"])
    except Exception as error:
        metadata["complete"] = False
        metadata["error"] = str(error)
        write_json(report, metadata)
        raise
    finally:
        if started:
            subprocess.run([real_docker, "rm", "--force", registry_name], check=False)


if __name__ == "__main__":
    try:
        if len(sys.argv) != 5:
            raise ValueError("Usage: native-images.py SOURCE_DIR RUN_DIR REPOSITORY WORKFLOW")
        main(*sys.argv[1:])
    except (ValueError, RuntimeError, KeyError, OSError, subprocess.CalledProcessError) as error:
        print(f"Native image preparation: {error}", file=sys.stderr)
        sys.exit(1)
