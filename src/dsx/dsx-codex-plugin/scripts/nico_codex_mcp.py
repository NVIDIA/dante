#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Verify a saved NICo MCP connection and register it with native Codex MCP.

Uses Codex's structured configuration API; never prints credentials or edits
unrelated settings. Kubernetes endpoint discovery belongs to nico-connect.
"""

import argparse
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import queue
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time

from nico_common import atomic_json, locked_file
from nico_read import Reader, ReadError, UUID, load_connection, registry_path


RUNTIME_FILES = ("nico_mcp_adapter.py", "nico_read.py", "nico_common.py")


class RegistrationError(Exception):
    """Safe registration failure, without backend or authentication payloads."""


class AppServer:
    """A task-free local Codex configuration client over JSON lines."""

    def __init__(self, codex="codex", codex_home=None):
        env = os.environ.copy()
        if codex_home:
            env["CODEX_HOME"] = str(codex_home)
        self.process = subprocess.Popen(
            [codex, "app-server", "--listen", "stdio://"], env=env,
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
            text=True, bufsize=1,
        )
        self.messages = queue.Queue()
        self.serial = 0
        threading.Thread(target=self._read, daemon=True).start()
        try:
            self.request("initialize", {
                "clientInfo": {"name": "dsx-codex-plugin", "version": "1"},
                "capabilities": {"experimentalApi": True},
            })
            self._send({"method": "initialized", "params": {}})
        except Exception:
            self.close()
            raise

    def _read(self):
        try:
            for line in self.process.stdout:
                try:
                    self.messages.put(json.loads(line))
                except ValueError:
                    continue
        finally:
            self.messages.put(None)

    def _send(self, message):
        self.process.stdin.write(json.dumps(message) + "\n")
        self.process.stdin.flush()

    def request(self, method, params, timeout=45):
        self.serial += 1
        request_id = self.serial
        self._send({"id": request_id, "method": method, "params": params})
        deadline = time.monotonic() + timeout
        while True:
            try:
                message = self.messages.get(timeout=max(0, deadline - time.monotonic()))
            except queue.Empty:
                raise RegistrationError("Codex configuration request timed out") from None
            if message is None:
                raise RegistrationError("Codex configuration service closed unexpectedly")
            if message.get("id") != request_id:
                continue
            if "error" in message:
                raise RegistrationError("Codex rejected " + method + "; configuration or version may have changed")
            return message.get("result")

    def close(self):
        if self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait()
        for stream in (self.process.stdin, self.process.stdout):
            if stream:
                stream.close()

    def __enter__(self):
        return self

    def __exit__(self, *args):
        self.close()


def mcp_data(result):
    """Decode upstream nico-mcp's JSON text result without exposing its body."""
    if not isinstance(result, dict) or result.get("isError"):
        raise RegistrationError("MCP verification call failed")
    blocks = result.get("content", [])
    if (not isinstance(blocks, list) or len(blocks) != 1
            or not isinstance(blocks[0], dict) or blocks[0].get("type") != "text"
            or not isinstance(blocks[0].get("text"), str)):
        raise RegistrationError("MCP verification returned an unsupported result shape")
    try:
        return json.loads(blocks[0]["text"])
    except (KeyError, ValueError, TypeError):
        raise RegistrationError("MCP verification returned invalid JSON") from None


def verify(profile, reader_factory=Reader):
    if not isinstance(profile.get("mcp"), dict) or not profile["mcp"].get("url"):
        raise RegistrationError("Discover and save this deployment's MCP endpoint first")
    reader = reader_factory(profile)
    metadata = reader.rest("metadata")["data"]
    catalog = reader.tools()
    names = sorted({item["name"] for item in catalog["tools"]})
    required = {"nico_get_metadata", "nico_get_all_site", "nico_get_site"}
    if not catalog.get("complete") or not required.issubset(names):
        raise RegistrationError("MCP catalog lacks the observational tools needed to verify this deployment")
    remote_metadata = mcp_data(reader.call("nico_get_metadata"))
    if not isinstance(metadata, dict) or remote_metadata != metadata:
        raise RegistrationError("MCP and saved REST metadata differ; verify the deployed MCP target")
    sites = mcp_data(reader.call("nico_get_all_site", {"pageNumber": 1, "pageSize": 100}))
    if not isinstance(sites, list) or any(not isinstance(item, dict) or
            not re.fullmatch(UUID, str(item.get("id", ""))) for item in sites):
        raise RegistrationError("MCP inventory returned invalid site identities")
    # A canonical detail comparison avoids assumptions about ordering/pagination.
    if sites:
        selected = sites[0]
        canonical = reader.rest("site/" + selected["id"])["data"]
        if not isinstance(canonical, dict):
            raise RegistrationError("REST site verification returned an unsupported result shape")
        for field in ("id", "org", "infrastructureProviderId"):
            if selected.get(field) != canonical.get(field):
                raise RegistrationError("MCP inventory does not match the saved REST deployment")
    else:
        baseline = reader.rest("site", query={"pageNumber": 1, "pageSize": 1})["data"]
        if baseline != []:
            raise RegistrationError("MCP inventory visibility differs from saved REST access")
    return {"tools": names, "inventoryCount": len(sites), "inventoryScope": "first site page",
            "verifiedAt": datetime.now(timezone.utc).isoformat()}


