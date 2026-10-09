#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Opt-in ARM64 Docker integration test; never run by unittest discovery.

python3 ci/dsx-publication/tests/smoke_native_vm.py --builder-image sha256:... \
    --cloud-image /path/to/verified-noble-arm64.img --sha256 ORIGINAL_SHA256 \
    --output /tmp/new-native-smoke-directory

Requires a native ARM64 Docker host with privileged loop mounts and network
access to Ubuntu package mirrors. Runs the original root provisioner, two
child layers, a forced-kill cleanup check, and a bounded UEFI boot. The boot
container installs temporary qemu-efi-aarch64/genisoimage packages. No registry
publication or guest binary execution occurs on the controller. Expect roughly
5–10 minutes with warm builder and cloud image caches; logs and disks are kept.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import textwrap
import time
import uuid

sys.dont_write_bytecode = True
REPO = Path(__file__).resolve().parents[3]
ADAPTER = REPO / "src/dante/pkg/dsx/nico_vm/assets/adapter"
EXECUTOR = ADAPTER / "native-image-builder.py"
ROOT_RECIPE = REPO / "src/dante/pkg/dsx/nico_vm/assets/reference/library/roots/ubuntu-24.04-arm64"
SPEC = importlib.util.spec_from_file_location("native_smoke_executor", EXECUTOR)
BUILDER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUILDER)


def run(args, **kwargs):
    return subprocess.run([str(a) for a in args], check=True, timeout=1200, **kwargs)


def shell(lines):
    return {"type": "shell", "inline": lines, "environment_vars": [], "execute_command": ""}


def file(content, destination):
    return {"type": "file", "content": content, "destination": destination}


def plan(image, source, name, backing, steps):
    return {"schema_version": 1, "recipe": "library/roots/ubuntu-24.04-arm64/build",
            "builder_image": image, "source": {
                "iso_url": source.as_uri(), "iso_checksum": "sha256:" + BUILDER.digest(source),
                "disk_size": "9G", "output_directory": "images", "vm_name": name + ".qcow2",
                "use_backing_file": backing, "format": "qcow2", "ssh_username": "vm",
                "cd_content": {"meta-data": "instance-id: native-smoke\nlocal-hostname: native-smoke\n",
                               "user-data": "#cloud-config\nusers:\n- name: vm\n  groups: [adm, sudo]\n  shell: /bin/bash\n  sudo: 'ALL=(ALL) NOPASSWD:ALL'\n  ssh_authorized_keys: []\ndisable_root: true\nssh_pwauth: false\n"}},
            "steps": steps}


