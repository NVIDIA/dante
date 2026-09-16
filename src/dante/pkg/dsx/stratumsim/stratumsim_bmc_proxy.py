# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""DANTE-only projection of the native simulator's BMC lease into Redfish."""

import argparse
import hashlib
import hmac
import http.client
import ipaddress
import json
import re
import ssl
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

BMC_PATH = "/redfish/v1/Managers/bmc/EthernetInterfaces/eth0"
LIMIT = 1 << 20
BIOS_PATH = "/redfish/v1/Systems/DGX/Bios"
PASSWORD_PATH = BIOS_PATH + "/Actions/Bios.ChangePassword"
HOST_PATH = "/redfish/v1/Managers/bmc/HostInterfaces/Self"
BIOS_DEFAULTS = {"KCSACP": "Deny All", "USB000": "Disabled", "VMXEN": "Enable",
                 "PCIS007": "Enabled", "LEM0001": 3, "NWSK000": "Enabled",
                 "NWSK001": "Disabled", "NWSK006": "Enabled", "NWSK002": "Disabled",
                 "NWSK007": "Disabled", "FBO001": "UEFI", "EndlessBoot": "Enabled",
                 "KcsInterfaceDisable": "Deny All", "RedfishEnable": "Enabled",
                 "TER001": "Enabled", "TER010": "Enabled", "TER06B": "COM1",
                 "TER0021": "115200", "TER0020": "115200", "TER012": "VT100Plus",
                 "TER011": "VT-UTF8", "TER05D": "None", "TCG006": "None"}


class CompatibilityState:
    """Explicit simulator-only state for unsupported native BIOS mutations."""
    def __init__(self):
        self.lock = threading.Lock()
        self.attributes = dict(BIOS_DEFAULTS)
        self.host_enabled = False
        self.revision = 0
        self.password_digest = hashlib.sha256(b"").digest()

    def change_password(self, payload):
        if (not isinstance(payload, dict) or set(payload) != {"PasswordName", "OldPassword", "NewPassword"}
                or payload["PasswordName"] not in ("SETUP001", "AdminPassword")
                or any(not isinstance(payload[key], str) or len(payload[key]) > 256 for key in payload)):
            raise ValueError("unsupported password mutation")
        old = hashlib.sha256(payload["OldPassword"].encode()).digest()
        new = hashlib.sha256(payload["NewPassword"].encode()).digest()
        with self.lock:
            if not hmac.compare_digest(self.password_digest, old):
                raise ValueError("incorrect simulated current password")
            self.password_digest = new
            self.revision += 1

    def patch(self, path, payload):
        with self.lock:
            if path == HOST_PATH:
                if set(payload) != {"InterfaceEnabled"} or type(payload["InterfaceEnabled"]) is not bool:
                    raise ValueError("unsupported host-interface mutation")
                self.host_enabled = payload["InterfaceEnabled"]
                self.revision += 1
                return
            if set(payload) != {"Attributes"} or not isinstance(payload["Attributes"], dict):
                raise ValueError("expected BIOS Attributes")
            attributes = payload["Attributes"]
            if not attributes or set(attributes) - set(BIOS_DEFAULTS):
                raise ValueError("unsupported BIOS attribute")
            if any(type(value) is not type(BIOS_DEFAULTS[key]) for key, value in attributes.items()):
                raise ValueError("invalid BIOS attribute type")
            updated = dict(attributes)
            for key in ("KCSACP", "KcsInterfaceDisable"):
                if key in updated:
                    if updated[key] not in ("Allow All", "Deny All"):
                        raise ValueError("invalid KCS mode")
                    other = "KcsInterfaceDisable" if key == "KCSACP" else "KCSACP"
                    if other in updated and updated[other] != updated[key]:
                        raise ValueError("conflicting KCS modes")
                    updated[other] = updated[key]
            if "USB000" in updated and updated["USB000"] not in ("Enabled", "Disabled"):
                raise ValueError("invalid USB mode")
            self.attributes.update(updated)
            self.revision += 1

    def project(self, path, document):
        with self.lock:
            if path == HOST_PATH:
                return {"@odata.id": HOST_PATH, "@odata.type": "#HostInterface.v1_3_0.HostInterface",
                        "Id": "Self", "Name": "Host Interface", "InterfaceEnabled": self.host_enabled,
                        "Status": {"State": "Enabled" if self.host_enabled else "Disabled", "Health": "OK"}}
            result = dict(document)
            result["Attributes"] = dict(document.get("Attributes", {}), **self.attributes)
            return result


def native_data(port, path):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    try:
        connection.request("GET", path)
        response = connection.getresponse()
        payload = response.read(LIMIT + 1)
        if response.status != 200 or len(payload) > LIMIT:
            raise ValueError("native API unavailable")
        envelope = json.loads(payload)
        if envelope.get("success") is not True:
            raise ValueError("native API reported failure")
        return envelope["data"]
    finally:
        connection.close()


