# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Execute the linker setup with native and cross-toolchain directory layouts."""

import importlib.util
from pathlib import Path
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[3]
SPEC = importlib.util.spec_from_file_location("pxe_builder_recipe", ROOT / "src/dante/pkg/dsx/nico_lab/assets/pxe/prepare-builder.py")
BUILDER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUILDER)
RECIPE = ("FROM ubuntu:24.04\nRUN set -eu; \\\n"
          "\tln -sf /usr/bin/ld.lld /usr/x86_64-linux-gnu/bin/ld.lld; \\\n"
          "\ttrue\n")


class PXEBuilderRecipeTests(unittest.TestCase):
    def test_native_and_cross_linker_setup_execute_without_changing_source(self):
        for cross_directory_exists in (False, True):
            with self.subTest(cross_directory_exists=cross_directory_exists), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                linker = root / "usr/bin/ld.lld"
                linker.parent.mkdir(parents=True)
                linker.write_text("native linker fixture")
                target = root / "usr/x86_64-linux-gnu/bin/ld.lld"
                if cross_directory_exists:
                    target.parent.mkdir(parents=True)
                original = root / "source/Dockerfile.pxe-build-container"
                original.parent.mkdir()
                original.write_text(RECIPE)
                # Native packages do not create the cross-directory: reproduce
                # the actual failure before running the generated recipe.
                run = RECIPE.split("RUN ", 1)[1].replace("/usr/", str(root / "usr") + "/")
                before = subprocess.run(["/bin/sh", "-c", run], capture_output=True, text=True)
                self.assertEqual(before.returncode == 0, cross_directory_exists)
                prepared = BUILDER.write_recipe(original, root / "generated/Dockerfile")
                run = prepared.read_text().split("RUN ", 1)[1].replace("/usr/", str(root / "usr") + "/")
                subprocess.run(["/bin/sh", "-c", run], check=True, capture_output=True, text=True)
                self.assertTrue(target.is_symlink())
                self.assertEqual(target.resolve(), linker.resolve())
                self.assertEqual(original.read_text(), RECIPE)
                self.assertEqual(BUILDER.prepare(prepared.read_text()), prepared.read_text())

    def test_unknown_or_duplicate_linker_setup_and_source_overwrite_are_rejected(self):
        for content in (RECIPE.replace("/usr/bin/ld.lld", "/usr/bin/other-linker"), RECIPE + RECIPE, "FROM ubuntu:24.04\n"):
            with self.subTest(content=content), self.assertRaisesRegex(ValueError, "Unsupported PXE linker setup"):
                BUILDER.prepare(content)
        with tempfile.TemporaryDirectory() as temporary:
            source = Path(temporary) / "Dockerfile"
            source.write_text(RECIPE)
            with self.assertRaisesRegex(ValueError, "preserve the original"):
                BUILDER.write_recipe(source, source)
            self.assertEqual(source.read_text(), RECIPE)


if __name__ == "__main__":
    unittest.main()
