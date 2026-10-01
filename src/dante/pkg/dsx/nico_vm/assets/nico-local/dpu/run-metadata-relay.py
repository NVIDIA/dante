#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Forward metadata to the real agent on the subfunction and tenant VRFs."""

import json
import os
import re
import signal
import subprocess
import threading


def metadata_interfaces():
    links = json.loads(subprocess.check_output(["ip", "-j", "-d", "link", "show"]))
    return {
        (link["ifname"], link["ifindex"])
        for link in links
        if link["ifname"] == "pf0dpu1"
        or (
            re.fullmatch(r"vpc_[0-9]+", link["ifname"])
            and link.get("linkinfo", {}).get("info_kind") == "vrf"
        )
    }


def stop(process):
    # socat forks accepted connections; close the whole listener's group.
    try:
        os.killpg(process.pid, signal.SIGTERM)
    except ProcessLookupError:
        pass
    try:
        process.wait(timeout=3)
    except subprocess.TimeoutExpired:
        os.killpg(process.pid, signal.SIGKILL)
        process.wait()


def main():
    stopped = threading.Event()
    for sig in (signal.SIGTERM, signal.SIGINT):
        signal.signal(sig, lambda *_: stopped.set())
    listeners = {}
    try:
        while not stopped.is_set():
            interfaces = metadata_interfaces()
            for identity, process in list(listeners.items()):
                # ifindex catches a VRF deleted and recreated with the same name.
                if identity not in interfaces or process.poll() is not None:
                    stop(process)
                    del listeners[identity]
            for identity in sorted(interfaces - listeners.keys()):
                name, _ = identity
                listeners[identity] = subprocess.Popen(
                    [
                        "socat",
                        "TCP4-LISTEN:80,bind=169.254.169.254,"
                        f"so-bindtodevice={name},reuseaddr,fork",
                        "TCP4:127.0.0.1:7777",
                    ],
                    start_new_session=True,
                )
                print(f"Metadata relay listening on {name}", flush=True)
            stopped.wait(1)
    finally:
        for process in listeners.values():
            stop(process)


if __name__ == "__main__":
    main()
