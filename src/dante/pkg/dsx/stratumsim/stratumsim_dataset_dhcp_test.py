# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import socket
import struct
import queue
import threading
import unittest
from unittest import mock

import stratumsim_dataset_dhcp as dhcp


class DatasetDHCPTests(unittest.TestCase):
    def test_parallel_batches_demultiplex_out_of_order_and_validate_ack(self):
        hosts = [{"mac": "02:00:00:01:00:%02x" % i,
                  "uuid": "00000000-0000-4000-8000-%012x" % i} for i in range(1, 33)]
        config = {"cidr": "198.18.1.0/24", "server": "192.168.7.194", "hosts": hosts, "workers": 16}
        for wrong_ack in (False, "mac", "peer", "server"):
            with self.subTest(wrong_ack=wrong_ack):
                sock = mock.MagicMock()
                sock.__enter__.return_value = sock
                replies = queue.LifoQueue()
                release, lock = threading.Event(), threading.Lock()
                counts = {"active": 0, "peak": 0, "discover": 0}
                def send(request, peer):
                    fields = dhcp.options(request)
                    packet = bytearray(self.packet())
                    packet[4:8], packet[28:34] = request[4:8], request[28:34]
                    packet[19] = request[33] + 4
                    packet[242] = 2 if fields[53] == b"\x01" else 5
                    if wrong_ack == "mac" and fields[53] == b"\x03":
                        packet[28] ^= 1
                    if wrong_ack == "peer" and fields[53] == b"\x03":
                        peer = ("203.0.113.1", 67)
                    if wrong_ack == "server" and fields[53] == b"\x03":
                        packet[248] ^= 1
                    if fields[53] == b"\x01":
                        with lock:
                            counts["active"] += 1
                            counts["discover"] += 1
                            counts["peak"] = max(counts["peak"], counts["active"])
                            if counts["discover"] == 16:
                                release.set()
                    replies.put((bytes(packet), peer))
                def receive(_size):
                    if not release.wait(0.01):
                        raise socket.timeout()
                    try:
                        packet, peer = replies.get(timeout=0.01)
                    except queue.Empty:
                        raise socket.timeout()
                    if dhcp.options(packet)[53] == b"\x05":
                        with lock:
                            counts["active"] -= 1
                    return packet, peer
                sock.sendto.side_effect, sock.recvfrom.side_effect = send, receive
                with mock.patch.object(dhcp.socket, "socket", return_value=sock) as factory:
                    if wrong_ack:
                        with self.assertRaises(ValueError):
                            dhcp.acquire_batch(config)
                    else:
                        leases = dhcp.acquire_batch(config)
                        self.assertEqual([l["mac"] for l in leases], [h["mac"] for h in hosts])
                        self.assertEqual([l["address"] for l in leases], ["198.18.1.%d" % (i+4) for i in range(1, 33)])
                        self.assertEqual(counts["peak"], 16)
                        self.assertEqual(sock.sendto.call_count, 64)
                    factory.assert_called_once()
                    sock.bind.assert_called_once_with(("198.18.1.3", 67))
                    sock.__exit__.assert_called_once()

    def test_parallel_xid_collision_fails_and_joins_workers(self):
        config = {"cidr": "198.18.1.0/24", "server": "192.168.7.194", "workers": 2, "hosts": [
            {"mac": "02:00:00:01:00:01", "uuid": "00000000-0000-4000-8000-000000000001"},
            {"mac": "02:00:00:01:00:02", "uuid": "00000000-0000-4000-8000-000000000002"}]}
        sock = mock.MagicMock()
        sock.__enter__.return_value = sock
        sock.recvfrom.side_effect = socket.timeout()
        with mock.patch.object(dhcp.socket, "socket", return_value=sock), mock.patch.object(dhcp.secrets, "token_bytes", return_value=b"same"):
            with self.assertRaisesRegex(ValueError, "duplicate DHCP transaction"):
                dhcp.acquire_batch(config)
        self.assertEqual(sock.sendto.call_count, 1)
        sock.__exit__.assert_called_once()

    def test_parallel_worker_limit_validated_before_socket(self):
        host = {"mac": "02:00:00:01:00:01", "uuid": "00000000-0000-4000-8000-000000000001"}
        for workers in (0, 17, -1, True, "16"):
            with mock.patch.object(dhcp.socket, "socket") as factory:
                with self.assertRaises(ValueError):
                    dhcp.acquire_batch({"hosts": [host], "workers": workers})
                factory.assert_not_called()

    def packet(self):
        packet = bytearray(240)
        packet[:3] = bytes([2, 1, 6])
        packet[4:8] = b"abcd"
        packet[16:20] = socket.inet_aton("198.18.1.5")
        packet[24:28] = socket.inet_aton("198.18.1.3")
        packet[28:34] = bytes.fromhex("020000010001")
        packet[236:240] = dhcp.COOKIE
        return bytes(packet) + b"\x35\x01\x05\x36\x04" + socket.inet_aton("192.168.7.194") + b"\x01\x04\xff\xff\xff\x00\x03\x04" + socket.inet_aton("198.18.1.1") + b"\x33\x04" + struct.pack("!I", 3600) + b"\xff"

    def verify(self, packet):
        return dhcp.ack_lease(packet, b"abcd", bytes.fromhex("020000010001"), "198.18.1.3", socket.inet_aton("192.168.7.194"), "198.18.1.0/24")

    def test_exact_ack_and_expiry_only(self):
        self.assertEqual(self.verify(self.packet()), {"address": "198.18.1.5", "prefix": 24, "gateway": "198.18.1.1", "lease_seconds": 3595})

    def test_foreign_ack_rejected(self):
        for offset in (0, 4, 16, 18, 24, 28, 236, 242, 248, 254, 260):
            packet = bytearray(self.packet())
            packet[offset] ^= 1
            with self.subTest(offset=offset), self.assertRaises(ValueError):
                self.verify(bytes(packet))

    def test_duplicate_or_truncated_options_rejected(self):
        for ending in (b"", b"\x35", b"\x35\x04\x05", b"\x35\x01\x05\x35\x01\x05\xff"):
            with self.assertRaises(ValueError):
                dhcp.options(self.packet()[:240] + ending)

    def test_batch_reuses_one_socket_and_checks_each_exchange(self):
        config = {"cidr": "198.18.1.0/24", "server": "192.168.7.194", "hosts": [
            {"mac": "02:00:00:01:00:01", "uuid": "00000000-0000-4000-8000-000000000001"},
            {"mac": "02:00:00:01:00:02", "uuid": "00000000-0000-4000-8000-000000000002"}]}
        sock = mock.MagicMock()
        sock.__enter__.return_value = sock
        sent = []
        sock.sendto.side_effect = lambda packet, peer: sent.append((packet, peer))
        def reply(_size):
            request, peer = sent[-1]
            packet = bytearray(self.packet())
            packet[4:8] = request[4:8]
            packet[28:34] = request[28:34]
            packet[19] = request[33] + 4
            packet[242] = 2 if dhcp.options(request)[53] == b"\x01" else 5
            return bytes(packet), peer
        sock.recvfrom.side_effect = reply
        with mock.patch.object(dhcp.socket, "socket", return_value=sock) as factory:
            leases = dhcp.acquire_batch(config)
        factory.assert_called_once()
        sock.bind.assert_called_once_with(("198.18.1.3", 67))
        sock.__exit__.assert_called_once()
        self.assertEqual(len(sent), 4)
        self.assertEqual([l["mac"] for l in leases], [h["mac"] for h in config["hosts"]])
        self.assertEqual([l["address"] for l in leases], ["198.18.1.5", "198.18.1.6"])
        self.assertTrue(all(0 < l["lease_seconds"] < 3595 for l in leases))

    def test_batch_checks_all_hosts_before_socket_or_packets(self):
        host = {"mac": "02:00:00:01:00:01", "uuid": "00000000-0000-4000-8000-000000000001"}
        for hosts in ([], [host]*65, [host,host], [host,dict(host,mac="02:00:00:01:00:02",uuid="bad")]):
            with mock.patch.object(dhcp.socket, "socket") as factory:
                with self.assertRaises(ValueError):
                    dhcp.acquire_batch({"cidr":"198.18.1.0/24","hosts":hosts})
                factory.assert_not_called()

    def test_batch_rejects_expiry_and_stops_on_failed_ack(self):
        config = {"cidr":"198.18.1.0/24","hosts":[
            {"mac":"02:00:00:01:00:01","uuid":"00000000-0000-4000-8000-000000000001"},
            {"mac":"02:00:00:01:00:02","uuid":"00000000-0000-4000-8000-000000000002"}]}
        with mock.patch.object(dhcp.socket,"socket"), mock.patch.object(dhcp,"acquire",side_effect=ValueError("foreign ACK")) as acquire:
            with self.assertRaisesRegex(ValueError,"foreign ACK"):
                dhcp.acquire_batch(config)
            self.assertEqual(acquire.call_count,1)
        with mock.patch.object(dhcp.socket,"socket"), mock.patch.object(dhcp,"acquire",side_effect=lambda *_:{"lease_seconds":20}), mock.patch.object(dhcp.time,"monotonic",side_effect=[0,0,30]):
            with self.assertRaisesRegex(ValueError,"expired"):
                dhcp.acquire_batch(config)


if __name__ == "__main__":
    unittest.main()
