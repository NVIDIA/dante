# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Own one software TPM for a Mirage Host OS, independent of guest power."""
import argparse
import fcntl
import os
import json
from pathlib import Path
import re
import shutil
import signal
import stat
import subprocess
import tempfile
import time
from uuid import UUID


def instance(project, name, fleet):
    nodes = json.loads(subprocess.check_output(
        ["incus", "--project", project, "list", name, "--fast", "--format=json"]))
    node, = [item for item in nodes if item["name"] == name]
    config = node["config"]
    if (node["type"] != "container" or config.get("user.dsx.fleet") != fleet or
            config.get("user.dsx.role") != "host-os" or name != config["user.dsx.chassis"] + "-host-os"):
        raise ValueError("expected this fleet's Host OS container")
    return node, str(UUID(config["volatile.uuid"]))


def provision_state(state, name):
    if not state.exists():
        with tempfile.TemporaryDirectory(dir=state.parent) as tmp:
            new = Path(tmp) / "state"
            new.mkdir(mode=0o700)
            subprocess.run(["swtpm_setup", "--tpm2", "--tpmstate", str(new), "--create-ek-cert",
                            "--create-platform-cert", "--lock-nvram", "--vmid", name,
                            "--write-ek-cert-files", str(new)], check=True, stdout=subprocess.DEVNULL)
            new.rename(state)
    if (state.is_symlink() or state.stat().st_uid != 0 or state.stat().st_mode & 0o077 or
            not all(not p.is_symlink() and p.is_file() and p.stat().st_size
                    for p in (state / "tpm2-00.permall", state / "ek-rsa2048.crt"))):
        raise ValueError("incomplete or incorrectly owned Mirage TPM state")


def device_numbers(path):
    st = path.stat()
    if not stat.S_ISCHR(st.st_mode):
        raise ValueError(f"expected character device at {path}")
    return os.major(st.st_rdev), os.minor(st.st_rdev)


def wait_for_devices(process, line):
    match = re.fullmatch(r"New TPM device: /dev/tpm(\d+) \(major/minor = (\d+)/(\d+)\)", line.strip())
    if not match:
        raise ValueError("swtpm did not announce a virtual TPM")
    index, major, minor = map(int, match.groups())
    result = []
    for stem, expected in (("tpm", (major, minor)), ("tpmrm", None)):
        name = stem + str(index)
        kernel = Path("/sys/class", stem, name, "dev")
        device = Path("/dev", name)
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline and process.poll() is None:
            try:
                pair = tuple(map(int, kernel.read_text().strip().split(":")))
                if (kernel.resolve() == Path("/sys/devices/virtual", stem, name, "dev") and
                        device_numbers(device) == pair and (expected is None or expected == pair)):
                    result.append(device)
                    break
            except FileNotFoundError:
                pass
            time.sleep(0.025)
        else:
            raise RuntimeError(f"swtpm or kernel did not publish {name}")
    return result


def specs(uid):
    return {f"mirage-{leaf}": {"type": "unix-char", "source": f"/dev/mirage-{uid}/{leaf}",
                               "path": "/dev/" + leaf, "mode": "0600"}
            for leaf in ("tpm0", "tpmrm0")}


def serve(project, name, fleet, uid, state):
    cli = ["incus", "--project", project, "config", "device"]
    owned = specs(uid)
    aliases = Path("/dev/mirage-" + uid)
    aliases.mkdir(mode=0o700, exist_ok=True)
    node, current = instance(project, name, fleet)
    if current != uid or aliases.is_symlink() or aliases.stat().st_uid != 0 or aliases.stat().st_mode & 0o077:
        raise ValueError("Host OS identity or device directory changed")
    for key, dev in node["expanded_devices"].items():
        if key in owned and dev == owned[key]:
            continue
        if key in owned or dev.get("type") == "tpm" or dev.get("path") in ("/dev/tpm0", "/dev/tpmrm0"):
            raise ValueError("Host OS already has a different TPM device")
    # Recover from an interrupted prior supervisor or host reboot. Existing
    # Incus device config may still name a kernel number from the old process.
    for key, spec in owned.items():
        if node["devices"].get(key) == spec:
            subprocess.run([*cli, "remove", name, key], check=True)
        Path(spec["source"]).unlink(missing_ok=True)
    stopping = False

    def stop(_signum, _frame):
        nonlocal stopping
        stopping = True

    signal.signal(signal.SIGTERM, stop)
    with subprocess.Popen(["swtpm", "chardev", "--vtpm-proxy", "--tpm2", "--tpmstate", "dir=" + str(state)],
                          stdout=subprocess.PIPE, text=True) as process:
        try:
            nodes = wait_for_devices(process, process.stdout.readline())
            for (key, spec), source in zip(owned.items(), nodes, strict=True):
                alias = Path(spec["source"])
                # Sources disappear on host reboot. A recycled /dev/tpmX
                # must never be selected by a stale instance configuration.
                os.link(source, alias)
                subprocess.run([*cli, "add", name, key, "unix-char",
                                *(f"{k}={v}" for k, v in spec.items() if k != "type")], check=True)
            subprocess.run(["systemd-notify", "--ready"], check=True)
            while not stopping:
                if process.poll() is not None:
                    raise RuntimeError("tray swtpm exited")
                time.sleep(0.2)
        finally:
            try:
                node, current = instance(project, name, fleet)
                if current == uid:
                    for key, spec in owned.items():
                        if node["devices"].get(key) == spec:
                            subprocess.run([*cli, "remove", name, key], check=True)
            finally:
                for spec in owned.values():
                    Path(spec["source"]).unlink(missing_ok=True)
                aliases.rmdir()
                if process.poll() is None:
                    process.terminate()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("ensure", "serve", "stop"))
    parser.add_argument("project")
    parser.add_argument("instance")
    parser.add_argument("fleet")
    args = parser.parse_args()
    os.umask(0o077)
    node, uid = instance(args.project, args.instance, args.fleet)
    unit = "mirage-vtpm-" + uid + ".service"
    root = Path("/var/lib/swtpm/mirage")
    state = root / uid
    if args.action == "serve":
        serve(args.project, args.instance, args.fleet, uid, state)
        return
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    if root.is_symlink() or root.stat().st_uid != 0 or root.stat().st_mode & 0o077:
        raise ValueError("unsafe Mirage TPM storage")
    with (root / (uid + ".lock")).open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        active = subprocess.run(["systemctl", "is-active", "--quiet", unit]).returncode == 0
        if args.action == "stop":
            if active:
                subprocess.run(["systemctl", "stop", unit], check=True)
            return
        if active:
            node, current = instance(args.project, args.instance, args.fleet)
            if current != uid:
                raise ValueError("Host OS was replaced while waiting for virtual TPM")
            for key, spec in specs(uid).items():
                if node["devices"].get(key) != spec:
                    raise RuntimeError("running virtual TPM does not match Incus mapping")
            return
        provision_state(state, args.instance)
        subprocess.run(["systemd-run", "--collect", "--unit", unit, "--service-type=notify",
                        "--property=NotifyAccess=all", "--property=KillMode=mixed",
                        "--property=TimeoutStartSec=45", "--property=UMask=0077",
                        "/usr/bin/python3", str(Path(__file__).resolve()), "serve",
                        args.project, args.instance, args.fleet], check=True)


if __name__ == "__main__":
    main()