def kill_cleanup(image, output, owner):
    name = owner + "-kill"
    code = """
import importlib.util, pathlib, subprocess, time
s=importlib.util.spec_from_file_location('builder','/tool/native-image-builder.py')
m=importlib.util.module_from_spec(s); s.loader.exec_module(m)
subprocess.run(['mount','--make-rprivate','/'],check=True)
raw=pathlib.Path('/var/tmp/dante-autoclear-smoke.raw')
with raw.open('wb') as f: f.truncate(32*1024*1024)
subprocess.run(['mkfs.ext4','-q','-F',str(raw)],check=True)
root=pathlib.Path('/var/tmp/dante-loop-root'); root.mkdir()
with m.loop_disk(raw) as device:
    subprocess.run(['mount',device,str(root)],check=True)
    pathlib.Path('/test/loop-device').write_text(pathlib.Path(device).name)
    time.sleep(600)
"""
    try:
        run(["docker", "run", "--detach", "--name", name, "--privileged", "--network", "none",
             "--label", "io.dante.native-owner=" + owner, "--mount", f"type=bind,src={output},dst=/test",
             "--mount", f"type=bind,src={ADAPTER},dst=/tool,readonly", image, "python3", "-c", code],
            stdout=subprocess.DEVNULL)
        deadline = time.monotonic() + 30
        while not (output / "loop-device").exists() and time.monotonic() < deadline:
            time.sleep(0.1)
        device = (output / "loop-device").read_text()
        if not re.fullmatch(r"loop[0-9]+", device):
            raise RuntimeError("Invalid cleanup test device")
        run(["docker", "kill", "--signal", "KILL", name], stdout=subprocess.DEVNULL)
        probe = "import pathlib,sys,time; p=pathlib.Path('/sys/class/block')/sys.argv[1]/'loop/backing_file'; time.sleep(1); assert not p.exists() or 'dante-autoclear-smoke.raw' not in p.read_text()"
        run(["docker", "run", "--rm", "--network", "none", image, "python3", "-c", probe, device])
    finally:
        subprocess.run(["docker", "rm", "--force", name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)


def boot(image, output, owner):
    name = owner + "-boot"
    script = r'''set -euo pipefail
apt-get update -qq
apt-get install -y --no-install-recommends qemu-efi-aarch64 genisoimage
mkdir /var/tmp/native-boot
printf 'instance-id: native-boot\nlocal-hostname: native-boot\n' >/var/tmp/native-boot/meta-data
printf '#cloud-config\nssh_pwauth: false\ndisable_root: true\n' >/var/tmp/native-boot/user-data
genisoimage -quiet -output /var/tmp/native-boot/seed.iso -volid cidata -joliet -rock /var/tmp/native-boot/user-data /var/tmp/native-boot/meta-data
cp /usr/share/AAVMF/AAVMF_VARS.fd /var/tmp/native-boot/vars.fd
exec qemu-system-aarch64 -machine virt,accel=tcg -cpu cortex-a72 -smp 2 -m 2048 -nographic -monitor none -nic none -snapshot -drive file=/usr/share/AAVMF/AAVMF_CODE.fd,if=pflash,format=raw,readonly=on -drive file=/var/tmp/native-boot/vars.fd,if=pflash,format=raw -drive file="$1/images/grandchild.qcow2",if=virtio,format=qcow2 -drive file=/var/tmp/native-boot/seed.iso,media=cdrom,readonly=on
'''
    log = output / "boot.log"
    try:
        with log.open("w") as stream:
            process = subprocess.Popen(["docker", "run", "--rm", "--name", name,
                                        "--label", "io.dante.native-owner=" + owner,
                                        "--mount", f"type=bind,src={output},dst={output},readonly", image,
                                        "bash", "-c", script, "bash", str(output)], stdout=stream, stderr=subprocess.STDOUT)
            deadline = time.monotonic() + 480
            while time.monotonic() < deadline:
                if "DANTE_NATIVE_UEFI_BOOT_PASS" in log.read_text(errors="replace"):
                    return
                if process.poll() is not None:
                    break
                time.sleep(1)
            raise RuntimeError("Native disk did not pass its UEFI boot check; inspect boot.log")
    finally:
        subprocess.run(["docker", "rm", "--force", name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
        if "process" in locals():
            process.wait(timeout=30)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--builder-image", required=True)
    parser.add_argument("--cloud-image", type=Path, required=True)
    parser.add_argument("--sha256", required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if not BUILDER.IMAGE.fullmatch(args.builder_image):
        parser.error("builder image must be immutable")
    source = args.cloud_image.resolve(strict=True)
    if not re.fullmatch(r"[0-9a-f]{64}", args.sha256) or BUILDER.digest(source) != args.sha256:
        parser.error("cloud image checksum mismatch")
    output = args.output.resolve(); output.mkdir()
    owner = "native-smoke-" + uuid.uuid4().hex
    env = dict(os.environ, DANTE_VM_NATIVE_OWNER=owner)
    started = time.monotonic()
    kill_cleanup(args.builder_image, output, owner)
    original = (ROOT_RECIPE / "build/Image.pkr.hcl").read_text()
    unit = textwrap.dedent(re.search(r"content\s*=\s*<<-UNIT\n(.*?)\n\s*UNIT", original, re.S)[1]) + "\n"
    root_steps = [{"type": "file", "source": str(ROOT_RECIPE / "first-boot.sh"), "destination": "/tmp/vm-library-first-boot"},
                  file(unit, "/tmp/vm-vsock-ssh.service"),
                  {"type": "shell", "script": str(ROOT_RECIPE / "provision.sh"), "environment_vars": [], "execute_command": "chmod +x '{{ .Path }}'; sudo -E '{{ .Path }}'"},
                  shell(["sudo apt-get install -y attr jq", "sudo sh -c 'echo native > /etc/native-proof'",
                         "sudo chmod 640 /etc/native-proof", "sudo chown 123:456 /etc/native-proof",
                         "sudo setfattr -n user.dante -v preserved /etc/native-proof",
                         "sudo ln /etc/native-proof /etc/native-hardlink", "sudo ln -s /etc/native-proof /etc/native-symlink"])]
    child_steps = [shell(["sudo test \"$(stat -c %i /etc/native-proof)\" = \"$(stat -c %i /etc/native-hardlink)\"",
                          "sudo rm /etc/native-hardlink", "sudo sh -c 'echo child > /etc/native-child'", "sudo update-grub"])]
    check = """#!/bin/sh
set -eu
test "$(uname -m)" = aarch64
test "$(stat -c %u:%g:%a /etc/native-proof)" = 123:456:640
test "$(readlink /etc/native-symlink)" = /etc/native-proof
test ! -e /etc/native-hardlink
test "$(cat /etc/native-child)" = child
getfattr -n user.dante /etc/native-proof | grep preserved
systemctl is-enabled ssh.service vm-vsock-ssh.service
test -x /usr/local/libexec/vm-first-boot
printf '\\nDANTE_NATIVE_UEFI_BOOT_PASS\\n' >/dev/ttyAMA0
"""
    service = "[Unit]\nAfter=network.target\n[Service]\nType=oneshot\nExecStart=/usr/local/sbin/native-boot-check\n[Install]\nWantedBy=multi-user.target\n"
    grandchild_steps = [file(check, "/tmp/native-boot-check"), file(service, "/tmp/native-boot-check.service"),
                        shell(["sudo install -m755 /tmp/native-boot-check /usr/local/sbin/native-boot-check",
                               "sudo install -m644 /tmp/native-boot-check.service /etc/systemd/system/native-boot-check.service",
                               "sudo systemctl enable native-boot-check.service", "sudo cloud-init clean --logs"])]
    timings = {}
    for name, steps in (("root", root_steps), ("child", child_steps), ("grandchild", grandchild_steps)):
        value = plan(args.builder_image, source, name, name != "root", steps)
        path = output / (name + ".json"); path.write_text(json.dumps(value, indent=2) + "\n")
        start = time.monotonic()
        with (output / (name + ".log")).open("w") as stream:
            run([sys.executable, EXECUTOR, path], cwd=output, env=env, stdout=stream, stderr=subprocess.STDOUT)
        timings[name] = round(time.monotonic() - start, 2)
        source = output / "images" / (name + ".qcow2")
    command = ["docker", "run", "--rm", "--network", "none", "--mount", f"type=bind,src={output},dst={output},readonly",
               args.builder_image, "qemu-img", "info", "--backing-chain", "--output=json", str(source)]
    chain = json.loads(run(command, stdout=subprocess.PIPE, text=True).stdout)
    expected = [str(output / "images" / (name + ".qcow2")) for name in ("grandchild", "child", "root")]
    if [entry["filename"] for entry in chain] != expected:
        raise RuntimeError("Native output backing chain changed")
    before_boot = {path: BUILDER.digest(Path(path)) for path in expected}
    boot(args.builder_image, output, owner)
    if before_boot != {path: BUILDER.digest(Path(path)) for path in expected}:
        raise RuntimeError("Read-only boot validation modified a candidate disk")
    report = {"complete": True, "builder_image": args.builder_image, "source_sha256": args.sha256,
              "sigkill_loop_cleanup": True, "original_root_recipe": True, "uefi_boot": True,
              "three_layer_chain": expected, "output_sha256": before_boot, "phase_seconds": timings,
              "elapsed_seconds": round(time.monotonic() - started, 2)}
    (output / "summary.json").write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()
