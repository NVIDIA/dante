# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Acquire an actual NICo lease inside the owned simulator pod; no host changes."""
import ipaddress
import contextlib
import json
import secrets
import socket
import struct
import sys
import time
import uuid
import concurrent.futures
import queue
import threading

COOKIE = bytes.fromhex("63825363")


def options(packet):
    if len(packet) < 240 or packet[236:240] != COOKIE:
        raise ValueError("invalid DHCP packet")
    found, cursor = {}, 240
    while cursor < len(packet):
        code = packet[cursor]
        cursor += 1
        if code == 255:
            return found
        if code == 0:
            continue
        if cursor >= len(packet):
            break
        size = packet[cursor]
        cursor += 1
        data = packet[cursor:cursor + size]
        if len(data) != size or code in found:
            raise ValueError("invalid or duplicate DHCP option")
        found[code] = data
        cursor += size
    raise ValueError("missing DHCP end")


def ack_lease(packet, xid, mac, relay, server, cidr):
    fields = options(packet)
    network = ipaddress.ip_network(cidr)
    if (packet[:3] != bytes([2, 1, 6]) or packet[4:8] != xid
            or packet[28:34] != mac or packet[24:28] != socket.inet_aton(relay)
            or fields.get(53) != b"\x05" or fields.get(54) != server):
        raise ValueError("DHCP ACK identity mismatch")
    address = ipaddress.ip_address(packet[16:20])
    mask = fields.get(1)
    duration = fields.get(51)
    if (mask != network.netmask.packed or len(duration or b"") != 4
            or address not in network or address <= network[4] or address == network.broadcast_address):
        raise ValueError("DHCP ACK address, mask or duration mismatch")
    seconds = struct.unpack("!I", duration)[0]
    if seconds <= 5 or seconds == 0xffffffff:
        raise ValueError("DHCP ACK must have a finite usable lease")
    gateway = fields.get(3, b"")[:4]
    if gateway != network[1].packed:
        raise ValueError("DHCP ACK gateway mismatch")
    return {"address": str(address), "prefix": network.prefixlen,
            "gateway": str(network[1]), "lease_seconds": seconds - 5}


def acquire(config, shared_socket=None):
    network = ipaddress.ip_network(config["cidr"])
    relay = str(network[3])  # reserved by the DANTE-created NICo network
    server = config["server"]
    ipaddress.IPv4Address(server)
    mac = bytes.fromhex(config["mac"].replace(":", ""))
    if len(mac) != 6 or mac[0] != 2:
        raise ValueError("requires an exact modeled host MAC")
    xid = secrets.token_bytes(4)
    header = bytearray(240)
    header[:4] = bytes([1, 1, 6, 1])
    header[4:8], header[24:28], header[28:34], header[236:240] = xid, socket.inet_aton(relay), mac, COOKIE
    def opt(code, data):
        return bytes([code, len(data)]) + data
    common = (opt(61, b"\x01" + mac) + opt(60, b"HTTPClient:Arch:00019:UNDI:003001")
              + opt(93, b"\x00\x13") + opt(94, b"\x01\x03\x01")
              + opt(97, b"\x00" + uuid.UUID(config["uuid"]).bytes)
              + opt(55, bytes([1, 3, 6, 51, 54, 66, 67])))
    with (socket.socket(socket.AF_INET, socket.SOCK_DGRAM) if shared_socket is None
          else contextlib.nullcontext(shared_socket)) as sock:
        if shared_socket is None:
            sock.setsockopt(socket.SOL_IP, 15, 1)  # IP_FREEBIND; native AnyIP route is pod-local
            sock.bind((relay, 67))
        sock.settimeout(4)
        def exchange(kind, extra, wanted):
            packet = (bytes(header) + opt(53, bytes([kind])) + common + extra + b"\xff").ljust(300, b"\x00")
            for _ in range(3):
                sock.sendto(packet, (server, 67))
                try:
                    reply, peer = sock.recvfrom(65535)
                except socket.timeout:
                    continue
                if (peer != (server, 67) or reply[:3] != bytes([2, 1, 6])
                        or reply[4:8] != xid or reply[28:34] != mac
                        or reply[24:28] != socket.inet_aton(relay)):
                    raise ValueError("DHCP response source or identity mismatch")
                if options(reply).get(53) != bytes([wanted]):
                    raise ValueError("DHCP server rejected exchange")
                return reply
            raise TimeoutError("NICo DHCP response timed out")
        offer = exchange(1, b"", 2)
        server_id = options(offer).get(54)
        # NICo advertises its service identity, which need not equal its pod IP.
        # The UDP source is checked above; the ACK must repeat this exact ID.
        if len(server_id or b"") != 4 or ipaddress.ip_address(server_id).is_unspecified:
            raise ValueError("invalid NICo DHCP server identifier")
        ack = exchange(3, opt(50, offer[16:20]) + opt(54, server_id), 5)
        lease = ack_lease(ack, xid, mac, relay, server_id, config["cidr"])
        if ack[16:20] != offer[16:20]:
            raise ValueError("DHCP ACK differs from offer")
        return lease


