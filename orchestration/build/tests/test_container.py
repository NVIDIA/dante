# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Bind release descriptors to OCI artifact bytes without contacting registries."""
import hashlib
import io
import json
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from container_build import oci_digest, resolve_image
from affected import affected


class ContainerInputs(unittest.TestCase):
    def test_immutable_image_reference_needs_no_mutable_tag_resolution(self):
        reference = 'registry.example/image:version@sha256:' + 'a' * 64
        with patch('container_build.subprocess.check_output') as execute:
            self.assertEqual(resolve_image(reference), reference)
            execute.assert_not_called()

    def test_oci_descriptor_requires_matching_payload(self):
        with tempfile.TemporaryDirectory() as directory:
            archive = Path(directory) / 'image.tar'
            payload = b'{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json"}'
            digest = hashlib.sha256(payload).hexdigest()
            for valid in (True, False):
                with tarfile.open(archive, 'w') as stream:
                    values = {'index.json': json.dumps({'manifests': [{'digest': 'sha256:' + digest}]}).encode(),
                              'blobs/sha256/' + digest: payload if valid else b'altered'}
                    for name, data in values.items():
                        entry = tarfile.TarInfo(name)
                        entry.size = len(data)
                        stream.addfile(entry, io.BytesIO(data))
                if valid:
                    self.assertEqual(oci_digest(archive), 'sha256:' + digest)
                else:
                    with self.assertRaisesRegex(ValueError, 'checksum'):
                        oci_digest(archive)

    def test_ci_includes_checkout_dependency_consumers(self):
        self.assertEqual(affected(['engine/src/dante/core/lib.go']), ['dsx', 'engine', 'infrastructure', 'nemoclaw', 'ovonsm'])
        self.assertEqual(affected(['blueprints/dsx/blueprint.yaml']), ['dsx'])
        self.assertEqual(affected(['blueprints/infrastructure/lib/example.go']), ['infrastructure', 'ovonsm'])
        self.assertGreater(len(affected(['build/assemble.py'])), 4)


if __name__ == '__main__':
    unittest.main()
