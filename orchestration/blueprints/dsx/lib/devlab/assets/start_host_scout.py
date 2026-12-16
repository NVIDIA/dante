# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Translate NICo's selected ARM64 Scout boot into an Incus userspace boot."""
import base64
import concurrent.futures
import ipaddress
import json
import os
import re
import subprocess
import sys
import time
from uuid import UUID


def scout_cmdline(script, host):
    kernels = [line.split() for line in script.splitlines() if line.strip().startswith("kernel ")]
    if len(kernels) != 1 or len(kernels[0]) < 3 or not kernels[0][1].endswith("/internal/aarch64/scout.efi"):
        raise ValueError("NICo did not select ARM64 Scout for " + host["host"])
    accepted = {}
    for word in kernels[0][2:]:
        name, _, value = word.partition("=")
        if name in ("mac", "machine_id", "cli_cmd", "server_uri", "pxe_uri"):
            if name in accepted:
                raise ValueError("ambiguous Scout boot argument " + name)
            accepted[name] = value
    if (accepted.get("mac", "").lower() != host["mac"] or
            accepted.get("machine_id") != str(UUID(host["interface_id"])) or
            accepted.get("cli_cmd") != "auto-detect"):
        raise ValueError("NICo PXE selected a different boot identity for " + host["host"])
    for key, scheme in (("server_uri", "https"), ("pxe_uri", "https?")):
        if not re.fullmatch(scheme + r"://[a-zA-Z0-9.-]+(?::[0-9]{1,5})?/?", accepted.get(key, "")):
            raise ValueError("invalid site URI for " + key)
    return " ".join(k + "=" + accepted[k] for k in sorted(accepted)) + "\n"


def deferred_boot(script, interface_id):
    lines = [line.strip() for line in script.splitlines() if line.strip()]
    if any(line.startswith(("kernel ", "chain ", "sanboot ")) for line in lines):
        return None
    tail = ["echo Could not continue boot due to invalid state ||", "sleep 5 ||"]
    if lines[-2:] == ["ifclose ||", "exit ||"]:
        tail.append("ifclose ||")
    tail.append("exit ||")
    if lines[-len(tail):] != tail or len(lines) < len(tail) + 2:
        return None
    interface, current = lines[-len(tail)-2:-len(tail)]
    state = current.removeprefix("echo Current state: ")
    if (interface != "echo Interface ID: " + interface_id or current == state or not state
            or re.search(r"failed|error|quarantin|decommission|assigned", state, re.I)):
        return None
    return state


def read_pxe(inside, lookup, expected_uuid, endpoint):
    deadline = time.monotonic() + 120
    while True:
        try:
            return inside("curl", "--interface", "tenant0", "--fail", "--silent", "--show-error",
                          "--max-time", "15", "--max-filesize", "65536", endpoint, stderr=subprocess.PIPE)
        except subprocess.CalledProcessError as error:
            # Rebooting can stop the guest or temporarily interrupt its PXE route.
            if error.returncode not in (7, 28, 137) and (error.stderr or "").strip() != "Error: Instance is not running":
                raise
            if lookup()["config"].get("volatile.uuid") != expected_uuid:
                raise ValueError("Scout instance changed while waiting for PXE") from error
            if time.monotonic() >= deadline:
                raise TimeoutError("Scout PXE read did not recover within 120 seconds") from error
            time.sleep(2)


def wait_for_host(node, lookup, fleet, chassis, image, deadline):
    name = chassis + "-host-os"
    instance = node["config"]["volatile.uuid"]
    while True:
        labels = node["config"]
        if (node["name"] != name or node["type"] != "container" or labels.get("volatile.uuid") != instance
                or labels.get("user.dsx.chassis") != chassis or labels.get("user.dsx.fleet") != fleet
                or labels.get("user.dsx.role") != "host-os" or labels.get("volatile.base_image") != image):
            raise ValueError("Scout container ownership or image changed: " + name)
        if node["status"] == "Running":
            return
        if node["status"] not in ("Stopped", "Stopping", "Starting") or time.monotonic() >= deadline:
            raise RuntimeError(f"Scout host {name} is {node['status']}")
        time.sleep(2)
        node = lookup()


def install_scout_bootstrap(inside, lookup, fleet, chassis, image, instance, *args, **kwargs):
    deadline = time.monotonic() + 120
    while True:
        try:
            return inside(*args, stderr=subprocess.PIPE, **kwargs)
        except subprocess.CalledProcessError as error:
            diagnostic = (error.stderr or "").strip()
            if error.returncode != 1 or diagnostic != "Reload daemon failed: Connection reset by peer":
                raise
            node = lookup()
            if node["config"].get("volatile.uuid") != instance:
                raise ValueError("Scout instance changed during bootstrap: " + chassis) from error
            if time.monotonic() >= deadline:
                raise TimeoutError("Scout systemd did not recover within 120 seconds: " + chassis) from error
            wait_for_host(node, lookup, fleet, chassis, image, deadline)
            print(chassis + ": retrying Scout bootstrap after systemd restarted", flush=True)
            time.sleep(2)


