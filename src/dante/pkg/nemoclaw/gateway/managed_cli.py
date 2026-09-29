# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Approve one native admin upgrade for the sandbox's canonical local CLI.

Executed inside the sandbox by the SSH client's normal execution/dry-run path.
Canonical storage is read-only; only the native approval command writes state.
"""

import base64
import hashlib
import json
from pathlib import Path
import re
import sqlite3
import subprocess
import sys

STATE_ROOT = Path("/sandbox/.openclaw")
KNOWN_SCOPES = {"operator.admin", "operator.pairing", "operator.read", "operator.write"}


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def identity():
    database = STATE_ROOT / "state/openclaw.sqlite"
    if database.exists():
        # Do not use immutable=1: the canonical identity can be in the WAL.
        with sqlite3.connect(database.as_uri() + "?mode=ro", uri=True) as conn:
            rows = conn.execute(
                "SELECT device_id, public_key_pem FROM device_identities "
                "WHERE identity_key = 'primary'"
            ).fetchall()
        require(len(rows) == 1, "canonical primary identity is ambiguous or absent")
        device_id, pem = rows[0]
    else:
        data = json.loads((STATE_ROOT / "identity/device.json").read_text())
        require(isinstance(data, dict) and data.get("version") == 1, "invalid identity document")
        device_id, pem = data.get("deviceId"), data.get("publicKeyPem")
    require(isinstance(device_id, str) and re.fullmatch(r"[a-f0-9]{64}", device_id), "invalid device ID")
    require(isinstance(pem, str), "missing identity public key")
    lines = pem.strip().splitlines()
    require(len(lines) >= 3 and lines[0] == "-----BEGIN PUBLIC KEY-----" and
            lines[-1] == "-----END PUBLIC KEY-----", "invalid public key PEM")
    der = base64.b64decode("".join(lines[1:-1]), validate=True)
    prefix = bytes.fromhex("302a300506032b6570032100")
    require(len(der) == len(prefix) + 32 and der.startswith(prefix), "public key is not Ed25519 SPKI")
    key = der[len(prefix):]
    require(hashlib.sha256(key).hexdigest() == device_id, "identity public key does not bind to device ID")
    return device_id, base64.urlsafe_b64encode(key).decode().rstrip("=")


def native(*args):
    result = subprocess.run(["openclaw", "devices", *args, "--json"],
                            capture_output=True, text=True, timeout=45, check=False)
    # Native output may include token material. Never forward it or exception text.
    require(result.returncode == 0, "native devices command failed")
    if args[0] == "approve":
        return None
    output = result.stdout.strip()
    # OpenClaw may prepend a diagnostic line before its JSON object.
    start = output.find("{")
    require(start >= 0, "native devices list did not return JSON")
    data = json.loads(output[start:])
    require(isinstance(data, dict), "invalid devices list")
    for key in ("pending", "paired"):
        require(isinstance(data.get(key), list) and
                all(isinstance(item, dict) for item in data[key]), "invalid devices list entries")
    return data


def validate_cli(entry, expected):
    require((entry.get("deviceId"), entry.get("publicKey")) == expected,
            "device identity or public key mismatch")
    require(entry.get("clientId") in ("cli", "openclaw-cli") and
            entry.get("clientMode") == "cli", "request is not the primary local CLI")
    require(entry.get("role") == "operator", "unexpected device role")
    require("roles" not in entry or entry["roles"] == ["operator"], "unexpected device roles")
    require(not entry.get("browserOrigin"), "browser request is not eligible")
    require("publicKeyPem" not in entry and "requestedScopes" not in entry,
            "ambiguous device metadata")


def scopes(value):
    require(isinstance(value, list) and all(isinstance(item, str) for item in value), "invalid scopes")
    require(len(value) == len(set(value)) and set(value) <= KNOWN_SCOPES, "unexpected scopes")
    return set(value)


def paired_device(data, expected, require_admin=False):
    entries = [item for item in data["paired"] if item.get("deviceId") == expected[0]]
    require(len(entries) == 1, "primary CLI must have exactly one paired device")
    entry = entries[0]
    validate_cli(entry, expected)
    granted = scopes(entry.get("scopes"))
    if "approvedScopes" in entry:
        require(scopes(entry["approvedScopes"]) == granted, "paired scope views disagree")
    if require_admin:
        require("operator.admin" in granted, "native approval did not grant admin")
    return entry


def select_request(data, expected):
    # Unrelated/browser requests are left pending. Multiple primary requests
    # are ambiguous, even when one superficially appears eligible.
    entries = [item for item in data["pending"] if item.get("deviceId") == expected[0]]
    require(len(entries) == 1, "expected one pending primary CLI request")
    entry = entries[0]
    validate_cli(entry, expected)
    require(scopes(entry.get("scopes")) == {"operator.admin"}, "admin upgrade requires exactly operator.admin")
    require("approvedScopes" not in entry, "ambiguous pending scope metadata")
    request_id = entry.get("requestId")
    require(isinstance(request_id, str) and re.fullmatch(
        r"[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}", request_id), "invalid native request ID")
    require(sum(item.get("requestId") == request_id for item in data["pending"]) == 1,
            "duplicate native request ID")
    paired_device(data, expected)
    return entry


def approve(expected_request_id):
    expected = identity()
    request = select_request(native("list"), expected)
    require(request["requestId"] == expected_request_id, "pending request differs from native restart request")
    # Re-read both authority and pending state immediately before mutation.
    require(identity() == expected, "primary identity changed during approval")
    current = select_request(native("list"), expected)
    require(current == request, "pending request changed during approval")
    native("approve", request["requestId"])
    require(identity() == expected, "primary identity changed after approval")
    after = native("list")
    paired_device(after, expected, require_admin=True)
    require(not any(item.get("requestId") == request["requestId"] for item in after["pending"]),
            "approved request remains pending")
    print(json.dumps({"event": "managed-local-cli-admin-approved", "deviceId": expected[0],
                      "requestId": request["requestId"], "scopes": ["operator.admin"]}))


def main(request_id):
    try:
        approve(request_id)
        return 0
    except Exception:
        # Even malformed native JSON or subprocess exceptions can contain
        # credentials, so use a fixed diagnostic with no native output.
        print("Managed local CLI admin approval failed closed; verify canonical identity, pending request, and scopes", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1] if len(sys.argv) == 2 else None))
