#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify a VMI and hash its inputs independently of the local import timestamp."""
from collections import deque
from datetime import datetime
import gzip
import hashlib
import json
import re
import struct
import tarfile

BLOCK = 64 << 10
MAX_TRAILER = 1 << 20
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")


def require(condition, message):
    if not condition:
        raise ValueError(message)


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, "duplicate VMI JSON field")
        result[key] = value
    return result


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


class TrailerReader:
    """Retain a bounded tail so tar read-ahead cannot hide a nonzero trailer."""
    def __init__(self, stream):
        self.stream = stream
        self.total = 0
        self.parts = deque()
        self.retained = 0

    def read(self, size):
        data = self.stream.read(size)
        self.total += len(data)
        self.parts.append(data)
        self.retained += len(data)
        while self.parts and self.retained - len(self.parts[0]) >= MAX_TRAILER:
            self.retained -= len(self.parts.popleft())
        return data

    def verify(self, end):
        # Consume the gzip footer as well: a truncated stream or bad CRC fails.
        while self.read(BLOCK):
            require(self.total - end <= MAX_TRAILER, "oversized VMI archive trailer")
        length = self.total - end
        require(1024 <= length <= MAX_TRAILER, "invalid VMI archive trailer length")
        require(not any(b"".join(self.parts)[-length:]), "nonzero VMI archive trailer")


def header(member, size):
    require(member.isfile() and not member.sparse, "VMI entries must be regular files")
    return canonical({"name": member.name, "size": size, "mode": member.mode,
                      "uid": member.uid, "gid": member.gid, "uname": member.uname,
                      "gname": member.gname, "mtime": member.mtime,
                      "pax": member.pax_headers})


def content_digest(stream, size, algorithm, payload_hash):
    digest = hashlib.sha256()
    if algorithm == "sha256-nz64k-v1":
        # Same versioned, allocation-independent protocol as vmctl/contentdigest.
        digest.update(b"vm.image.content/sha256-nz64k/v1\0" + struct.pack(">QQ", size, BLOCK))
    else:
        require(algorithm == "sha256", "unsupported VMI content digest")
    remaining, index = size, 0
    while remaining:
        block = stream.read(min(BLOCK, remaining))
        require(len(block) == min(BLOCK, remaining), "truncated VMI disk")
        payload_hash.update(block)
        if algorithm == "sha256":
            digest.update(block)
        elif block.strip(b"\0"):
            digest.update(struct.pack(">Q", index) + hashlib.sha256(block).digest())
        remaining -= len(block)
        index += 1
    return algorithm + ":" + digest.hexdigest()


def archive_digest(path):
    result = hashlib.sha256(b"vm.image/pxe-input/v1\0")
    with open(path, "rb") as raw, gzip.GzipFile(fileobj=raw) as compressed:
        reader = TrailerReader(compressed)
        with tarfile.open(fileobj=reader, mode="r|") as archive:
            first = archive.next()
            require(first is not None and first.name == "manifest.json" and
                    first.isfile() and 0 < first.size <= 1 << 20, "invalid VMI manifest entry")
            manifest = json.load(archive.extractfile(first), object_pairs_hook=unique_object)
            require(isinstance(manifest, dict) and manifest.get("schema") == "vm.image/v2",
                    "PXE requires a vm.image/v2 archive")
            source = manifest.get("source")
            require(isinstance(source, dict) and isinstance(source.get("createdAt"), str),
                    "VMI source timestamp is missing")
            created = datetime.fromisoformat(source["createdAt"].replace("Z", "+00:00"))
            require(created.tzinfo is not None, "VMI source timestamp has no timezone")
            require(isinstance(source.get("name"), str) and source["name"] and
                    type(source.get("version")) is int and source["version"] > 0,
                    "invalid VMI source identity")
            # Import assigns a new local timestamp. Every other manifest field,
            # including source name/version/build inputs and hardware, is retained.
            del source["createdAt"]
            encoded = canonical(manifest)
            result.update(header(first, len(encoded)) + b"\0" + encoded + b"\0")
            layers = manifest.get("layers")
            require(isinstance(layers, list) and len(layers) == 1,
                    "PXE requires a flattened VMI with exactly one layer")
            seen, parent = set(), ""
            for layer in layers:
                require(isinstance(layer, dict) and DIGEST.fullmatch(layer.get("hash", "")),
                        "invalid VMI layer identity")
                require(layer.get("parentHash", "") == parent, "invalid VMI layer chain")
                parent = layer["hash"]
                disk = layer.get("disk", {})
                name = "layers/" + parent.removeprefix("sha256:") + "/disk.qcow2"
                require(disk.get("name") == name and name not in seen, "invalid or duplicate VMI disk path")
                require(disk.get("format") == "qcow2" and type(disk.get("sizeBytes")) is int
                        and 0 <= disk["sizeBytes"] <= 16 << 40, "invalid VMI disk format or size")
                seen.add(name)
                member = archive.next()
                require(member is not None and member.name == name and member.size == disk["sizeBytes"],
                        "VMI disk entry does not match its manifest")
                result.update(header(member, member.size) + b"\0")
                expected = disk.get("contentDigest", "")
                require(isinstance(expected, str) and ":" in expected, "invalid VMI content digest")
                algorithm, value = expected.split(":", 1)
                require(re.fullmatch(r"[0-9a-f]{64}", value), "invalid VMI content digest")
                required = "sha256-nz64k-v1" if layer.get("identityVersion") == 5 else "sha256"
                require(layer.get("identityVersion") in (2, 3, 4, 5) and algorithm == required,
                        "VMI content digest does not match its identity version")
                actual = content_digest(archive.extractfile(member), member.size, algorithm, result)
                require(actual == expected, "VMI disk content digest mismatch")
                result.update(b"\0")
                end = member.offset_data + ((member.size + 511) // 512) * 512
            require(manifest.get("topHash") == parent, "VMI top identity does not match its layers")
            require(archive.next() is None, "unexpected VMI archive entry")
            reader.verify(end)
    return result.digest()
