#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Lab-only TCP routing by the original destination IP inside one Pod netns."""
import argparse
import asyncio
import contextlib
import ipaddress
import json
import signal
import socket
import time
from pathlib import Path


def read_routes(path, field="routes"):
    document = json.loads(Path(path).read_text())
    raw = document.get(field)
    if not isinstance(raw, dict) or not raw:
        raise ValueError("route map requires a nonempty routes object")
    routes = {}
    for destination, endpoint in raw.items():
        destination = str(ipaddress.IPv4Address(destination))
        if not isinstance(endpoint, dict):
            raise ValueError("each route requires host and port")
        host, port = endpoint.get("host"), endpoint.get("port")
        if not isinstance(host, str) or not host or any(c.isspace() for c in host) or "/" in host:
            raise ValueError("upstream host must be an IP address or DNS hostname")
        if type(port) is not int or not 1 <= port <= 65535:
            raise ValueError("upstream port must be an integer from 1 to 65535")
        routes[destination] = (host, port)
    return routes


class FleetBridge:
    def __init__(self, routes, *, host="0.0.0.0", port=443, health_port=8089,
                 max_connections=8192, connect_timeout=5, idle_timeout=15):
        if not 1 <= max_connections <= 8192 or connect_timeout <= 0 or idle_timeout <= 0:
            raise ValueError("invalid connection limits")
        self.routes = routes
        self.host, self.port, self.health_port = host, port, health_port
        self.max_connections = max_connections
        self.connect_timeout, self.idle_timeout = connect_timeout, idle_timeout
        self.sessions = set()
        self.handlers = set()
        self.writers = set()
        self.rejected_connections = 0
        self.server = self.health_server = None
        self.ready = False

    async def start(self):
        self.server = await asyncio.start_server(
            lambda r, w: self._spawn_handler(self._accept, r, w),
            self.host, self.port, family=socket.AF_INET,
            backlog=self.max_connections, limit=16384)
        try:
            self.health_server = await asyncio.start_server(
                lambda r, w: self._spawn_handler(self._health, r, w),
                self.host, self.health_port, family=socket.AF_INET,
                backlog=16, limit=1024)
        except BaseException:
            await self.close()
            raise
        self.ready = True

    def _spawn_handler(self, callback, reader, writer):
        self.writers.add(writer)
        task = asyncio.create_task(self._run_handler(callback, reader, writer),
                                   name="fleet-handler")
        self.handlers.add(task)
        task.add_done_callback(self.handlers.discard)

    async def _run_handler(self, callback, reader, writer):
        try:
            await callback(reader, writer)
        finally:
            writer.transport.abort()
            self.writers.discard(writer)

    async def _close_writer(self, writer):
        writer.close()
        with contextlib.suppress(Exception):
            await asyncio.wait_for(writer.wait_closed(), 2)

    async def _open_upstream(self, host, port):
        return await asyncio.open_connection(host, port, limit=16384)

    async def _accept(self, reader, writer):
        task = asyncio.current_task()
        destination = writer.get_extra_info("sockname")[0]
        endpoint = self.routes.get(destination)
        if not self.ready or endpoint is None or len(self.sessions) >= self.max_connections:
            self.rejected_connections += 1
            await self._close_writer(writer)
            return
        self.sessions.add(task)
        upstream_writer = None
        transfer = watchdog = None
        try:
            upstream_reader, upstream_writer = await asyncio.wait_for(
                self._open_upstream(*endpoint), self.connect_timeout)
            self.writers.add(upstream_writer)
            for transport_writer in (writer, upstream_writer):
                transport_writer.transport.set_write_buffer_limits(high=16384, low=8192)
            activity = [time.monotonic()]

            async def pump(source, target):
                while data := await source.read(16384):
                    activity[0] = time.monotonic()
                    target.write(data)
                    await target.drain()
                    activity[0] = time.monotonic()
                if target.can_write_eof():
                    target.write_eof()
                    await target.drain()

            async def idle_watch():
                while True:
                    remaining = self.idle_timeout - (time.monotonic() - activity[0])
                    if remaining <= 0:
                        raise TimeoutError("connection idle deadline exceeded")
                    await asyncio.sleep(remaining)

            transfer = asyncio.gather(
                asyncio.create_task(pump(reader, upstream_writer), name="fleet-pump"),
                asyncio.create_task(pump(upstream_reader, writer), name="fleet-pump"))
            watchdog = asyncio.create_task(idle_watch(), name="fleet-idle-watch")
            done, _ = await asyncio.wait([transfer, watchdog], return_when=asyncio.FIRST_COMPLETED)
            for completed in done:
                await completed
        except (ConnectionError, OSError, TimeoutError):
            # Never log payloads, TLS records, headers, credentials or endpoints.
            pass
        finally:
            for pending in (transfer, watchdog):
                if pending is not None:
                    pending.cancel()
            await asyncio.gather(*(p for p in (transfer, watchdog) if p is not None),
                                 return_exceptions=True)
            if upstream_writer is not None:
                await self._close_writer(upstream_writer)
                self.writers.discard(upstream_writer)
            await self._close_writer(writer)
            self.sessions.discard(task)

    async def _health(self, reader, writer):
        try:
            request = await asyncio.wait_for(reader.readline(), 2)
            healthy = self.ready and request.startswith(b"GET /healthz ")
            code = b"200 OK" if healthy else b"503 Service Unavailable"
            body = json.dumps({"ready": healthy, "routes": len(self.routes),
                               "active_connections": len(self.sessions),
                               "connection_limit": self.max_connections,
                               "idle_timeout_seconds": self.idle_timeout,
                               "rejected_connections": self.rejected_connections}).encode()
            writer.write(b"HTTP/1.1 " + code + b"\r\nContent-Type: application/json\r\n"
                         b"Connection: close\r\nContent-Length: " + str(len(body)).encode()
                         + b"\r\n\r\n" + body)
            await asyncio.wait_for(writer.drain(), 2)
        except (ConnectionError, OSError, TimeoutError, ValueError):
            pass
        finally:
            await self._close_writer(writer)

    async def close(self):
        self.ready = False
        servers = [s for s in (self.server, self.health_server) if s is not None]
        for server in servers:
            # Stop accepting first. Python 3.12+ wait_closed also waits for
            # accepted transports, so awaiting it here deadlocks keepalive.
            server.close()
        await asyncio.sleep(0)
        if self.handlers:
            await asyncio.wait(list(self.handlers), timeout=3)
        # End retained keepalive and slow health connections after the grace.
        # Abort transports before cancellation so handler cleanup cannot wait
        # indefinitely for peer reads or pending writes.
        for writer in list(self.writers):
            writer.transport.abort()
        pending = list(self.handlers)
        for task in pending:
            task.cancel()
        if pending:
            _, stubborn = await asyncio.wait(pending, timeout=1)
            for task in stubborn:
                task.cancel()
        with contextlib.suppress(TimeoutError):
            await asyncio.wait_for(
                asyncio.gather(*(s.wait_closed() for s in servers)), 1)
        await asyncio.sleep(0)


