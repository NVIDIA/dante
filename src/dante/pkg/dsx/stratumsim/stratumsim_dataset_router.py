# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Explicit per-BMC routing for a DANTE-owned dataset; no default upstream."""

import argparse
import datetime
import functools
import gzip
import http.client
import ipaddress
import json
import os
import re
import signal
import ssl
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qsl, urlsplit

LIMIT = 4 << 20
VR_BIOS_TYPES = {"TPM": str, "EmbeddedUefiShell": str, "GpuExposeAsPcie": bool}


def forwarded_address(value):
    """NICo supplies one original host, not a trusted arbitrary proxy chain."""
    match = re.fullmatch(r'host=(?:"([0-9.]+)"|([0-9.]+))', value or "", re.I)
    if not match:
        raise ValueError("one IPv4 Forwarded host is required")
    return str(ipaddress.IPv4Address(match[1] or match[2]))


def load_routes(filename):
    stat = os.stat(filename)
    return _load_routes(filename, stat.st_ino, stat.st_mtime_ns, stat.st_size)


@functools.lru_cache(maxsize=2)
def _load_routes(filename, inode, modified, size):
    # Kubernetes replaces ConfigMap files atomically. Revalidate on replacement,
    # but do not parse thousands of identities for every Redfish request.
    opener = gzip.open if filename.endswith(".gz") else open
    with opener(filename, mode="rt", encoding="utf-8") as stream:
        config = json.load(stream)
    # Destinations are deliberately not request-controlled. Only the inspected
    # simulator pod address is accepted, never a URL, hostname, or arbitrary port.
    upstream = str(ipaddress.IPv4Address(config["simulator_pod_ip"]))
    routes = {}
    identities = set()
    for device in config["model"]["devices"]:
        address = str(ipaddress.IPv4Address(device["bmc_address"]))
        if ipaddress.IPv4Address(address) not in ipaddress.IPv4Network("198.19.0.0/16"):
            raise ValueError("BMC outside dedicated virtual range")
        port = device["redfish_port"]
        if type(port) is not int or not 1 <= port < 65535:
            raise ValueError("invalid native Redfish port")
        if address in routes or device["label"] in identities:
            raise ValueError("duplicate dataset route")
        identities.add(device["label"])
        routes[address] = dict(device, upstream=upstream)
    if config["model"]["version"] != "dante-tray-host-v1":
        raise ValueError("unsupported identity model")
    for device in config.get("preserved", []):
        address = str(ipaddress.IPv4Address(device["bmc_address"]))
        if (address in routes or device.get("role") != "passthrough"
                or not re.fullmatch(r"[a-z0-9-]+\.[a-z0-9-]+\.svc\.cluster\.local", device["upstream"])
                or type(device["redfish_port"]) is not int or not 1 <= device["redfish_port"] < 65535):
            raise ValueError("invalid verified existing simulator route")
        routes[address] = device
    return routes


def collection(path, name, members):
    return {"@odata.id": path, "@odata.type": "#EthernetInterfaceCollection.EthernetInterfaceCollection",
            "Name": name, "Members": members, "Members@odata.count": len(members)}


def native_path(device, path):
    if device["role"] == "switch":
        prefix = "/redfish/v1/Chassis/MGX_NVSwitch_0"
        if path == prefix or path.startswith(prefix + "/"):
            return path.replace(prefix, "/redfish/v1/Chassis/GBNvlinkSwitch_0", 1)
    return path


def switch_links(value):
    if isinstance(value, list):
        return [switch_links(item) for item in value]
    if isinstance(value, dict):
        return {key: (item.replace("/redfish/v1/Chassis/GBNvlinkSwitch_0",
                                   "/redfish/v1/Chassis/MGX_NVSwitch_0", 1)
                      if key == "@odata.id" and isinstance(item, str)
                      else switch_links(item)) for key, item in value.items()}
    return value


