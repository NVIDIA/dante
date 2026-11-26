# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import asyncio
import contextlib
import json
import tempfile
import time
import unittest
from pathlib import Path
from unittest.mock import patch

from network_bridge import FleetBridge, read_routes


class BridgeTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.writers = []
        self.received = asyncio.Queue()

        async def echo(reader, writer):
            self.writers.append(writer)
            try:
                while data := await reader.read(65536):
                    await self.received.put(data)
                    writer.write(data)
                    await writer.drain()
                writer.close()
                await writer.wait_closed()
            except ConnectionError:
                pass

        self.upstream = await asyncio.start_server(echo, "127.0.0.1", 0)
        self.target = ("127.0.0.1", self.upstream.sockets[0].getsockname()[1])
        self.bridge = None

    async def asyncTearDown(self):
        for writer in self.writers:
            writer.close()
        for writer in self.writers:
            with contextlib.suppress(Exception):
                await writer.wait_closed()
        if self.bridge:
            await self.bridge.close()
        self.upstream.close()
        await self.upstream.wait_closed()

    async def start(self, **kwargs):
        routes = kwargs.pop("routes", {"127.0.0.1": self.target})
        self.bridge = FleetBridge(routes, host="127.0.0.1", port=0, health_port=0, **kwargs)
        await self.bridge.start()
        return self.bridge.server.sockets[0].getsockname()[1]

    async def connect(self, port):
        reader, writer = await asyncio.open_connection("127.0.0.1", port)
        self.writers.append(writer)
        return reader, writer

    async def test_opaque_bytes_and_half_close(self):
        port = await self.start()
        reader, writer = await self.connect(port)
        payload = b"\x16\x03\x03\x00\x06\x00\xffopaque\x00" * 10000
        writer.write(payload)
        await writer.drain()
        writer.write_eof()
        response = await asyncio.wait_for(reader.read(), 3)
        self.assertEqual(response, payload)

    async def test_unknown_destination_is_rejected_without_upstream(self):
        port = await self.start(routes={"127.0.0.2": self.target})
        reader, _ = await self.connect(port)
        self.assertEqual(await asyncio.wait_for(reader.read(), 1), b"")
        self.assertTrue(self.received.empty())

    async def test_idle_deadline_closes_real_tcp_session(self):
        port = await self.start(idle_timeout=0.08)
        reader, writer = await self.connect(port)
        writer.write(b"x")
        await writer.drain()
        self.assertEqual(await asyncio.wait_for(reader.readexactly(1), 1), b"x")
        self.assertEqual(await asyncio.wait_for(reader.read(), 1), b"")

    async def test_connection_deadline_closes_client(self):
        port = await self.start(connect_timeout=0.05)
        async def stalled(*_):
            await asyncio.sleep(10)
        with patch.object(self.bridge, "_open_upstream", side_effect=stalled):
            reader, _ = await self.connect(port)
            self.assertEqual(await asyncio.wait_for(reader.read(), 1), b"")

    async def test_connection_cap_rejects_excess(self):
        port = await self.start(max_connections=1)
        first, writer = await self.connect(port)
        writer.write(b"held")
        await writer.drain()
        self.assertEqual(await asyncio.wait_for(first.readexactly(4), 1), b"held")
        second, _ = await self.connect(port)
        self.assertEqual(await asyncio.wait_for(second.read(), 1), b"")
        self.assertEqual(self.bridge.rejected_connections, 1)
        writer.write(b"still-live")
        await writer.drain()
        self.assertEqual(await asyncio.wait_for(first.readexactly(10), 1), b"still-live")

    async def test_256_simultaneous_real_tcp_forwards(self):
        port = await self.start()
        clients = await asyncio.wait_for(
            asyncio.gather(*(self.connect(port) for _ in range(256))), 10)
        async def roundtrip(index, reader, writer):
            message = f"connection-{index}".encode()
            writer.write(message)
            await writer.drain()
            self.assertEqual(await reader.readexactly(len(message)), message)
        await asyncio.wait_for(asyncio.gather(*(
            roundtrip(i, reader, writer) for i, (reader, writer) in enumerate(clients))), 10)
        self.assertEqual(len(self.bridge.sessions), 256)
        self.assertEqual(self.bridge.rejected_connections, 0)
        for _, writer in clients:
            writer.close()
        await asyncio.gather(*(writer.wait_closed() for _, writer in clients))

    async def test_shutdown_with_256_active_clients_and_partial_health_request(self):
        port = await self.start()
        clients = await asyncio.wait_for(
            asyncio.gather(*(self.connect(port) for _ in range(256))), 10)
        async def roundtrip(reader, writer):
            writer.write(b"keepalive")
            await writer.drain()
            self.assertEqual(await reader.readexactly(9), b"keepalive")
        await asyncio.wait_for(asyncio.gather(*(
            roundtrip(reader, writer) for reader, writer in clients)), 10)
        health_port = self.bridge.health_server.sockets[0].getsockname()[1]
        health_reader, health_writer = await self.connect(health_port)
        health_writer.write(b"GET /hea")
        await health_writer.drain()
        self.assertEqual(len(self.bridge.sessions), 256)
        started = time.monotonic()
        await asyncio.wait_for(self.bridge.close(), 6)
        self.assertLess(time.monotonic() - started, 6)
        self.assertFalse(self.bridge.ready)
        self.assertFalse(self.bridge.sessions)
        self.assertFalse(self.bridge.handlers)
        self.assertFalse(self.bridge.writers)
        self.assertFalse([t for t in asyncio.all_tasks()
                          if t.get_name().startswith("fleet-") and not t.done()])
        self.assertTrue(all(data == b"" for data in await asyncio.wait_for(
            asyncio.gather(*(reader.read() for reader, _ in clients)), 1)))
        await asyncio.wait_for(health_reader.read(), 1)

    async def test_health_reports_listener_and_routes(self):
        await self.start()
        port = self.bridge.health_server.sockets[0].getsockname()[1]
        reader, writer = await self.connect(port)
        writer.write(b"GET /healthz HTTP/1.1\r\nHost: localhost\r\n\r\n")
        await writer.drain()
        response = await asyncio.wait_for(reader.read(), 1)
        self.assertTrue(response.startswith(b"HTTP/1.1 200 OK"))
        status = json.loads(response.split(b"\r\n\r\n", 1)[1])
        self.assertEqual(status["routes"], 1)
        self.assertEqual(status["connection_limit"], 8192)
        self.assertEqual(status["rejected_connections"], 0)
        self.assertEqual(status["idle_timeout_seconds"], 15)


