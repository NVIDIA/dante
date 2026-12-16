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


def runtime_image(config, cache, work):
    source_hash = config["runtime_source_sha256"]
    repository = config["registry"] + "/devlab"
    insecure = config["registry_insecure"]
    tag = "source-" + source_hash
    receipt_path = cache / (tag + ".json")
    if receipt_path.is_file():
        receipt = json.loads(receipt_path.read_bytes())
        if receipt["source"] == source_hash and receipt["repository"] == repository:
            pinned = receipt["digest"]
            if not re.fullmatch("sha256:[0-9a-f]{64}", pinned):
                raise ValueError("invalid Devlab runtime publication receipt")
            if ref := manifest(repository, pinned, insecure):
                return ref
    archive = cache / ("runtime-" + source_hash + ".tar")
    if digest(archive) != source_hash:
        raise ValueError("Devlab runtime source archive checksum mismatch")
    metadata = work / "runtime-build.json"
    with archive.open("rb") as source:
        subprocess.run([*BUILDX, "--pull", "--no-cache", "--target", "devlab",
                        "--file", "container/Dockerfile.dsx", "--tag", repository + ":" + tag,
                        "--push", "--metadata-file", str(metadata), "-"], stdin=source, check=True)
    published = json.loads(metadata.read_bytes())["containerimage.digest"]
    if not re.fullmatch("sha256:[0-9a-f]{64}", published):
        raise ValueError("missing Devlab runtime image digest")
    ref = manifest(repository, published, insecure)
    if not ref:
        raise ValueError("Devlab runtime image is unavailable after publication")
    pending = work / "runtime-receipt.json"
    pending.write_text(json.dumps({"source": source_hash, "repository": repository, "digest": published}))
    pending.replace(receipt_path)
    return ref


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
               adapter / "installed-bfb.patch", adapter / "nvlink-topology.patch"]
    if config.get("build_power_shelf"):
        patches.append(adapter / "power-shelf.patch")
    modules = [adapter / "devlab_inventory.rs", adapter / "devlab_pki.rs"]
    recipe = digest(*patches, *modules)
    tag = hashlib.sha256((stock + config["revision"] + recipe).encode()).hexdigest()
    repo = config["registry"] + "/devlab-bmc-mock"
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
                    "--label", "io.devlab.bmc.inventory-binding=" + recipe,
                    "-t", repo + ":" + tag, "--push", str(source)], check=True)
    ref = manifest(repo, tag, insecure)
    if not ref:
        raise ValueError("inventory-enabled Rust BMC parent missing after publication")
    return ref


def switch_nvos(config, work, cache):
    assets = ROOT / "nvlink-switch-tray"
    revision = config["revision"]
    builder = config.get("nvos_builder_image")
    repo = config["registry"] + "/devlab-nvos"
    archive_sha = config.get("nvos_archive_sha256") or ""
    recipe = ("Dockerfile", "devlab-nvos.rs", "infra-controller.patch",
              *(str(p.relative_to(assets)) for p in sorted((assets / "control").glob("*.go"))))
    tag = hashlib.sha256((revision + (builder or "") + archive_sha +
                          digest(*(assets / name for name in recipe))).encode()).hexdigest()
    insecure = config["registry_insecure"]
    if ref := manifest(repo, tag, insecure):
        return ref
    if archive_sha:
        archive = cache / ("nvos-" + archive_sha + ".tar")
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
        archive = work / "infra.tar"
        if not archive.exists():
            subprocess.run(["git", "-C", config["source_path"], "archive", "-o", str(archive), revision], check=True)
        subprocess.run(["tar", "-xf", str(archive), "-C", str(tree)], check=True)
        for name in recipe:
            (context / name).parent.mkdir(parents=True, exist_ok=True)
            (context / name).write_bytes((assets / name).read_bytes())
        builder_args = ["--build-arg", "NVOS_BUILDER_IMAGE=" + builder] if builder else []
        subprocess.run([*BUILDX, *builder_args, "-t", repo + ":" + tag, "--push", str(context)], check=True)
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
        raise ValueError("Devlab rack images require the selected ARM64 build host")
    os.environ["BUILDX_BUILDER"] = config["builder"]
    rev = config["revision"]
    source = ["git", "-C", config["source_path"]]
    if subprocess.check_output([*source, "rev-parse", rev + "^{commit}"], text=True).strip() != rev:
        raise ValueError("pinned infra-controller source unavailable")
    created = int(subprocess.check_output([*source, "show", "-s", "--format=%ct", rev]))
    cache = Path.home() / ".cache/dsx/devlab-builders" / config["builder"]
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
        if config.get("runtime_source_sha256"):
            config["worker_image"] = runtime_image(config, cache, work)
        bmc = inventory_bmc(config, work)
        roles = [] if config.get("device_images_only") else ["host-bmc", "dpu-bmc", "dpu-os", "host-os", "tenant-os"]
        if config.get("build_power_shelf"):
            roles.append("power-shelf")
        nvos = None
        if config.get("build_switch_tray"):
            nvos = switch_nvos(config, work, cache)
            roles.append("nvlink-switch-tray")
        for role in roles:
            parent = bmc if role in RUST_BMC_ROLES else ""
            if role == "dpu-os":
                parent = config.get("worker_image") or ""
            if role == "host-os":
                scout, parent = scout_input(config, cache, work, recipe)
            repo = config["registry"] + "/devlab-" + role
            role_nvos = nvos if role == "nvlink-switch-tray" else None
            inputs = [repo, rev, parent, recipe, role_nvos]
            os_image = config.get("bmc_os_image") if role in RUST_BMC_ROLES else None
            if os_image:
                inputs.append(os_image)
            tag = hashlib.sha256(json.dumps(inputs).encode()).hexdigest()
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
                          nvos_image=role_nvos, bmc_os_image=os_image)
                if target.exists():
                    if (target / "owned-import").is_file():
                        prior_fp = (target / "owned-import").read_text()
                        (cache / ("import-" + prior_fp)).write_text(role)
                    target.rename(work / ("previous-" + role))
                staged.rename(target)
            receipt = json.loads((target / "receipt.json").read_bytes())
            ref = receipt["publishedImage"]
            if not ref.startswith(repo + "@sha256:") or (cached or manifest(
                    repo, ref.split("@")[1], config["registry_insecure"])) != ref:
                raise ValueError("published role image unavailable: " + ref)
            fingerprint = receipt["fingerprint"]
            # The Devlab project shares images with the default project.
            install(target, "default", role, fingerprint, sudo=True, track_import=True)
            results[role] = {"image": ref, "fingerprint": fingerprint}
        if config.get("runtime_source_sha256"):
            print("DEVLAB_RUNTIME_IMAGE " + config["worker_image"])
    return results


if __name__ == "__main__":
    print("DEVLAB_RACK_IMAGES " + json.dumps(prepare(json.load(sys.stdin))))
