#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise the privileged native export through real Packer and vmctl.

Run explicitly on Linux as an unprivileged user with passwordless sudo:
  python3 smoke_native_vm_handoff.py --vmctl /path/to/vm --packer /path/to/packer

Requires PyYAML, qemu-utils, the host qemu-system binary, and ssh-keygen. Uses
only tiny local disks; it does not boot guests, access registries, or use KVM.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import platform
import shlex
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.parse

sys.dont_write_bytecode = True
SCRIPT = Path(__file__).resolve()
BUILDER = SCRIPT.parents[3] / "src/dante/pkg/dsx/nico_vm/assets/adapter/native-image-builder.py"
SIZE = 8 * 1024 * 1024


def run(arguments, *, env=None, check=True):
    result = subprocess.run([str(value) for value in arguments], env=env, capture_output=True,
                            text=True, timeout=120)
    if check and result.returncode:
        raise RuntimeError(f"Command failed ({result.returncode}): {shlex.join(map(str, arguments))}\n"
                           + result.stdout + result.stderr)
    return result


def produce(plan_path):
    """Packer calls this as root to emulate only the privileged disk producer."""
    if os.geteuid() != 0:
        raise RuntimeError("The producer must run as root")
    plan = json.loads(plan_path.read_text())
    work = plan_path.parent
    with tempfile.TemporaryDirectory(prefix="vm-handoff-producer-") as temporary:
        disk = Path(temporary) / "disk.qcow2"
        if plan["parent"]:
            parent = Path(urllib.parse.unquote(urllib.parse.urlsplit(plan["parent"]).path))
            assert "sha256:" + hashlib.sha256(parent.read_bytes()).hexdigest() == plan["checksum"]
            # Grandchildren receive a temporary prepared parent. Its backing
            # path must match the file mounted by native backing_files(); a
            # lexical child/../root path needs absent directories in Docker.
            backing = json.loads(run(["qemu-img", "info", "--output=json", parent]).stdout).get("backing-filename")
            if backing:
                assert Path(backing).is_absolute() and str(Path(backing).resolve(strict=True)) == backing, backing
            run(["qemu-img", "create", "-f", "qcow2", "-F", "qcow2", "-b", parent, disk])
        else:
            run(["qemu-img", "create", "-f", "qcow2", disk, str(SIZE)])
        run(["qemu-io", "-f", "qcow2", "-c",
             f"write -P {plan['pattern']} {plan['offset']} 4096", disk])
        if plan["legacy"]:
            # Reproduce the old root-owned0644 export, including os.replace's
            # ownership preservation at the subsequent unprivileged boundary.
            shutil.copy2(disk, work / "result.qcow2")
            (work / "result.qcow2").chmod(0o644)
        else:
            spec = importlib.util.spec_from_file_location("native_builder", BUILDER)
            builder = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(builder)
            builder.export_disk(disk, work)


def recipe(directory, index, legacy=False):
    directory.mkdir()
    command = shlex.join(["sudo", "-n", sys.executable, str(SCRIPT), "--produce", "output/plan.json"])
    # This mirrors execute()'s final rename without starting a guest/container.
    rename = shlex.join([sys.executable, "-c",
                         "import os; os.replace('output/result.qcow2', 'output/disk.qcow2')"])
    directory.joinpath("Image.pkr.hcl").write_text('''
packer { required_version = ">= 1.14.0" }
variable "vm_parent_url" { default = "" }
variable "vm_parent_checksum" { default = "" }
variable "vm_parent_virtual_size_bytes" { default = "" }
variable "vm_ssh_authorized_key" { default = "" }
variable "vm_ssh_private_key_file" { default = "" }
source "file" "handoff" {
  content = jsonencode({ parent = var.vm_parent_url, checksum = var.vm_parent_checksum,
                         offset = %d, pattern = %d, legacy = %s })
  target = "output/plan.json"
}
locals {
  vm_format = "qcow2"
  vm_arch = %s
  vm_cpus = "1"
  vm_memory_mib = "128"
}
build {
  sources = ["source.file.handoff"]
  post-processors {
    post-processor "shell-local" { inline = %s }
    post-processor "artifice" { files = ["output/disk.qcow2"] }
  }
}
''' % (index * 4096, 0x31 + index, str(legacy).lower(), json.dumps(platform.machine()),
       json.dumps([command, rename])))


