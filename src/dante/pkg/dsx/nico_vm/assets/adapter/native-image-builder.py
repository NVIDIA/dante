#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Execute an evaluated, reviewed Packer plan using native host-architecture provisioning.

libguestfs transfers filesystem metadata; package installation and compilation
run in a native chroot. The source disk is read-only and output is atomic.
"""
import argparse
import base64
import contextlib
import errno
import fcntl
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import platform
import posixpath
import re
import shlex
import shutil
import signal
import stat
import struct
import subprocess
import tempfile
import threading
import time
import urllib.parse
import urllib.request
import uuid


IMAGE = re.compile(r"(?:sha256:|[A-Za-z0-9][A-Za-z0-9./:_-]*@sha256:)[0-9a-f]{64}\Z")
SOURCE_KEYS = {"iso_url", "iso_checksum", "disk_size", "output_directory", "vm_name",
               "use_backing_file", "format", "ssh_username", "cd_content"}
TAR_OPTIONS = ["--numeric-owner", "--xattrs", "--xattrs-include=*", "--acls", "--sparse"]


def native_architecture(machine=None):
    value = machine if machine is not None else platform.machine()
    try:
        return {"arm64": "arm64", "aarch64": "arm64", "amd64": "amd64", "x86_64": "amd64"}[value]
    except KeyError:
        raise ValueError("Native image provisioning requires Linux AMD64 or ARM64") from None


class Cancelled(BaseException):
    def __init__(self, signum):
        self.signum = signum


def cancel(signum, _frame):
    raise Cancelled(signum)


def owner_labels():
    owner = os.environ.get("DANTE_VM_NATIVE_OWNER", "")
    if owner and not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,127}", owner):
        raise ValueError("Invalid native build cleanup owner")
    return ["--label", "io.dante.native-owner=" + owner] if owner else []


def digest(path):
    result = hashlib.sha256()
    with Path(path).open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            result.update(block)
    return result.hexdigest()


def validate(plan):
    if set(plan) != {"schema_version", "recipe", "builder_image", "source", "steps"} or plan["schema_version"] != 1:
        raise ValueError("Unsupported native image plan")
    if not isinstance(plan["recipe"], str) or not isinstance(plan["builder_image"], str) or not IMAGE.fullmatch(plan["builder_image"]):
        raise ValueError("Native builder requires an immutable image identity")
    source = plan["source"]
    if not isinstance(source, dict) or set(source) != SOURCE_KEYS:
        raise ValueError("Unsupported native disk source")
    if source["format"] != "qcow2" or source["ssh_username"] != "vm" or type(source["use_backing_file"]) is not bool:
        raise ValueError("Native image requires qcow2 and the reviewed vm account")
    if not isinstance(source["cd_content"], dict) or any(not isinstance(k, str) or not isinstance(v, str) for k, v in source["cd_content"].items()):
        raise ValueError("Invalid cloud-init content")
    for key in SOURCE_KEYS - {"cd_content", "use_backing_file", "disk_size"}:
        if not isinstance(source[key], str) or not source[key] or "\0" in source[key]:
            raise ValueError("Invalid native image source field: " + key)
    if not isinstance(source["disk_size"], (str, int)) or isinstance(source["disk_size"], bool):
        raise ValueError("Invalid disk size")
    for key in ("output_directory", "vm_name"):
        path = PurePosixPath(source[key])
        if path.is_absolute() or ".." in path.parts or not path.parts:
            raise ValueError("Native output must remain in the recipe directory")
    if len(PurePosixPath(source["vm_name"]).parts) != 1:
        raise ValueError("Native disk name must be a basename")
    if not isinstance(plan["steps"], list) or not plan["steps"]:
        raise ValueError("Native image needs explicit provisioning steps")
    for step in plan["steps"]:
        if not isinstance(step, dict):
            raise ValueError("Invalid native provisioning step")
        kind = step.get("type")
        if kind == "file":
            if set(step) not in ({"type", "source", "destination"}, {"type", "content", "destination"}):
                raise ValueError("Unsupported file provisioner")
            if any(not isinstance(value, str) or "\0" in value for value in step.values()):
                raise ValueError("Invalid file provisioner value")
            path = PurePosixPath(step["destination"])
            if not path.is_absolute() or ".." in path.parts or len(path.parts) < 2:
                raise ValueError("Unsafe guest file destination")
        elif kind == "shell":
            if set(step) not in ({"type", "script", "environment_vars", "execute_command"},
                                 {"type", "inline", "environment_vars", "execute_command"}):
                raise ValueError("Unsupported shell provisioner")
            if "inline" in step and (not isinstance(step["inline"], list) or any(not isinstance(x, str) for x in step["inline"])):
                raise ValueError("Shell inline must contain strings")
            if "script" in step and not isinstance(step["script"], str):
                raise ValueError("Shell script must be a path")
            if not isinstance(step["environment_vars"], list) or any(not isinstance(x, str) or not re.match(r"^[A-Za-z_][A-Za-z0-9_]*=", x) for x in step["environment_vars"]):
                raise ValueError("Invalid shell environment")
            command = step["execute_command"]
            if not isinstance(command, str) or "<no value>" in command or re.search(r"{{(?!\s*\.(?:Path|Vars)\s*}})", command):
                raise ValueError("Unsupported shell command template")
        else:
            raise ValueError("Unsupported provisioner: " + str(kind))
    return plan


def load_plan(path, encoded=False):
    contents = path.read_bytes()
    if encoded:
        contents = base64.b64decode(contents, validate=True)
    return validate(json.loads(contents))


class Runner:
    def __init__(self, seconds=3300):
        self.deadline = time.monotonic() + seconds

    def chroot(self, root, *args, **kwargs):
        # Package hooks may start daemons or create storage mounts directly,
        # bypassing policy-rc.d. Give each command private mount/PID namespaces:
        # when its init exits, the kernel stops its remaining processes and
        # releases its mounts before we sync or export the guest filesystem.
        # Keep PID 1 outside the chroot so systemctl still recognizes offline
        # provisioning even when sudo removes SYSTEMD_OFFLINE from the env.
        return self.run(["unshare", "--mount", "--pid", "--fork", "--kill-child",
                         "--propagation", "private", "--mount-proc=" + str(root / "proc"),
                         "/bin/sh", "-c", '"$@" & wait "$!"', "dante-native-chroot",
                         "chroot", root, *args], **kwargs)

    def run(self, args, capture=False, check=True, env=None, timeout=900, cwd=None):
        remaining = min(timeout, self.deadline - time.monotonic())
        if remaining <= 0:
            raise TimeoutError("Native image build deadline exceeded")
        # Log phases, never commands containing evaluated environment or keys.
        done = threading.Event()
        def progress():
            while not done.wait(30):
                print("Native image: operation still running", flush=True)
        watcher = threading.Thread(target=progress, daemon=True)
        watcher.start()
        process = subprocess.Popen([str(x) for x in args], stdout=subprocess.PIPE if capture else None,
                                   env=env, cwd=cwd, text=True, start_new_session=True)
        try:
            output, _ = process.communicate(timeout=remaining)
        except BaseException:
            os.killpg(process.pid, signal.SIGKILL)
            process.wait()
            raise
        finally:
            done.set()
            watcher.join()
        if check and process.returncode:
            raise RuntimeError(f"Native image operation {args[0]} failed ({process.returncode})")
        return (output or "").strip() if capture else process.returncode


class Guest:
    def __init__(self, runner, disk):
        self.runner, self.disk, self.env = runner, disk, None

    def __enter__(self):
        value = self.runner.run(["guestfish", "--listen"], capture=True)
        match = re.fullmatch(r"GUESTFISH_PID=(\d+);\s*export GUESTFISH_PID;?", value)
        if not match:
            raise ValueError("Invalid guestfish session")
        self.env = dict(os.environ, GUESTFISH_PID=match[1])
        try:
            self.call("add-drive-opts", self.disk, "format:qcow2", "readonly:false")
            self.call("run", timeout=180)
            roots = self.call("inspect-os").splitlines()
            if len(roots) != 1:
                raise ValueError("Native disk must contain one Linux root")
            if native_architecture(self.call("inspect-get-arch", roots[0])) != native_architecture():
                raise ValueError("Native disk architecture must match the provisioning host")
            self.mounts = dict(line.split(": ", 1) for line in self.call("inspect-get-mountpoints", roots[0]).splitlines())
            if "/" not in self.mounts:
                raise ValueError("Guest has no root mount")
            self.identities = {p: self.call("vfs-uuid", dev) for p, dev in self.mounts.items()}
            for path, device in sorted(self.mounts.items(), key=lambda x: (len(x[0]), x[0])):
                self.call("mount", device, path)
            return self
        except BaseException:
            self.__exit__(None, None, None)
            raise

    def call(self, *args, timeout=900):
        return self.runner.run(["guestfish", "--remote", *map(str, args)], capture=True, env=self.env, timeout=timeout)

    def __exit__(self, *_):
        if self.env:
            # Cleanup must still work when the build deadline has expired.
            subprocess.run(["guestfish", "--remote", "exit"], env=self.env, timeout=30, check=False)
            self.env = None


def guest_path(root, value, follow_final=True):
    """Resolve guest absolute links against the guest root, never the host root."""
    if not value.startswith("/") or "\0" in value:
        raise ValueError("Guest paths must be absolute")
    pending = list(PurePosixPath(posixpath.normpath(value)).parts[1:])
    parts, links = [], 0
    while pending:
        part = pending.pop(0)
        path = root.joinpath(*parts, part)
        if path.is_symlink() and (pending or follow_final):
            links += 1
            if links > 40:
                raise ValueError("Guest symlink cycle")
            target = os.readlink(path)
            value = posixpath.normpath(posixpath.join("/", *parts, target))
            pending = list(PurePosixPath(value).parts[1:]) + pending
            parts = []
        else:
            parts.append(part)
    return root.joinpath(*parts)


def tree_paths(root):
    result = set()
    for parent, directories, files in os.walk(root, followlinks=False):
        for name in directories + files:
            result.add("/" + str((Path(parent) / name).relative_to(root)))
    return result


def deleted_roots(before, after, mounts):
    deleted = before - after
    result = sorted(p for p in deleted if not any(str(a) in deleted for a in PurePosixPath(p).parents))
    if any(m == p or m.startswith(p + "/") for p in result for m in mounts):
        raise ValueError("Provisioning removed a guest filesystem mountpoint")
    return result


@contextlib.contextmanager
def mounted_chroot(runner, root):
    mounted, saved = [], []
    provisioning = False
    try:
        for name, kind in (("proc", "proc"), ("sys", "sysfs"), ("dev", "tmpfs"), ("run", "tmpfs")):
            target = root / name
            target.mkdir(exist_ok=True)
            runner.run(["mount", "-t", kind, "-o", "nosuid", kind, target])
            mounted.append(target)
        for name in ("null", "zero", "random", "urandom", "tty"):
            target = root / "dev" / name
            target.touch()
            runner.run(["mount", "--bind", "/dev/" + name, target])
            mounted.append(target)
        # Bash process substitution (including DKMS hooks) opens /dev/fd/N.
        # Resolve descriptors through each chroot process's private proc mount.
        for name, target in (("fd", "/proc/self/fd"), ("stdin", "/proc/self/fd/0"),
                             ("stdout", "/proc/self/fd/1"), ("stderr", "/proc/self/fd/2")):
            (root / "dev" / name).symlink_to(target)
        (root / "dev/pts").mkdir(exist_ok=True)
        runner.run(["mount", "-t", "devpts", "-o", "newinstance,ptmxmode=0666", "devpts", root / "dev/pts"])
        mounted.append(root / "dev/pts")
        (root / "dev/ptmx").symlink_to("pts/ptmx")
        (root / "dev/shm").mkdir(exist_ok=True)
        runner.run(["mount", "-t", "tmpfs", "-o", "nosuid,nodev,mode=1777", "tmpfs", root / "dev/shm"])
        mounted.append(root / "dev/shm")
        hosts = guest_path(root, "/etc/hosts")
        host_content = hosts.read_bytes() if hosts.exists() else b"127.0.0.1 localhost\n"
        replacements = {"/etc/resolv.conf": Path("/etc/resolv.conf").read_bytes(),
                        "/etc/hosts": host_content + ("\n127.0.0.1 " + platform.node() + "\n").encode(),
                        "/usr/sbin/policy-rc.d": b"#!/bin/sh\nexit 101\n"}
        # GRUB needs the original partition devices; defer it to libguestfs
        # after filesystem writeback, while all apt/DKMS work stays native.
        if guest_path(root, "/usr/sbin/update-grub").exists():
            replacements["/usr/sbin/update-grub"] = b"#!/bin/sh\ntouch /run/dante-native-grub\n"
        for name, data in replacements.items():
            path = guest_path(root, name, follow_final=False)
            backup = path.with_name(path.name + ".dante-native-original")
            if backup.exists() or backup.is_symlink():
                raise ValueError("Guest contains a native build backup")
            existed = path.exists() or path.is_symlink()
            if existed:
                path.rename(backup)
            saved.append((path, backup, existed, data if name == "/etc/resolv.conf" else None))
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data)
            path.chmod(0o755 if name.startswith("/usr") else 0o644)
        provisioning = True
        yield
    finally:
        for path, backup, existed, resolver in reversed(saved):
            # Recipes may deliberately replace the temporary build resolver
            # with their guest-boot configuration. Keep that explicit change;
            # otherwise restore the original resolver, including its symlink.
            if provisioning and resolver is not None and (path.is_symlink() or not path.exists() or path.read_bytes() != resolver):
                backup.unlink(missing_ok=True)
                continue
            path.unlink(missing_ok=True)
            if existed:
                backup.rename(path)
        failures = []
        for target in reversed(mounted):
            result = subprocess.run(["umount", "--recursive", str(target)], timeout=30, check=False)
            if result.returncode:
                failures.append(str(target))
        if failures:
            raise RuntimeError("Could not unmount native build filesystems: " + ", ".join(failures))


def cloud_users(runner, root, content):
    import yaml
    if set(content) - {"meta-data", "user-data"}:
        raise ValueError("Unsupported cloud-init disk content")
    config = yaml.safe_load(content.get("user-data", ""))
    metadata = yaml.safe_load(content.get("meta-data", ""))
    if not isinstance(metadata, dict) or set(metadata) != {"instance-id", "local-hostname"} or not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,62}", str(metadata["local-hostname"])):
        raise ValueError("Unsupported cloud-init instance metadata")
    if not isinstance(config, dict) or set(config) - {"users", "disable_root", "ssh_pwauth", "bootcmd"}:
        raise ValueError("Unsupported cloud-init configuration")
    if config.get("disable_root") is not True or config.get("ssh_pwauth") is not False:
        raise ValueError("Native build requires locked root/password SSH")
    if config.get("bootcmd", []) not in ([], ["systemctl mask --runtime apt-daily.service apt-daily-upgrade.service\n"]):
        raise ValueError("Unsupported cloud-init boot command")
    users = config.get("users")
    if not isinstance(users, list) or len(users) != 1 or not isinstance(users[0], dict):
        raise ValueError("Native image requires one explicit vm account")
    user = users[0]
    if set(user) != {"name", "groups", "shell", "sudo", "ssh_authorized_keys"} or user["name"] != "vm" or user["groups"] != ["adm", "sudo"] or user["shell"] != "/bin/bash" or user["sudo"] != "ALL=(ALL) NOPASSWD:ALL":
        raise ValueError("Unsupported native build account")
    keys = user["ssh_authorized_keys"]
    if not isinstance(keys, list) or any(not isinstance(k, str) or "\n" in k for k in keys):
        raise ValueError("Invalid build public key")
    if runner.chroot(root, "id", "vm", check=False):
        runner.chroot(root, "useradd", "--create-home", "--shell", "/bin/bash", "--groups", "adm,sudo", "vm")
    runner.chroot(root, "usermod", "--lock", "root")
    guest_path(root, "/etc/hostname").write_text(metadata["local-hostname"] + "\n")
    sudo = guest_path(root, "/etc/sudoers.d/90-cloud-init-users")
    sudo.parent.mkdir(exist_ok=True)
    sudo.write_text("vm ALL=(ALL) NOPASSWD:ALL\n")
    sudo.chmod(0o440)
    ssh = guest_path(root, "/etc/ssh/sshd_config.d/50-cloud-init.conf")
    ssh.parent.mkdir(parents=True, exist_ok=True)
    ssh.write_text("PasswordAuthentication no\n")


def prepare_file_source(value, recipe, basename):
    """Adapt reviewed runtime operations while preserving offline image state."""
    if recipe != "examples/nico-local-dpf/dpu":
        return value
    commands = {
        "remove-software-stack.sh": (
            "systemctl disable --now mlx5-backend.service mlx5-ovs.service mlx5-ovsdb.service nico-hardware-shim.service vm-nico-dpu-agent.service vm-nico-dhcp-server.service",
        ),
        "install-kubernetes.sh": (
            "systemctl enable --now containerd.service",
            "systemctl disable --now kubelet.service",
        ),
    }
    if basename not in commands:
        return value
    # Noble's systemctl --now contacts the service manager even in a chroot.
    # Configure the real unit links, leaving service startup to guest boot.
    for command in commands[basename]:
        original = "\n" + command + "\n"
        if value.count(original) != 1:
            raise ValueError("DPU service offline provisioning contract changed")
        value = value.replace(original, "\n" + command.replace(" --now ", " ") + "\n")
    if basename != "install-kubernetes.sh":
        return value
    probe = "modprobe fwctl\ntest -d /sys/class/fwctl"
    if value.count(probe) != 1:
        raise ValueError("DPU firmware-control offline provisioning contract changed")
    # Module loading belongs to guest boot. Validate the module for the exact
    # kernel selected by the driver installer, independent of the host kernel.
    return value.replace(probe, '''native_kernel=$(sed -n 's/^kernel=//p' /usr/share/vm/dpu-driver)
test -n "$native_kernel"
modinfo -k "$native_kernel" fwctl >/dev/null''')


def prepare_script(value, recipe=""):
    # This wait observes the build boot, not a required image side effect.
    value = re.sub(r"(?m)^([ \t]*)(?:sudo\s+)?cloud-init status --wait[ \t]*$",
                   r"\1: # No cloud-init daemon runs during native provisioning", value)
    if recipe in ("library/network/tor/arm64/build", "library/network/tor/amd64/build"):
        runtime_check = "sysctl -p /etc/sysctl.d/90-vm-tor-forwarding.conf\nsystemctl restart frr\nsystemctl is-active --quiet frr\nvtysh -c 'show version'"
        if value.count(runtime_check) != 1:
            raise ValueError("ToR offline provisioning contract changed")
        value = value.replace(runtime_check, "systemctl is-enabled --quiet frr.service\nvtysh -C -f /etc/frr/frr.conf")
    return value


def provision(runner, root, plan):
    cloud_users(runner, root, plan["source"]["cd_content"])
    accounts = [line.split(":") for line in guest_path(root, "/etc/passwd").read_text().splitlines() if line.startswith("vm:")]
    if len(accounts) != 1:
        raise ValueError("Native provisioning account is missing or ambiguous")
    uid, gid = int(accounts[0][2]), int(accounts[0][3])
    for number, step in enumerate(plan["steps"]):
        print(f"Native image: provisioning step {number + 1}/{len(plan['steps'])}", flush=True)
        if step["type"] == "file":
            destination = guest_path(root, step["destination"])
            if "content" in step:
                destination.parent.mkdir(parents=True, exist_ok=True)
                destination.write_text(step["content"])
            else:
                source = Path(step["source"])
                if source.is_dir():
                    if not step["source"].endswith("/"):
                        destination /= source.name
                    shutil.copytree(source, destination, dirs_exist_ok=True, symlinks=True)
                else:
                    if destination.is_dir():
                        destination /= source.name
                    destination.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copy2(source, destination)
                    if plan["recipe"] == "examples/nico-local-dpf/dpu" and source.name in ("install-kubernetes.sh", "remove-software-stack.sh"):
                        destination.write_text(prepare_file_source(source.read_text(), plan["recipe"], source.name))
            for parent, directories, files in os.walk(destination, followlinks=False):
                for name in directories + files:
                    os.chown(Path(parent) / name, uid, gid, follow_symlinks=False)
            os.chown(destination, uid, gid, follow_symlinks=False)
            continue
        script = Path(step["script"]).read_text() if "script" in step else "#!/bin/sh\nset -e\n" + "\n".join(step["inline"]) + "\n"
        guest = f"/tmp/dante-native-step-{number}.sh"
        path = guest_path(root, guest)
        path.write_text(prepare_script(script, plan["recipe"]))
        path.chmod(0o755)
        os.chown(path, uid, gid)
        command = step["execute_command"] or "chmod +x {{ .Path }}; {{ .Vars }} {{ .Path }}"
        variables = " ".join(name + "=" + shlex.quote(value) for name, value in (item.split("=", 1) for item in step["environment_vars"]))
        command = re.sub(r"{{\s*\.Path\s*}}", shlex.quote(guest), command)
        command = re.sub(r"{{\s*\.Vars\s*}}", lambda _: variables, command)
        try:
            runner.chroot(root, "/usr/sbin/runuser", "-u", "vm", "--", "/usr/bin/env",
                        "HOME=/home/vm", "USER=vm", "LANG=C.UTF-8", "TERM=dumb", "SYSTEMD_OFFLINE=1",
                        *step["environment_vars"], "/bin/sh", "-c", "cd /home/vm && " + command)
        finally:
            path.unlink(missing_ok=True)
    # Portable images never contain build authorization or build SSH host keys.
    for directory in ("/home/vm/.ssh", "/root/.ssh"):
        guest_path(root, directory + "/authorized_keys", follow_final=False).unlink(missing_ok=True)
    for key in guest_path(root, "/etc/ssh").glob("ssh_host_*"):
        if key.is_file() or key.is_symlink():
            key.unlink()


@contextlib.contextmanager
def loop_disk(raw):
    """Atomically attach with AUTOCLEAR so even SIGKILL releases this disk."""
    # Stable Linux UAPI: loop_config is 304 bytes, with loop_info64 flags at
    # offset60. AUTOCLEAR|PARTSCAN is set during LOOP_CONFIGURE, never afterward.
    with raw.open("r+b") as stream, open("/dev/loop-control", "rb") as control:
        for _ in range(32):
            number = fcntl.ioctl(control.fileno(), 0x4C82)  # LOOP_CTL_GET_FREE
            device = Path("/dev/loop" + str(number))
            if not device.exists():
                os.mknod(device, stat.S_IFBLK | 0o600, os.makedev(7, number))
            details = device.stat()
            if not stat.S_ISBLK(details.st_mode) or details.st_rdev != os.makedev(7, number):
                raise ValueError("Invalid native loop node")
            descriptor = os.open(device, os.O_RDWR | os.O_CLOEXEC)
            try:
                config = bytearray(304)
                struct.pack_into("=I", config, 0, stream.fileno())
                struct.pack_into("=I", config, 60, 4 | 8)
                fcntl.ioctl(descriptor, 0x4C0A, config)  # LOOP_CONFIGURE
            except OSError as error:
                os.close(descriptor)
                if error.errno == errno.EBUSY:
                    continue
                raise
            try:
                yield str(device)
            finally:
                os.close(descriptor)
            return
    raise RuntimeError("Could not allocate an unused native loop device")


def loop_available(_runner, directory):
    """Loop devices are optional; a positively tested path avoids TCG tar I/O."""
    probe = directory / "loop-probe.raw"
    with probe.open("wb") as stream:
        stream.truncate(16 * 1024 * 1024)
    try:
        with loop_disk(probe):
            pass
    except (RuntimeError, OSError):
        return False
    finally:
        probe.unlink()
    return True


def provision_loop(runner, disk, root, plan, mounts, identities, source):
    """Modify the original filesystems directly, retaining GPT, UUIDs and EFI."""
    raw = disk.with_suffix(".raw")
    runner.run(["qemu-img", "convert", "-f", "qcow2", "-O", "raw", disk, raw])
    loop = loop_disk(raw)
    device = loop.__enter__()
    mounted, partitions = [], []
    try:
        for path, guest_device in sorted(mounts.items(), key=lambda x: (len(x[0]), x[0])):
            match = re.fullmatch(r"/dev/sd[a-z]([0-9]+)", guest_device)
            if not match:
                raise ValueError("Unsupported native partition device")
            partition = device + "p" + match[1]
            # Minimal container hosts may not run udev; create only the exact
            # kernel-reported device node in this container's private /dev.
            major, minor = (Path("/sys/class/block") / Path(partition).name / "dev").read_text().strip().split(":")
            if not Path(partition).exists():
                runner.run(["mknod", partition, "b", major, minor])
            details = Path(partition).stat()
            if not stat.S_ISBLK(details.st_mode) or details.st_rdev != os.makedev(int(major), int(minor)):
                raise ValueError("Native partition node does not match the attached disk")
            if runner.run(["blkid", "-s", "UUID", "-o", "value", partition], capture=True) != identities[path]:
                raise ValueError("Native loop filesystem identity differs")
            target = guest_path(root, path)
            target.mkdir(parents=True, exist_ok=True)
            runner.run(["mount", partition, target])
            mounted.append(target)
            partitions.append((partition, identities[path]))
        with mounted_chroot(runner, root):
            provision(runner, root, plan)
            grub = (root / "run/dante-native-grub").exists()
        for partition, identity in partitions:
            if runner.run(["blkid", "-s", "UUID", "-o", "value", partition], capture=True) != identity:
                raise ValueError("Native provisioning changed a filesystem UUID")
        runner.run(["sync", "-f", root])
    finally:
        failures = []
        for target in reversed(mounted):
            if subprocess.run(["umount", str(target)], timeout=30, check=False).returncode:
                failures.append(str(target))
        loop.__exit__(None, None, None)
        if failures:
            raise RuntimeError("Could not release native disk: " + ", ".join(failures))
    disk.unlink()
    if plan["source"]["use_backing_file"]:
        # Safe rebase compares the modified raw disk with the original parent,
        # producing a real delta even when the parent itself has backing files.
        runner.run(["qemu-img", "create", "-f", "qcow2", "-F", "raw", "-b", raw, disk])
        runner.run(["qemu-img", "rebase", "-f", "qcow2", "-F", "qcow2", "-b", source, disk])
    else:
        runner.run(["qemu-img", "convert", "-f", "raw", "-O", "qcow2", raw, disk])
    raw.unlink()
    if grub:
        with Guest(runner, disk) as guest:
            guest.call("command", "/usr/sbin/update-grub", timeout=180)
            guest.call("sync")


def export_disk(disk, work):
    # Provisioning needs root, but vmctl finalizes and caches the disk as the
    # caller. Keep guest ownership inside the disk intact; transfer only these
    # two output files to the owner of the caller's private work directory.
    owner = work.stat()
    result = work / "result.qcow2"
    shutil.copyfile(disk, result)
    result.chmod(0o600)
    os.chown(result, owner.st_uid, owner.st_gid)
    receipt = work / "complete.json"
    receipt.write_text(json.dumps({"schema_version": 1, "complete": True}))
    receipt.chmod(0o600)
    os.chown(receipt, owner.st_uid, owner.st_gid)


def inside(plan_path):
    if platform.system() != "Linux" or platform.machine() not in ("aarch64", "arm64", "x86_64", "amd64") or os.geteuid() != 0:
        raise ValueError("Native image executor must run as root on Linux AMD64 or ARM64")
    plan = json.loads(plan_path.read_text())
    runner = Runner(int(os.environ.get("DANTE_NATIVE_IMAGE_TIMEOUT_SECONDS", "3300")))
    source = Path(urllib.parse.unquote(urllib.parse.urlsplit(plan["source"]["iso_url"]).path))
    native_work = Path(tempfile.mkdtemp(prefix="dante-native-", dir="/var/tmp"))
    disk, root = native_work / "result.qcow2", native_work / "root"
    before_tar, after_tar = native_work / "before.tar", native_work / "after.tar"
    if plan["source"]["use_backing_file"]:
        runner.run(["qemu-img", "create", "-f", "qcow2", "-F", "qcow2", "-b", source, disk])
    else:
        runner.run(["qemu-img", "convert", "-f", "qcow2", "-O", "qcow2", source, disk])
    size = str(plan["source"]["disk_size"])
    if size:
        if not re.fullmatch(r"[1-9][0-9]*[MG]?", size):
            raise ValueError("Unsupported native disk size")
        # Packer interprets a bare disk_size in MiB.
        requested = int(size.rstrip("MG")) * (1024 ** (3 if size.endswith("G") else 2))
        info = json.loads(runner.run(["qemu-img", "info", "--output=json", disk], capture=True))
        if requested > info["virtual-size"]:
            runner.run(["qemu-img", "resize", disk, str(requested)])
    print("Native image: extracting guest filesystems", flush=True)
    root.mkdir()
    native_loop = loop_available(runner, native_work)
    with Guest(runner, disk) as guest:
        # Root cloud images already carry their filesystem layout. Grow only
        # its existing ext4 partition; never replace GPT, EFI or filesystem IDs.
        root_device = guest.mounts["/"]
        if guest.call("vfs-type", root_device) != "ext4":
            raise ValueError("Native image root must use ext4")
        grow_root(guest, root_device)
        if not native_loop:
            guest.call("tar-out", "/", before_tar, "numericowner:true", "xattrs:true", "acls:true", "selinux:true")
            runner.run(["tar", *TAR_OPTIONS, "--same-permissions", "--delay-directory-restore", "-xf", before_tar, "-C", root])
            before_tar.unlink()
            before = tree_paths(root)
            with mounted_chroot(runner, root):
                provision(runner, root, plan)
                grub = (root / "run/dante-native-grub").exists()
            after = tree_paths(root)
            for path in deleted_roots(before, after, guest.mounts):
                guest.call("rm-rf", path)
            print("Native image: writing guest filesystems", flush=True)
            runner.run(["tar", *TAR_OPTIONS, "-cf", after_tar, "-C", root, "."])
            guest.call("tar-in", after_tar, "/", "xattrs:true", "acls:true", "selinux:true")
            after_tar.unlink()
            if grub:
                guest.call("command", "/usr/sbin/update-grub", timeout=180)
        for path, device in guest.mounts.items():
            if guest.call("vfs-uuid", device) != guest.identities[path]:
                raise ValueError("Native provisioning changed a filesystem UUID")
        guest.call("sync")
        mounts, identities = guest.mounts, guest.identities
    if native_loop:
        print("Native image: provisioning through native loop mounts", flush=True)
        provision_loop(runner, disk, root, plan, mounts, identities, source)
    runner.run(["qemu-img", "check", disk])
    export_disk(disk, Path("/work"))


def grow_root(guest, root_device):
    """Grow the existing final GPT partition without changing any identity."""
    device = guest.call("part-to-dev", root_device)
    number = int(guest.call("part-to-partnum", root_device))
    if guest.call("part-get-parttype", device) != "gpt":
        raise ValueError("Native root requires the reviewed GPT layout")
    parts = guest.call("part-list", device)
    records = [dict(re.findall(r"(part_num|part_end):\s*(\d+)", block))
               for block in re.findall(r"\{([^}]+)\}", parts)]
    if not records or any(set(x) != {"part_num", "part_end"} for x in records):
        raise ValueError("Invalid guest partition table")
    if int(max(records, key=lambda p: int(p["part_end"]))["part_num"]) != number:
        raise ValueError("Root must be the physically final partition")
    guid = guest.call("part-get-disk-guid", device)
    root_guid = guest.call("part-get-gpt-guid", device, number)
    guest.call("umount-all")
    guest.call("part-expand-gpt", device)
    sectors = int(guest.call("blockdev-getsz", device))
    guest.call("part-resize", device, number, sectors - 34)
    guest.call("e2fsck-f", root_device)
    guest.call("resize2fs", root_device)
    if guest.call("part-get-disk-guid", device) != guid or guest.call("part-get-gpt-guid", device, number) != root_guid:
        raise ValueError("Growing the root changed GPT identity")
    for path, device in sorted(guest.mounts.items(), key=lambda x: (len(x[0]), x[0])):
        guest.call("mount", device, path)


def download(url, target):
    if urllib.parse.urlsplit(url).scheme != "https":
        raise ValueError("Native image downloads require HTTPS")
    with urllib.request.urlopen(url, timeout=60) as response, target.open("wb") as output:
        shutil.copyfileobj(response, output, 1024 * 1024)


def source_image(source, work):
    url = urllib.parse.urlsplit(source["iso_url"])
    if url.scheme == "file" and url.netloc in ("", "localhost"):
        path = Path(urllib.parse.unquote(url.path)).resolve(strict=True)
        if not path.is_file():
            raise ValueError("Parent disk must be a regular file")
    elif url.scheme == "https" and not source["use_backing_file"]:
        path = work / "source.qcow2"
        download(source["iso_url"], path)
    else:
        raise ValueError("Invalid native image source URL")
    checksum = source["iso_checksum"]
    if checksum.startswith("file:https://"):
        checksum_file = work / "SHA256SUMS"
        download(checksum[5:], checksum_file)
        name = PurePosixPath(url.path).name
        matches = [line.split()[0] for line in checksum_file.read_text().splitlines()
                   if len(line.split()) == 2 and line.split()[1].lstrip("*") == name]
        if len(matches) != 1:
            raise ValueError("Cloud image checksum is missing or ambiguous")
        checksum = "sha256:" + matches[0]
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", checksum) or digest(path) != checksum[7:]:
        raise ValueError("Native source disk checksum mismatch")
    return path


def backing_files(runner, image, disk):
    """Inspect each local layer without opening an unresolved backing chain."""
    result = []
    while True:
        disk = disk.resolve(strict=True)
        if not disk.is_file() or disk in result or len(result) >= 32:
            raise ValueError("Invalid or cyclic native backing chain")
        if any(disk.is_relative_to(p) for p in ("/work", "/tool", "/input", "/dev", "/proc", "/sys")) or any(c in str(disk) for c in ",\n\r"):
            raise ValueError("Native backing path conflicts with container mounts")
        info = json.loads(runner.run(["docker", "run", "--rm", *owner_labels(), "--network", "none", "--mount",
                                     f"type=bind,src={disk},dst={disk},readonly", "--entrypoint", "qemu-img",
                                     image, "info", "--output=json", "-f", "qcow2", disk], capture=True))
        if info.get("format") != "qcow2":
            raise ValueError("Native backing layers must all be qcow2")
        result.append(disk)
        backing = info.get("backing-filename")
        if not backing:
            return result
        if not isinstance(backing, str) or ":" in backing:
            raise ValueError("Native backing layers must be local files")
        disk = disk.parent / backing


def execute(plan_path, encoded=False, force=False):
    plan_path = plan_path.resolve(strict=True)
    recipe = Path.cwd().resolve()
    plan = load_plan(plan_path, encoded)
    runner = Runner()
    architecture = native_architecture()
    if native_architecture(runner.run(["docker", "info", "--format", "{{.Architecture}}"], capture=True, timeout=30)) != architecture:
        raise ValueError("Native image builds require a matching Docker host architecture")
    output = recipe / plan["source"]["output_directory"] / plan["source"]["vm_name"]
    if not output.resolve().is_relative_to(recipe) or output.is_symlink():
        raise ValueError("Native image output escapes recipe")
    output.parent.mkdir(parents=True, exist_ok=True)
    if output.exists():
        if not output.is_file():
            raise ValueError("Native image output must be a regular file")
        if not force:
            raise ValueError("Native image output already exists; use --force to rebuild")
    with tempfile.TemporaryDirectory(prefix="dante-native-image-", dir=output.parent) as temporary:
        work = Path(temporary)
        disk = source_image(plan["source"], work)
        chain = backing_files(runner, plan["builder_image"], disk)
        if output.exists() and any(output.samefile(layer) for layer in chain):
            raise ValueError("Native image output aliases a source disk")
        plan["source"]["iso_url"] = disk.as_uri()
        for number, step in enumerate(plan["steps"]):
            for field in ("source", "script"):
                if field not in step:
                    continue
                original = (recipe / step[field]).resolve(strict=True)
                contents = step[field].endswith("/")
                target = work / "inputs" / str(number) / original.name
                target.parent.mkdir(parents=True, exist_ok=True)
                if original.is_dir():
                    shutil.copytree(original, target, symlinks=True)
                elif original.is_file():
                    shutil.copy2(original, target)
                else:
                    raise ValueError("Provisioning input must be a regular file or directory")
                step[field] = "/work/" + str(target.relative_to(work)) + ("/" if contents else "")
        (work / "plan.json").write_text(json.dumps(plan))
        tools = work / "tools"
        tools.mkdir()
        for name in ("native-image-builder.py", "native-image-container.sh"):
            shutil.copy2(Path(__file__).with_name(name), tools / name)
        name = "dante-native-" + uuid.uuid4().hex
        command = ["docker", "run", "--rm", "--name", name, *owner_labels(), "--platform", "linux/" + architecture, "--privileged",
                   "--mount", f"type=bind,src={work},dst=/work",
                   "--mount", f"type=bind,src={tools},dst=/tool,readonly"]
        for layer in chain:
            command.extend(["--mount", f"type=bind,src={layer},dst={layer},readonly"])
        command.extend(["--entrypoint", "/bin/bash", plan["builder_image"], "/tool/native-image-container.sh", "/work/plan.json"])
        try:
            runner.run(command, timeout=3300)
            receipt = json.loads((work / "complete.json").read_text())
            if receipt != {"schema_version": 1, "complete": True} or not (work / "result.qcow2").is_file():
                raise ValueError("Native executor did not complete")
            # Check with the host caller's permissions before Packer reports
            # success. vmctl must be able to rewrite the child's backing path.
            try:
                with (work / "result.qcow2").open("r+b"):
                    pass
            except OSError as error:
                raise ValueError("Native image output is not writable by the build user") from error
            if plan["source"]["use_backing_file"]:
                runner.run(["docker", "run", "--rm", *owner_labels(), "--network", "none", "--mount",
                            f"type=bind,src={work},dst=/work", "--entrypoint", "qemu-img",
                            plan["builder_image"], "rebase", "-u", "-f", "qcow2", "-F", "qcow2",
                            "-b", disk, "/work/result.qcow2"])
            # A forced Packer rebuild may leave the prior recipe output here.
            # Keep it until the new disk is complete, then replace it atomically.
            os.replace(work / "result.qcow2", output)
        finally:
            subprocess.run(["docker", "rm", "--force", name], stdout=subprocess.DEVNULL,
                           stderr=subprocess.DEVNULL, timeout=30, check=False)
    print("Native image: completed", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--inside", action="store_true")
    mode.add_argument("--encoded-plan", action="store_true", help="decode the base64 plan emitted by Packer")
    parser.add_argument("--force", action="store_true", help="atomically replace an existing completed output")
    parser.add_argument("plan", type=Path)
    args = parser.parse_args()
    signal.signal(signal.SIGTERM, cancel)
    signal.signal(signal.SIGINT, cancel)
    try:
        if args.inside:
            inside(args.plan)
        else:
            execute(args.plan, encoded=args.encoded_plan, force=args.force)
    except Cancelled as error:
        parser.exit(128 + error.signum, "Native image build cancelled\n")
    except (ValueError, RuntimeError, OSError, subprocess.SubprocessError) as error:
        parser.exit(1, f"Native image build failed: {error}\n")
