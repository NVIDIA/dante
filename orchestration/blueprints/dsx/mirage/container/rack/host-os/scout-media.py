#!/usr/bin/python3 -I
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Expose the modeled single-namespace controller to Scout and erase its virtual media."""
import fcntl
import json
import os
from pathlib import Path
import re
import secrets
import stat
import subprocess
import sys
import tempfile

STORE = Path("/var/lib/mirage/scout-media")
TOOLS = Path("/opt/mirage/block-tools")
LIBS = TOOLS / "lib"
INVENTORY = Path("/etc/mirage/hardware.json")


def tool(name, args, directory):
    return subprocess.check_output([LIBS / "ld-linux-aarch64.so.1", "--library-path", LIBS,
                                    TOOLS / name, *args], cwd=directory, text=True)


def image_args(name):
    return ["--object", "secret,id=k,file=key", "--image-opts",
            "driver=qcow2,encrypt.key-secret=k,file.driver=file,file.filename=" + name]


def blank(directory, capacity):
    tool("qemu-img", ["create", "-q", "--object", "secret,id=k,file=key", "-f", "qcow2",
                      "-o", "encrypt.format=luks,encrypt.key-secret=k", "next", str(capacity)], directory)
    check = json.loads(tool("qemu-img", ["info", "--output=json", *image_args("next")], directory))
    if check["virtual-size"] != capacity or check["format"] != "qcow2":
        raise ValueError("encrypted namespace differs from equipment capacity")
    tool("qemu-io", ["-r", "-c", "read -P 0 0 512", *image_args("next")], directory)


def sync(path):
    with path.open("rb") as f:
        os.fsync(f.fileno())


def commit_image(directory):
    sync(directory / "next")
    os.replace(directory / "next", directory / "namespace.qcow2")
    fd = os.open(directory, os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def prepare(directory, identity, marker):
    if not directory.exists():
        with tempfile.TemporaryDirectory(dir=STORE) as tmp:
            new = Path(tmp) / "volume"
            new.mkdir(mode=0o700)
            (new / "key").write_text(secrets.token_hex(32))
            (new / "identity").write_text(json.dumps(identity))
            blank(new, identity["capacity"])
            # Seed the actual namespace, through the encrypted block driver.
            if marker:
                seed = marker.encode()
                if len(seed) > 512:
                    raise ValueError("modeled storage marker is too large")
                (new / "seed").write_bytes(seed.ljust(512, b"\0"))
                tool("qemu-io", ["-c", "write -s seed 0 512", *image_args("next")], new)
                (new / "seed").unlink()
            sync(new / "key")
            sync(new / "identity")
            commit_image(new)
            new.rename(directory)
    if json.loads((directory / "identity").read_bytes()) != identity:
        raise ValueError("modeled device serial or capacity changed")
    if not stat.S_ISREG((directory / "namespace.qcow2").lstat().st_mode):
        raise ValueError("expected a regular encrypted virtual namespace")


def erase(directory, capacity):
    # Stage the replacement before erasing the only old LUKS keyslot. A
    # retried operation can finish a previously interrupted key destruction.
    blank(directory, capacity)
    old = image_args("namespace.qcow2")
    info = json.loads(tool("qemu-img", ["info", "--output=json", *old], directory))
    slots = info["format-specific"]["data"]["encrypt"]["slots"]
    if any(slot["active"] for slot in slots[1:]):
        raise ValueError("unexpected additional virtual-media keyslot")
    if slots[0]["active"]:
        tool("qemu-img", ["amend", "--force", "-o", "encrypt.state=inactive,encrypt.keyslot=0", *old], directory)
    after = json.loads(tool("qemu-img", ["info", "--output=json", *old], directory))
    if any(slot["active"] for slot in after["format-specific"]["data"]["encrypt"]["slots"]):
        raise ValueError("virtual-media erase did not destroy the old keyslot")
    sync(directory / "namespace.qcow2")
    commit_image(directory)


def main():
    os.umask(0o077)
    record = json.loads(INVENTORY.read_bytes())
    if record["role"] != "host-os" or subprocess.check_output(["systemd-detect-virt", "-c"], text=True).strip() != "lxc":
        raise ValueError("expected a Mirage Incus Host OS")
    devices = record["device"].get("storage_media", [])
    args = sys.argv[1:]
    init = args == ["prepare"]
    STORE.mkdir(parents=True, exist_ok=True, mode=0o700)
    for item in devices:
        hw = item["hardware"]
        name = Path(hw["pci_path"]).name
        if item["kind"] != "nvme" or not re.fullmatch(r"nvme[0-9]+", name):
            raise ValueError("unsupported storage media")
        node = Path("/dev") / name
        directory = STORE / name
        cap = int(hw["capacity_mib"]) << 20
        if cap <= 0:
            raise ValueError("invalid media capacity")
        if not init and (len(args) < 2 or args[1] != str(node)):
            continue
        identity = dict(serial=hw["serial"], capacity=cap, model=hw["model"])
        with (STORE / (name + ".lock")).open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            if init:
                prepare(directory, identity, item.get("content_marker"))
                if not node.exists():
                    node.write_text(hw["serial"])
            if not stat.S_ISREG(node.lstat().st_mode) or node.read_text() != hw["serial"]:
                raise ValueError("controller marker differs from inventory")
            if init:
                continue
            if json.loads((directory / "identity").read_bytes()) != identity:
                raise ValueError("media identity changed")
            if args == ["id-ctrl", str(node), "-o", "json"]:
                print(json.dumps(dict(tnvmcap=cap, cntlid=1, oacs=2, sn=hw["serial"], mn=hw["model"],
                                      fr=hw.get("firmware_rev") or "unspecified")))
            elif args == ["list-ns", str(node), "-a"]:
                print("[   0]:0x1")
            elif args == ["format", str(node), "-s2", "-f", "-n", "0x1"]:
                erase(directory, cap)
                print("Erased the encrypted Mirage namespace")
            else:
                raise ValueError("unsupported virtual NVMe operation")
            return
    if not init:
        raise ValueError("device is absent from Mirage inventory")


if __name__ == "__main__":
    main()
