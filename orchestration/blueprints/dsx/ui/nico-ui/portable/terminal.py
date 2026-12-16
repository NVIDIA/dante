# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Instance-scoped WebSocket terminals, using a local PTY and system SSH.

No DANTE imports or runtime package installation. The browser supplies only an
instance ID; NICo inventory and operator configuration determine the command.
"""

import fcntl
import json
import os
from pathlib import Path
import pty
import re
import select
import shlex
import signal
import socket
import struct
import subprocess
import sys
import termios
import threading
import time
from urllib.parse import urlencode

sys.path.insert(0, str(Path(__file__).resolve().parent / "vendor"))
from wsproto import ConnectionType, WSConnection
from wsproto.events import AcceptConnection, BytesMessage, CloseConnection, Ping, TextMessage
from wsproto.utilities import LocalProtocolError, RemoteProtocolError


class TerminalError(ValueError):
    pass


def profiles(raw):
    result = json.loads(raw)
    if not isinstance(result, dict):
        raise ValueError()
    for site, access in result.items():
        if (not site.strip() or not isinstance(access, dict)
                or set(access) - {"mode", "host", "vmCommand", "proxyJump"}
                or not all(isinstance(v, str) and v and not any(ord(c) < 32 for c in v) for v in access.values())):
            raise ValueError()
        mode = access.get("mode", "ssh")
        if mode not in ("ssh", "local") or access.get("vmCommand", "vm").startswith("-"):
            raise ValueError()
        if mode == "local":
            if "host" in access or "proxyJump" in access:
                raise ValueError()
        elif not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_@.:%+\[\]-]*", access.get("host", "")):
            raise ValueError()
        if "proxyJump" in access and not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_@.:%+,\[\]-]*", access["proxyJump"]):
            raise ValueError()
    return result


def command(access, name):
    if not isinstance(name, str) or not name.strip() or name.startswith("-") or any(ord(c) < 32 for c in name):
        raise TerminalError("The registered VM name is not a valid shell target.")
    helper = [access.get("vmCommand", "vm"), "shell", name]
    if access.get("mode", "ssh") == "local":
        return helper
    return ["ssh", "-tt", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=15",
            "-o", "ServerAliveInterval=30", "-o", "ServerAliveCountMax=3",
            *(["-J", access["proxyJump"]] if access.get("proxyJump") else []),
            access["host"], shlex.join(helper)]


def collection(server, resource, site):
    items = []
    for page in range(1, 101):
        query = {"siteId": site, "pageNumber": page, "pageSize": 100}
        if resource == "expected-machine":
            query["orderBy"] = "BMC_MAC_ADDRESS_ASC"
        payload, headers = server.nico_get(resource + "?" + urlencode(query))
        batch = payload if isinstance(payload, list) else payload.get("items") if isinstance(payload, dict) else None
        if not isinstance(batch, list) or not all(isinstance(item, dict) for item in batch):
            raise TerminalError("NICo returned invalid machine inventory.")
        items.extend(batch)
        pagination = json.loads(headers.get("X-Pagination", "{}"))
        if not isinstance(pagination, dict):
            raise TerminalError("NICo returned invalid inventory pagination.")
        total = pagination.get("total")
        if total is not None:
            if not isinstance(total, int) or total < 0:
                raise TerminalError("NICo returned invalid inventory pagination.")
            if len(items) >= total:
                return items
            if not batch:
                break
        elif len(batch) < 100:
            return items
    raise TerminalError("Machine inventory is incomplete; refresh NICo and try again.")


def resolve(server, instance_id):
    if not isinstance(instance_id, str) or not re.fullmatch(r"[A-Za-z0-9_-]{1,128}", instance_id):
        raise TerminalError("Select a valid instance.")
    instance, _ = server.nico_get("instance/" + instance_id)
    tenant, _ = server.nico_get("tenant/current")
    if (not isinstance(instance, dict) or not isinstance(tenant, dict)
            or instance.get("id") != instance_id or not tenant.get("id")
            or instance.get("tenantId") != tenant["id"]):
        raise TerminalError("This instance is not allocated to the configured tenant.")
    if instance.get("status") != "Ready" or not instance.get("machineId"):
        raise TerminalError("The instance must be Ready and allocated to a machine.")
    site = instance.get("siteId")
    access = server.settings.ssh_access.get(site)
    if not access:
        raise TerminalError("Configure this site's NICO_SITE_ID and NICO_VM_MODE in demo.env.")
    machines = [m for m in collection(server, "machine", site) if m.get("siteId") == site]
    registrations = [r for r in collection(server, "expected-machine", site) if r.get("siteId") == site]
    selected = [m for m in machines if m.get("id") == instance["machineId"]]
    if len(selected) != 1 or selected[0].get("instanceId") != instance_id:
        raise TerminalError("The machine allocation has changed or could not be verified. Refresh and retry.")
    machine = selected[0]

    def matches(record, candidate):
        if record.get("machineId"):
            return record["machineId"] in (candidate.get("id"), candidate.get("controllerMachineId"))
        serial = candidate.get("serialNumber") or (candidate.get("metadata") or {}).get("serialNumber")
        return bool(record.get("chassisSerialNumber")) and record["chassisSerialNumber"] == serial

    linked = [r for r in registrations if matches(r, machine)]
    if (len(linked) != 1 or sum(matches(linked[0], m) for m in machines) != 1
            or sum(r.get("name") == linked[0].get("name") for r in registrations) != 1):
        raise TerminalError("A unique expected-machine registration is required to identify the VM.")
    return command(access, linked[0].get("name")), access.get("mode", "ssh")


def dimensions(message):
    cols, rows = message.get("cols", 80), message.get("rows", 24)
    if type(cols) is not int or type(rows) is not int or not 2 <= cols <= 500 or not 2 <= rows <= 300:
        raise TerminalError("Terminal size is out of range.")
    return cols, rows


class Process:
    def __init__(self, argv, cols, rows):
        self.lock = threading.Lock()
        self.closed = False
        self.fd, slave = pty.openpty()
        try:
            self.resize(cols, rows)
            # Keep normal SSH/VM configuration and agent access, but no demo API
            # credentials or Python loader overrides in the interactive child.
            env = {k: v for k, v in os.environ.items() if not k.startswith(("NICO_", "PYTHON"))}
            env.update(TERM="xterm-256color", COLORTERM="truecolor")
            self.child = subprocess.Popen([sys.executable, "-I", str(Path(__file__).with_name("pty_child.py")), *argv],
                                          stdin=slave, stdout=slave, stderr=slave, env=env,
                                          start_new_session=True, close_fds=True)
            os.set_blocking(self.fd, False)
        except BaseException:
            os.close(self.fd)
            raise
        finally:
            os.close(slave)

    def resize(self, cols, rows):
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))

    def close(self):
        with self.lock:
            if self.closed:
                return
            self.closed = True
            os.close(self.fd)
            try:
                os.killpg(self.child.pid, signal.SIGHUP)
            except ProcessLookupError:
                pass
            except PermissionError:
                # Closing the PTY can exit the child before Darwin signals its group.
                # Reap an already exited child and propagate a genuine permission error.
                if self.child.poll() is None:
                    raise
            try:
                self.child.wait(timeout=1)
            except subprocess.TimeoutExpired:
                pass
            try:
                os.killpg(self.child.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            except PermissionError:
                if self.child.poll() is None:
                    raise
            self.child.wait()


class Sessions:
    def __init__(self, limit):
        self.limit = limit
        self.lock = threading.Lock()
        self.active = {}
        self.stopping = False

    def add(self, connection):
        with self.lock:
            if self.stopping or len(self.active) >= self.limit:
                return False
            self.active[connection] = None
            return True

    def attach(self, connection, process):
        with self.lock:
            if self.stopping:
                process.close()
                raise TerminalError("The server is stopping.")
            self.active[connection] = process

    def remove(self, connection):
        with self.lock:
            self.active.pop(connection, None)

    def close(self):
        with self.lock:
            self.stopping = True
            active = list(self.active.items())
        for connection, process in active:
            try:
                connection.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
            if process:
                process.close()


def serve(handler):
    server, connection = handler.server, handler.connection
    if not server.settings.terminal_enabled:
        handler.error(404, "Terminal access is disabled.")
        return
    if (handler.command != "GET" or handler.path != "/terminal"
            or handler.headers.get("Origin") != "http://" + handler.headers.get("Host", "")
            or handler.headers.get("Transfer-Encoding") or handler.headers.get("Content-Length") not in (None, "0")):
        handler.error(403, "Terminals require the local UI origin and a WebSocket connection.")
        return
    ws = WSConnection(ConnectionType.SERVER)
    try:
        ws.initiate_upgrade_connection([(k.encode("ascii"), v.encode("latin-1")) for k, v in handler.headers.items()], handler.path)
        list(ws.events())
        handshake = ws.send(AcceptConnection())
    except (LocalProtocolError, RemoteProtocolError, ValueError, UnicodeError):
        handler.error(400, "Invalid WebSocket upgrade.")
        return
    if not server.terminals.add(connection):
        # Complete the upgrade so the browser can display the reason; the
        # WebSocket API hides HTTP error bodies when an upgrade is rejected.
        handler.close_connection = True
        try:
            connection.sendall(handshake + ws.send(TextMessage(data=json.dumps({
                "type": "error", "message": f"Terminal limit ({server.terminals.limit}) reached. Close a terminal and reconnect, or raise NICO_TERMINAL_MAX_SESSIONS in demo.env and restart the server."
            }))) + ws.send(CloseConnection(code=1008)))
        except OSError:
            pass
        return
    handler.close_connection = True
    process = None
    started = last_input = time.monotonic()
    pending, fragments = bytearray(), ""
    unacknowledged = 0

    def send(event):
        connection.sendall(ws.send(event))

    def status(kind, message):
        send(TextMessage(data=json.dumps({"type": kind, "message": message})))

    try:
        connection.settimeout(10)
        connection.sendall(handshake)
        while True:
            now = time.monotonic()
            if not process and now - started > 10:
                raise TerminalError("Timed out waiting for an instance selection.")
            if now - last_input > 1800 or now - started > 28800:
                raise TerminalError("Terminal session expired. Reconnect to continue.")
            # Pause PTY reads until xterm has rendered previous output. Socket
            # writability alone cannot bound the browser's rendering queue.
            readable, writable, _ = select.select([connection] + ([process.fd] if process and unacknowledged < 131072 else []),
                                                  [process.fd] if process and pending else [], [], 0.5)
            if connection in readable:
                data = connection.recv(16384)
                if not data:
                    return
                ws.receive_data(data)
                for event in ws.events():
                    if isinstance(event, CloseConnection):
                        send(event.response())
                        return
                    if isinstance(event, Ping):
                        send(event.response())
                    if isinstance(event, BytesMessage):
                        raise TerminalError("Terminal input must use JSON messages.")
                    if not isinstance(event, TextMessage):
                        continue
                    fragments += event.data
                    if len(fragments.encode("utf-8")) > 32768:
                        raise TerminalError("Terminal message is too large.")
                    if not event.message_finished:
                        continue
                    message = json.loads(fragments)
                    fragments = ""
                    if not isinstance(message, dict):
                        raise TerminalError("Invalid terminal message.")
                    kind = message.get("type")
                    if kind == "disconnect":
                        return
                    if kind == "connect" and not process:
                        if set(message) - {"type", "instanceId", "cols", "rows"}:
                            raise TerminalError("Only an instance ID and terminal size may be supplied.")
                        cols, rows = dimensions(message)
                        argv, mode = resolve(server, message.get("instanceId"))
                        process = Process(argv, cols, rows)
                        server.terminals.attach(connection, process)
                        status("ready", "VM shell started · " + ("local VM host" if mode == "local" else "SSH to VM host"))
                    elif kind == "input" and process:
                        value = message.get("data")
                        if not isinstance(value, str):
                            raise TerminalError("Invalid terminal input.")
                        pending.extend(value.encode("utf-8"))
                        if len(pending) > 65536:
                            raise TerminalError("Too much queued input. Reconnect and paste a smaller command.")
                        last_input = now
                    elif kind == "resize" and process:
                        process.resize(*dimensions(message))
                    elif kind == "ack" and process:
                        count = message.get("bytes")
                        if type(count) is not int or not 0 < count <= unacknowledged:
                            raise TerminalError("Invalid terminal output acknowledgement.")
                        unacknowledged -= count
                    else:
                        raise TerminalError("Connect to an instance before sending terminal input.")
            if process and process.fd in writable:
                try:
                    count = os.write(process.fd, pending)
                    del pending[:count]
                except BlockingIOError:
                    pass
            if process and process.fd in readable:
                try:
                    output = os.read(process.fd, min(16384, 131072 - unacknowledged))
                except BlockingIOError:
                    continue
                except OSError:
                    output = b""  # Linux returns EIO when the slave PTY closes.
                if not output:
                    code = process.child.wait(timeout=2)
                    status("exit", f"Shell exited (status {code}). Reconnect to open a new shell.")
                    return
                send(BytesMessage(data=output))
                unacknowledged += len(output)
    except TerminalError as error:
        try:
            status("error", str(error))
        except (OSError, LocalProtocolError):
            pass
    except (OSError, ValueError, LocalProtocolError, RemoteProtocolError, subprocess.TimeoutExpired):
        try:
            status("error", "Terminal connection failed. Check the VM helper, SSH access and NICo connectivity.")
        except (OSError, LocalProtocolError):
            pass
    finally:
        if process:
            process.close()
        server.terminals.remove(connection)
        try:
            send(CloseConnection(code=1000, reason="Session ended"))
        except (OSError, LocalProtocolError):
            pass
