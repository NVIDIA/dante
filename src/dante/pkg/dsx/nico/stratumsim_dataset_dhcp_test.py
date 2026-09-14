# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import socket
import struct
import unittest

import stratumsim_dataset_dhcp as dhcp


class DatasetDHCPTests(unittest.TestCase):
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


if __name__ == "__main__":
    unittest.main()
