#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Prepare the DH compute unit's boot flash, writable flash and native devices."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile

import yaml


def write_manifest(manifest, stack):
    pending = manifest.with_suffix(".pending")
    pending.write_text(yaml.safe_dump(stack, sort_keys=False))
    os.replace(pending, manifest)


def configure_inventory(stack, uefi, bsp):
    inventory = stack["devices"]["dh-bluefield-fru"]["parameters"]
    oob_mac = stack["vms"]["dh-dpu"]["env"]["DPU_OOB_MAC"]["value"]
    inventory.update(uefi_version=uefi, bsp_version=bsp, oob_mac=oob_mac)


def update_inventory(manifest, uefi, bsp):
    stack = yaml.safe_load(manifest.read_text())
    configure_inventory(stack, uefi, bsp)
    write_manifest(manifest, stack)


def prepare(adapter, manifest, state, package, rshim, uefi, bsp):
    sys.path.insert(0, str(adapter))
    import stock_dpu_bmc as bmc

    stack = yaml.safe_load(manifest.read_text())
    old = stack["vms"]["dh-dpu-bmc"]
    versions = {"uefi": uefi, "bsp": bsp, "nic": old["env"]["BMC_DPU_NIC_FIRMWARE"]["value"]}
    bmc.attach_unit(stack, state, {"firmware": str(package), "rshim_image": rshim}, "dh-dpu-bmc", "dh-dpu", "dh-mlx5",
                    "dh-rshim", "dh-bluefield-fru", "dh", "dh-tmfifo", versions)
    configure_inventory(stack, uefi, bsp)
    # Build the device against the same SDK as the site daemon.
    module = Path(stack["devices"]["dh-bluefield-fru"]["build"]) / "go.mod"
    with module.open("a") as output:
        output.write(f'\nreplace github.com/NVIDIA/vmctl => "{state.parent}/source/dante-vm"\n')
    vm = stack["vms"]["dh-dpu-bmc"]
    directory = state / "stock-dpu-bmc/dh"
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    firmware = Path(vm["firmware"])
    firmware.write_bytes(bmc.payload(package))
    cert = directory / "certificate.pem"
    identity = directory / "identity.pem"
    with tempfile.TemporaryDirectory(dir=directory) as temp:
        tmp = Path(temp)
        if not identity.exists():
            subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "3650",
                            "-subj", "/CN=library-bmc", "-addext", "subjectAltName=DNS:library-bmc,IP:10.45.1.31",
                            "-keyout", tmp/"key", "-out", tmp/"cert"], check=True)
            combined = tmp / "identity"
            combined.write_bytes((tmp/"cert").read_bytes() + (tmp/"key").read_bytes())
            combined.chmod(0o600)
            combined.replace(identity)
        subprocess.run(["openssl", "x509", "-in", identity, "-out", cert], check=True)
        overlay = tmp / "overlay"
        tls = overlay / "etc/ssl/certs/https/server.pem"
        tls.parent.mkdir(parents=True)
        tls.write_bytes(identity.read_bytes())
        tls.chmod(0o600)
        network = overlay / "etc/systemd/network/00-bmc-eth0.network.d/site.conf"
        network.parent.mkdir(parents=True)
        network.write_text("[Network]\nAddress=10.45.1.31/24\n[Route]\nDestination=10.44.0.0/15\nGateway=10.45.1.1\n")
        bmc.prepare(directory, firmware, False, old["nics"][0]["mac"], overlay)
        tag = "nico-local/dh-bf3-rw-flash"
        archive = tmp / "image.tar.gz"
        subprocess.run([sys.executable, Path(__file__).with_name("create-vmctl-image-artifact.py"),
                        "--board-flash", "--disk", directory/"inputs/flash.qcow2", "--output", archive,
                        "--name", tag, "--arch", "aarch64"], check=True)
        subprocess.run([state.parent/"bin/vm", "--state-dir", state, "image", "import", archive,
                        "--tag", tag, "--replace"], check=True)
        vm.update(image=tag, wait_ready=False, depends_on=old["depends_on"])
        write_manifest(manifest, stack)


if __name__ == "__main__":
    if sys.argv[1] == "--update-inventory":
        update_inventory(Path(sys.argv[2]), *sys.argv[3:])
    else:
        prepare(*(Path(value).resolve() for value in sys.argv[1:5]), *sys.argv[5:])