def smoke(vmctl, packer):
    if platform.system() != "Linux" or os.geteuid() == 0:
        raise RuntimeError("Run this smoke as a nonroot Linux user")
    for tool in ("sudo", "qemu-img", "qemu-io", "qemu-system-" + platform.machine(), "ssh-keygen"):
        if not shutil.which(tool):
            raise RuntimeError("Required tool is missing: " + tool)
    run(["sudo", "-n", "true"])
    with tempfile.TemporaryDirectory(prefix="vm-handoff-", dir="/tmp") as temporary:
        root = Path(temporary)
        bin_dir = root / "bin"
        bin_dir.mkdir()
        (bin_dir / "packer").symlink_to(packer)
        env = {key: value for key, value in os.environ.items()
               if not key.startswith(("VM_", "DANTE_VM_", "PKR_VAR_"))}
        env.update(PATH=str(bin_dir) + os.pathsep + env["PATH"], CHECKPOINT_DISABLE="1",
                   PYTHONDONTWRITEBYTECODE="1", VM_STATE_DIR=str(root / "state"))
        for variable, name in (("XDG_RUNTIME_DIR", "runtime"), ("XDG_CONFIG_HOME", "config"),
                               ("XDG_STATE_HOME", "user-state")):
            (root / name).mkdir(mode=0o700)
            env[variable] = str(root / name)
        with (root / "daemon.log").open("w+") as log:
            daemon = subprocess.Popen([str(vmctl), "daemon", "--command-only"], env=env,
                                      stdout=log, stderr=subprocess.STDOUT)
            try:
                for _ in range(100):
                    if (root / "runtime/vm/daemon.sock").is_socket():
                        break
                    if daemon.poll() is not None:
                        log.seek(0)
                        raise RuntimeError("Private daemon failed: " + log.read())
                    time.sleep(0.1)
                else:
                    raise RuntimeError("Private daemon did not become ready")

                def vm(*args, check=True):
                    return run([vmctl, "--state-dir", root / "state", *args], env=env, check=check)

                def build(name, parent=None, legacy=False):
                    directory = root / name
                    recipe(directory, 0 if parent is None else (2 if name == "grandchild" else 1), legacy)
                    args = ["image", "build", "-t", name]
                    if parent:
                        args += ["--from", parent]
                    return vm(*args, directory, check=not legacy)

                build("root")
                failed = build("legacy-child", "root", legacy=True)
                assert failed.returncode != 0 and "child image backing reference could not be canonicalized" in failed.stderr, failed
                bad = (root / "legacy-child/output/disk.qcow2").stat()
                assert (bad.st_uid, bad.st_mode & 0o777) == (0, 0o644)
                print("PASS: legacy root-owned0644 child fails actual vmctl finalization", flush=True)
                build("child", "root")
                build("grandchild", "child")
                images = {value["tag"]: value for value in json.loads(vm("image", "list", "--json").stdout)}
                assert set(images) == {"root", "child", "grandchild"}, images
                for index, name in enumerate(("root", "child", "grandchild")):
                    value = images[name]
                    assert value["managed"] and value["build_input"]["hash"]
                    for filename in ("disk.qcow2", "complete.json"):
                        info = (root / name / "output" / filename).stat()
                        assert (info.st_uid, info.st_gid, info.st_mode & 0o777) == (os.getuid(), os.getgid(), 0o600)
                    disk_info = json.loads(run(["qemu-img", "info", "--output=json", value["disk_path"]]).stdout)
                    if index:
                        parent = images[("root", "child")[index - 1]]
                        assert value["parent_hash"] == parent["hash"]
                        expected = "../" + parent["hash"].removeprefix("sha256:") + "/" + Path(parent["disk_path"]).name
                        assert disk_info["backing-filename"] == expected, disk_info
                    else:
                        assert not disk_info.get("backing-filename")
                    # Warm local builds must not call Packer's producer again.
                    receipt = root / name / "output/complete.json"
                    before = receipt.stat().st_mtime_ns
                    args = ["image", "build", "-t", name]
                    if index:
                        args += ["--from", ("root", "child")[index - 1]]
                    cached = vm(*args, root / name)
                    assert value["hash"] in cached.stdout and receipt.stat().st_mtime_ns == before

                archive = root / "flattened.tar.gz"
                vm("image", "export", "grandchild", "--flatten", "--output", archive)
                flattened = root / "flattened.qcow2"
                with tarfile.open(archive) as exported:
                    disks = [member for member in exported.getmembers() if member.isfile() and member.name != "manifest.json"]
                    assert len(disks) == 1
                    with exported.extractfile(disks[0]) as source, flattened.open("wb") as target:
                        shutil.copyfileobj(source, target)
                assert not json.loads(run(["qemu-img", "info", "--output=json", flattened]).stdout).get("backing-filename")
                raw = root / "flattened.raw"
                run(["qemu-img", "convert", "-f", "qcow2", "-O", "raw", flattened, raw])
                expected = b"".join(bytes([0x31 + index]) * 4096 for index in range(3)) + bytes(SIZE - 3 * 4096)
                assert raw.read_bytes() == expected
                print(json.dumps({"result": "PASS", "uid": os.getuid(), "gid": os.getgid(),
                                  "images": len(images), "flattened_sha256": hashlib.sha256(expected).hexdigest(),
                                  "checks": ["ownership", "canonical_backing", "grandchild", "local_cache", "flattened_bytes"]}), flush=True)
            finally:
                daemon.terminate()
                try:
                    daemon.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    daemon.kill()
                    daemon.wait(timeout=10)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--vmctl", type=Path)
    parser.add_argument("--packer", type=Path)
    parser.add_argument("--produce", type=Path, help=argparse.SUPPRESS)
    args = parser.parse_args()
    if args.produce:
        produce(args.produce.resolve(strict=True))
    elif args.vmctl and args.packer:
        smoke(args.vmctl.resolve(strict=True), args.packer.resolve(strict=True))
    else:
        parser.error("--vmctl and --packer are required")
