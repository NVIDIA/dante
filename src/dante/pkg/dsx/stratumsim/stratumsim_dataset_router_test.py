# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import io
import gzip
import json
import os
import socket
import subprocess
import sys
import threading
import http.client
import tempfile
import unittest
from email.message import Message
from types import SimpleNamespace
from unittest.mock import Mock, patch

import stratumsim_dataset_router as router


DEVICE = {"label": "tray-a", "role": "host", "redfish_port": 20000,
          "upstream": "10.1.0.5", "bmc_address": "198.19.78.32",
          "bmc_mac": "02:01:02:03:04:05", "host_mac": "02:05:04:03:02:01",
          "system_uuid": "00000000-0000-4000-8000-000000000001",
          "expected_serial": "STRATUMSIM-MODELED-SERIAL",
          "source_system": {"uri": "/redfish/v1/Systems/HGX_Baseboard_0",
                            "serial": "original-serial", "model": "VeraRubin"}}


class DatasetRouterTest(unittest.TestCase):
    def test_sigterm_drains_an_inflight_mutation_and_exits(self):
        script = '''
import time
import stratumsim_dataset_router as router
class TLS:
    def wrap_socket(self, request, server_side): return request
class Reply(router.BaseHTTPRequestHandler):
    def do_POST(self):
        print("ACTIVE", flush=True)
        time.sleep(0.3)
        self.send_response(200)
        self.send_header("Content-Length", "4")
        self.end_headers()
        self.wfile.write(b"done")
    def log_message(self, *_): pass
server = router.DatasetHTTPServer(("127.0.0.1", 0), Reply)
server.tls_context = TLS()
print(server.server_address[1], flush=True)
router.serve_router(server)
'''
        process = subprocess.Popen([sys.executable, "-c", script],
                                   cwd=os.path.dirname(router.__file__),
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        client = None
        try:
            port = int(process.stdout.readline())
            client = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
            client.request("POST", "/redfish/v1/Systems/system/Actions/Reset")
            self.assertEqual(process.stdout.readline().strip(), "ACTIVE")
            process.terminate()
            response = client.getresponse()
            self.assertEqual(response.status, 200)
            self.assertEqual(response.read(), b"done")
            self.assertEqual(process.wait(timeout=3), 0)
        finally:
            if client: client.close()
            if process.poll() is None: process.kill()
            process.communicate(timeout=3)

    def test_slow_tls_client_does_not_block_accepting_another_client(self):
        entered, release = threading.Event(), threading.Event()
        class TLS:
            calls = 0
            def wrap_socket(self, request, server_side):
                self.calls += 1
                if self.calls == 1:
                    entered.set()
                    release.wait(3)
                return request
        class Reply(router.BaseHTTPRequestHandler):
            def do_GET(self):
                self.send_response(200)
                self.send_header("Content-Length", "0")
                self.end_headers()
            def log_message(self, *_):
                pass
        server = router.DatasetHTTPServer(("127.0.0.1", 0), Reply)
        server.tls_context = TLS()
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        stalled = socket.create_connection(server.server_address, timeout=2)
        client = http.client.HTTPConnection(*server.server_address, timeout=2)
        try:
            self.assertTrue(entered.wait(2))
            client.request("GET", "/")
            self.assertEqual(client.getresponse().status, 200)
            self.assertFalse(release.is_set())
            self.assertEqual(server.request_queue_size, 1024)
            self.assertEqual(router.Handler.protocol_version, "HTTP/1.1")
        finally:
            release.set()
            stalled.close()
            client.close()
            server.shutdown()
            server.server_close()
            worker.join(3)

    def test_compressed_route_catalog_refreshes_without_per_request_reparse(self):
        config = {"simulator_pod_ip": "10.1.0.5", "model": {"version": "dante-tray-host-v1", "devices": [DEVICE]}}
        with tempfile.TemporaryDirectory() as directory:
            filename = os.path.join(directory, "routes.json.gz")
            with gzip.open(filename, "wt") as stream:
                json.dump(config, stream)
            first = router.load_routes(filename)
            self.assertIs(router.load_routes(filename), first)
            config["simulator_pod_ip"] = "10.1.0.6"
            replacement = filename + ".new"
            with gzip.open(replacement, "wt") as stream:
                json.dump(config, stream)
            os.replace(replacement, filename)
            self.assertEqual(router.load_routes(filename)[DEVICE["bmc_address"]]["upstream"], "10.1.0.6")

    def test_bios_overlay_requires_native_evidence_and_is_not_attestation(self):
        original = {"Attributes": {"SecureBoot": False}}
        self.assertNotIn("TPM", router.project_vr_bios(original, {"Attributes": {}})["Attributes"])
        pending = {"Attributes": {"TPM": "Enabled", "EmbeddedUefiShell": "Disabled", "GpuExposeAsPcie": True}}
        projected = router.project_vr_bios(original, pending)
        self.assertEqual(projected["Attributes"]["TPM"], "Enabled")
        self.assertFalse(projected["Oem"]["DANTE"]["PhysicalRebootVerified"])
        self.assertEqual(original, {"Attributes": {"SecureBoot": False}})
        for invalid in ({}, {"Attributes": {"GpuExposeAsPcie": "true"}}):
            with self.assertRaises(ValueError):
                router.project_vr_bios(original, invalid)

    def test_each_tray_has_its_own_modeled_http_boot_option(self):
        for mac in ("02:00:00:01:00:01", "02:00:00:01:00:02"):
            device = dict(DEVICE, type="vera-rubin-compute-tray", host_mac=mac)
            path = device["source_system"]["uri"] + "/BootOptions"
            options = router.synthetic_interface(device, path)
            self.assertEqual(options["Members"][0]["BootOptionReference"], "DANTEHostHTTP")
            option = router.synthetic_interface(device, options["Members"][0]["@odata.id"])
            self.assertEqual(option["DisplayName"], "UEFI HTTPv4 (MAC:" + mac.replace(":", "").upper() + ")")
            self.assertIn(mac.replace(":", ""), option["UefiDevicePath"])
            self.assertFalse(option["Oem"]["DANTE"]["NativePXEVerified"])
            expanded = router.expand_members(device, options, lambda uri: router.synthetic_interface(device, uri))
            self.assertEqual(expanded["Members"][0]["BootOptionReference"], "DANTEHostHTTP")
        self.assertIsNone(router.synthetic_interface(DEVICE, path))

    def test_vera_rubin_root_selects_host_not_bluefield_driver(self):
        source = {"Vendor": "NVIDIA", "Product": "<name of the product>"}
        device = dict(DEVICE, type="vera-rubin-compute-tray")
        projected = router.project(device, "/redfish/v1", source)
        self.assertEqual(projected["Product"], "VR NVL72")
        self.assertEqual(projected["Vendor"], "NVIDIA")
        self.assertEqual(projected["Oem"]["DANTE"]["SourceProduct"], source["Product"])
        for role in ("switch", "power_shelf", "passthrough"):
            self.assertEqual(router.project(dict(device, role=role), "/redfish/v1", source), source)
        self.assertEqual(source["Product"], "<name of the product>")

    def test_switch_alias_keeps_native_vendor_and_serial_provenance(self):
        device = dict(DEVICE, role="switch")
        path = "/redfish/v1/Chassis/GBNvlinkSwitch_0"
        source = {"@odata.id": path, "Id": "GBNvlinkSwitch_0", "SerialNumber": "native-switch", "Manufacturer": "NVIDIA"}
        projected = router.project(device, path, source)
        self.assertEqual(projected["Id"], "MGX_NVSwitch_0")
        self.assertEqual(projected["Manufacturer"], "NVIDIA")
        self.assertEqual(projected["Oem"]["DANTE"]["SourceSerialNumber"], "native-switch")
        self.assertEqual(router.native_path(device, projected["@odata.id"]), path)
        self.assertEqual(source["SerialNumber"], "native-switch")

    def test_expansion_reads_native_members_and_preserves_passthrough(self):
        source = {"Members": [{"@odata.id": "/redfish/v1/Chassis/one"}]}
        read = Mock(return_value={"Id": "one", "SerialNumber": "native"})
        expanded = router.expand_members(DEVICE, source, read)
        self.assertEqual(expanded["Members"][0]["SerialNumber"], "native")
        read.assert_called_once_with("/redfish/v1/Chassis/one")
        self.assertNotIn("SerialNumber", source["Members"][0])
        with self.assertRaises(ValueError):
            router.expand_members(DEVICE, {"Members": [{"@odata.id": "https://foreign/redfish/v1"}]}, read)
        original = {"Vendor": "ami", "UUID": "unchanged"}
        self.assertEqual(router.project({"role":"passthrough"}, "/redfish/v1", original), original)

    def test_original_host_must_be_one_exact_ip(self):
        for value in ('host=198.19.78.32', 'host="198.19.78.32"'):
            self.assertEqual(router.forwarded_address(value), DEVICE["bmc_address"])
        for value in (None, "", "host=localhost", "host=127.0.0.1:1234",
                      "host=198.19.78.32,host=127.0.0.1", "host=198.19.78.32;for=evil",
                      "host=http://127.0.0.1/", "host=999.0.0.1"):
            with self.subTest(value=value), self.assertRaises(ValueError):
                router.forwarded_address(value)

    def test_projection_preserves_inventory_and_source_identity(self):
        original = {"UUID": "", "Model": "VeraRubin", "SerialNumber": "original-serial",
                    "ProcessorSummary": {"Count": 6}, "MemorySummary": {"TotalSystemMemoryGiB": 0}}
        result = router.project(DEVICE, DEVICE["source_system"]["uri"], original)
        self.assertEqual(result["UUID"], DEVICE["system_uuid"])
        self.assertEqual(result["Model"], original["Model"])
        self.assertEqual(result["ProcessorSummary"], original["ProcessorSummary"])
        self.assertEqual(result["MemorySummary"], original["MemorySummary"])
        self.assertEqual(result["Oem"]["DANTE"]["SourceSystem"]["serial"], "original-serial")
        self.assertEqual(original["UUID"], "")
        nic = router.synthetic_interface(DEVICE, DEVICE["source_system"]["uri"] + "/EthernetInterfaces/DANTEHost0")
        self.assertEqual(nic["MACAddress"], DEVICE["host_mac"])
        self.assertFalse(nic["Oem"]["DANTE"]["NativeLeaseVerified"])

    def handler(self, path):
        handler = object.__new__(router.Handler)
        handler.server = SimpleNamespace(routes_file="not-read-in-test")
        handler.command = "GET"
        handler.path = path
        handler.headers = Message()
        handler.headers["Forwarded"] = "host=" + DEVICE["bmc_address"]
        handler.headers["Authorization"] = "test-authorization"
        handler.rfile = io.BytesIO()
        handler.wfile = io.BytesIO()
        for name in ("send_error", "send_response", "send_header", "end_headers"):
            setattr(handler, name, Mock())
        return handler

    @patch.object(router, "load_routes", return_value={DEVICE["bmc_address"]: DEVICE})
    @patch.object(router.http.client, "HTTPSConnection")
    def test_synthetic_interface_preserves_native_authentication_failure(self, connection, _):
        handler = self.handler(DEVICE["source_system"]["uri"] + "/EthernetInterfaces")
        response = connection.return_value.getresponse.return_value
        response.status = 401
        response.read.return_value = b'{"error":"unauthorized"}'
        response.getheader.return_value = None
        handler.forward()
        handler.send_response.assert_called_once_with(401)
        self.assertEqual(handler.wfile.getvalue(), response.read.return_value)
        request = connection.return_value.request.call_args
        self.assertEqual(request.args[1], DEVICE["source_system"]["uri"])
        self.assertEqual(request.kwargs["headers"]["Authorization"], "test-authorization")
        connection.return_value.close.assert_called_once()

    @patch.object(router, "load_routes", return_value={})
    @patch.object(router.http.client, "HTTPSConnection")
    def test_unknown_bmc_has_no_fallback(self, connection, _):
        handler = self.handler("/redfish/v1")
        handler.forward()
        handler.send_error.assert_called_once_with(404, "Unknown dataset BMC")
        connection.assert_not_called()

    @patch.object(router, "load_routes", return_value={DEVICE["bmc_address"]: DEVICE})
    @patch.object(router.http.client, "HTTPSConnection")
    def test_read_connection_reuse_is_scoped_and_never_replays(self, connection, _):
        handler = self.handler("/redfish/v1")
        response = connection.return_value.getresponse.return_value
        response.status = 200
        response.read.return_value = b'{}'
        response.getheader.return_value = None
        handler.forward()
        handler.forward()
        self.assertEqual(connection.call_count, 1)
        self.assertEqual(connection.return_value.request.call_count, 2)
        connection.return_value.close.assert_not_called()
        handler.headers.replace_header("Authorization", "different-authorization")
        handler.forward()
        self.assertEqual(connection.call_count, 2)
        self.assertEqual(connection.return_value.close.call_count, 1)
        handler.command = "POST"
        handler.forward()
        self.assertEqual(connection.call_count, 3)
        self.assertIsNone(handler._upstream)
        handler.command = "GET"
        connection.return_value.request.side_effect = OSError("closed connection")
        before = connection.return_value.request.call_count
        handler.forward()
        self.assertEqual(connection.return_value.request.call_count, before + 1)
        handler.send_error.assert_called_once_with(503, "Dataset routing or native Redfish unavailable")
        self.assertIsNone(handler._upstream)

    @patch.object(router, "load_routes", return_value={DEVICE["bmc_address"]: DEVICE})
    @patch.object(router.http.client, "HTTPSConnection")
    def test_foreign_or_traversal_paths_never_reach_upstream(self, connection, _):
        for path in ("http://evil/redfish/v1", "/redfish/v10", "/redfish/v1/../secret", "/redfish/v1/%2e%2e"):
            with self.subTest(path=path):
                handler = self.handler(path)
                handler.forward()
                handler.send_error.assert_called_once()
        connection.assert_not_called()


if __name__ == "__main__":
    unittest.main()
