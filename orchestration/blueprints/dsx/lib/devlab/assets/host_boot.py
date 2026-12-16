#!/usr/bin/python3 -I
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Measure the release image and selected Host OS launch inputs for a Devlab vTPM."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tarfile
import tempfile
from uuid import UUID

INIT = "usr/lib/systemd/systemd"
SCOUT = "opt/forge/forge-scout"
UNIT = "etc/systemd/system/forge-scout.service"
DROP = UNIT + ".d/"
# This profile covers launch artifacts. Per-tray identities, credentials,
# runtime files, shared host kernel and firmware are outside these measurements.
BASE_FILES = (INIT, SCOUT, UNIT, "opt/forge/forge-scout-pre.sh",
              DROP + "10-incus.conf", DROP + "50-forge-scout-network.conf")
LINKS = {"sbin": "usr/sbin", "usr/sbin/init": "../lib/systemd/systemd"}
OVERLAYS = (DROP + "20-site-ca.conf", DROP + "30-devlab-hardware.conf",
            "etc/systemd/system/devlab-scout-hardware.service",
            "usr/local/lib/devlab/scout-hardware.py", "usr/local/lib/dsx/tenant-source-rule",
            "etc/systemd/system/devlab-tenant-routing.service",
            "etc/systemd/system/devlab-tenant-routing.path")


def sha(data):
    return hashlib.sha256(data).hexdigest()


def add_file(digest, file):
    for chunk in iter(lambda: file.read(1 << 20), b""):
        digest.update(chunk)


def file_hash(file):
    digest = hashlib.sha256()
    add_file(digest, file)
    return digest.hexdigest()


def image_paths(pin):
    if not re.fullmatch(r"[0-9a-f]{64}", pin):
        raise ValueError("expected a deployment receipt with an exact Incus fingerprint")
    meta = Path("/var/lib/incus/images", pin)
    return meta, meta.with_suffix(".rootfs")


def image_hash(pin):
    digest = hashlib.sha256()
    for path in image_paths(pin):
        with path.open("rb") as f:
            add_file(digest, f)
    actual = digest.hexdigest()
    if actual != pin:
        raise ValueError("cached Incus image differs from deployment receipt")
    return actual


def valid_overlay_paths(paths):
    extras = set(paths) - set(OVERLAYS)
    if not set(OVERLAYS).issubset(paths):
        return False
    if not extras:
        return True
    media = {"usr/local/lib/devlab/scout-media.py", "opt/devlab/block-tools/qemu-img",
             "opt/devlab/block-tools/qemu-io", "opt/devlab/block-tools/lib/ld-linux-aarch64.so.1"}
    return media.issubset(extras) and all(re.fullmatch(r"opt/devlab/block-tools/lib/[A-Za-z0-9_.+-]+", name)
                                          for name in extras - media)


def reference(pin, overlays):
    image_hash(pin)
    meta, rootfs = image_paths(pin)
    with tarfile.open(meta) as archive:
        properties = json.load(archive.extractfile("metadata.yaml"))["properties"]
    files, links = {}, {}
    with subprocess.Popen(["zstd", "-dc", rootfs], stdout=subprocess.PIPE) as proc:
        with tarfile.open(fileobj=proc.stdout, mode="r|", bufsize=1 << 20) as archive:
            for entry in archive:
                path = entry.name.removeprefix("./")
                if path in BASE_FILES:
                    if not entry.isfile() or path in files:
                        raise ValueError("unexpected release entry: " + path)
                    files[path] = file_hash(archive.extractfile(entry))
                if path in LINKS:
                    if not entry.issym() or path in links:
                        raise ValueError("unexpected release symlink: " + path)
                    links[path] = entry.linkname
        # Drain the zstd stream even if tar ended on the first padding block.
        while proc.stdout.read(1 << 20):
            pass
        if proc.wait():
            raise ValueError("could not read release rootfs")
    if (set(files) != set(BASE_FILES) or links != LINKS or properties["dsx.role"] != "host-os"
            or files[SCOUT] != properties["dsx.scout.sha256"]):
        raise ValueError("Host OS release does not match its Scout packaging receipt")
    if not valid_overlay_paths(set(overlays)) or not all(re.fullmatch(r"[0-9a-f]{64}", h) for h in overlays.values()):
        raise ValueError("expected independently reviewed Devlab overlay digests")
    return {"image": pin, "properties": properties, "files": files | overlays}


def events(image, files):
    # Separate PCRs allow independent checks of the base release, init, Scout,
    # and the named service inputs. Canonical JSON binds paths to their bytes.
    inputs = {path: value for path, value in files.items() if path not in (INIT, SCOUT)}
    return {8: image, 9: files[INIT], 10: files[SCOUT],
            11: sha(json.dumps(inputs, separators=(",", ":"), sort_keys=True).encode())}