def acquire_parallel(config, sock, workers):
    """Multiplex independent exchanges by XID on one owned relay socket.

    Each worker retains acquire's full peer/MAC/relay/server/ACK validation.
    Multiple recvfrom callers or SO_REUSEPORT would misdeliver replies, so a
    single receiver dispatches packets to bounded transaction-local queues.
    """
    lock, stopped = threading.Lock(), threading.Event()
    routes, failures = {}, []
    sock.settimeout(0.1)

    class ExchangeSocket:
        def __init__(self):
            self.xid, self.timeout = None, 4
            self.inbox = queue.Queue(maxsize=8)

        def settimeout(self, timeout):
            self.timeout = timeout

        def sendto(self, packet, peer):
            xid = packet[4:8]
            with lock:
                if failures:
                    raise failures[0]
                if stopped.is_set():
                    raise RuntimeError("DHCP batch canceled")
                if self.xid is None:
                    if xid in routes:
                        raise ValueError("duplicate DHCP transaction ID")
                    self.xid = xid
                    routes[xid] = self.inbox
                elif self.xid != xid:
                    raise ValueError("DHCP transaction identity changed")
            return sock.sendto(packet, peer)

        def recvfrom(self, _size):
            deadline = time.monotonic() + self.timeout
            while not stopped.is_set():
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise socket.timeout()
                try:
                    return self.inbox.get(timeout=min(remaining, 0.1))
                except queue.Empty:
                    continue
            with lock:
                if failures:
                    raise failures[0]
            raise RuntimeError("DHCP batch canceled")

        def close(self):
            with lock:
                if self.xid is not None:
                    routes.pop(self.xid, None)

    def receive():
        while not stopped.is_set():
            try:
                packet, peer = sock.recvfrom(65535)
                with lock:
                    inbox = routes.get(packet[4:8])
                # Late replies for completed transactions cannot satisfy any
                # active exchange. Unknown XIDs never produce accepted leases.
                if inbox is not None:
                    inbox.put_nowait((packet, peer))
            except socket.timeout:
                continue
            except Exception as error:
                with lock:
                    failures.append(error)
                stopped.set()

    def run(host):
        channel = ExchangeSocket()
        try:
            lease = acquire(dict(config, **host), channel)
            return lease, time.monotonic()
        except Exception as error:
            with lock:
                if not failures:
                    failures.append(error)
            stopped.set()
            raise
        finally:
            channel.close()

    receiver = threading.Thread(target=receive)
    receiver.start()
    try:
        with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
            return list(pool.map(run, config["hosts"]))
    finally:
        stopped.set()
        receiver.join()


def acquire_batch(config):
    hosts = config["hosts"]
    if not hosts or len(hosts) > 64 or len({h["mac"].lower() for h in hosts}) != len(hosts):
        raise ValueError("requires 1 to 64 distinct modeled hosts")
    workers = config.get("workers", 1)
    if type(workers) is not int or not 1 <= workers <= 16:
        raise ValueError("requires 1 to 16 DHCP workers")
    # Validate every identity before the first packet. One socket remains bound
    # for this bounded batch. The standard profile retains serial exchanges.
    for host in hosts:
        mac = bytes.fromhex(host["mac"].replace(":", ""))
        if len(mac) != 6 or mac[0] != 2 or uuid.UUID(host["uuid"]).int == 0:
            raise ValueError("invalid modeled host identity")
    leases = []
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.setsockopt(socket.SOL_IP, 15, 1)
        sock.bind((str(ipaddress.ip_network(config["cidr"])[3]), 67))
        if workers > 1:
            leases = acquire_parallel(config, sock, workers)
        else:
            for host in hosts:
                lease = acquire(dict(config, **host), sock)
                leases.append((lease, time.monotonic()))
    result = []
    for host, (lease, acquired) in zip(hosts, leases):
        lease["lease_seconds"] -= int(time.monotonic() - acquired) + 1
        if lease["lease_seconds"] <= 10:
            raise ValueError("DHCP lease expired during batch acquisition")
        result.append(dict(lease, mac=host["mac"]))
    return result


if __name__ == "__main__":
    config = json.loads(sys.argv[1])
    print(json.dumps(acquire_batch(config) if "hosts" in config else acquire(config)))
