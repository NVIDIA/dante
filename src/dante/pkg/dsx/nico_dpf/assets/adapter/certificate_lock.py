# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Keep transient DPF addresses from restarting the existing MicroK8s cluster."""
from pathlib import Path
import subprocess
import sys


def configure(runtime, phase, node_ip="", snap_data=Path("/var/snap/microk8s/current")):
    lock = snap_data / "var/lock/no-cert-reissue"
    record = runtime / "certificate-lock-owned"
    owner = f"dante-nico-dpf:{runtime}\n"
    if lock.is_symlink() or record.is_symlink():
        raise SystemExit("refusing a symlink in MicroK8s certificate lock ownership")
    if phase == "prepare":
        # Preserve the existing API identity before suppressing dynamic SANs.
        for address in ["127.0.0.1", node_ip]:
            if not address:
                raise SystemExit("MicroK8s node address is required")
            checked = subprocess.run(["openssl", "x509", "-in", str(snap_data / "certs/server.crt"),
                                      "-noout", "-checkip", address], check=True, capture_output=True, text=True)
            # OpenSSL also exits zero for a SAN mismatch; inspect its verdict.
            if checked.stdout.strip() != f"IP {address} does match certificate":
                raise SystemExit(f"MicroK8s API certificate does not cover {address}")
        if record.exists():
            if record.read_text() != owner or not lock.exists() or lock.read_text() != owner:
                raise SystemExit("MicroK8s certificate lock ownership changed")
            return
        if lock.exists():
            if lock.read_text() != owner:
                if lock.read_text().startswith("dante-nico-dpf:"):
                    raise SystemExit("another DPF runtime owns the MicroK8s certificate lock")
                return  # An existing administrator lock remains theirs.
        else:
            with lock.open("x") as output:
                output.write(owner)
        record.write_text(owner)
    elif phase == "destroy":
        if not record.exists():
            return
        if record.read_text() != owner or (lock.exists() and lock.read_text() != owner):
            raise SystemExit("MicroK8s certificate lock ownership changed; retaining it")
        lock.unlink(missing_ok=True)
        record.unlink()
    else:
        raise SystemExit("unsupported certificate lock phase")


if __name__ == "__main__":
    configure(Path(sys.argv[1]), sys.argv[2], sys.argv[3] if len(sys.argv) > 3 else "")