class RouteTests(unittest.TestCase):
    def test_protocol_routes_remain_distinct_for_the_same_address(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "routes.json"
            path.write_text(json.dumps({name: {"198.18.8.1": {"host": "localhost", "port": port}}
                for name, port in [("routes", 25000), ("ssh_routes", 26000), ("nmxc_routes", 27000)]}))
            self.assertEqual(read_routes(path)["198.18.8.1"], ("localhost", 25000))
            self.assertEqual(read_routes(path, "ssh_routes")["198.18.8.1"], ("localhost", 26000))
            self.assertEqual(read_routes(path, "nmxc_routes")["198.18.8.1"], ("localhost", 27000))
            with self.assertRaises(ValueError):
                read_routes(path, "absent_routes")

    def test_route_configuration(self):
        for limit in (0, 8193):
            with self.assertRaises(ValueError):
                FleetBridge({}, max_connections=limit)
        self.assertEqual(FleetBridge({}, max_connections=8192).max_connections, 8192)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "routes.json"
            path.write_text(json.dumps({"routes": {"198.18.0.10": {
                "host": "stratum.namespace.svc.cluster.local", "port": 10443}}}))
            self.assertEqual(read_routes(path)["198.18.0.10"],
                             ("stratum.namespace.svc.cluster.local", 10443))
            path.write_text(json.dumps({"routes": {"not-an-ip": {"host": "localhost", "port": 443}}}))
            with self.assertRaises(ValueError):
                read_routes(path)


if __name__ == "__main__":
    unittest.main()