def project_bmc(document, leases, label):
    matches = [lease for lease in leases if lease.get("equipment") == label
               and lease.get("interface") == "bmc"
               and lease.get("network") == "dante-bmc"]
    if len(matches) != 1:
        raise ValueError("expected one native BMC lease")
    lease = matches[0]
    if lease.get("source") != "static" or lease.get("state") != "static_bound":
        raise ValueError("native BMC lease is not statically bound")
    mac = lease.get("mac", "")
    if not re.fullmatch(r"(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}", mac):
        raise ValueError("invalid native BMC MAC")
    address = str(ipaddress.IPv4Address(lease["address"]))
    prefix = lease["prefix"]
    if type(prefix) is not int or not 0 <= prefix <= 32:
        raise ValueError("invalid native BMC prefix")
    gateway = str(ipaddress.IPv4Address(lease.get("gateway") or "0.0.0.0"))
    result = dict(document)
    result.update(MACAddress=mac.upper(), PermanentMACAddress=mac.upper(),
                  DHCPv4={"DHCPEnabled": False},
                  IPv4Addresses=[{"Address": address, "AddressOrigin": "Static",
                                  "SubnetMask": str(ipaddress.IPv4Network(
                                      f"{address}/{prefix}", strict=False).netmask),
                                  "Gateway": gateway}])
    # Never retain a host lease in the static-address representation either.
    if "IPv4StaticAddresses" in result:
        result["IPv4StaticAddresses"] = [dict(result["IPv4Addresses"][0])]
    return result


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path.split("?", 1)[0] in (BIOS_PATH, BIOS_PATH + "/Settings", BIOS_PATH + "/SD", HOST_PATH):
            return self.compatibility_request(False)
        if self.path.split("?", 1)[0] != BMC_PATH:
            self.send_error(404)
            return
        # Authenticate against the simulator first, preserving its failures.
        connection = http.client.HTTPSConnection(
            "127.0.0.1", self.server.redfish_port, timeout=10,
            context=ssl._create_unverified_context())  # pod-loopback self-signed TLS
        try:
            headers = {"Accept-Encoding": "identity"}
            if self.headers.get("Authorization"):
                headers["Authorization"] = self.headers["Authorization"]
            if self.headers.get("X-Auth-Token"):
                headers["X-Auth-Token"] = self.headers["X-Auth-Token"]
            connection.request("GET", self.path, headers=headers)
            response = connection.getresponse()
            payload = response.read(LIMIT + 1)
            if len(payload) > LIMIT:
                raise ValueError("oversized Redfish response")
            if response.status == 200:
                catalog = native_data(self.server.api_port, "/api/v1/management-networks")
                networks = catalog["networks"]
                if networks:
                    if not any(n.get("label") == "dante-bmc" for n in networks):
                        raise ValueError("foreign native network catalog")
                    leases = native_data(self.server.api_port,
                                         "/api/v1/management-networks/dante-bmc/leases")
                    payload = json.dumps(project_bmc(json.loads(payload), leases["leases"],
                                                     self.server.label)).encode()
                # Empty catalog is the initial Redfish-only profile, before
                # native host networking is configured. Pass its identity through.
            self.send_response(response.status)
            for name in ("Content-Type", "WWW-Authenticate", "OData-Version"):
                if response.getheader(name):
                    self.send_header(name, response.getheader(name))
            self.send_header("Content-Length", str(len(payload)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            self.wfile.write(payload)
        except (OSError, ValueError, KeyError, TypeError, http.client.HTTPException):
            self.send_error(503, "Native BMC identity unavailable")
        finally:
            connection.close()

    def do_PATCH(self):
        if self.path.split("?", 1)[0] not in (BIOS_PATH, BIOS_PATH + "/Settings", BIOS_PATH + "/SD", HOST_PATH):
            self.send_error(405)
            return
        self.compatibility_request(True)

    def do_POST(self):
        if self.path.split("?", 1)[0] != PASSWORD_PATH:
            self.send_error(405)
            return
        self.compatibility_request(True)

    def compatibility_request(self, mutate):
        path = self.path.split("?", 1)[0]
        connection = http.client.HTTPSConnection("127.0.0.1", self.server.redfish_port,
            timeout=10, context=ssl._create_unverified_context())
        try:
            # Authenticate every simulated read/write against an existing
            # upstream resource; the support-only native profile has no HostInterface.
            headers = {"Accept-Encoding": "identity"}
            for key in ("Authorization", "X-Auth-Token"):
                if self.headers.get(key):
                    headers[key] = self.headers[key]
            connection.request("GET", BMC_PATH if path == HOST_PATH else BIOS_PATH, headers=headers)
            response = connection.getresponse()
            body = response.read(LIMIT + 1)
            if len(body) > LIMIT:
                raise ValueError("oversized upstream response")
            status = response.status
            if status == 200:
                if mutate:
                    length = int(self.headers.get("Content-Length", "0"))
                    if not 0 < length <= LIMIT:
                        self.send_error(400, "Invalid simulated mutation size")
                        return
                    try:
                        payload = json.loads(self.rfile.read(length))
                        if path == PASSWORD_PATH:
                            self.server.compatibility.change_password(payload)
                        else:
                            self.server.compatibility.patch(path, payload)
                    except (ValueError, TypeError, KeyError):
                        self.send_error(400, "Unsupported simulated mutation")
                        return
                    status, body = 204, b""
                else:
                    body = json.dumps(self.server.compatibility.project(path, json.loads(body))).encode()
            self.send_response(status)
            if response.getheader("WWW-Authenticate"):
                self.send_header("WWW-Authenticate", response.getheader("WWW-Authenticate"))
            self.send_header("Content-Type", "application/json")
            self.send_header("ETag", 'W/"dante-compat-' + str(self.server.compatibility.revision) + '"')
            self.send_header("OData-Version", "4.0")
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            self.wfile.write(body)
        except (OSError, ValueError, KeyError, TypeError, http.client.HTTPException):
            self.send_error(503, "Native Redfish unavailable")
        finally:
            connection.close()

    def log_message(self, format, *args):
        # Do not log request URLs, headers, tokens, or payloads.
        pass


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api-port", type=int, required=True)
    parser.add_argument("--redfish-port", type=int, required=True)
    parser.add_argument("--label", required=True)
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 10002), Handler)
    server.api_port, server.redfish_port, server.label = args.api_port, args.redfish_port, args.label
    server.compatibility = CompatibilityState()
    server.serve_forever()