def extended(value):
    return sha(bytes(32) + bytes.fromhex(value))


def check_launch(root, policy):
    # Resolve only the two reviewed symlinks. All other path components belong
    # to a stopped guest and must be real directories leading to regular files.
    for path, target in LINKS.items():
        if os.readlink(root / path) != target:
            raise ValueError("init symlink differs from release: " + path)
    expected = policy["files"]
    if not set(BASE_FILES).issubset(expected) or not valid_overlay_paths(set(expected) - set(BASE_FILES)):
        raise ValueError("incomplete launch policy")
    actual = {}
    for name in sorted(expected):
        path = root / name
        if any(p.is_symlink() for p in path.parents if p.is_relative_to(root) and p != root):
            raise ValueError("unexpected symlink in launch path: " + name)
        if not stat.S_ISREG(path.lstat().st_mode):
            raise ValueError("expected regular launch input: " + name)
        with path.open("rb") as f:
            actual[name] = file_hash(f)
        if actual[name] != expected[name]:
            raise ValueError("launch input differs from reviewed reference: " + name)
    if "usr/local/lib/devlab/scout-media.py" in expected:
        basedir = root / "opt/devlab/block-tools"
        found = {str(path.relative_to(root)) for path in basedir.rglob("*") if not path.is_dir() or path.is_symlink()}
        if found != {k for k in expected if k.startswith("opt/devlab/block-tools/")}:
            raise ValueError("unexpected files in virtual storage tools")
    dropins = {p.name for p in (root / DROP).iterdir() if p.name.endswith(".conf")}
    if dropins != {name.removeprefix(DROP) for name in expected if name.startswith(DROP)}:
        raise ValueError("unexpected Scout service drop-in")
    return events(image_hash(policy["image"]), actual)


def measure(device, values):
    # A guest reboot leaves its per-tray TPM running. Verify the launch again
    # on every start, and extend only fresh PCRs, including after partial failure.
    def read():
        data = subprocess.check_output(["tpm2_pcrread", "-T", device, "sha256:8,9,10,11"], text=True)
        return {int(k): v.lower() for k, v in re.findall(r"^\s*(\d+)\s*:\s*0x([a-fA-F0-9]{64})\s*$", data, re.M)}
    before = read()
    goal = {k: extended(v) for k, v in values.items()}
    if before.keys() != goal.keys() or any(before[k] not in ("0" * 64, goal[k]) for k in goal):
        raise ValueError("unexpected existing PCR state; refusing to start")
    for k, value in values.items():
        if before[k] != goal[k]:
            subprocess.run(["tpm2_pcrextend", "-T", device, f"{k}:sha256={value}"], check=True)
    if read() != goal:
        raise ValueError("vTPM readback differs from reviewed launch measurements")


