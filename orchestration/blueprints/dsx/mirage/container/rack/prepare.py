#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build and import the four workshop role images on the ARM64 build host."""
import fcntl
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import sys
import tarfile
import tempfile
from urllib.error import HTTPError
from urllib.request import Request, urlopen

from build import RUST_BMC_ROLES, build, digest, output
from import_image import install

ROOT = Path(__file__).resolve().parent
BUILDX = ["docker", "buildx", "build", "--platform", "linux/arm64"]
MEDIA = ", ".join(["application/vnd.oci.image.index.v1+json", "application/vnd.oci.image.manifest.v1+json",
                   "application/vnd.docker.distribution.manifest.list.v2+json", "application/vnd.docker.distribution.manifest.v2+json"])


def manifest(repository, version, insecure):
    host, name = repository.split("/", 1)
    url = f"{'http' if insecure else 'https'}://{host}/v2/{name}/manifests/{version}"
    try:
        with urlopen(Request(url, method="HEAD", headers={"Accept": MEDIA}), timeout=20) as response:
            value = response.headers.get("Docker-Content-Digest", "")
    except HTTPError as err:
        if err.code == 404:
            return None
        raise
    if not re.fullmatch("sha256:[0-9a-f]{64}", value) or (version.startswith("sha256:") and version != value):
        raise ValueError("unexpected OCI digest for " + repository)
    return repository + "@" + value


def bmc_parent(config, work):
    insecure = config["registry_insecure"]
    if ref := config.get("bmc_image"):
        if manifest(*ref.split("@"), insecure) != ref:
            raise ValueError("selected Rust BMC parent is unavailable: " + ref)
        return ref
    repo = config["registry"] + "/bmc-mock"
    rev = config["revision"]
    ref = manifest(repo, rev, insecure)
    if ref:
        return ref
    # Use the selected commit even when the checkout has unrelated local edits.
    archive = work / "infra.tar"
    subprocess.run(["git", "-C", config["source_path"], "archive", "-o", str(archive), rev], check=True)
    with archive.open("rb") as source:
        subprocess.run([*BUILDX, "-f", "crates/bmc-mock/Dockerfile", "--build-arg", "VERSION=0.1.0",
                        "--build-arg", "CI_COMMIT_SHORT_SHA=" + rev, "-t", repo + ":" + rev,
                        "--push", "-"], stdin=source, check=True)
    ref = manifest(repo, rev, insecure)
    if not ref:
        raise ValueError("Rust BMC parent missing after publication")
    return ref


def inventory_bmc(config, work):
    stock = bmc_parent(config, work)
    adapter = ROOT / "bmc-mock"
    patches = [adapter / "inventory.patch", adapter / "pki.patch", adapter / "power.patch",
               adapter / "installed-bfb.patch"]
    if config.get("build_power_shelf"):
        patches.append(adapter / "power-shelf.patch")
    modules = [adapter / "mirage_inventory.rs", adapter / "mirage_pki.rs"]
    recipe = digest(*patches, *modules)
    tag = hashlib.sha256((stock + config["revision"] + recipe).encode()).hexdigest()
    repo = config["registry"] + "/mirage-bmc-mock"
    insecure = config["registry_insecure"]
    if ref := manifest(repo, tag, insecure):
        return ref
    source = work / "bmc-source"
    source.mkdir()
    archive = work / "infra.tar"
    if not archive.exists():
        subprocess.run(["git", "-C", config["source_path"], "archive", "-o", str(archive), config["revision"]], check=True)
    subprocess.run(["tar", "-xf", str(archive), "-C", str(source)], check=True)
    for patch in patches:
        subprocess.run(["git", "apply", str(patch)], cwd=source, check=True)
    for module in modules:
        (source / "crates/bmc-mock/src" / module.name).write_bytes(module.read_bytes())
    subprocess.run([*BUILDX, "-f", str(source / "crates/bmc-mock/Dockerfile"),
                    "--build-arg", "RUNTIME_IMAGE=" + stock, "--build-arg", "VERSION=0.1.0",
                    "--build-arg", "CI_COMMIT_SHORT_SHA=" + config["revision"],
                    "--label", "io.mirage.bmc.inventory-binding=" + recipe,
                    "-t", repo + ":" + tag, "--push", str(source)], check=True)
    ref = manifest(repo, tag, insecure)
    if not ref:
        raise ValueError("inventory-enabled Rust BMC parent missing after publication")
    return ref