def install_runtime(destination, source=None):
    source = source or Path(__file__).resolve().parent
    files = {name: (source / name).read_bytes() for name in RUNTIME_FILES}
    digest = hashlib.sha256(b"".join(name.encode() + data for name, data in sorted(files.items()))).hexdigest()[:20]
    destination = destination.expanduser().resolve()
    plugin_root = Path(__file__).resolve().parents[1]
    if destination == plugin_root or plugin_root in destination.parents:
        raise RegistrationError("Install the connection runtime outside the plugin checkout/cache")
    target = destination / digest
    with locked_file(destination / "install"):
        if target.exists():
            if any(not (target / name).is_file() or (target / name).read_bytes() != data for name, data in files.items()):
                raise RegistrationError("Connection runtime content differs from its recorded version")
            return target
        staging = Path(tempfile.mkdtemp(prefix=".install-", dir=destination))
        try:
            for name, data in files.items():
                path = staging / name
                with path.open("xb") as stream:
                    os.chmod(path, 0o600)
                    stream.write(data)
                    stream.flush()
                    os.fsync(stream.fileno())
            os.replace(staging, target)
        finally:
            if staging.exists():
                shutil.rmtree(staging)
    return target


def make_entry(connection, profile, runtime, registry, tools):
    command = [str(Path(sys.executable).resolve()), str(runtime / "nico_mcp_adapter.py"),
               "--connection", connection, "--registry", str(registry),
               "--expected-mcp-url", profile["mcp"]["url"],
               "--expected-rest-base", profile["rest"]["base_url"],
               "--expected-org", profile["rest"]["org"],
               "--expected-api-name", profile["rest"]["api_name"]]
    return {"command": command[0], "args": command[1:],
            "enabled": True, "enabled_tools": tools,
            "startup_timeout_sec": 45, "tool_timeout_sec": 45}


def configure(api, name, entry, config_path, receipt, save_pending=None):
    response = api.request("config/read", {"includeLayers": True})
    layer = next((item for item in reversed(response.get("layers", []))
                  if item["name"].get("type") == "user" and
                  item["name"].get("file") == str(config_path)), None)
    if layer is None:
        raise RegistrationError("Codex did not return the expected user configuration layer")
    current = layer["config"].get("mcp_servers", {}).get(name)
    previous = receipt.get(name, {}).get("config")
    pending = receipt.get(name, {}).get("pendingConfig")
    if current is not None and current != entry and current != previous and current != pending:
        raise RegistrationError("An independently managed Codex server uses this name; preserve it and resolve the conflict")
    if current != entry:
        if save_pending:
            save_pending(current)
        result = api.request("config/batchWrite", {
            "edits": [{"keyPath": "mcp_servers." + name, "value": entry, "mergeStrategy": "replace"}],
            "filePath": str(config_path), "expectedVersion": layer["version"], "reloadUserConfig": True,
        })
        if result.get("status") != "ok":
            raise RegistrationError("Codex registration was written but overridden by another configuration layer")
    effective = api.request("config/read", {"includeLayers": False})["config"].get("mcp_servers", {}).get(name, {})
    if any(effective.get(key) != value for key, value in entry.items()):
        raise RegistrationError("Codex effective MCP configuration does not match the verified registration")


def register(connection, codex_home, runtime_dir, codex="codex", reader_factory=Reader, api_factory=AppServer):
    selected, profile = load_connection(connection)
    if not re.fullmatch(r"[a-z0-9][a-z0-9_-]{0,63}", selected):
        raise RegistrationError("Connection name cannot be used as a native Codex server identifier")
    name = "nico-" + selected
    verified = verify(profile, reader_factory)
    config_path = codex_home.expanduser().resolve() / "config.toml"
    receipt_path = config_path.parent / "nico-mcp-registrations.json"
    with locked_file(receipt_path):
        receipts = json.loads(receipt_path.read_text()) if receipt_path.exists() else {}
        runtime = install_runtime(runtime_dir)
        entry = make_entry(selected, profile, runtime, registry_path().resolve(), verified["tools"])
        def save_pending(current):
            receipts[name] = {"connection": selected, "config": current, "pendingConfig": entry}
            atomic_json(receipt_path, receipts)
        with api_factory(codex, config_path.parent) as api:
            configure(api, name, entry, config_path, receipts, save_pending)
        receipts[name] = {"connection": selected, "config": entry, "verifiedAt": verified["verifiedAt"]}
        atomic_json(receipt_path, receipts)
    return {"serverName": name, "connection": selected, "url": profile["mcp"]["url"],
            "transport": "stdio", "upstreamTransport": "streamable-http",
            "configPath": str(config_path), "runtimePath": str(runtime),
            "configured": True, "enabledToolCount": len(verified["tools"]),
            "inventoryCount": verified["inventoryCount"], "inventoryScope": verified["inventoryScope"],
            "verifiedAt": verified["verifiedAt"], "taskCatalogVerified": False,
            "nextCheck": "Refresh native MCP connections and inspect the actual task tool catalog."}


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    add = commands.add_parser("register", help="Verify saved MCP and register native Codex tools")
    add.add_argument("--connection")
    add.add_argument("--codex-home", type=Path, default=Path(os.environ.get("CODEX_HOME", "~/.codex")))
    add.add_argument("--runtime-dir", type=Path, default=Path("~/.local/share/dsx-codex-plugin/mcp"))
    add.add_argument("--codex", default="codex")
    args = parser.parse_args(argv)
    try:
        print(json.dumps(register(args.connection, args.codex_home, args.runtime_dir, args.codex), indent=2))
        return 0
    except RegistrationError as error:
        print("NICo MCP registration failed: " + str(error), file=sys.stderr)
        return 1
    except (ReadError, OSError, ValueError, KeyError, TypeError):
        # Config responses and credential sources can contain secrets. Do not echo
        # arbitrary backend errors, raw exception text, or process output.
        print("NICo MCP registration failed; verify saved endpoint, authentication, target, Codex version, and server-name ownership. Credentials and backend details withheld.", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
