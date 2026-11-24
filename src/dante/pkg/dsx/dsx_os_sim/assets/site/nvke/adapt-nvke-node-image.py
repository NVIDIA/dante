#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Give nvke's stock node image (os-image/packer, non-FDE) vmctl's guest contract and pack it as a dsx-site vmctl
image artifact.

The stock image boots once under QEMU/KVM with a NoCloud seed: a throwaway builder key, and the SSH host key the
image keeps (the artifact carries its public half, which the site trusts until it rotates every guest's key). The
adapter checks what the NVKE image must provide (nvke-agent, the TPM attestor, spire-agent, socat), records an
inventory, and installs:

- /usr/local/libexec/vm-first-boot (nvke-node-first-boot.sh) and vm-nico-node-bootstrap.service: the vm user's key,
  the endpoint and management interfaces from /etc/vm/environment, the host name, and the readiness marker;
- vm-vsock-ssh.service, which `vm shell` reaches the guest through, and passwordless sudo for vm.

It installs no Kubernetes or CNI package and writes no SPIRE, CA or host entries: the NVKE bootstrap (nvkectl, or the
collections' nkectl roles) does that per site. It then generalizes the guest (cloud-init state, machine ID,
authorized keys, the image's own netplan, logs, the root-growth marker) and powers it off.

The artifact is a tar of image.tar.gz (vm.image/v1), ssh_host_ed25519_key.pub and provenance.json.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tarfile
import time

AAVMF_CODE = Path("/usr/share/AAVMF/AAVMF_CODE.fd")
AAVMF_VARS = Path("/usr/share/AAVMF/AAVMF_VARS.fd")

CHECK = r"""set -eu
command -v socat
test -x /usr/local/bin/nvke-agent
test -x /usr/local/bin/get_tpm_pubhash
systemctl is-enabled spire-agent.service
ls /usr/lib/nvke/debs/*.deb >/dev/null
"""

INVENTORY = r"""set -eu
. /etc/os-release
printf 'os=%s\n' "$PRETTY_NAME"
printf 'kernel=%s\n' "$(ls /lib/modules | sort -V | tail -n 1)"
printf 'nvke-agent=%s\n' "$(dpkg-query -W -f='${Version}' nvke-agent 2>/dev/null || /usr/local/bin/nvke-agent -version 2>&1 | head -n 1)"
printf 'spire-agent=%s\n' "$(dpkg-query -W -f='${Version}' spire-agent 2>/dev/null || echo unknown)"
for deb in /usr/lib/nvke/debs/*.deb; do
  printf 'offline-package=%s %s\n' "$(dpkg-deb -f "$deb" Package)" "$(dpkg-deb -f "$deb" Version)"
done
"""

SANITIZE = r"""set -eu
install -d -m 0755 /usr/local/libexec
install -m 0755 /tmp/vm-first-boot /usr/local/libexec/vm-first-boot
install -m 0644 /tmp/vm-nico-node-bootstrap.service /etc/systemd/system/vm-nico-node-bootstrap.service
systemctl enable vm-nico-node-bootstrap.service
cat >/etc/systemd/system/vm-vsock-ssh.service <<'UNIT'
[Unit]
Description=Bridge VM vsock to local SSH
After=ssh.socket ssh.service
Wants=ssh.socket
[Service]
ExecStart=/usr/bin/socat VSOCK-LISTEN:22,reuseaddr,fork TCP:127.0.0.1:22
Restart=always
[Install]
WantedBy=multi-user.target
UNIT
systemctl enable vm-vsock-ssh.service
printf 'vm ALL=(ALL) NOPASSWD:ALL\n' >/etc/sudoers.d/90-vm
chmod 0440 /etc/sudoers.d/90-vm
visudo -cf /etc/sudoers.d/90-vm
# vmctl's first boot owns the interfaces: drop the image's DHCP-on-every-NIC netplan and cloud-init networking.
rm -f /etc/netplan/*.yaml
printf 'network: {config: disabled}\n' >/etc/cloud/cloud.cfg.d/99-disable-network-config.cfg
systemctl mask systemd-networkd-wait-online.service
systemctl disable --now apt-daily.timer apt-daily-upgrade.timer unattended-upgrades.service 2>/dev/null || true
systemctl mask apt-daily.service apt-daily-upgrade.service apt-daily.timer apt-daily-upgrade.timer unattended-upgrades.service
# Keep the baked host key: the site trusts it until it rotates each guest's key.
chmod 0600 /etc/ssh/ssh_host_ed25519_key
chmod 0644 /etc/ssh/ssh_host_ed25519_key.pub
find /etc/ssh -maxdepth 1 -name 'ssh_host_*' ! -name 'ssh_host_ed25519_key*' -delete
printf 'ssh_deletekeys: false\n' >/etc/cloud/cloud.cfg.d/99-preserve-ssh-host-keys.cfg
# Generalize: nothing of the adapter VM's identity stays in the image.
hostnamectl set-hostname nvke-node
sed -i '/^127\.0\.1\.1[[:space:]]/d' /etc/hosts
cloud-init clean --logs --seed
rm -rf /home/ubuntu/.ssh /home/vm/.ssh /root/.ssh
rm -f /var/lib/dbus/machine-id /var/lib/systemd/random-seed /var/lib/systemd/credential.secret
truncate -s 0 /etc/machine-id
# The image grows its LVM root on first boot and marks it done; the marker of this boot must not ship.
rm -f /root/.lvm-growth-firstboot-done
rm -rf /var/lib/spire-agent/* /var/lib/nvke/* /var/lib/nke/* /var/lib/landscape/landscape-sysinfo.cache
rm -f /root/.bash_history /home/*/.bash_history
find /var/log -type f \( -name '*.gz' -o -name '*.[0-9]' \) -delete
find /var/log -type f -exec truncate -s 0 {} +
rm -rf /var/log/journal/*
rm -f /tmp/vm-first-boot /tmp/vm-nico-node-bootstrap.service
sync
systemd-run --on-active=2 systemctl poweroff
"""


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def free_port() -> int:
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        return probe.getsockname()[1]


def run(*args: str, **kwargs) -> subprocess.CompletedProcess:
    return subprocess.run(list(args), check=True, **kwargs)


class Guest:
    def __init__(self, work: Path, port: int, key: Path):
        self.work, self.port, self.key = work, port, key

    def ssh(self, command: str, stdin: str | None = None, timeout: int = 900, check: bool = True):
        argv = ["ssh", "-i", str(self.key), "-p", str(self.port), "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes",
                "-o", "ConnectTimeout=10", "-o", "StrictHostKeyChecking=yes",
                "-o", f"UserKnownHostsFile={self.work / 'known_hosts'}", "-o", "GlobalKnownHostsFile=/dev/null",
                "-o", "HostKeyAlias=nvke-node-adapter", "-o", "LogLevel=ERROR", "vm@127.0.0.1", command]
        return subprocess.run(argv, input=stdin, text=True, capture_output=True, timeout=timeout, check=check)

    def copy(self, source: Path, destination: str) -> None:
        run("scp", "-q", "-i", str(self.key), "-P", str(self.port), "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes",
            "-o", "StrictHostKeyChecking=yes", "-o", f"UserKnownHostsFile={self.work / 'known_hosts'}",
            "-o", "GlobalKnownHostsFile=/dev/null", "-o", "HostKeyAlias=nvke-node-adapter", "-o", "LogLevel=ERROR",
            str(source), f"vm@127.0.0.1:{destination}", timeout=300)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--source", required=True, type=Path, help="nvke's non-FDE node qcow2")
    parser.add_argument("--work", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--name", required=True, help="vmctl image name, e.g. nvke/node-arm64")
    parser.add_argument("--first-boot", required=True, type=Path)
    parser.add_argument("--bootstrap-unit", required=True, type=Path)
    parser.add_argument("--artifact-tool", required=True, type=Path, help="create-vmctl-image-artifact.py")
    parser.add_argument("--source-commit", required=True)
    parser.add_argument("--disk-gib", type=int, default=80)
    parser.add_argument("--cpus", type=int, default=16)
    parser.add_argument("--memory-mib", type=int, default=24576)
    args = parser.parse_args()
    if not args.source.is_file() or args.source.is_symlink():
        raise SystemExit(f"source image must be a regular file: {args.source}")
    for firmware in (AAVMF_CODE, AAVMF_VARS):
        if not firmware.is_file():
            raise SystemExit(f"AAVMF firmware is missing: {firmware}")

    os.umask(0o077)
    work = args.work
    if work.exists():
        shutil.rmtree(work)
    work.mkdir(parents=True)
    key, host_key = work / "builder-key", work / "host-key"
    run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", str(key), "-C", "nvke-node-adapter-builder")
    run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", str(host_key), "-C", "nvke-node-image")
    host_public = host_key.with_suffix(".pub").read_text().strip()
    (work / "known_hosts").write_text(f"nvke-node-adapter {host_public}\n")
    builder_public = key.with_suffix(".pub").read_text().strip()
    private_lines = "".join("    " + line + "\n" for line in host_key.read_text().splitlines())
    (work / "user-data").write_text(
        "#cloud-config\n"
        "ssh_deletekeys: true\n"
        "ssh_keys:\n"
        "  ed25519_private: |\n" + private_lines +
        f"  ed25519_public: {host_public}\n"
        "users:\n"
        "  - default\n"
        "  - name: vm\n"
        "    groups: [adm, sudo]\n"
        "    shell: /bin/bash\n"
        "    lock_passwd: true\n"
        "    sudo: ALL=(ALL) NOPASSWD:ALL\n"
        f"    ssh_authorized_keys: [{json.dumps(builder_public)}]\n"
        "disable_root: true\n"
        "ssh_pwauth: false\n")
    (work / "meta-data").write_text("instance-id: nvke-node-adapter\nlocal-hostname: nvke-node-adapter\n")
    run("cloud-localds", str(work / "seed.iso"), str(work / "user-data"), str(work / "meta-data"))
    disk = work / "disk.qcow2"
    run("qemu-img", "create", "-q", "-f", "qcow2", "-F", "qcow2", "-b", str(args.source.resolve()), str(disk))
    run("qemu-img", "resize", "-q", str(disk), f"{args.disk_gib}G")
    shutil.copyfile(AAVMF_VARS, work / "AAVMF_VARS.fd")
    port = free_port()
    console = work / "console.log"
    qemu_log = (work / "qemu.log").open("w")
    qemu = subprocess.Popen(
        ["qemu-system-aarch64", "-machine", "virt,accel=kvm,gic-version=3", "-cpu", "host", "-smp", "4", "-m", "4096",
         "-display", "none", "-monitor", "none", "-serial", f"file:{console}", "-no-reboot",
         "-drive", f"if=pflash,format=raw,readonly=on,file={AAVMF_CODE}",
         "-drive", f"if=pflash,format=raw,file={work / 'AAVMF_VARS.fd'}",
         "-drive", f"if=virtio,format=qcow2,file={disk}",
         "-drive", f"if=virtio,format=raw,readonly=on,file={work / 'seed.iso'}",
         "-netdev", f"user,id=net0,hostfwd=tcp:127.0.0.1:{port}-:22", "-device", "virtio-net-pci,netdev=net0"],
        stdout=qemu_log, stderr=subprocess.STDOUT, start_new_session=True)
    guest = Guest(work, port, key)
    inventory = ""
    try:
        deadline = time.monotonic() + 900
        while True:
            if qemu.poll() is not None:
                raise SystemExit(f"the adapter VM exited; see {console}")
            if guest.ssh("true", timeout=30, check=False).returncode == 0:
                break
            if time.monotonic() > deadline:
                raise SystemExit(f"the adapter VM did not answer SSH with the baked host key; see {console}")
            time.sleep(5)
        status = guest.ssh("sudo cloud-init status --wait --long", check=False)
        print(status.stdout, end="", flush=True)
        if status.returncode not in (0, 2):
            raise SystemExit(f"cloud-init failed in the adapter VM: {status.stderr}")
        check = guest.ssh("sudo sh -s", stdin=CHECK, check=False)
        if check.returncode != 0:
            raise SystemExit(f"the NVKE image lacks what the node needs:\n{check.stdout}{check.stderr}")
        inventory = guest.ssh("sudo sh -s", stdin=INVENTORY).stdout
        (work / "dpkg-l.txt").write_text(guest.ssh("dpkg -l").stdout)
        print(inventory, end="", flush=True)
        guest.copy(args.first_boot, "/tmp/vm-first-boot")
        guest.copy(args.bootstrap_unit, "/tmp/vm-nico-node-bootstrap.service")
        guest.ssh("sudo sh -s", stdin=SANITIZE)
        qemu.wait(timeout=300)
    finally:
        if qemu.poll() is None:
            qemu.terminate()
            try:
                qemu.wait(timeout=30)
            except subprocess.TimeoutExpired:
                qemu.kill()
                qemu.wait()
        qemu_log.close()
    run("qemu-img", "check", "-q", str(disk))
    final = work / "final.qcow2"
    run("qemu-img", "convert", "-q", "-c", "-O", "qcow2", str(disk), str(final))
    image = work / "image.tar.gz"
    run("python3", str(args.artifact_tool), "--disk", str(final), "--output", str(image), "--name", args.name,
        "--arch", "aarch64", "--cpus", str(args.cpus), "--memory-mib", str(args.memory_mib), "--probe-interval", "2s",
        "--probe-command", "test -f /run/vm-nico-local-node-ready")
    (work / "ssh_host_ed25519_key.pub").write_text(host_public + "\n")
    facts = dict(line.split("=", 1) for line in inventory.splitlines() if "=" in line and
                 not line.startswith("offline-package="))
    provenance = {
        "schema": "dsx-site-nvke-node-provenance/v1",
        "name": args.name,
        "source": {"repository": "github.com/dsx-ai-factory/nvke", "commit": args.source_commit,
                   "build": "make -C os-image/packer os-image-non-fde ARCH=arm64"},
        "stockImage": {"file": args.source.name, "sha256": sha256_file(args.source),
                       "bytes": args.source.stat().st_size},
        "disk": {"sha256": sha256_file(final), "bytes": final.stat().st_size, "virtualGiB": args.disk_gib},
        "inventory": facts,
        "offlinePackages": [line.split("=", 1)[1] for line in inventory.splitlines()
                            if line.startswith("offline-package=")],
    }
    (work / "provenance.json").write_text(json.dumps(provenance, indent=2, sort_keys=True) + "\n")
    pending = args.output.with_name(args.output.name + ".tmp")
    with tarfile.open(pending, "w") as archive:
        for name in ("image.tar.gz", "ssh_host_ed25519_key.pub", "provenance.json"):
            info = archive.gettarinfo(str(work / name), arcname=name)
            info.uid = info.gid = 0
            info.uname = info.gname = "root"
            info.mode = 0o644
            info.mtime = 0
            with (work / name).open("rb") as source:
                archive.addfile(info, source)
    pending.replace(args.output)
    args.output.chmod(0o644)
    print(json.dumps({"artifact": str(args.output), "provenance": provenance}, indent=2))


if __name__ == "__main__":
    main()
