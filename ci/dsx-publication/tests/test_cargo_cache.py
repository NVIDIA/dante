# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise audited upstream recipes and keep runtime files outside cache mounts."""

import importlib.util
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[3]
SCRIPT = ROOT / "src/dante/pkg/dsx/buildhost/assets/cargo-cache.py"
SPEC = importlib.util.spec_from_file_location("cargo_cache", SCRIPT)
CACHE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CACHE)
FIXTURES = Path(__file__).parent / "fixtures/cargo-cache"
RECIPES = {
    **{name: "dev/docker/" + name for name in (
        "Dockerfile.build-container-x86_64", "Dockerfile.build-container-aarch64",
        "Dockerfile.release-container-sa-x86_64", "Dockerfile.release-container-aarch64",
        "Dockerfile.pxe-build-container")},
    "Dockerfile.machine-a-tron": "crates/machine-a-tron/Dockerfile",
    "Dockerfile.bmc-mock": "crates/bmc-mock/Dockerfile",
    "Dockerfile.rms-base": "nv-rms/Dockerfile",
    "Dockerfile.rms-ci-nico": "nv-rms/Dockerfile",
}


def patched(name):
    return CACHE.patch_recipe((FIXTURES / name).read_text(), RECIPES[name])


class CargoCacheTests(unittest.TestCase):
    def test_every_upstream_variant_is_cached_and_idempotent(self):
        for name, recipe in RECIPES.items():
            with self.subTest(recipe=name):
                original = (FIXTURES / name).read_text()
                output = patched(name)
                self.assertNotEqual(output, original)
                self.assertEqual(CACHE.patch_recipe(output, recipe), output)
                for _, _, block in CACHE._runs(output):
                    if CACHE._cargo_run(block):
                        self.assertIn("id=dante-cargo-registry-v1,", block)
                        self.assertIn("id=dante-cargo-git-v1,", block)
                        for mount in re.findall(r"--mount=type=cache,[^\s]+", block):
                            if "id=dante-cargo-" in mount:
                                self.assertIn("sharing=locked", mount)
                        self.assertNotIn("cargo cache -r", block)
                    elif "cargo new " in block:
                        self.assertNotIn("--mount", block)

    def test_tool_installs_keep_bins_and_rustup_in_the_image(self):
        for name in ("Dockerfile.build-container-x86_64", "Dockerfile.build-container-aarch64", "Dockerfile.pxe-build-container"):
            with self.subTest(recipe=name):
                block = next(block for _, _, block in CACHE._runs(patched(name)) if "cargo install " in block)
                targets = re.findall(r"--mount=[^\s]*target=([^,\s]+)", block)
                home = "/root/.cargo" if "pxe" in name else "/usr/local/cargo"
                self.assertEqual(targets, [home + "/registry", home + "/git"])
                self.assertNotIn("rm -rf", block)
                # Cargo installation receipts and bin/ remain in the layer.
                self.assertNotIn("target=" + home + ",", block)

    def test_service_staging_preserves_cache_and_all_runtime_copy_inputs(self):
        for name in ("Dockerfile.release-container-sa-x86_64", "Dockerfile.release-container-aarch64"):
            with self.subTest(recipe=name), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                output = patched(name)
                block = next(block for _, _, block in CACHE._runs(output) if "cargo make " in block)
                sources = set(re.findall(r"/dante-artifacts/bin/([\w.-]+)", output))
                self.assertGreater(len(sources), 5)
                target = root / "target"
                (target / "release").mkdir(parents=True)
                (target / "debug").mkdir()
                for binary in sources:
                    (target / "release" / binary).write_text(binary)
                (target / "debug/keep-cache").write_text("cached")
                stage = block[block.index("mkdir -p /dante-artifacts/bin"):]
                stage = stage.replace("/carbide/target", str(target)).replace("/dante-artifacts", str(root / "artifacts"))
                environment = os.environ.copy()
                if sys.platform == "darwin":
                    # The image has GNU cp; provide its -t spelling on macOS.
                    utility = root / "cp"
                    utility.write_text('#!/bin/sh\nif [ "$1" = -t ]; then\n  destination=$2; shift 2\n  exec /bin/cp "$@" "$destination"\nfi\nexec /bin/cp "$@"\n')
                    utility.chmod(0o755)
                    environment["PATH"] = str(root) + os.pathsep + environment["PATH"]
                subprocess.run(["sh", "-eu", "-c", stage], check=True, capture_output=True, text=True, env=environment)
                self.assertTrue((target / "debug/keep-cache").exists())
                self.assertTrue((target / "release" / next(iter(sources))).exists())
                # Ending RUN unmounts target; every later COPY must still work.
                shutil.rmtree(target)
                for binary in sources:
                    self.assertEqual((root / "artifacts/bin" / binary).read_text(), binary)
                self.assertNotIn("/carbide/target/bin", output)
                self.assertIn("id=sccache-", output)

    def test_rms_stages_runtime_binaries_in_the_build_run(self):
        for name in ("Dockerfile.rms-base", "Dockerfile.rms-ci-nico"):
            with self.subTest(recipe=name), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                output = patched(name)
                block = next(block for _, _, block in CACHE._runs(output) if "cargo build " in block)
                target = root / "target/release"
                target.mkdir(parents=True)
                for binary in ("rackmanagementservice", "nvfwupd"):
                    (target / binary).write_text(binary)
                stage = block[block.index("install -d /artifacts"):]
                stage = stage.replace("/app/target", str(root / "target")).replace("/artifacts", str(root / "artifacts"))
                subprocess.run(["sh", "-eu", "-c", stage], check=True, capture_output=True, text=True)
                shutil.rmtree(root / "target")
                for binary in ("rackmanagementservice", "nvfwupd"):
                    self.assertEqual((root / "artifacts" / binary).read_text(), binary)
                    self.assertIn("COPY --from=builder /artifacts/" + binary, output)
                if name == "Dockerfile.rms-base":
                    # Separate test compilation reuses the same target mount.
                    test = next(block for _, _, block in CACHE._runs(output) if "cargo test " in block)
                    self.assertIn("dante-cargo-target-nv-rms-${TARGETARCH}-v1", test)

    def test_cross_builds_share_downloads_and_isolate_target_artifacts(self):
        for name, binary in (("Dockerfile.machine-a-tron", "machine-a-tron"), ("Dockerfile.bmc-mock", "bmc-mock")):
            with self.subTest(recipe=name):
                output = patched(name)
                self.assertIn("ENV CARGO_HOME=/cargo-home", output)
                self.assertIn("target=/cargo-home/registry,sharing=locked", output)
                self.assertNotIn("target=/cargo-home,", output)
                self.assertIn("dante-cargo-target-" + binary + "-${TARGETARCH}-v1", output)
                self.assertIn('cp "/cargo-target/${rust_target}/release/' + binary + '" /artifacts/' + binary, output)
                self.assertIn("COPY --from=builder /artifacts/" + binary, output)

    def test_target_scopes_are_distinct_across_recipes(self):
        scopes = {}
        for name, recipe in RECIPES.items():
            for scope in re.findall(r"id=(dante-cargo-target-[^,]+)", patched(name)):
                self.assertIn("${TARGETARCH}", scope)
                self.assertIn("ARG TARGETARCH", patched(name))
                if scope in scopes:
                    self.assertEqual(scopes[scope], recipe)
                scopes[scope] = recipe

    def test_generated_rms_overlay_is_preserved(self):
        source = (FIXTURES / "Dockerfile.rms-ci-nico").read_text()
        overlay = "ENV CARGO_HTTP_MULTIPLEXING=false CARGO_BUILD_JOBS=8\n"
        source = source.replace("AS builder\n", "AS builder\n" + overlay)
        self.assertIn(overlay, CACHE.patch_recipe(source, "nv-rms/Dockerfile"))

    def test_unrecognized_upstream_shapes_fail_before_writing(self):
        changes = {
            "Dockerfile.build-container-x86_64": ("cargo cache -r registry-index,registry-sources", "cargo cache -a"),
            "Dockerfile.release-container-aarch64": ("/carbide/target/release", "/new-target/release"),
            "Dockerfile.machine-a-tron": ("id=nico-mat-cross-cargo-home", "id=new-cache"),
            "Dockerfile.rms-base": ("/app/target/release/nvfwupd", "/new-output/nvfwupd"),
        }
        for name, (old, new) in changes.items():
            with self.subTest(recipe=name), self.assertRaisesRegex(ValueError, "Unsupported Cargo recipe shape"):
                CACHE.patch_recipe((FIXTURES / name).read_text().replace(old, new), RECIPES[name])
        damaged = patched("Dockerfile.rms-base").replace("id=dante-cargo-git-v1", "id=wrong-cache")
        with self.assertRaisesRegex(ValueError, "missing shared git"):
            CACHE.patch_recipe(damaged, "nv-rms/Dockerfile")

    def test_unrelated_recipe_is_unchanged(self):
        original = "FROM example\nRUN cargo build\n"
        self.assertEqual(CACHE.patch_recipe(original, "someone-else/Dockerfile"), original)

    def test_cli_keeps_source_unchanged_and_refuses_overwrite(self):
        with tempfile.TemporaryDirectory() as temporary:
            source = Path(temporary) / "Dockerfile"
            destination = Path(temporary) / "generated/Dockerfile"
            original = (FIXTURES / "Dockerfile.rms-base").read_text()
            source.write_text(original)
            command = [sys.executable, str(SCRIPT), "--recipe", "nv-rms/Dockerfile", "--input", str(source), "--output"]
            subprocess.run(command + [str(destination)], check=True, capture_output=True, text=True)
            self.assertEqual(destination.read_text(), patched("Dockerfile.rms-base"))
            self.assertEqual(source.read_text(), original)
            result = subprocess.run(command + [str(source)], capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("preserve the original", result.stderr)
            self.assertEqual(source.read_text(), original)

    def test_local_recipes_follow_the_same_policy_and_are_idempotent(self):
        directory = ROOT / "src/dante/pkg/dsx/rms_test/runtime/docker"
        for name in ("Dockerfile.rms", "Dockerfile.device-environment"):
            with self.subTest(recipe=name):
                source = (directory / name).read_text()
                self.assertTrue(source.startswith("# syntax=docker/dockerfile:1.7\n"))
                self.assertEqual(CACHE.patch_recipe(source, "rms-test/" + name), source)
                self.assertIn("${TARGETARCH}-v1", source)
                self.assertIn("COPY --from=builder /artifacts/", source)


if __name__ == "__main__":
    unittest.main()