def switch_nvos(config, work):
    assets = ROOT / "nvlink-switch-tray"
    revision = config["nvos_revision"]
    builder = config["nvos_builder_image"]
    source = ["git", "-C", config["nvos_source_path"]]
    if subprocess.check_output([*source, "rev-parse", revision + "^{commit}"], text=True).strip() != revision:
        raise ValueError("the pinned InfraSim NVOS source is unavailable")
    repo = config["registry"] + "/mirage-nvos"
    archive_sha = config.get("nvos_archive_sha256") or ""
    recipe = ("Dockerfile", "mirage-nvos.rs", "nmxc-hello.patch")
    tag = hashlib.sha256((revision + builder + archive_sha + digest(*(assets / name for name in recipe))).encode()).hexdigest()
    insecure = config["registry_insecure"]
    if ref := manifest(repo, tag, insecure):
        return ref
    if archive_sha:
        archive = Path.home() / ".cache/dsx/mirage-rack" / ("nvos-" + archive_sha + ".tar")
        if digest(archive) != archive_sha:
            raise ValueError("staged NVOS image archive differs from its SHA-256")
        with tarfile.open(archive) as saved:
            entry, = json.load(saved.extractfile("manifest.json"))
            loaded, = entry["RepoTags"]
        if not re.fullmatch(r"[a-z0-9][a-z0-9._/-]*:[\w.-]+", loaded):
            raise ValueError("unexpected NVOS image tag in the archive")
        subprocess.run(["docker", "image", "load", "--input", str(archive)], check=True)
        if output("docker", "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", loaded) != "linux/arm64":
            raise ValueError("NVOS image archive must contain a Linux ARM64 image")
        subprocess.run(["docker", "image", "tag", loaded, repo + ":" + tag], check=True)
        subprocess.run(["docker", "image", "push", repo + ":" + tag], check=True)
    else:
        context = work / "nvos-build"
        tree = context / "source"
        tree.mkdir(parents=True)
        archive = work / "nvos.tar"
        subprocess.run([*source, "archive", "-o", str(archive), revision], check=True)
        subprocess.run(["tar", "-xf", str(archive), "-C", str(tree)], check=True)
        for name in recipe:
            (context / name).write_bytes((assets / name).read_bytes())
        subprocess.run([*BUILDX, "--build-arg", "NVOS_BUILDER_IMAGE=" + builder,
                        "-t", repo + ":" + tag, "--push", str(context)], check=True)
    ref = manifest(repo, tag, insecure)
    if not ref:
        raise ValueError("tray-local NVOS image missing after publication")
    return ref


def scout_input(config, cache, work, recipe):
    rev = config["revision"]
    parent = Path(config.get("scout_input") or cache / ("scout-" + rev + "-" + recipe))
    if not parent.exists() and not config.get("scout_input"):
        package = work / "package"
        subprocess.run([*BUILDX, "-f", str(ROOT / "host-os/Dockerfile.scout-package"),
                        "--build-arg", "NICO_REVISION=" + rev, "--output", "type=local,dest=" + str(package),
                        str(ROOT / "host-os")], check=True)
        if (package / "nico-revision").read_text().strip() != rev:
            raise ValueError("unexpected Scout package revision")
        deb = package / "forge-scout.deb"
        dest = work / "discovery"
        subprocess.run([sys.executable, str(ROOT / "host-os/build_rootfs.py"), "--package", str(deb),
                        "--package-sha256", digest(deb), "--nico-revision", rev, "--output", str(dest)], check=True)
        dest.rename(parent)
    receipt = json.loads((parent / "receipt.json").read_bytes())
    if (receipt["nicoRevision"] != rev or receipt["architecture"] != "aarch64" or
            receipt["role"] != "host-os-discovery" or digest(parent / "scout.squashfs") != receipt["squashfsSHA256"]):
        raise ValueError("Scout discovery input differs from the selected revision or digest")
    return parent, receipt["squashfsSHA256"]