def project(device, path, document):
    """Read-only identity projection; never manufacture a lifecycle transition."""
    result = dict(document)
    if device["role"] == "passthrough":
        return result
    original_path = native_path(device, path)
    chassis = {"switch": "/redfish/v1/Chassis/GBNvlinkSwitch_0",
               "power_shelf": "/redfish/v1/Chassis/PowerShelf_0"}.get(device["role"])
    if chassis and original_path == chassis:
        result["Oem"] = dict(result.get("Oem") or {})
        result["Oem"]["DANTE"] = {"SourceChassisID": document.get("Id"),
                                     "SourceSerialNumber": document.get("SerialNumber"),
                                     "IdentityProjection": "dante-tray-host-v1"}
        result["SerialNumber"] = device["expected_serial"]
        if device["role"] == "switch":
            result["Id"] = "MGX_NVSwitch_0"
    if device["role"] == "switch":
        result = switch_links(result)
    if path == "/redfish/v1":
        if result.get("Vendor", "").lower() == "ami":
            result["Vendor"] = "AMI"
        # Native tray fixtures currently expose a placeholder Product. NICo's
        # NVIDIA fallback selects the BlueField driver (and requests Card1).
        # Select the actual fixture family, not a different vendor's driver.
        if (device.get("type") == "vera-rubin-compute-tray"
                and device["role"] == "host" and result.get("Vendor") == "NVIDIA"):
            result["Oem"] = dict(result.get("Oem") or {})
            result["Oem"]["DANTE"] = {"SourceProduct": document.get("Product"),
                                       "EquipmentType": device["type"],
                                       "IdentityProjection": "dante-tray-host-v1"}
            result["Product"] = "VR NVL72"
    if path == "/redfish/v1/Managers/bmc":
        result["DateTime"] = datetime.datetime.now(datetime.timezone.utc).isoformat()
        result["DateTimeLocalOffset"] = "+00:00"
    if path == "/redfish/v1/Managers/bmc/EthernetInterfaces/eth0":
        result.update(MACAddress=device["bmc_mac"], PermanentMACAddress=device["bmc_mac"],
                      DHCPv4={"DHCPEnabled": False},
                      IPv4Addresses=[{"Address": device["bmc_address"], "SubnetMask": "255.255.0.0",
                                      "AddressOrigin": "Static", "Gateway": "0.0.0.0"}])
        if "IPv4StaticAddresses" in result:
            result["IPv4StaticAddresses"] = list(result["IPv4Addresses"])
    system = device.get("source_system", {}).get("uri")
    if device["role"] == "host" and path == system:
        result.update(UUID=device["system_uuid"], SerialNumber=device["expected_serial"],
                      EthernetInterfaces={"@odata.id": system + "/EthernetInterfaces"})
        result["Oem"] = dict(result.get("Oem") or {})
        result["Oem"]["DANTE"] = {"Model": "one-compute-tray-per-lab-host-v1",
                                   "SourceSystem": device["source_system"]}
        if device.get("type") == "vera-rubin-compute-tray":
            result["Boot"] = dict(result.get("Boot") or {})
            result["Boot"].setdefault("BootOrder", ["DANTEHostHTTP"])
            result["Boot"]["BootOptions"] = {"@odata.id": system + "/BootOptions"}
    return result


def project_vr_bios(document, pending):
    """Explicit lab BIOS overlay backed by native accepted pending settings.

    The native profile records PATCHes but does not apply pending attributes,
    even on reset. Never supply desired defaults or mask a native read failure.
    This is BIOS emulation, not evidence of a physical reboot or attestation.
    """
    attributes = pending.get("Attributes")
    if not isinstance(attributes, dict):
        raise ValueError("native pending BIOS attributes unavailable")
    overlay = {key: value for key, value in attributes.items() if key in VR_BIOS_TYPES}
    if any(type(value) is not VR_BIOS_TYPES[key] for key, value in overlay.items()):
        raise ValueError("invalid native pending BIOS attribute type")
    result = dict(document)
    result["Attributes"] = dict(document.get("Attributes") or {}, **overlay)
    result["Oem"] = dict(result.get("Oem") or {})
    result["Oem"]["DANTE"] = {"BiosEmulation": "native-pending-overlay-v1",
                               "NativePendingAttributes": overlay,
                               "PhysicalRebootVerified": False}
    return result


