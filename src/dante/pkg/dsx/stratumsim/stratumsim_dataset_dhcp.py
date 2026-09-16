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


def acquire_batch(config):
    hosts = config["hosts"]
    if not hosts or len(hosts) > 64 or len({h["mac"].lower() for h in hosts}) != len(hosts):
        raise ValueError("requires 1 to 64 distinct modeled hosts")
    # Validate every identity before the first packet. One socket remains bound
    # for this bounded batch; exchanges stay serialized and ACK-verified.
    for host in hosts:
        mac = bytes.fromhex(host["mac"].replace(":", ""))
        if len(mac) != 6 or mac[0] != 2 or uuid.UUID(host["uuid"]).int == 0:
            raise ValueError("invalid modeled host identity")
    leases = []
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.setsockopt(socket.SOL_IP, 15, 1)
        sock.bind((str(ipaddress.ip_network(config["cidr"])[3]), 67))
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