async def main(args):
    bridge = FleetBridge(read_routes(args.routes), port=args.port,
                         health_port=args.health_port, max_connections=args.max_connections,
                         idle_timeout=args.idle_timeout)
    stop = asyncio.Event()
    for sig in (signal.SIGINT, signal.SIGTERM):
        asyncio.get_running_loop().add_signal_handler(sig, stop.set)
    extra_bridges = []
    document = json.loads(Path(args.routes).read_text())
    try:
        for field, port, health_port in [("ssh_routes", 22, 8090), ("nmxc_routes", 9370, 8091)]:
            if document.get(field):
                extra = FleetBridge(read_routes(args.routes, field), port=port, health_port=health_port,
                                    max_connections=args.max_connections, idle_timeout=300)
                extra_bridges.append(extra)
                await extra.start()
        await bridge.start()
        print(f"Fleet TCP bridge ready: {len(bridge.routes)} routes, limit {bridge.max_connections}", flush=True)
        await stop.wait()
    finally:
        await bridge.close()
        for extra in extra_bridges:
            await extra.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("routes", help="JSON route map path")
    parser.add_argument("--port", type=int, default=443)
    parser.add_argument("--health-port", type=int, default=8089)
    parser.add_argument("--max-connections", type=int, default=8192,
                        help="simultaneous forwards, 1-8192 (default: 8192)")
    parser.add_argument("--idle-timeout", type=float, default=15,
                        help="shared bidirectional idle deadline in seconds (default: 15)")
    asyncio.run(main(parser.parse_args()))
