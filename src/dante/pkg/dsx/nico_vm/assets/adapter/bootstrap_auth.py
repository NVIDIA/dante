# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Manage the MicroK8s authenticator required by DPF agent bootstrap."""
import json
from pathlib import Path
import re
import subprocess
import sys

FLAG = "--enable-bootstrap-token-auth=true"


def restart():
    subprocess.run(["systemctl", "restart", "snap.microk8s.daemon-kubelite.service"], check=True, timeout=180)
    subprocess.run(["/snap/bin/microk8s", "status", "--wait-ready"], check=True, timeout=900)


def configure(runtime, phase, snap_data=Path("/var/snap/microk8s/current")):
    args = snap_data/"args/kube-apiserver"
    record = runtime/"bootstrap-auth-owned.json"
    if phase not in ["prepare", "prepare-deferred", "restart", "destroy"]:
        raise ValueError("unsupported bootstrap authentication phase")
    if args.is_symlink() or record.is_symlink():
        raise ValueError("refusing a symlink in bootstrap authentication ownership")
    state = json.loads(record.read_text()) if record.exists() else None
    if state and (state.get("runtime") != str(runtime) or state.get("state") not in ["enabling", "enabled", "disabling"]):
        raise ValueError("bootstrap authentication ownership changed")
    if phase == "destroy" and state is None:
        return
    text = args.read_text()
    settings = [line for line in text.splitlines() if re.match(r"\s*--enable-bootstrap-token-auth(?:[=\s]|$)", line)]

    def save(status):
        record.write_text(json.dumps({"runtime": str(runtime), "state": status}) + "\n")
        record.chmod(0o600)

    if phase == "restart":
        # Finish a preparation that left the restart to its caller.
        if state is None or state["state"] != "enabling":
            return
        if settings != [FLAG]:
            raise ValueError("owned bootstrap authentication setting was removed")
        restart()
        save("enabled")
    elif phase in ["prepare", "prepare-deferred"]:
        if state and state["state"] == "disabling":
            raise ValueError("finish bootstrap authentication cleanup before preparing again")
        if settings and settings != [FLAG]:
            raise ValueError("conflicting MicroK8s bootstrap-token authentication setting")
        if state and state["state"] == "enabled" and not settings:
            raise ValueError("owned bootstrap authentication setting was removed")
        if settings == [FLAG] and (state is None or state["state"] == "enabled"):
            return
        save("enabling")
        if not settings:
            args.write_text(text + ("" if not text or text.endswith("\n") else "\n") + FLAG + "\n")
        # The restart interrupts every client of the API server. A caller
        # that prepares beside other cluster work restarts once that is done.
        if phase == "prepare-deferred":
            return
        restart()
        save("enabled")
    else:
        if settings != [FLAG] and not (settings == [] and state["state"] == "disabling"):
            raise ValueError("owned bootstrap authentication setting changed; retaining it")
        save("disabling")
        args.write_text("".join(line for line in text.splitlines(keepends=True) if line.rstrip("\r\n") != FLAG))
        restart()
        record.unlink()


if __name__ == "__main__":
    configure(Path(sys.argv[1]), sys.argv[2])
