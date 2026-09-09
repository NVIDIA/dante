# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import http.client
import json
import threading
import unittest
from unittest.mock import MagicMock, patch
from http.server import ThreadingHTTPServer

import stratumsim_bmc_proxy as proxy


class BMCProjectionTests(unittest.TestCase):
    def setUp(self):
        self.lease = dict(equipment="nico-dgx-h100", interface="bmc", network="dante-bmc",
                          mac="aa:bb:cc:dd:ee:01", address="192.168.50.250", prefix=32,
                          source="static", state="static_bound")
        self.host = dict(self.lease, interface="host-boot", network="dante-host",
                         mac="02:00:00:00:20:01", address="198.18.0.2",
                         source="external_dhcp", state="dhcp_bound")
        self.document = dict(Id="eth0", MACAddress=self.host["mac"],
                             IPv4Addresses=[{"Address": self.host["address"]}],
                             IPv4StaticAddresses=[{"Address": self.host["address"]}])

    def test_host_lease_cannot_overwrite_bmc_identity(self):
        original = copy.deepcopy(self.document)
        result = proxy.project_bmc(self.document, [self.host, self.lease], "nico-dgx-h100")
        self.assertEqual(result["MACAddress"], "AA:BB:CC:DD:EE:01")
        self.assertEqual(result["IPv4Addresses"][0]["Address"], "192.168.50.250")
        self.assertEqual(result["IPv4StaticAddresses"][0]["SubnetMask"], "255.255.255.255")
        self.assertNotIn("198.18.0.2", json.dumps(result))
        self.assertEqual(original, self.document)

    def test_missing_duplicate_foreign_and_invalid_leases_fail_closed(self):
        cases = [[], [self.host], [self.lease, self.lease],
                 [dict(self.lease, equipment="foreign")],
                 [dict(self.lease, state="unconfigured")],
                 [dict(self.lease, source="external_import")],
                 [dict(self.lease, mac="invalid")], [dict(self.lease, address="invalid")],
                 [dict(self.lease, prefix=33)]]
        for leases in cases:
            with self.subTest(leases=leases), self.assertRaises(ValueError):
                proxy.project_bmc(self.document, leases, "nico-dgx-h100")

    def request(self, status, native, payload=None):
        connection = MagicMock()
        response = connection.getresponse.return_value
        response.status = status
        response.read.return_value = payload or json.dumps(self.document).encode()
        response.getheader.side_effect = lambda name: {"Content-Type": "application/json", "WWW-Authenticate": "Basic"}.get(name)
        server = ThreadingHTTPServer(("127.0.0.1", 0), proxy.Handler)
        server.api_port, server.redfish_port, server.label = 8088, 10000, "nico-dgx-h100"
        with patch.object(proxy.http.client, "HTTPSConnection", return_value=connection), patch.object(proxy, "native_data", side_effect=native) as api:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            try:
                client = http.client.HTTPConnection(*server.server_address)
                client.request("GET", proxy.BMC_PATH, headers={"Authorization": "Basic test"})
                result = client.getresponse()
                body = result.read()
                connection.request.assert_called_once_with("GET", proxy.BMC_PATH,
                    headers={"Accept-Encoding": "identity", "Authorization": "Basic test"})
                return result.status, body, api.call_count
            finally:
                client.close()
                server.shutdown()
                server.server_close()
                thread.join()

    def test_upstream_auth_failure_is_preserved_without_native_reads(self):
        status, body, calls = self.request(401, [], b"unauthorized")
        self.assertEqual((status, body, calls), (401, b"unauthorized", 0))

    def test_empty_initial_catalog_passes_upstream_identity(self):
        status, body, _ = self.request(200, [{"networks": []}])
        self.assertEqual(status, 200)
        self.assertEqual(json.loads(body), self.document)

    def test_native_api_failure_does_not_return_corrupt_identity(self):
        status, _, _ = self.request(200, OSError("unavailable"))
        self.assertEqual(status, 503)

    def test_http_projection_reads_native_lease(self):
        status, body, _ = self.request(200, [{"networks": [{"label": "dante-bmc"}]}, {"leases": [self.lease]}])
        self.assertEqual(status, 200)
        self.assertEqual(json.loads(body)["MACAddress"], "AA:BB:CC:DD:EE:01")


