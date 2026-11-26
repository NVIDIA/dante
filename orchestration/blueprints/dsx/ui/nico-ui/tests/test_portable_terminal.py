# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import copy
import http.client
import json
import os
from pathlib import Path
import socket
import tempfile
import threading
import time
import unittest
from unittest.mock import patch
from urllib.parse import parse_qs, urlsplit

from test_portable_server import portable
from terminal import TerminalError, command, profiles, resolve
from wsproto import ConnectionType, WSConnection
from wsproto.events import AcceptConnection, BytesMessage, CloseConnection, Request, TextMessage


class Inventory:
    def __init__(self):
        self.instance = {"id": "instance-a", "tenantId": "tenant-a", "siteId": "site-a", "status": "Ready", "machineId": "machine-a"}
        self.machines = [{"id": "machine-a", "siteId": "site-a", "instanceId": "instance-a", "serialNumber": "SERIAL-A"}]
        self.registrations = [{"id": "registration-a", "siteId": "site-a", "machineId": "machine-a", "name": "a VM; literal $(text)"}]
        self.calls = []

    def get(self, path):
        self.calls.append(path)
        parsed = urlsplit(path)
        if parsed.path == "instance/instance-a":
            return copy.deepcopy(self.instance), {}
        if parsed.path == "tenant/current":
            return {"id": "tenant-a"}, {}
        data = self.machines if parsed.path == "machine" else self.registrations
        # Deliberately paginate one row at a time to exercise all-page resolution.
        page = int(parse_qs(parsed.query)["pageNumber"][0])
        return copy.deepcopy(data[page - 1:page]), {"X-Pagination": json.dumps({"total": len(data)})}


class Client:
    def __init__(self, server):
        self.connection = socket.create_connection(("127.0.0.1", server.server_port), timeout=5)
        self.connection.settimeout(5)
        self.ws = WSConnection(ConnectionType.CLIENT)
        host = f"127.0.0.1:{server.server_port}"
        self.connection.sendall(self.ws.send(Request(host=host, target="/terminal", extra_headers=[(b"Origin", ("http://" + host).encode())])))
        self.messages, self.output = [], b""
        self.acknowledge = True
        self.read()

    def read(self):
        data = self.connection.recv(65536)
        if not data:
            raise EOFError("WebSocket closed")
        self.ws.receive_data(data)
        for event in self.ws.events():
            if isinstance(event, TextMessage):
                self.messages.append(json.loads(event.data))
            if isinstance(event, BytesMessage):
                self.output += event.data
                if self.acknowledge:
                    self.send(type="ack", bytes=len(event.data))
            if isinstance(event, CloseConnection):
                self.messages.append({"type": "close"})

    def send(self, **message):
        self.connection.sendall(self.ws.send(TextMessage(data=json.dumps(message))))

    def until(self, predicate):
        deadline = time.monotonic() + 8
        while not predicate():
            if time.monotonic() > deadline:
                raise AssertionError((self.messages, self.output))
            self.read()

    def close(self):
        self.connection.close()


class PortableTerminalTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="nico terminal ")
        self.root = Path(self.tmp.name)
        (self.root / "web").mkdir()
        (self.root / "web/index.html").write_text("test")
        self.helper = self.root / "vm helper"
        self.helper.write_text("""#!/usr/bin/env python3
import os, sys, signal, json, fcntl, termios, struct
assert sys.argv[1] == 'shell' and len(sys.argv) == 3
signal.signal(signal.SIGINT, lambda *args: print('CANCELLED', flush=True))
print('VM:' + sys.argv[2], flush=True)
print('TTY:' + str(os.isatty(0)) + ',CONTROLLING:' + str(os.tcgetpgrp(0) == os.getpgrp()), flush=True)
print('SECRET:' + str('NICO_CLIENT_SECRET' in os.environ), flush=True)
for line in sys.stdin:
    value = line.rstrip('\\n')
    if value == 'size':
        rows, cols, _, _ = struct.unpack('HHHH', fcntl.ioctl(0, termios.TIOCGWINSZ, b'\\0'*8))
        print('SIZE:' + str(rows) + ',' + str(cols), flush=True)
    elif value == 'exit':
        sys.exit(7)
    elif value == 'flood':
        print('x'*262144, flush=True)
    else:
        print('INPUT:' + value, flush=True)
""")
        self.helper.chmod(0o700)
        self.env = {"NICO_REST_URL": "http://127.0.0.1:1/", "NICO_TOKEN_URL": "http://127.0.0.1:1/token",
                    "NICO_ORGANIZATION": "test-org", "NICO_CLIENT_ID": "test-client", "NICO_CLIENT_SECRET": "private",
                    "NICO_TERMINAL_MAX_SESSIONS": "8",
                    "NICO_SSH_ACCESS_JSON": json.dumps({"site-a": {"mode": "local", "vmCommand": str(self.helper)}})}
        self.server = portable.DemoServer(portable.Settings(self.env, self.root), ("127.0.0.1", 0))
        self.inventory = Inventory()
        self.server.nico_get = self.inventory.get
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        self.clients = []

    def tearDown(self):
        for client in self.clients:
            client.close()
        self.server.shutdown()
        self.server.server_close()
        self.thread.join()
        self.tmp.cleanup()

    def client(self, **extra):
        client = Client(self.server)
        self.clients.append(client)
        client.send(type="connect", instanceId="instance-a", cols=100, rows=30, **extra)
        return client

    def assert_rejected(self):
        client = self.client()
        client.until(lambda: any(m["type"] == "error" for m in client.messages))
        self.assertFalse(any(m["type"] == "ready" for m in client.messages))
        self.assertEqual(client.output, b"")

    def test_local_interactive_pty_resize_utf8_ctrl_c_and_cleanup(self):
        with patch.dict(os.environ, {"NICO_CLIENT_SECRET": "must-not-reach-child"}):
            client = self.client()
            client.until(lambda: b"SECRET:False" in client.output)
        self.assertIn(b"TTY:True,CONTROLLING:True", client.output)
        self.assertIn(b"VM:a VM; literal $(text)", client.output)
        client.send(type="input", data="h\u00e9llo \U0001f680\n")
        client.until(lambda: "INPUT:h\u00e9llo \U0001f680".encode() in client.output)
        client.send(type="resize", cols=123, rows=42)
        client.send(type="input", data="size\n")
        client.until(lambda: b"SIZE:42,123" in client.output)
        client.send(type="input", data="\x03")
        client.until(lambda: b"CANCELLED" in client.output)
        process = next(p for p in self.server.terminals.active.values() if p)
        client.send(type="disconnect")
        deadline = time.monotonic() + 5
        while self.server.terminals.active and time.monotonic() < deadline:
            time.sleep(0.02)
        self.assertFalse(self.server.terminals.active)
        self.assertIsNotNone(process.child.poll())

    def test_exit_and_reconnect_resolve_updated_registration(self):
        client = self.client()
        client.until(lambda: b"TTY:True" in client.output)
        client.send(type="input", data="exit\n")
        client.until(lambda: any(m["type"] == "exit" for m in client.messages))
        self.assertIn("status 7", next(m["message"] for m in client.messages if m["type"] == "exit"))
        self.inventory.registrations[0]["name"] = "replacement-vm-73"
        second = self.client()
        second.until(lambda: b"VM:replacement-vm-73" in second.output)

    def test_server_shutdown_terminates_shell(self):
        client = self.client()
        client.until(lambda: b"TTY:True" in client.output)
        process = next(p for p in self.server.terminals.active.values() if p)
        self.server.server_close()
        self.assertIsNotNone(process.child.poll())

    def test_remote_argv_quotes_vm_name_and_keeps_jump_hosts(self):
        argv = command({"host": "demo@arbitrary-host", "proxyJump": "jump-one,jump-two", "vmCommand": "/a path/vm"}, "VM; $(echo bad)")
        self.assertEqual(argv[-4:], ["-J", "jump-one,jump-two", "demo@arbitrary-host", "'/a path/vm' shell 'VM; $(echo bad)'"])
        self.assertIn("StrictHostKeyChecking=yes", argv)
        self.assertEqual(command({"mode": "local", "vmCommand": "/a path/vm"}, "VM; $(echo bad)"), ["/a path/vm", "shell", "VM; $(echo bad)"])

    def test_profile_validation_and_public_config(self):
        self.assertTrue(self.server.settings.public_config()["terminalEnabled"])
        self.assertEqual(self.server.settings.public_config()["terminalPath"], "/terminal")
        for profile in [{"mode": "guess"}, {"mode": "local", "host": "self"}, {"host": "-oBad"},
                        {"host": "some host"}, {"host": "ok", "proxyJump": "-oBad"}, {"mode": "local", "vmCommand": "-bad"}]:
            with self.subTest(profile=profile), self.assertRaises(ValueError):
                profiles(json.dumps({"site": profile}))
        settings = portable.Settings({**self.env, "NICO_TERMINAL_ENABLED": "false"}, self.root)
        self.assertFalse(settings.public_config()["terminalEnabled"])

    def test_denies_browser_supplied_command_or_target(self):
        client = self.client(host="untrusted-host", command="echo bad")
        client.until(lambda: any(m["type"] == "error" for m in client.messages))
        self.assertEqual(self.inventory.calls, [])

    def test_rejects_foreign_tenant_pending_reallocation_and_missing_site(self):
        for change in [{"tenantId": "other"}, {"status": "Provisioning"}, {"machineId": "other"}, {"siteId": "other"}]:
            with self.subTest(change=change):
                self.inventory = Inventory()
                self.inventory.instance.update(change)
                self.server.nico_get = self.inventory.get
                self.assert_rejected()
        self.inventory = Inventory()
        self.inventory.machines[0]["instanceId"] = "replacement-instance"
        self.server.nico_get = self.inventory.get
        self.assert_rejected()

    def test_rejects_duplicate_names_and_conflicting_registrations_on_later_pages(self):
        self.inventory.registrations.append({**self.inventory.registrations[0], "id": "duplicate", "machineId": "different"})
        self.assert_rejected()
        self.inventory.registrations[-1].update(name="another-name", machineId="machine-a")
        self.assert_rejected()
        self.assertTrue(any("pageNumber=2" in path for path in self.inventory.calls))

    def test_serial_fallback_requires_unique_match(self):
        record = self.inventory.registrations[0]
        record.pop("machineId")
        record["chassisSerialNumber"] = "SERIAL-A"
        self.assertEqual(resolve(self.server, "instance-a")[0][-1], record["name"])
        self.inventory.machines.append({**self.inventory.machines[0], "id": "duplicate"})
        with self.assertRaises(TerminalError):
            resolve(self.server, "instance-a")

    def test_requires_origin_and_valid_websocket_and_can_be_disabled(self):
        origin = f"http://127.0.0.1:{self.server.server_port}"
        for headers, expected in [({}, 403), ({"Origin": "https://evil.example"}, 403), ({"Origin": origin}, 400)]:
            conn = http.client.HTTPConnection("127.0.0.1", self.server.server_port)
            conn.request("GET", "/terminal", headers=headers)
            response = conn.getresponse()
            self.assertEqual(response.status, expected)
            response.read()
            conn.close()
        self.server.settings.terminal_enabled = False
        conn = http.client.HTTPConnection("127.0.0.1", self.server.server_port)
        conn.request("GET", "/terminal", headers={"Origin": origin})
        response = conn.getresponse()
        self.assertEqual(response.status, 404)
        response.read()
        conn.close()

    def test_oversized_and_fragmented_input_is_bounded(self):
        client = Client(self.server)
        self.clients.append(client)
        for _ in range(3):
            client.connection.sendall(client.ws.send(TextMessage(data="x" * 12000, message_finished=False)))
        client.until(lambda: any(m["type"] == "error" for m in client.messages))
        self.assertFalse(self.inventory.calls)

    def test_session_limit_includes_waiting_connections(self):
        for _ in range(8):
            self.clients.append(Client(self.server))
        rejected = Client(self.server)
        self.clients.append(rejected)
        rejected.until(lambda: any(m["type"] == "error" for m in rejected.messages))
        error = next(m["message"] for m in rejected.messages if m["type"] == "error")
        self.assertIn("Terminal limit (8)", error)
        self.assertIn("NICO_TERMINAL_MAX_SESSIONS in demo.env", error)
        self.assertFalse(self.inventory.calls)
        # Closing a pane frees a slot without disturbing the remaining shells.
        self.clients[0].send(type="disconnect")
        self.clients[0].until(lambda: any(m["type"] == "close" for m in self.clients[0].messages))
        replacement = self.client()
        replacement.until(lambda: any(m["type"] == "ready" for m in replacement.messages))
        for client in self.clients[1:8]:
            client.send(type="connect", instanceId="instance-a", cols=80, rows=24)
            client.until(lambda: b"SECRET:False" in client.output)
        self.assertEqual(len(self.server.terminals.active), 8)

    def test_session_limit_configuration(self):
        env = {k: v for k, v in self.env.items() if k != "NICO_TERMINAL_MAX_SESSIONS"}
        self.assertEqual(portable.Settings(env, self.root).terminal_max_sessions, 16)
        for value in ("1", "64"):
            self.assertEqual(portable.Settings({**env, "NICO_TERMINAL_MAX_SESSIONS": value}, self.root).terminal_max_sessions, int(value))
        for value in ("0", "-1", "65", "1.5", "nan", "", "true"):
            with self.subTest(value=value), self.assertRaisesRegex(portable.ConfigurationError, "NICO_TERMINAL_MAX_SESSIONS"):
                portable.Settings({**env, "NICO_TERMINAL_MAX_SESSIONS": value}, self.root)

    def test_slow_browser_bounds_output_and_can_resume(self):
        client = self.client()
        client.until(lambda: b"SECRET:False" in client.output)
        client.acknowledge = False
        initial = len(client.output)
        client.send(type="input", data="flood\n")
        client.until(lambda: len(client.output) - initial >= 131072)
        self.assertEqual(len(client.output) - initial, 131072)
        client.connection.settimeout(0.15)
        with self.assertRaises(socket.timeout):
            client.read()
        client.connection.settimeout(5)
        client.acknowledge = True
        client.send(type="ack", bytes=131072)
        client.until(lambda: len(client.output) - initial > 262144)


if __name__ == "__main__":
    unittest.main()
