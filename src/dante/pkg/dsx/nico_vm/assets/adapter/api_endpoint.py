# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Advertise a certificate-verified API endpoint on the modeled DPU OOB network."""
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

ENDPOINT = "192.168.50.250"
RESOURCE = "dpf-operator-system/dpfoperatorconfig/dpfoperatorconfig"


def run(*args):
    return subprocess.run(list(args), check=True, capture_output=True, text=True).stdout


def validate_address(address):
    ip = ipaddress.ip_address(address)
    if ip in ipaddress.ip_network("10.0.2.0/24") or ip.is_loopback or ip.is_unspecified:
        raise ValueError("API endpoint collides with guest-local networking")
    if address != ENDPOINT:
        raise ValueError("API endpoint must use the owned DPU OOB address")


def extend_template(template, names, address):
    # Preserve all currently issued identities, including administrator SANs.
    additions = {"IP": [address], "DNS": []}
    for kind, value in re.findall(r"(IP Address|DNS):([^,\s]+)", names):
        additions["IP" if kind == "IP Address" else "DNS"].append(value)
    section = re.search(r"(?m)^\[\s*alt_names\s*\]\s*$", template)
    if not section:
        raise ValueError("MicroK8s certificate template has no alt_names section")
    lines = []
    for kind, values in additions.items():
        entries = re.findall(r"(?m)^" + kind + r"\.(\d+)\s*=\s*(\S+)", template)
        used = {int(number) for number, _ in entries}
        existing = {value for _, value in entries}
        for value in dict.fromkeys(values):
            if value in existing:
                continue
            number = max(used, default=0) + 1
            used.add(number)
            lines.append(f"{kind}.{number} = {value}")
    return template[:section.end()] + "\n" + "\n".join(lines) + template[section.end():] if lines else template


def ensure_certificate(runtime, address, snap=Path("/var/snap/microk8s/current")):
    cert = snap / "certs/server.crt"
    ca = snap / "certs/ca.crt"
    template = snap / "certs/csr.conf.template"
    owner = f"dante-nico-dpf:{runtime}\n"
    lock = snap / "var/lock/no-cert-reissue"
    if lock.is_symlink() or not lock.exists() or lock.read_text() != owner:
        raise ValueError("DANTE must own the MicroK8s certificate lock before endpoint reconciliation")
    if run("openssl", "x509", "-in", str(cert), "-noout", "-checkip", address).strip() == f"IP {address} does match certificate":
        return
    original_ca = ca.read_bytes()
    original = template.read_text()
    names = run("openssl", "x509", "-in", str(cert), "-noout", "-ext", "subjectAltName")
    updated = extend_template(original, names, address)
    backup = runtime / "backups/api-csr.conf.template.original"
    if not backup.exists():
        backup.write_text(original)
    template.write_text(updated)
    # Only the server leaf is refreshed. The CA and client credentials remain.
    run("/snap/bin/microk8s", "refresh-certs", "-e", "server.crt")
    if ca.read_bytes() != original_ca:
        raise ValueError("MicroK8s CA unexpectedly changed during server certificate refresh")
    if run("openssl", "x509", "-in", str(cert), "-noout", "-checkip", address).strip() != f"IP {address} does match certificate":
        raise ValueError("refreshed API certificate does not cover the DPU endpoint")


def configure(runtime, kubectl, kubeconfig, address=ENDPOINT):
    validate_address(address)
    if (runtime / ".dante-owned").read_text().strip() != str(runtime):
        raise ValueError("DPF runtime ownership mismatch")
    interfaces = json.loads(run("ip", "-j", "address", "show", "dev", "nico-vm-oob"))
    if not any(a.get("local") == address for i in interfaces for a in i.get("addr_info", [])):
        raise ValueError("DPU API address is not assigned to the owned OOB bridge")
    kube = [kubectl, "--kubeconfig", kubeconfig]
    current = json.loads(run(*kube, "get", "dpfoperatorconfig", "dpfoperatorconfig", "-n", "dpf-operator-system", "-o", "json"))
    applied_path = runtime / "backups/kubernetes-after.json"
    applied = json.loads(applied_path.read_text())
    previous = applied[RESOURCE]
    if current["metadata"]["uid"] != previous["metadata"]["uid"]:
        raise ValueError("refusing a replaced DPF operator configuration")
    # deploy-dpf reapplies its generic manifest before this simulation adapter.
    # Accept the original owned baseline on reruns, but never arbitrary drift.
    baseline_path = runtime / "backups/kubernetes-before.json"
    baseline = json.loads(baseline_path.read_text()).get(RESOURCE, {}) if baseline_path.exists() else {}
    baseline_overrides = baseline.get("spec", {}).get("overrides", {}) if baseline.get("metadata", {}).get("uid") == current["metadata"]["uid"] else {}
    desired = {"kubernetesAPIServerVIP": address, "kubernetesAPIServerPort": 16443}
    for key, value in desired.items():
        observed = current["spec"]["overrides"].get(key)
        allowed = [previous["spec"]["overrides"].get(key), value]
        if key in baseline_overrides:
            allowed.append(baseline_overrides[key])
        if observed not in allowed:
            raise ValueError("DPF API endpoint changed outside DANTE: " + key)
    ensure_certificate(runtime, address)
    # Check routing, certificate identity, and the API's actual health before advertising it.
    for attempt in range(30):
        try:
            run(*kube, "--server", f"https://{address}:16443", "--insecure-skip-tls-verify=false",
                "--certificate-authority", "/var/snap/microk8s/current/certs/ca.crt",
                "--request-timeout=5s", "get", "--raw=/livez")
            break
        except subprocess.CalledProcessError:
            if attempt == 29:
                raise
            time.sleep(2)
    patch = [{"op": "test", "path": "/metadata/resourceVersion", "value": current["metadata"]["resourceVersion"]}]
    for key, value in desired.items():
        if current["spec"]["overrides"].get(key) != value:
            patch.append({"op": "add", "path": "/spec/overrides/" + key, "value": value})
    if len(patch) > 1:
        run(*kube, "patch", "dpfoperatorconfig", "dpfoperatorconfig", "-n", "dpf-operator-system", "--type=json", "-p", json.dumps(patch))
    # Preserve the original restore baseline and unrelated fields in the applied record.
    previous["spec"]["overrides"].update(desired)
    temporary = applied_path.with_suffix(".tmp")
    temporary.write_text(json.dumps(applied))
    temporary.chmod(0o600)
    ownership = applied_path.stat()
    os.chown(temporary, ownership.st_uid, ownership.st_gid)
    temporary.replace(applied_path)
    (runtime / "kubernetes-api-address").write_text(address + "\n")
    print(f"DANTE DPF API endpoint verified: https://{address}:16443; guest resources left unchanged")


if __name__ == "__main__":
    configure(Path(sys.argv[1]), sys.argv[2], sys.argv[3])