def bind(project, name, fleet, pin, upgrade=None):
    """Install the independently reviewed release policy before the first guest boot."""
    image_paths(pin)
    cli = ["incus", "--project", project]
    node, = [n for n in json.loads(subprocess.check_output([*cli, "list", name, "--fast", "-f", "json"]))
             if n["name"] == name]
    config = node["expanded_config"]
    if (node["type"] != "container" or config.get("volatile.base_image") != pin
            or config.get("user.dsx.fleet") != fleet or config.get("user.dsx.role") != "host-os"
            or name != config["user.dsx.chassis"] + "-host-os" or config.get("security.privileged") == "true"):
        raise ValueError("unexpected Host OS instance for measured launch")
    uid = str(UUID(config["volatile.uuid"]))
    root = Path("/var/lib/swtpm/devlab")
    release = root / "boot" / "approved" / pin
    baseline = release
    state = root / uid
    for directory in (root, root / "boot", release.parent, release, state):
        if directory.is_symlink() or directory.stat().st_uid != 0 or directory.stat().st_mode & 0o077:
            raise ValueError(f"expected private host-owned measurement directory: {directory}")
    revision = upgrade or config.get("user.dsx.scout-release")
    if revision:
        if not re.fullmatch(r"[0-9a-f]{64}", revision):
            raise ValueError("invalid Scout release PCR 11")
        release = baseline / revision
        if release.is_symlink() or release.stat().st_uid != 0 or release.stat().st_mode & 0o077:
            raise ValueError("expected a private reviewed release directory")
    policy = json.loads((release / "reference.json").read_bytes())
    files = policy["files"]
    if ((revision and policy["reference_pcrs"]["11"] != revision)
            or policy["image"] != pin or not set(BASE_FILES).issubset(files)
            or not valid_overlay_paths(set(files) - set(BASE_FILES))
            or any(not re.fullmatch(r"[0-9a-f]{64}", digest) for digest in files.values())
            or policy["reference_pcrs"] != {str(k): extended(v) for k, v in events(pin, files).items()}):
        raise ValueError("reviewed release policy does not match this image")
    policy["lxc_name"] = project + "_" + name if project != "default" else name
    target = state / "measured-launch.json"
    hook = f"lxc.hook.pre-start = {root}/boot/host_boot.py start {uid}"
    current = config.get("raw.lxc", "").strip()
    if current and current != hook:
        raise ValueError("conflicting raw LXC configuration on " + name)
    existing = json.loads(target.read_bytes()) if target.exists() else None
    if upgrade:
        if node["status"] != "Stopped" or current != hook or existing is None:
            raise ValueError("a release upgrade requires a stopped, measured instance")
        original = json.loads((baseline / "reference.json").read_bytes())
        original["lxc_name"] = policy["lxc_name"]
        if existing not in (original, policy):
            raise ValueError("current measurement policy differs from the release being upgraded")
    elif existing is not None and existing != policy:
        raise ValueError("this instance already has a different measured launch policy")
    if current == hook and existing == policy and config.get("user.dsx.scout-release") == revision:
        return
    if node["status"] != "Stopped":
        raise ValueError("initial measured launch setup requires the selected Host OS to be stopped")
    # Older imported images need the reviewed overlay that accompanied their
    # qualification. New images can already contain these files. The launch
    # hook verifies every selected path, including files supplied by the image.
    for path in sorted(set(files) - set(BASE_FILES)):
        source = release / "overlay" / path
        if source.is_file():
            data = source.read_bytes()
            if sha(data) != files[path]:
                raise ValueError("release overlay digest differs for " + path)
            mode = "0755" if path.startswith(("usr/local/", "opt/devlab/")) else "0644"
            subprocess.run([*cli, "file", "push", "-p", "--uid", "0", "--gid", "0", "--mode", mode,
                            "-", name + "/" + path], input=data, check=True)
    with tempfile.NamedTemporaryFile(dir=state, delete=False) as stream:
        stream.write(json.dumps(policy).encode())
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(stream.name, target)
    settings = ["raw.lxc=" + hook]
    if revision:
        settings.append("user.dsx.scout-release=" + revision)
    subprocess.run([*cli, "config", "set", name, *settings], check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    ref = sub.add_parser("reference")
    ref.add_argument("fingerprint")
    ref.add_argument("overlays", type=Path)
    launch = sub.add_parser("start")
    launch.add_argument("uuid", type=UUID)
    setup = sub.add_parser("bind")
    for key in ("project", "instance", "fleet", "fingerprint"):
        setup.add_argument(key)
    setup.add_argument("--upgrade", metavar="PCR11", help="Select a separately reviewed overlay on a stopped measured Host OS")
    args = parser.parse_args()
    if args.action == "bind":
        bind(args.project, args.instance, args.fleet, args.fingerprint, args.upgrade)
        return
    if args.action == "reference":
        policy = reference(args.fingerprint, json.loads(args.overlays.read_bytes()))
        policy["reference_pcrs"] = {k: extended(v) for k, v in events(policy["image"], policy["files"]).items()}
        print(json.dumps(policy, indent=2, sort_keys=True))
        return
    state = Path("/var/lib/swtpm/devlab") / str(args.uuid)
    policy = json.loads((state / "measured-launch.json").read_bytes())
    if os.environ.get("LXC_NAME") != policy["lxc_name"] or os.environ.get("LXC_HOOK_TYPE") != "pre-start":
        raise ValueError("expected a pre-start event for the selected Incus host")
    root = Path("/var/lib/incus/containers", policy["lxc_name"], "rootfs").resolve(strict=True)
    # Incus writes the instance backup in host-owned storage. Check its
    # effective settings on every start, including operator-initiated restarts.
    import yaml
    instance = yaml.safe_load((root.parent / "backup.yaml").read_bytes())["container"]
    config = instance["expanded_config"]
    if (str(args.uuid) != config["volatile.uuid"] or config["volatile.base_image"] != policy["image"]
            or config["user.dsx.role"] != "host-os" or instance["type"] != "container"
            or (instance["name"] if instance["project"] == "default" else
                instance["project"] + "_" + instance["name"]) != policy["lxc_name"]
            or config.get("raw.lxc", "").strip() !=
            f"lxc.hook.pre-start = /var/lib/swtpm/devlab/boot/host_boot.py start {args.uuid}"):
        raise ValueError("Incus launch identity or configuration differs from the reviewed Host OS")
    for device in instance["expanded_devices"].values():
        target = device.get("path", "").strip("/")
        if target and any(name == target or name.startswith(target + "/") for name in (*policy["files"], *LINKS)):
            raise ValueError("device shadows a reviewed Host OS launch input: " + target)
    values = check_launch(root, policy)
    measure("device:/dev/devlab-" + str(args.uuid) + "/tpmrm0", values)


if __name__ == "__main__":
    main()
