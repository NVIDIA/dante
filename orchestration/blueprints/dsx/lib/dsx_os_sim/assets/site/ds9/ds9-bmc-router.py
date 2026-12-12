#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""DS9 BMC router: the DS9 racks' Redfish and NVOS endpoints without one network address per device.

A port of DANTE's InfraSim dataset router (src/dante/pkg/dsx/stratumsim/stratumsim_dataset_router.py) and of the
pod-local network bridge of its NICo factory (src/dante/pkg/dsx/nico_factory/assets/network_bridge.py). InfraSim
serves every DS9 device on its own port of one upstream address (10.48.0.2 in the simulator's netns ds9); the
expected records keep each device's fixed ds9-oob address, which no interface holds.

Two places run it:
  router   (Deployment ds9-bmc/ds9-bmc-router, Service :443): NICo's Redfish client, pointed here by the dynamic
           config BMC_PROXY, sends each request with "Forwarded: host=<BMC address>". A DS9 BMC goes to its
           InfraSim port; any other BMC (the simulator's VM, rack and DPU BMCs) passes through unchanged to
           <address>:443, as BMC_PROXY sends every BMC here.
  sidecar  (--sidecar; the simulator's bridge in netns ds9, where every DS9 address is local: ip route add local A dev lo,
           and the host routes them all via the upstream): what connects to the addresses directly (RMS). A connection's
           local destination selects the device: NVOS ports (443, 22, 9370, 9339 on a switch's NVOS address) are relayed
           as TCP; a BMC's :443 is served like the router. DANTE's factory puts this bridge in the RMS pod; here RMS is
           an Argo CD application, so the simulator carries it.

The Redfish responses of DS9 devices get the identity fixes of the earlier per-address proxy (NICo requires them):
InfraSim's generated serials (over 32 characters) become SIM-<16 hex of sha256(serial)>, a Manager without
DateTime gets the current time, and the BMC firmware item (*FW_BMC_0) is described as "BMC image".

Usage: ds9-bmc-router.py --routes ROUTES_JSON --certificate CERT --key KEY [--port 10443 | --sidecar]
ROUTES_JSON: {"upstream": IP, "bmcs": {address: port}, "relays": {address: {"443": port, "22": port, ...}}}
DS9_ROUTER_WORKERS (default 1): processes pre-forked on the listening sockets (one Python process is GIL-bound)."""
import pathlib
import sys
import argparse, datetime, hashlib, http.client, ipaddress, json, os, re, select, socket, socketserver, ssl, \
    threading
from http.server import BaseHTTPRequestHandler, HTTPServer

SERIAL = re.compile(rb"(?:STRATUMSIM|INFRASIM)-(?:CHS|SYS)-[A-Z0-9-]+")
FORWARDED = re.compile(r'\s*(?:for=[^;,]*;\s*)?host="?([0-9.]+)(?::[0-9]+)?"?\s*', re.I)
HOP = {"host", "connection", "content-length", "transfer-encoding", "keep-alive", "forwarded", "proxy-connection",
       "upgrade", "te", "trailer"}
ROUTES = {}
UPSTREAM = threading.local()
UPSTREAM_TLS = ssl._create_unverified_context()


def short(m):
    return b"SIM-" + hashlib.sha256(m.group(0)).hexdigest()[:16].upper().encode()


def load_routes(filename):
    config = json.loads(pathlib.Path(filename).read_text())
    upstream = str(ipaddress.IPv4Address(config["upstream"]))
    bmcs = {str(ipaddress.IPv4Address(a)): int(p) for a, p in config["bmcs"].items()}
    relays = {str(ipaddress.IPv4Address(a)): {int(k): int(v) for k, v in ports.items()}
              for a, ports in config.get("relays", {}).items()}
    if set(bmcs) & set(relays):
        raise ValueError("an address is both a BMC and an NVOS relay")
    return {"upstream": upstream, "bmcs": bmcs, "relays": relays}


def fix(data):
    """The DS9 identity fixes (see the module docstring)."""
    data = SERIAL.sub(short, data)
    if b"#Manager." in data and b'"DateTime"' not in data:
        try:
            doc = json.loads(data)
            if str(doc.get("@odata.type", "")).startswith("#Manager."):
                doc["DateTime"] = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S+00:00")
                doc["DateTimeLocalOffset"] = "+00:00"
                data = json.dumps(doc).encode()
        except ValueError:
            pass  # not JSON after all: forward the body unchanged
    if b"FW_BMC_0" in data:
        # OpenBMC (bmcweb) describes the BMC firmware item as "BMC image"; InfraSim leaves Description empty, and
        # NICo Flow reads a tray's firmware version only from an item with that description (or ID BMC/FW_BMC_0).
        try:
            doc = json.loads(data)

            def describe(o):
                if isinstance(o, dict):
                    if str(o.get("@odata.type", "")).startswith("#SoftwareInventory.") and \
                            str(o.get("Id", "")).endswith("FW_BMC_0") and not o.get("Description"):
                        o["Description"] = "BMC image"
                    for v in o.values():
                        describe(v)
                elif isinstance(o, list):
                    for v in o:
                        describe(v)
            describe(doc)
            data = json.dumps(doc).encode()
        except ValueError:
            pass  # not JSON after all: forward the body unchanged
    return data


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass  # no tokens, bodies or credentials in logs

    def target(self):
        values = self.headers.get_all("Forwarded") or []
        if len(values) > 1:
            raise ValueError("ambiguous original BMC")
        if values:
            match = FORWARDED.fullmatch(values[0])
            if not match:
                raise ValueError("unsupported Forwarded header")
            return str(ipaddress.IPv4Address(match[1]))
        # Sidecar: the connection's local destination is the device (its address is local in this pod).
        address = self.connection.getsockname()[0]
        if address not in ROUTES["bmcs"]:
            raise ValueError("no Forwarded header and no DS9 BMC at the local address")
        return address

    def forward(self):
        try:
            address = self.target()
        except ValueError as e:
            self.send_error(400, str(e))
            return
        if self.headers.get("Transfer-Encoding"):
            self.send_error(411, "Content-Length required")
            return
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0)) or None
        headers = {k: v for k, v in self.headers.items() if k.lower() not in HOP}
        headers["Host"] = address
        port = ROUTES["bmcs"].get(address)
        if port is None and (address in ROUTES["relays"] or self.server.sidecar):
            self.send_error(404, "not a DS9 BMC")
            return
        host = ROUTES["upstream"] if port is not None else address
        port = port if port is not None else 443
        # One kept-alive upstream connection per thread and destination (a TLS handshake per request was most of the
        # earlier proxy's CPU). A connection the upstream closed gets one fresh retry; only for reads.
        pool = UPSTREAM.__dict__.setdefault("pool", {})
        for attempt in (0, 1):
            up = pool.get((host, port))
            if up is None:
                up = pool[(host, port)] = http.client.HTTPSConnection(host, port, context=UPSTREAM_TLS, timeout=120)
            try:
                up.request(self.command, self.path, body=body, headers=headers)
                resp = up.getresponse()
                data = resp.read()
                break
            except (http.client.HTTPException, OSError) as e:
                up.close()
                pool.pop((host, port), None)
                if attempt or self.command not in ("GET", "HEAD"):
                    self.send_error(503, "BMC unavailable: %s" % type(e).__name__)
                    return
        if host == ROUTES["upstream"] and self.command == "GET":
            data = fix(data)
        self.send_response(resp.status, resp.reason)
        for k, v in resp.getheaders():
            if k.lower() not in HOP and not (k.lower() == "etag" and host == ROUTES["upstream"]):
                self.send_header(k, v)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    do_GET = do_POST = do_PATCH = do_PUT = do_DELETE = do_HEAD = forward


def relay(downstream, upstream_port):
    """TCP relay to the upstream's port (NVOS SSH, NVUE, NMX-C, gNMI)."""
    try:
        up = socket.create_connection((ROUTES["upstream"], upstream_port), timeout=10)
    except OSError:
        downstream.close()
        return
    up.settimeout(None)
    downstream.settimeout(None)
    socks = [downstream, up]
    try:
        while True:
            readable, _, _ = select.select(socks, [], [], 900)
            if not readable:
                break
            for s in readable:
                data = s.recv(65536)
                if not data:
                    return
                (up if s is downstream else downstream).sendall(data)
    except OSError as e:
        print("ds9-bmc-router: relay to port %d closed: %s" % (upstream_port, e), file=sys.stderr)
    finally:
        up.close()
        downstream.close()


class Server(socketserver.ThreadingMixIn, HTTPServer):
    # TLS handshakes run in each connection's thread, never in accept; a deep backlog (DANTE's queue of 1024).
    daemon_threads = True
    allow_reuse_address = True
    request_queue_size = 1024
    sidecar = False
    tls = None
    # At most MAX_CONNECTIONS connections per worker, so a busy worker stops accepting and the shared queue's other
    # workers take the load (Linux wakes the busiest acceptors first).
    MAX_CONNECTIONS = 512
    slots = threading.BoundedSemaphore(MAX_CONNECTIONS)

    def get_request(self):
        self.slots.acquire()
        try:
            return super().get_request()  # non-blocking listener: another worker may have taken the connection
        except OSError:
            self.slots.release()
            raise

    def shutdown_request(self, request):
        try:
            super().shutdown_request(request)
        finally:
            self.slots.release()

    def finish_request(self, request, client_address):
        address, port = request.getsockname()[:2]
        relayed = ROUTES["relays"].get(address, {}).get(port) if self.sidecar else None
        if relayed is not None:
            relay(request, relayed)
            return
        if self.sidecar and port != 443:
            request.close()
            return
        request.settimeout(30)  # also the idle keep-alive limit
        try:
            request = self.tls.wrap_socket(request, server_side=True)
        except (OSError, ssl.SSLError):
            request.close()
            return
        self.RequestHandlerClass(request, client_address, self)


def main():
    global ROUTES
    parser = argparse.ArgumentParser()
    parser.add_argument("--routes", required=True)
    parser.add_argument("--certificate", required=True)
    parser.add_argument("--key", required=True)
    parser.add_argument("--port", type=int, default=10443)
    parser.add_argument("--sidecar", action="store_true", help="route by local destination (the simulator's bridge)")
    args = parser.parse_args()
    ROUTES = load_routes(args.routes)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.minimum_version = ssl.TLSVersion.TLSv1_2
    context.load_cert_chain(args.certificate, args.key)
    ports = sorted({443} | {p for ports in ROUTES["relays"].values() for p in ports}) if args.sidecar else [args.port]
    servers = []
    for port in ports:
        server = Server(("0.0.0.0", port), Handler)
        server.sidecar, server.tls = args.sidecar, context
        server.socket.setblocking(False)
        servers.append(server)
    # Pre-fork on the listening sockets (one shared accept queue each).
    for _ in range(int(os.environ.get("DS9_ROUTER_WORKERS", "1")) - 1):
        if os.fork() == 0:
            break
    print("ds9-bmc-router: %d BMCs, %d NVOS relays, ports %s, pid %d" % (
        len(ROUTES["bmcs"]), len(ROUTES["relays"]), ports, os.getpid()), flush=True)
    for server in servers[1:]:
        threading.Thread(target=server.serve_forever, daemon=True).start()
    servers[0].serve_forever()


if __name__ == "__main__":
    main()
