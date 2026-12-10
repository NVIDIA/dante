#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Redfish identity adapter for the dsx-site-stratum rack.

InfraSim derives every Redfish serial as INFRASIM-CHS|SYS-<label>-<resource>-<hash> (STRATUMSIM- before the rename;
over 32 characters, and only GB200 compute and DPU profiles accept authored serials), but site inventories and NICo
key devices by serials of at most 32 characters. This proxy terminates TLS for each device's Redfish address
(iptables REDIRECTs <device-ip>:443 here), forwards the request unchanged to that device's InfraSim listener, and
rewrites each generated serial in the response to a stable short serial: SIM-<16 hex of sha256(serial)>. It also
adds the current DateTime to Manager resources that lack one (the Vera Rubin power shelf's BMC), as NICo checks BMC
time before ingesting a device.

InfraSim serves the Vera Rubin power shelf's BMC (the psN-bmc interfaces) as a VR200 compute tray: its service root
names an NVIDIA VR200 NVL with Systems, and its chassis include PowerShelf_0 with manufacturer NVIDIA and the tray's
BlueField and ConnectX chassis. NICo ingests a power shelf only from a Lite-On BMC: no Systems, a PowerShelf_0 chassis
from LITE-ON TECHNOLOGY CORP. and Lite-On power supplies, whose PowerState is a boolean. For these BMCs the proxy
answers /redfish/v1/Systems with 404, drops Systems, Vendor and Product from the service root, lists PowerShelf_0 as
the only chassis, reports it from Lite-On and reports each power supply's PowerState as a boolean.

Remove each part once InfraSim serves it.

Usage: redfish-identity-proxy.py LISTEN_PORT IFACES_FILE IP_DIR CERT KEY"""
import datetime, hashlib, http.client, json, http.server, re, socket, socketserver, ssl, sys
ifaces = ipdir = None
SERIAL = re.compile(rb"(?:STRATUMSIM|INFRASIM)-(?:CHS|SYS)-[A-Z0-9-]+")
short = lambda m: b"SIM-" + hashlib.sha256(m.group(0)).hexdigest()[:16].upper().encode()
SYSTEMS = re.compile(r"/redfish/v1/Systems(?:[/?#]|$)")
LITE_ON = "LITE-ON TECHNOLOGY CORP."

def routes():
    """Each device address's InfraSim port, and whether the device is a power shelf (psN-bmc)."""
    r = {}
    with open(ifaces) as f:
        lines = f.readlines()
    for line in lines:
        name, _mac, _label, *ports = line.split()
        try:
            with open(f"{ipdir}/{name}.ip") as f:
                ip = f.read().strip()
        except OSError:
            continue  # the interface has no address yet
        for p in ports:
            if p.startswith("443:"): r[ip] = (int(p.split(":")[1]), name.startswith("ps"))
    return r

def as_lite_on(doc):
    """Rewrites one Redfish resource of a power shelf BMC in place; members a collection inlines ($expand) too."""
    kind = str(doc.get("@odata.type", ""))
    if kind.startswith("#ServiceRoot."):
        for key in ("Systems", "Vendor", "Product"):
            doc.pop(key, None)
    elif kind.startswith("#ChassisCollection."):
        members = [m for m in doc.get("Members") or []
                   if isinstance(m, dict) and str(m.get("@odata.id", "")).rstrip("/").endswith("/PowerShelf_0")]
        doc["Members"], doc["Members@odata.count"] = members, len(members)
    elif kind.startswith("#Chassis.") and doc.get("Id") == "PowerShelf_0":
        doc["Manufacturer"] = LITE_ON
    elif kind.startswith("#PowerSupply.") and not isinstance(doc.get("PowerState"), bool):
        state = doc.get("PowerState")
        doc["PowerState"] = state in ("On", "PoweringOn") if isinstance(state, str) else \
            (doc.get("Status") or {}).get("State", "Enabled") == "Enabled"
    for member in doc.get("Members") or []:
        if isinstance(member, dict) and "@odata.type" in member:
            as_lite_on(member)

def lite_on_shelf(data):
    """A power shelf BMC's Redfish body as a Lite-On shelf's BMC reports it; other bodies unchanged."""
    try:
        doc = json.loads(data)
    except ValueError:
        return data
    if not isinstance(doc, dict):
        return data
    before = json.dumps(doc, sort_keys=True)
    as_lite_on(doc)
    return data if json.dumps(doc, sort_keys=True) == before else json.dumps(doc).encode()

class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, *a): pass
    def _proxy(self):
        raw = self.connection.getsockopt(socket.SOL_IP, 80, 16)  # SO_ORIGINAL_DST
        dst = socket.inet_ntoa(raw[4:8])
        route = routes().get(dst)
        if route is None:
            self.send_error(502, "unknown device"); return
        port, shelf = route
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if shelf and SYSTEMS.match(self.path):
            missing = json.dumps({"error": {"code": "Base.1.0.ResourceMissingAtURI",
                                            "message": f"{self.path} does not exist on a power shelf"}}).encode()
            self.send_response(404); self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(missing))); self.end_headers()
            if self.command != "HEAD": self.wfile.write(missing)
            return
        up = http.client.HTTPSConnection("127.0.0.1", port, context=ssl._create_unverified_context(), timeout=60)
        hdrs = {k: v for k, v in self.headers.items() if k.lower() not in ("host", "connection", "content-length")}
        hdrs["Host"] = self.headers.get("Host") or dst
        up.request(self.command, self.path, body=body or None, headers=hdrs)
        resp = up.getresponse(); data = SERIAL.sub(short, resp.read())
        if self.command == "GET" and b"#Manager." in data and b'"DateTime"' not in data:
            try:
                doc = json.loads(data)
                if str(doc.get("@odata.type", "")).startswith("#Manager."):
                    doc["DateTime"] = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S+00:00")
                    doc["DateTimeLocalOffset"] = "+00:00"
                    data = json.dumps(doc).encode()
            except ValueError as e:
                print(f"redfish-identity-proxy: {self.path}: Manager body is not JSON, forwarding unchanged: {e}",
                      file=sys.stderr)
        if shelf and self.command == "GET" and resp.status == 200:
            data = lite_on_shelf(data)
        self.send_response(resp.status, resp.reason)
        for k, v in resp.getheaders():
            if k.lower() not in ("content-length", "transfer-encoding", "connection"): self.send_header(k, v)
        self.send_header("Content-Length", str(len(data))); self.end_headers()
        if self.command != "HEAD": self.wfile.write(data)
        up.close()
    do_GET = do_POST = do_PATCH = do_PUT = do_DELETE = do_HEAD = _proxy

class Server(socketserver.ThreadingMixIn, http.server.HTTPServer):
    daemon_threads = True; allow_reuse_address = True
def main():
    global ifaces, ipdir
    listen, ifaces, ipdir, cert, key = int(sys.argv[1]), sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5]
    srv = Server(("0.0.0.0", listen), Handler)
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); ctx.load_cert_chain(cert, key)
    srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
    srv.serve_forever()

if __name__ == "__main__":
    main()