def synthetic_interface(device, path):
    system = device.get("source_system", {}).get("uri")
    if device["role"] != "host" or not system:
        return None
    if device.get("type") == "vera-rubin-compute-tray":
        options = system + "/BootOptions"
        option = options + "/DANTEHostHTTP"
        if path == options:
            return {"@odata.id": path, "@odata.type": "#BootOptionCollection.BootOptionCollection",
                    "Name": "DANTE modeled host boot options", "Members": [synthetic_interface(device, option)],
                    "Members@odata.count": 1}
        if path == option:
            mac = device["host_mac"].replace(":", "").upper()
            return {"@odata.id": path, "@odata.type": "#BootOption.v1_0_4.BootOption",
                    "Id": "DANTEHostHTTP", "Name": "DANTE modeled HTTP boot",
                    "BootOptionReference": "DANTEHostHTTP", "BootOptionEnabled": True,
                    "Alias": "UefiHttp", "DisplayName": "UEFI HTTPv4 (MAC:" + mac + ")",
                    "UefiDevicePath": "MAC(" + mac.replace(":", "") + ",0x1)/IPv4(0.0.0.0)/Uri()",
                    "Oem": {"DANTE": {"Simulated": True, "NativePXEVerified": False}}}
    interfaces = system + "/EthernetInterfaces"
    interface = interfaces + "/DANTEHost0"
    if path == interfaces:
        return collection(path, "DANTE modeled host interface", [{"@odata.id": interface}])
    if path == interface:
        return {"@odata.id": path, "@odata.type": "#EthernetInterface.v1_6_2.EthernetInterface",
                "Id": "DANTEHost0", "Name": "DANTE modeled host interface",
                "EthernetInterfaceType": "Physical", "InterfaceEnabled": True,
                "MACAddress": device["host_mac"], "PermanentMACAddress": device["host_mac"],
                "Oem": {"DANTE": {"Simulated": True, "NativeLeaseVerified": False}}}
    return None


def expand_members(device, document, read):
    """Implement one-level Redfish expansion using actual member GETs."""
    members = document.get("Members")
    if not isinstance(members, list) or len(members) > 128:
        raise ValueError("unsupported native collection expansion")
    result = dict(document)
    expanded = []
    for member in members:
        uri = member.get("@odata.id", "")
        parsed = urlsplit(uri)
        if (parsed.scheme or parsed.netloc or parsed.query or parsed.fragment
                or not uri.startswith("/redfish/v1/") or "%" in uri
                or any(p in (".", "..") for p in uri.split("/"))):
            raise ValueError("unsafe native collection member")
        expanded.append(project(device, uri.rstrip("/"), read(uri)))
    result["Members"] = expanded
    return result