def start(fleet, cfg, host):
    name = host["host"] + "-host-os"
    cli = ["incus", "--project", os.environ["INCUS_PROJECT"]]
    def lookup():
        node, = json.loads(subprocess.check_output([*cli, "list", name, "--fast", "--format=json"]))
        return node

    node = lookup()
    labels = node["config"]
    wait_for_host(node, lookup, fleet, host["host"], cfg["image"], time.monotonic() + 510)

    def inside(*args, data=None, timeout=150, stderr=None):
        return subprocess.check_output([*cli, "exec", name, "--", *args], input=data, text=True,
                                       timeout=timeout, stderr=stderr)

    if (inside("cat", "/etc/devlab/system-serial").strip() != host["serial"] or
            inside("cat", "/sys/class/net/tenant0/address").strip() != host["mac"]):
        raise ValueError("Scout hardware differs from NICo's boot identity: " + name)
    # The PXE service identifies the client by its source address. Use the
    # host-facing PF, as the firmware would. Never execute iPXE response text.
    endpoint = "http://" + str(ipaddress.IPv4Address(cfg["pxe"])) + "/api/v0/pxe/boot?buildarch=arm64"
    previous_state = None
    while True:
        reply = read_pxe(inside, lookup, labels["volatile.uuid"], endpoint)
        # Host boot is deferred while NICo provisions its DPU. The enclosing
        # workflow owns the deadline. Re-read the actual selection from PXE.
        state = deferred_boot(reply, host["interface_id"])
        if state is None:
            break
        if state != previous_state:
            print(f"{name}: NICo deferred Scout boot in {state}", flush=True)
            previous_state = state
        time.sleep(10)
    cmdline = scout_cmdline(reply, host)
    if not re.fullmatch(r"[0-9a-f]{64}", cfg["ca"]):
        raise ValueError("missing pinned NICo CA digest")
    # Reject a changed interface on replay. Install the trust check first,
    # then atomically release the image's ConditionPathExists gate.
    install_scout_bootstrap(inside, lookup, fleet, host["host"], cfg["image"], labels["volatile.uuid"],
                           "flock", "-w", "30", "/run/devlab-scout-bootstrap.lock", "sh", "-ec", r"""
umask 077
file=/etc/devlab/scout-cmdline
check=/etc/devlab/scout-ca.sha256
drop=/etc/systemd/system/forge-scout.service.d/20-site-ca.conf
stage=$(mktemp /etc/devlab/.cmdline.XXXXXXXX)
trap 'rm -f "$stage"' EXIT
cat > "$stage"
if test -e "$file"; then cmp "$file" "$stage"; fi
if test -e "$check"; then test "$(cat "$check")" = "$1  /opt/forge/forge_root.pem"; fi
printf '%s  /opt/forge/forge_root.pem\n' "$1" > "$check.tmp"
mv "$check.tmp" "$check"
printf '%s\n' '[Service]' 'ExecStartPre=/usr/bin/sha256sum --check --status /etc/devlab/scout-ca.sha256' > "$drop.tmp"
mv "$drop.tmp" "$drop"
systemctl daemon-reload
mv "$stage" "$file"
systemctl start --no-block forge-scout.service
""", "scout", cfg["ca"], data=cmdline)

    # NICo can restart the chassis during enrollment. Observe from the Incus
    # host so its power cycle cannot kill the process waiting for the certificate.
    deadline = time.monotonic() + 510
    while time.monotonic() < deadline:
        result = subprocess.run([*cli, "exec", name, "--", "sh", "-ec", r"""
test "$(cat /etc/devlab/scout-cmdline)" = "$1"
test "$(sha256sum /opt/forge/forge_root.pem)" = "$2  /opt/forge/forge_root.pem"
pid=$(systemctl show -p MainPID --value forge-scout.service)
test "$(readlink "/proc/$pid/exe")" = /opt/forge/forge-scout
test -s /opt/forge/machine_cert.key
openssl verify -CAfile /opt/forge/forge_root.pem -untrusted /opt/forge/machine_cert.pem /opt/forge/machine_cert.pem
""", "scout", cmdline.rstrip(), cfg["ca"]], capture_output=True, timeout=30)
        if result.returncode == 0:
            current = lookup()
            if current["config"]["volatile.uuid"] != labels["volatile.uuid"]:
                raise ValueError("Scout instance changed during enrollment: " + name)
            return
        time.sleep(2)
    raise TimeoutError("Stock Scout did not present a machine certificate from its site: " + name)


if __name__ == "__main__":
    fleet, encoded = sys.argv[1:]
    cfg = json.loads(base64.b64decode(encoded))
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        list(pool.map(lambda host: start(fleet, cfg, host), cfg["hosts"]))