def host_image(parent, destination, repo, tag, work):
    args = [*BUILDX, "-f", str(ROOT / "host-os/Dockerfile.incus"), "--build-context", "scout-input=" + str(parent)]
    meta = work / "host-push.json"
    subprocess.run([*args, "--target", "host-os", "-t", repo + ":" + tag, "--push",
                    "--metadata-file", str(meta), str(ROOT / "host-os")], check=True)
    image = repo + "@" + json.loads(meta.read_bytes())["containerimage.digest"]
    subprocess.run([*args, "--target", "incus-image", "--output", "type=local,dest=" + str(destination),
                    str(ROOT / "host-os")], check=True)
    receipt = destination / "receipt.json"
    data = json.loads(receipt.read_bytes())
    data["publishedImage"] = image
    receipt.write_text(json.dumps(data) + "\n")


def prepare(config):
    if platform.machine() != "aarch64":
        raise ValueError("Mirage rack images require the selected ARM64 build host")
    os.environ["BUILDX_BUILDER"] = config["builder"]
    rev = config["revision"]
    source = ["git", "-C", config["source_path"]]
    if subprocess.check_output([*source, "rev-parse", rev + "^{commit}"], text=True).strip() != rev:
        raise ValueError("pinned infra-controller source unavailable")
    created = int(subprocess.check_output([*source, "show", "-s", "--format=%ct", rev]))
    cache = Path.home() / ".cache/dsx/mirage-rack"
    cache.mkdir(mode=0o700, parents=True, exist_ok=True)
    # Embedded recipes and immutable parents identify a build. Keep completed
    # roles on failure so a retry only repeats the unfinished work.
    checksum = hashlib.sha256()
    for p in sorted(ROOT.rglob("*")):
        if p.is_file() and "__pycache__" not in p.parts and p.suffix != ".pyc":
            checksum.update(str(p.relative_to(ROOT)).encode() + b"\0" + bytes.fromhex(digest(p)))
    recipe = checksum.hexdigest()
    results = {}
    with (cache / ".lock").open("a") as lock, tempfile.TemporaryDirectory(dir=cache) as temp:
        fcntl.flock(lock, fcntl.LOCK_EX)
        work = Path(temp)
        bmc = inventory_bmc(config, work)
        roles = [] if config.get("device_images_only") else ["host-bmc", "dpu-bmc", "dpu-os", "host-os", "tenant-os"]
        if config.get("build_power_shelf"):
            roles.append("power-shelf")
        nvos = None
        if config.get("build_switch_tray"):
            nvos = switch_nvos(config, work)
            roles.append("nvlink-switch-tray")
        for role in roles:
            parent = bmc if role in RUST_BMC_ROLES else ""
            if role == "dpu-os":
                parent = config.get("worker_image") or ""
            if role == "host-os":
                scout, parent = scout_input(config, cache, work, recipe)
            repo = config["registry"] + "/mirage-" + role
            role_nvos = nvos if role == "nvlink-switch-tray" else None
            tag = hashlib.sha256(json.dumps([repo, rev, parent, recipe, role_nvos]).encode()).hexdigest()
            target = cache / tag
            cached = None
            if target.exists():
                prior = json.loads((target / "receipt.json").read_bytes())["publishedImage"]
                name, sep, version = prior.partition("@")
                if name != repo or not sep or not re.fullmatch("sha256:[0-9a-f]{64}", version):
                    raise ValueError("retained role receipt identifies a different image")
                cached = manifest(repo, version, config["registry_insecure"])
            if not cached:
                staged = work / role
                if role == "host-os":
                    host_image(scout, staged, repo, tag, work)
                else:
                    build(role, staged, parent if role in RUST_BMC_ROLES else None, repo + ":" + tag,
                          recipe_revision=recipe, created=created, worker_image=parent if role == "dpu-os" else None,
                          nvos_image=role_nvos)
                if target.exists():
                    target.rename(work / ("previous-" + role))
                staged.rename(target)
            receipt = json.loads((target / "receipt.json").read_bytes())
            ref = receipt["publishedImage"]
            if not ref.startswith(repo + "@sha256:") or (cached or manifest(
                    repo, ref.split("@")[1], config["registry_insecure"])) != ref:
                raise ValueError("published role image unavailable: " + ref)
            fingerprint = receipt["fingerprint"]
            # The Mirage project shares images with the default project.
            install(target, "default", role, fingerprint, sudo=True)
            results[role] = {"image": ref, "fingerprint": fingerprint}
    return results


if __name__ == "__main__":
    print("MIRAGE_RACK_IMAGES " + json.dumps(prepare(json.load(sys.stdin))))