class DatasetHTTPServer(ThreadingHTTPServer):
    # All dataset BMCs share this listener. The default five-entry queue drops
    # NICo's concurrent exploration connections. Do TLS work in each worker,
    # never in the single accept loop (including TCP readiness probes).
    request_queue_size = 1024
    # Keep workers alive while shutdown drains their bounded requests.
    daemon_threads = False
    draining = False

    def process_request_thread(self, request, client_address):
        try:
            request.settimeout(15)
            secured = self.tls_context.wrap_socket(request, server_side=True)
        except (OSError, ssl.SSLError):
            request.close()
            return
        super().process_request_thread(secured, client_address)


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def close_upstream(self):
        cached = getattr(self, "_upstream", None)
        self._upstream = None
        if cached is not None:
            cached[1].close()

    def finish(self):
        try:
            self.close_upstream()
        finally:
            super().finish()

    def do_GET(self):
        self.forward()

    def do_POST(self):
        self.forward()

    def do_PATCH(self):
        self.forward()

    def do_DELETE(self):
        self.forward()

    def forward(self):
        upstream = None
        keep = False
        try:
            if len(self.headers.get_all("Forwarded", [])) != 1:
                raise ValueError("ambiguous original BMC")
            address = forwarded_address(self.headers.get("Forwarded"))
            routes = load_routes(self.server.routes_file)
            device = routes.get(address)
            if device is None:
                self.send_error(404, "Unknown dataset BMC")
                return
            parsed = urlsplit(self.path)
            path = parsed.path.rstrip("/")
            if (parsed.scheme or parsed.netloc or not path.startswith("/redfish/v1")
                    or (path != "/redfish/v1" and not path.startswith("/redfish/v1/"))
                    or any(part in (".", "..") for part in path.split("/")) or "%" in path
                    or self.headers.get("Transfer-Encoding")):
                raise ValueError("unsupported Redfish request")
            length = int(self.headers.get("Content-Length", "0"))
            if not 0 <= length <= LIMIT:
                raise ValueError("request too large")
            body = self.rfile.read(length) if length else None
            headers = {name: self.headers[name] for name in
                       ("Authorization", "X-Auth-Token", "Content-Type", "If-Match") if name in self.headers}
            headers["Accept-Encoding"] = "identity"
            if device["role"] == "passthrough":
                headers["Forwarded"] = "host=" + address
            # A synthesized GET is still authenticated by the native System.
            synth = synthetic_interface(device, path) if self.command == "GET" else None
            upstream_path = device["source_system"]["uri"] if synth is not None else native_path(device, path)
            expand = (self.command == "GET" and device["role"] != "passthrough"
                      and parse_qsl(parsed.query) == [("$expand", ".")])
            if parsed.query and synth is None and not expand:
                upstream_path += "?" + parsed.query
            # At most one upstream per downstream connection, never shared
            # between clients, BMCs or authentication contexts. Only successful
            # reads retain it; mutations and failed requests are never replayed.
            key = (address, device["upstream"], device["redfish_port"],
                   headers.get("Authorization"), headers.get("X-Auth-Token"))
            cached = getattr(self, "_upstream", None)
            if self.command != "GET" or cached is None or cached[0] != key:
                self.close_upstream()
                upstream = http.client.HTTPSConnection(device["upstream"], device["redfish_port"],
                                                      timeout=15, context=ssl._create_unverified_context())
            else:
                upstream = cached[1]
            self._upstream = (key, upstream)
            upstream.request(self.command, upstream_path, body=body, headers=headers)
            response = upstream.getresponse()
            payload = response.read(LIMIT + 1)
            if len(payload) > LIMIT:
                raise ValueError("response too large")
            transformed = False
            if self.command == "GET" and response.status == 200:
                document = synth if synth is not None else project(device, path, json.loads(payload))
                def read_member(uri):
                    synthetic = synthetic_interface(device, uri)
                    if synthetic is not None:
                        return synthetic
                    upstream.request("GET", native_path(device, uri), headers=headers)
                    member_response = upstream.getresponse()
                    member_payload = member_response.read(LIMIT + 1)
                    if member_response.status != 200 or len(member_payload) > LIMIT:
                        raise ValueError("native collection member unavailable")
                    return json.loads(member_payload)
                if (device.get("type") == "vera-rubin-compute-tray" and device["role"] == "host"
                        and path == device["source_system"]["uri"] + "/Bios"):
                    document = project_vr_bios(document, read_member(path + "/Settings"))
                if expand:
                    document = expand_members(device, document, read_member)
                payload = json.dumps(document).encode()
                transformed = True
            self.send_response(response.status)
            for name in ("Content-Type", "WWW-Authenticate", "OData-Version", "X-Auth-Token", "Location"):
                if response.getheader(name):
                    self.send_header(name, response.getheader(name))
            # Native ETags do not describe projected representations.
            if not transformed and response.getheader("ETag"):
                self.send_header("ETag", response.getheader("ETag"))
            self.send_header("Content-Length", str(len(payload)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            self.wfile.write(payload)
            keep = self.command == "GET" and response.status == 200
        except (OSError, ValueError, KeyError, TypeError, http.client.HTTPException):
            self.send_error(503, "Dataset routing or native Redfish unavailable")
        finally:
            if getattr(self.server, "draining", False):
                self.close_connection = True
                keep = False
            if not keep:
                self.close_upstream()

    def log_message(self, *_):
        # Do not log auth tokens, request bodies or query-string credentials.
        pass


def serve_router(server):
    def terminate(*_):
        server.draining = True
        # shutdown must run outside the serve_forever thread.
        threading.Thread(target=server.shutdown, daemon=True).start()

    previous = signal.signal(signal.SIGTERM, terminate)
    try:
        server.serve_forever(poll_interval=0.1)
    finally:
        server.server_close()
        signal.signal(signal.SIGTERM, previous)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--routes", required=True)
    parser.add_argument("--certificate", required=True)
    parser.add_argument("--key", required=True)
    parser.add_argument("--port", type=int, default=10443)
    args = parser.parse_args()
    load_routes(args.routes)
    server = DatasetHTTPServer(("0.0.0.0", args.port), Handler)
    server.routes_file = args.routes
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.minimum_version = ssl.TLSVersion.TLSv1_2
    context.load_cert_chain(args.certificate, args.key)
    server.tls_context = context
    serve_router(server)
