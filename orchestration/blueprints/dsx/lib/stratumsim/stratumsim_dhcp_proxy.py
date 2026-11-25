# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Pod-local DHCP wire compatibility, exclusively for DANTE's simulated MAC.

NICo remains the DHCP authority. Only its known uint32 PXE discovery-control
encoding is narrowed to uint8, with PXE_END appended. Leases are never invented.
"""
import argparse
import ipaddress
import selectors
import socket
import time

MAC = bytes.fromhex("020000002001")
COOKIE = bytes.fromhex("63825363")


def validate(packet, operation, gateway, allowed_macs=None):
    allowed_macs = {MAC} if allowed_macs is None else allowed_macs
    if (len(packet) < 240 or packet[:3] != bytes([operation, 1, 6])
            or packet[28:34] not in allowed_macs or packet[236:240] != COOKIE
            or packet[24:28] != socket.inet_aton(gateway)):
        raise ValueError("unexpected DHCP identity or relay")


def normalize_reply(packet):
    output = bytearray(packet[:240])
    cursor = 240
    while cursor < len(packet):
        code = packet[cursor]
        cursor += 1
        if code == 255:
            output.extend(packet[cursor - 1:])
            return bytes(output).ljust(300, b"\x00")
        if code == 0:
            output.append(0)
            continue
        if cursor >= len(packet):
            raise ValueError("missing DHCP option length")
        length = packet[cursor]
        cursor += 1
        data = packet[cursor:cursor + length]
        if len(data) != length:
            raise ValueError("truncated DHCP option")
        cursor += length
        # Exact NICo hook encoding only; do not reinterpret arbitrary vendors.
        if code == 43 and data in (b"\x06\x04\x00\x00\x00\x08", b"\x06\x04\x00\x00\x00\x08\xff"):
            data = b"\x06\x01\x08\xff"
        output.extend(bytes([code, len(data)]) + data)
    raise ValueError("missing DHCP END")


def transaction_key(packet):
    return packet[4:8], packet[28:34]


def serve(server, gateway, relay, macs=None):
    allowed_macs = {bytes.fromhex(mac.replace(":", "")) for mac in macs} if macs else {MAC}
    if any(len(mac) != 6 or mac[0] & 1 for mac in allowed_macs):
        raise ValueError("invalid DHCP host MAC allowlist")
    for address in (server, gateway, relay):
        ipaddress.IPv4Address(address)
    if gateway == relay:
        raise ValueError("adapter and native relay addresses must differ")
    native = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    native.bind(("127.0.0.1", 1067))
    upstream = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    # Native StratumSIM owns the pod-local AnyIP route. No host sysctls,
    # firewall changes, interface addresses, or broadcast sockets are used.
    upstream.setsockopt(socket.SOL_IP, 15, 1)  # Linux IP_FREEBIND
    upstream.bind((relay, 67))
    selector = selectors.DefaultSelector()
    selector.register(native, selectors.EVENT_READ)
    selector.register(upstream, selectors.EVENT_READ)
    transactions = {}
    while True:
        for event, _ in selector.select(timeout=1):
            sock = event.fileobj
            packet, peer = sock.recvfrom(65535)
            now = time.monotonic()
            transactions = {key: expiry for key, expiry in transactions.items() if expiry > now}
            try:
                if sock is native:
                    if peer != (gateway, 67):
                        continue
                    validate(packet, 1, gateway, allowed_macs)
                    transactions[transaction_key(packet)] = now + 30
                    packet = packet[:24] + socket.inet_aton(relay) + packet[28:]
                    upstream.sendto(packet, (server, 67))
                else:
                    if peer != (server, 67) or transaction_key(packet) not in transactions:
                        continue
                    validate(packet, 2, relay, allowed_macs)
                    packet = normalize_reply(packet)
                    packet = packet[:24] + socket.inet_aton(gateway) + packet[28:]
                    native.sendto(packet, (gateway, 67))
            except (ValueError, OSError) as error:
                # Never log raw packets, MACs, credentials, or server payloads.
                print("DHCP adapter rejected exchange: " + type(error).__name__, flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--server", required=True)
    parser.add_argument("--gateway", required=True)
    parser.add_argument("--relay", required=True)
    parser.add_argument("--mac", action="append", help="Exact modeled host MAC; repeat for dataset hosts")
    args = parser.parse_args()
    serve(args.server, args.gateway, args.relay, args.mac)
