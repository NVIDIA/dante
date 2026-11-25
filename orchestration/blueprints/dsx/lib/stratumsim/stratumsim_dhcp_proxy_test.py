# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import socket
import unittest

import stratumsim_dhcp_proxy as proxy


class DHCPCompatibilityTests(unittest.TestCase):
    def test_dataset_macs_are_allowlisted_and_same_xid_does_not_alias(self):
        first = self.packet(b"\xff")
        second = bytearray(first)
        second[28:34] = bytes.fromhex("020000010002")
        allowed = {proxy.MAC, bytes(second[28:34])}
        proxy.validate(bytes(second), 2, "198.18.0.2", allowed)
        self.assertNotEqual(proxy.transaction_key(first), proxy.transaction_key(bytes(second)))
        with self.assertRaises(ValueError):
            proxy.validate(bytes(second), 2, "198.18.0.2")
        with self.assertRaises(ValueError):
            proxy.validate(first, 2, "198.18.0.2", set())

    def packet(self, options):
        header = bytearray(240)
        header[:3] = bytes([2, 1, 6])
        header[24:28] = socket.inet_aton("198.18.0.2")
        header[28:34] = proxy.MAC
        header[236:240] = proxy.COOKIE
        return bytes(header) + options

    def test_narrows_only_known_nico_encoding(self):
        untouched = b"\x35\x01\x05\x36\x04\xc0\xa8\xb0\xc8"
        for terminator in (b"", b"\xff"):
            vendor = b"\x06\x04\x00\x00\x00\x08" + terminator
            original = self.packet(untouched + bytes([43, len(vendor)]) + vendor + b"\xff")
            fixed = proxy.normalize_reply(original)
            self.assertEqual(fixed[:240], original[:240])
            self.assertEqual(fixed[240:240 + len(untouched)], untouched)
            self.assertIn(b"\x2b\x04\x06\x01\x08\xff\xff", fixed)
            self.assertGreaterEqual(len(fixed), 300)

    def test_preserves_valid_and_unknown_vendor_options(self):
        for vendor in (b"\x06\x01\x08\xff", b"\x06\x04\x00\x00\x00\x09", b"vendor"):
            packet = self.packet(bytes([43, len(vendor)]) + vendor + b"\xff").ljust(300, b"\x00")
            self.assertEqual(proxy.normalize_reply(packet), packet)

    def test_rejects_truncated_options(self):
        for options in (b"\x2b", b"\x2b\x06\x06", b"\x00"):
            with self.assertRaises(ValueError):
                proxy.normalize_reply(self.packet(options))

    def test_rejects_foreign_mac_gateway_and_operation(self):
        packet = self.packet(b"\xff")
        proxy.validate(packet, 2, "198.18.0.2")
        for offset in (0, 1, 2, 24, 28, 236):
            altered = bytearray(packet)
            altered[offset] ^= 1
            with self.assertRaises(ValueError):
                proxy.validate(bytes(altered), 2, "198.18.0.2")


if __name__ == "__main__":
    unittest.main()
