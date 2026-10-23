# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise the real recipe adapter through the Docker CLI boundary."""

import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest import mock


SCRIPTS = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("docker_cargo_cache", SCRIPTS / "docker-cargo-cache.py")
M = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(M)
FIXTURES = SCRIPTS / "tests/fixtures/cargo-cache"


class DockerCargoCacheTests(unittest.TestCase):
    def test_build_preserves_context_flags_source_and_specific_ignore(self):
        for prefix, option in ((["build"], "-f"), (["buildx", "build"], "--file=")):
            with self.subTest(prefix=prefix), tempfile.TemporaryDirectory() as directory:
                root = Path(directory) / "source with spaces"
                root.mkdir()
                source = root / "Dockerfile.release-container-aarch64"
                original = (FIXTURES / source.name).read_text()
                source.write_text(original)
                (root / ".dockerignore").write_text("wrong-ignore\n")
                ignore = Path(str(source) + ".dockerignore")
                ignore.write_text(".git\ntarget-arm64-local/\n!target/release/needed\n")
                flags = ["--platform", "linux/arm64", "--build-arg", "VALUE=literal $(not a command)",
                         "--secret", "id=token,src=/private/token", "--push", "--tag", "example/image:test"]
                file_args = [option, str(source)] if option == "-f" else [option + str(source)]
                args = [*prefix, *flags, *file_args, str(root)]
                captured = []

                def docker(command):
                    captured.append(command)
                    rewritten = M.build_input(command[1:])[2]
                    self.assertNotEqual(rewritten, source)
                    self.assertIn("id=dante-cargo-registry-v1", rewritten.read_text())
                    self.assertIn("/dante-artifacts/bin", rewritten.read_text())
                    self.assertEqual(Path(str(rewritten) + ".dockerignore").read_bytes(), ignore.read_bytes())
                    self.assertEqual(command[1:1 + len(prefix) + len(flags)], [*prefix, *flags])
                    self.assertEqual(command[-1], str(root))
                    return 17

                with mock.patch.object(M.subprocess, "call", side_effect=docker):
                    self.assertEqual(M.run(args, "/usr/bin/docker"), 17)
                self.assertEqual(source.read_text(), original)
                self.assertEqual(len(captured), 1)

    def test_implicit_rms_dockerfile_and_context_ignore(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "Dockerfile"
            source.write_text((FIXTURES / "Dockerfile.rms-base").read_text())
            (root / ".dockerignore").write_text("target\n.git\n")

            def docker(command):
                copied = Path(command[command.index("--file") + 1])
                self.assertEqual(Path(str(copied) + ".dockerignore").read_text(), "target\n.git\n")
                self.assertIn("COPY --from=builder /artifacts/rackmanagementservice", copied.read_text())
                return 0

            with mock.patch.object(M.subprocess, "call", side_effect=docker):
                self.assertEqual(M.run(["build", str(root)], "/docker"), 0)

    def test_known_recipe_drift_fails_before_docker(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "Dockerfile.pxe-build-container"
            source.write_text("FROM ubuntu\nRUN cargo install changed-tool\n")
            with mock.patch.object(M.subprocess, "call") as docker:
                with self.assertRaisesRegex(ValueError, "Unsupported"):
                    M.run(["build", "-f", str(source), str(root)], "/docker")
                docker.assert_not_called()

    def test_non_cargo_and_non_build_commands_pass_through(self):
        with tempfile.TemporaryDirectory() as directory:
            (Path(directory) / "Dockerfile").write_text("FROM scratch\nCOPY . /payload/\n")
            for args in (["build", directory], ["buildx", "build", "-"], ["run", "--rm", "builder", "cargo", "build"],
                         ["build", "https://example.test/source.git"], ["image", "inspect", "image:tag"]):
                with self.subTest(args=args), mock.patch.object(M.subprocess, "call", return_value=3) as docker:
                    self.assertEqual(M.run(args, "/real-docker"), 3)
                    docker.assert_called_once_with(["/real-docker", *args])

    def test_cold_build_disables_layers_even_for_unrecognized_recipes(self):
        with tempfile.TemporaryDirectory() as directory:
            (Path(directory) / "Dockerfile").write_text("FROM scratch\n")
            for prefix in (["build"], ["buildx", "build"]):
                with mock.patch.dict(M.os.environ, {"DANTE_BUILD_NO_CACHE": "true"}), mock.patch.object(M.subprocess, "call", return_value=0) as docker:
                    M.run([*prefix, directory], "/docker")
                    docker.assert_called_once_with(["/docker", *prefix, "--no-cache", directory])

    def test_cache_scope_isolates_cargo_mounts_without_changing_source(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "Dockerfile"
            original = (FIXTURES / "Dockerfile.rms-base").read_text()
            source.write_text(original)
            def docker(command):
                patched = Path(command[command.index("--file") + 1]).read_text()
                self.assertIn("id=dante-cargo-registry-v1-0123456789abcdef,", patched)
                self.assertIn("--no-cache", command)
                return 0
            with mock.patch.dict(M.os.environ, {"DANTE_BUILD_NO_CACHE": "true", "DANTE_BUILD_CACHE_SCOPE": "0123456789abcdef"}), mock.patch.object(M.subprocess, "call", side_effect=docker):
                self.assertEqual(M.run(["build", directory], "/docker"), 0)
            self.assertEqual(source.read_text(), original)

    def test_rebuild_invalidates_each_stage_without_no_cache(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "Dockerfile"
            original = "FROM alpine AS first\nRUN echo one\nFROM alpine\nRUN echo two\n"
            source.write_text(original)
            copies = []
            def docker(command):
                copies.append(Path(command[command.index("--file") + 1]).read_text())
                self.assertNotIn("--no-cache", command)
                return 0
            with mock.patch.dict(M.os.environ, {"DANTE_BUILD_REBUILD": "true", "DANTE_BUILD_NO_CACHE": "false"}), mock.patch.object(M.subprocess, "call", side_effect=docker):
                M.run(["build", directory], "/docker")
                M.run(["build", directory], "/docker")
            self.assertNotEqual(copies[0], copies[1])
            for content in copies:
                self.assertEqual(content.count("ARG DANTE_BUILD_CACHE_BUST="), 2)
                self.assertIn("RUN echo one", content)
                self.assertIn("RUN echo two", content)
            self.assertEqual(source.read_text(), original)

    def test_temp_copies_of_cross_recipe_are_recognized(self):
        for fixture, canonical in (("Dockerfile.machine-a-tron", "machine-a-tron"), ("Dockerfile.bmc-mock", "bmc-mock")):
            content = (FIXTURES / fixture).read_text()
            self.assertEqual(M.recipe_name(Path("/tmp/context/Dockerfile"), content), f"crates/{canonical}/Dockerfile")


if __name__ == "__main__":
    unittest.main()