class CompatibilityStateTests(unittest.TestCase):
    def test_password_rotation_validates_old_value_without_exposing_it(self):
        state = proxy.CompatibilityState()
        state.change_password({"PasswordName": "SETUP001", "OldPassword": "", "NewPassword": "simulated-only"})
        with self.assertRaises(ValueError):
            state.change_password({"PasswordName": "SETUP001", "OldPassword": "wrong", "NewPassword": "next"})
        state.change_password({"PasswordName": "SETUP001", "OldPassword": "simulated-only", "NewPassword": "next"})
        self.assertNotIn("simulated-only", json.dumps(state.project(proxy.BIOS_PATH, {})))
        with self.assertRaises(ValueError):
            state.change_password({"PasswordName": "unknown", "OldPassword": "next", "NewPassword": ""})

    def test_ami_machine_setup_attributes_are_supported(self):
        state = proxy.CompatibilityState()
        console = {key: proxy.BIOS_DEFAULTS[key] for key in ("TER001", "TER010", "TER06B", "TER0021", "TER0020", "TER012", "TER011", "TER05D")}
        state.patch(proxy.BIOS_PATH, {"Attributes": console})
        state.patch(proxy.BIOS_PATH, {"Attributes": {"TCG006": "TPM Clear"}})
        self.assertEqual(state.project(proxy.BIOS_PATH, {})["Attributes"]["TCG006"], "TPM Clear")

    def test_both_lockdown_representations_follow_actual_mutations(self):
        state = proxy.CompatibilityState()
        for locked in (False, True):
            kcs, usb = ("Deny All", "Disabled") if locked else ("Allow All", "Enabled")
            state.patch(proxy.BIOS_PATH + "/SD", {"Attributes": {"KCSACP": kcs, "USB000": usb}})
            state.patch(proxy.HOST_PATH, {"InterfaceEnabled": not locked})
            bios = state.project(proxy.BIOS_PATH, {"Attributes": {"NativeAttribute": "preserved"}})
            self.assertEqual(bios["Attributes"]["KCSACP"], kcs)
            self.assertEqual(bios["Attributes"]["KcsInterfaceDisable"], kcs)
            self.assertEqual(bios["Attributes"]["NativeAttribute"], "preserved")
            self.assertEqual(state.project(proxy.HOST_PATH, {})["InterfaceEnabled"], not locked)

    def test_unsupported_mutations_do_not_change_state(self):
        state = proxy.CompatibilityState()
        for path, body in [(proxy.HOST_PATH, {"InterfaceEnabled": "true"}),
                           (proxy.BIOS_PATH, {"Attributes": {"unknown": "value"}}),
                           (proxy.BIOS_PATH, {"Attributes": {"KCSACP": "Allow All", "KcsInterfaceDisable": "Deny All"}})]:
            with self.assertRaises(ValueError):
                state.patch(path, body)
        self.assertEqual(state.revision, 0)
        self.assertEqual(state.attributes, proxy.BIOS_DEFAULTS)

    def test_authenticated_http_patch_is_observed_by_subsequent_get(self):
        connection = MagicMock()
        upstream = connection.getresponse.return_value
        upstream.status = 200
        upstream.read.return_value = b'{"Attributes":{}}'
        upstream.getheader.return_value = None
        server = ThreadingHTTPServer(("127.0.0.1", 0), proxy.Handler)
        server.redfish_port = 10000
        server.compatibility = proxy.CompatibilityState()
        with patch.object(proxy.http.client, "HTTPSConnection", return_value=connection):
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            try:
                client = http.client.HTTPConnection(*server.server_address)
                client.request("PATCH", proxy.BIOS_PATH + "/SD", json.dumps({"Attributes": {"KCSACP": "Allow All", "USB000": "Enabled"}}), {"Authorization": "Basic test"})
                response = client.getresponse()
                self.assertEqual(response.status, 204)
                response.read()
                client.request("GET", proxy.BIOS_PATH, headers={"Authorization": "Basic test"})
                response = client.getresponse()
                self.assertEqual(response.status, 200)
                self.assertEqual(json.loads(response.read())["Attributes"]["KcsInterfaceDisable"], "Allow All")
                self.assertTrue(response.getheader("ETag"))
                client.request("POST", proxy.PASSWORD_PATH, json.dumps({"PasswordName": "AdminPassword", "OldPassword": "", "NewPassword": "simulated-test"}), {"Authorization": "Basic test"})
                response = client.getresponse()
                self.assertEqual(response.status, 204)
                response.read()
                password_digest = server.compatibility.password_digest
                upstream.status = 401
                upstream.read.return_value = b"unauthorized"
                client.request("PATCH", proxy.HOST_PATH, json.dumps({"InterfaceEnabled": True}), {"Authorization": "Basic invalid"})
                response = client.getresponse()
                self.assertEqual(response.status, 401)
                response.read()
                self.assertFalse(server.compatibility.host_enabled)
                client.request("POST", proxy.PASSWORD_PATH, json.dumps({"PasswordName": "AdminPassword", "OldPassword": "simulated-test", "NewPassword": "unauthorized-change"}), {"Authorization": "Basic invalid"})
                response = client.getresponse()
                self.assertEqual(response.status, 401)
                response.read()
                self.assertEqual(server.compatibility.password_digest, password_digest)
                self.assertTrue(all(call.args[0] == "GET" for call in connection.request.call_args_list))
            finally:
                client.close()
                server.shutdown()
                server.server_close()
                thread.join()


if __name__ == "__main__":
    unittest.main()
