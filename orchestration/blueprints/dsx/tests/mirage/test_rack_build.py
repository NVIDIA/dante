# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "mirage/container/rack"))
import build
from import_image import verify


class RackBuildTests(unittest.TestCase):
    def test_packaging_reads_the_exact_image_pushed_for_each_role(self):
        source = "spark:5000/nico/bmc-mock@sha256:" + "a" * 64
        manifest = "sha256:" + "b" * 64
        for role in ("host-bmc", "dpu-bmc", "power-shelf", "dpu-os"):
            tag = "spark:5000/nico/" + role + ":build1"
            published = tag.rsplit(":", 1)[0] + "@" + manifest
            upstream = source if role in build.RUST_BMC_ROLES else None
            calls = []

            def buildx(args, **kwargs):
                calls.append(args)
                recipe = (Path(args[-1]) / "Dockerfile").read_text()
                metadata = Path(args[args.index("--metadata-file") + 1])
                if "--push" in args:
                    self.assertIn(tag, args)
                    self.assertEqual(args[args.index("--target") + 1], role)
                    if upstream:
                        self.assertIn("BMC_MOCK_IMAGE=" + upstream, args)
                        self.assertIn("COPY --from=upstream-bmc /usr/local/bin/bmc-mock", recipe)
                    metadata.write_text(json.dumps({"containerimage.digest": manifest}))
                else:
                    self.assertTrue(recipe.startswith("FROM " + published + " AS published-role\n"))
                    metadata.write_text("{}")
                    artifacts = Path(args[args.index("--output") + 1].removeprefix("type=local,dest="))
                    artifacts.mkdir()
                    (artifacts / "rootfs.tar.gz").write_bytes(b"test filesystem")
                    (artifacts / "packages.tsv").write_text("test package")

            with self.subTest(role=role), tempfile.TemporaryDirectory() as temp, \
                    patch.object(build.subprocess, "run", side_effect=buildx), \
                    patch.object(build, "output", side_effect=["checkout", "1", "buildx"]):
                target = Path(temp) / role
                build.build(role, target, upstream, tag)
                receipt = json.loads((target / "receipt.json").read_bytes())
                _, _, properties = verify(target, role, receipt["fingerprint"])
                self.assertEqual(properties["dsx.oci.image"], published)
                self.assertEqual(properties.get("dsx.bmc.image"), upstream)
                self.assertEqual(len(calls), 2)

    def test_bmc_build_rejects_missing_or_mutable_binary_source(self):
        with tempfile.TemporaryDirectory() as temp:
            for image in (None, "spark:5000/nico/bmc-mock:latest"):
                with self.subTest(image=image), self.assertRaises(ValueError):
                    build.build("host-bmc", Path(temp) / "image", image)
