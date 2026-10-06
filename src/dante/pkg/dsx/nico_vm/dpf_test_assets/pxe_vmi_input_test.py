#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Behavioral regressions for cache identities after independent VMI restores."""
import copy
import gzip
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("pxe_vmi", ROOT / "assets/adapter/pxe_vmi_input.py")
VMI = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(VMI)


class ExportInputs(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        (self.root / "dante").mkdir()
        (self.root / "dante-source-manifest.json").write_text("pinned-source")
        self.payload = b"verified immutable disk\0" * 10000
        identity = "sha256:" + "a" * 64
        self.manifest = {
            "schema": "vm.image/v2", "topHash": identity,
            "source": {"name": "nico-local-dpf/dpu-os", "version": 1,
                       "createdAt": "2026-10-03T07:40:49.625069481Z"},
            "layers": [{"identityVersion": 4, "hash": identity,
                        "virtualSizeBytes": 1 << 30,
                        "hardware": {"arch": "aarch64", "cpus": 4, "memoryMiB": 8192},
                        "disk": {"name": "layers/" + "a" * 64 + "/disk.qcow2",
                                 "format": "qcow2", "sizeBytes": len(self.payload),
                                 "contentDigest": "sha256:" + hashlib.sha256(self.payload).hexdigest()}}],
        }

    def archive(self, name="image.vmi", manifest=None, payload=None, extra=None, trailer=b"", header=None):
        manifest = copy.deepcopy(self.manifest if manifest is None else manifest)
        payload = self.payload if payload is None else payload
        output = io.BytesIO()
        with tarfile.open(fileobj=output, mode="w", format=tarfile.PAX_FORMAT) as archive:
            entries = [("manifest.json", json.dumps(manifest).encode()),
                       (manifest["layers"][0]["disk"]["name"], payload)]
            if extra:
                entries.append(extra)
            for filename, contents in entries:
                info = tarfile.TarInfo(filename)
                info.mode, info.size = 0o600, len(contents)
                for field, value in (header or {}).items():
                    setattr(info, field, value)
                archive.addfile(info, io.BytesIO(contents))
        path = self.root / name
        path.write_bytes(gzip.compress(output.getvalue() + trailer, mtime=0))
        return path

    def key(self, path, base="sha256:base", flag="true"):
        command = [sys.executable, str(ROOT / "assets/adapter/pxe-input-digest.py"),
                   "final", base, flag, str(path)]
        return subprocess.check_output(command, env={**os.environ, "DANTE_DPF_SOURCE": str(self.root)}, text=True)

    def test_independent_restore_timestamps_share_key(self):
        first = self.archive("first.vmi")
        restored = copy.deepcopy(self.manifest)
        restored["source"]["createdAt"] = "2026-10-05T20:00:00Z"
        second = self.archive("second.vmi", restored)
        self.assertNotEqual(first.read_bytes(), second.read_bytes())
        self.assertEqual(self.key(first), self.key(second))

    def test_payload_and_functional_metadata_change_key(self):
        baseline = self.key(self.archive())
        for field, value in [("cpus", 8), ("arch", "x86_64")]:
            manifest = copy.deepcopy(self.manifest)
            manifest["layers"][0]["hardware"][field] = value
            self.assertNotEqual(baseline, self.key(self.archive("hardware.vmi", manifest)))
        for field, value in [("name", "other-image"), ("version", 2),
                             ("buildInput", {"hash": "sha256:" + "b" * 64})]:
            manifest = copy.deepcopy(self.manifest)
            manifest["source"][field] = value
            self.assertNotEqual(baseline, self.key(self.archive("identity.vmi", manifest)))
        payload = self.payload + b"new disk contents"
        manifest = copy.deepcopy(self.manifest)
        manifest["layers"][0]["disk"].update(sizeBytes=len(payload), contentDigest="sha256:" + hashlib.sha256(payload).hexdigest())
        self.assertNotEqual(baseline, self.key(self.archive("changed.vmi", manifest, payload)))
        self.assertNotEqual(baseline, self.key(self.archive(), base="sha256:other"))
        self.assertNotEqual(baseline, self.key(self.archive(), flag="false"))

    def test_archive_permissions_and_metadata_change_key(self):
        baseline = self.key(self.archive())
        for field, value in [("mode", 0o644), ("uid", 1000), ("gid", 1000),
                             ("uname", "builder"), ("gname", "builder"), ("mtime", 1)]:
            with self.subTest(field=field):
                self.assertNotEqual(baseline, self.key(self.archive(header={field: value})))

    def test_payload_corruption_is_rejected(self):
        path = self.archive(payload=b"x" + self.payload[1:])
        with self.assertRaisesRegex(ValueError, "content digest mismatch"):
            VMI.archive_digest(path)

    def test_truncated_or_bad_crc_archive_is_rejected(self):
        path = self.archive()
        original = path.read_bytes()
        for corrupt in [original[:-6], original[:-8] + bytes([original[-8] ^ 1]) + original[-7:]]:
            path.write_bytes(corrupt)
            with self.assertRaises((EOFError, OSError, tarfile.TarError)):
                VMI.archive_digest(path)

    def test_unexpected_entries_and_nonzero_trailers_are_rejected(self):
        for path in [self.archive("extra.vmi", extra=("unexpected", b"data")),
                     self.archive("trailer.vmi", trailer=b"hidden data")]:
            with self.assertRaises(ValueError):
                VMI.archive_digest(path)

    def test_declared_disk_size_and_schema_are_checked(self):
        for field, value in [("sizeBytes", 1), ("name", "../../disk.qcow2"), ("format", "raw")]:
            manifest = copy.deepcopy(self.manifest)
            manifest["layers"][0]["disk"][field] = value
            with self.assertRaises(ValueError):
                VMI.archive_digest(self.archive(manifest=manifest))
        manifest = copy.deepcopy(self.manifest)
        manifest["schema"] = "unknown"
        with self.assertRaises(ValueError):
            VMI.archive_digest(self.archive(manifest=manifest))
        manifest = copy.deepcopy(self.manifest)
        manifest["layers"].append(copy.deepcopy(manifest["layers"][0]))
        with self.assertRaisesRegex(ValueError, "exactly one layer"):
            VMI.archive_digest(self.archive(manifest=manifest))

    def test_nonzero_digest_binds_zero_block_positions_and_partial_tail(self):
        # Independent direct construction of the documented vmctl content protocol.
        import struct
        payload = bytes(65536) + b"x" * 65536 + b"end"
        digest = hashlib.sha256(b"vm.image.content/sha256-nz64k/v1\0" + struct.pack(">QQ", len(payload), 65536))
        digest.update(struct.pack(">Q", 1) + hashlib.sha256(b"x" * 65536).digest())
        digest.update(struct.pack(">Q", 2) + hashlib.sha256(b"end").digest())
        manifest = copy.deepcopy(self.manifest)
        manifest["layers"][0]["identityVersion"] = 5
        manifest["layers"][0]["disk"].update(sizeBytes=len(payload), contentDigest="sha256-nz64k-v1:" + digest.hexdigest())
        VMI.archive_digest(self.archive(manifest=manifest, payload=payload))
        with self.assertRaisesRegex(ValueError, "content digest mismatch"):
            VMI.archive_digest(self.archive(manifest=manifest, payload=b"!" + payload[1:]))


if __name__ == "__main__":
    unittest.main()
