# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Persistent Cargo caches survive publication cleanup and serialize workers."""

import fcntl
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
import unittest

import test_publication as lifecycle


SCRIPTS = Path(__file__).resolve().parents[1]


@unittest.skipUnless(shutil.which("flock"), "Host flock is required")
class CargoCacheLifecycleTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="dante-cargo-cache-test-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        self.cache = self.root / "persistent cache"
        self.state = self.root / "docker"
        self.state.mkdir()
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.log = self.root / "calls.jsonl"
        docker = self.bin / "docker"
        docker.write_text(f"#!{sys.executable}\n" + r'''
import json, os, pathlib, sys
args = sys.argv[1:]
state = pathlib.Path(os.environ["CACHE_TEST_DOCKER_ROOT"])
with open(os.environ["CACHE_TEST_LOG"], "a") as stream:
    stream.write(json.dumps({"args": args, "run": os.environ["CACHE_TEST_RUN"],
                            "auth": os.environ.get("DOCKER_CONFIG"),
                            "buildx": os.environ.get("BUILDX_CONFIG")}) + "\n")
if args[:1] == ["info"]:
    if "--format" in args:
        print(state)
elif args[:2] == ["container", "inspect"]:
    sys.exit(0 if (state / args[2]).exists() else 1)
elif args[:2] == ["container", "rm"]:
    (state / args[-1]).unlink()
elif args[:2] == ["buildx", "create"]:
    builder = args[args.index("--name") + 1]
    node = args[args.index("--node") + 1]
    volume = state / (node + "_state")
    volume.mkdir(exist_ok=True)
    counter = volume / "uses"
    counter.write_text(str(int(counter.read_text()) + 1 if counter.exists() else 1))
    (state / ("buildx_buildkit_" + node)).write_text(builder)
elif args[:3] == ["buildx", "inspect", "--bootstrap"]:
    if args[-1] != "default":
        sys.exit(int(os.environ.get("CACHE_TEST_BOOTSTRAP_EXIT", "0")))
elif args[:2] == ["buildx", "rm"]:
    for container in state.glob("buildx_buildkit_*"):
        if container.read_text() == args[-1]:
            container.unlink()
            if "--keep-state" not in args:
                import shutil
                shutil.rmtree(state / (container.name.removeprefix("buildx_buildkit_") + "_state"))
else:
    raise SystemExit("Unexpected docker arguments: " + repr(args))
''')
        docker.chmod(0o755)

    def start(self, name, **overrides):
        run = self.root / name
        (run / "auth").mkdir(parents=True)
        (run / "reports").mkdir()
        (run / "build").mkdir()
        (run / "auth/secret").write_text("run-only credential")
        source = (SCRIPTS / "run-publication.sh").read_text()
        identity = source[source.index("# The BuildKit node identity"):source.index("# Source files must retain")]
        cleanup = source[source.index("cleanup() {"):source.index('export DOCKER_CONFIG=')]
        script = "\n".join([
            "set -euo pipefail",
            f"source {shlex.quote(str(SCRIPTS / 'prepare-builder.sh'))}",
            'run_dir="$CACHE_TEST_RUN"',
            'mode=${CACHE_TEST_MODE:-images}; command_mode=images; architecture=amd64',
            identity,
            "builder_created=false; agent_started=false; cargo_cache_lock_fd=''",
            "unset DANTE_VM_NATIVE_OWNER",
            cleanup,
            'export DOCKER_CONFIG="$run_dir/auth/docker" BUILDX_CONFIG="$run_dir/auth/buildx"',
            'mkdir -p "$DOCKER_CONFIG" "$BUILDX_CONFIG"',
            'uname() { if [[ "$1" == -s ]]; then printf Linux; else printf x86_64; fi; }',
            # Mock only the capacity probe; path validation uses real Python.
            'python3() { if [[ "$#" == 3 && "$2" == "$run_dir" && "$3" == "$CACHE_TEST_DOCKER_ROOT" ]]; then cat >/dev/null; else command python3 "$@"; fi; }',
            'prepare_builder "$run_dir" "$builder" "$architecture"',
            'mkdir -p "$DANTE_CARGO_CACHE_ROOT/registry"',
            'printf dependency > "$DANTE_CARGO_CACHE_ROOT/registry/retained"',
            'printf "%s" "$DANTE_CARGO_CACHE_ROOT" > "$run_dir/prepared"',
            'if [[ ${CACHE_TEST_HOLD:-false} == true ]]; then while [[ ! -f "$run_dir/release" ]]; do sleep 0.05; done; fi',
            'exit "${CACHE_TEST_EXIT:-0}"',
        ])
        env = dict(os.environ, PATH=str(self.bin) + os.pathsep + os.environ["PATH"],
                   DSX_CARGO_CACHE_ROOT=str(self.cache), DSX_WORKFLOW="images-publish-all",
                   CACHE_TEST_DOCKER_ROOT=str(self.state), CACHE_TEST_LOG=str(self.log),
                   CACHE_TEST_RUN=str(run))
        env.update(overrides)
        process = subprocess.Popen(["bash", "-c", script], env=env, text=True,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.addCleanup(lambda: process.poll() is None and process.kill())
        return process, run

    def finish(self, process, expected=0):
        stdout, stderr = process.communicate(timeout=15)
        self.assertEqual(process.returncode, expected, stdout + stderr)

    def events(self):
        return [json.loads(line) for line in self.log.read_text().splitlines()]

    def wait_prepared(self, process, run):
        deadline = time.monotonic() + 10
        while not (run / "prepared").exists():
            if process.poll() is not None or time.monotonic() > deadline:
                self.fail("Builder did not become ready: " + repr(process.communicate(timeout=1)))
            time.sleep(0.02)

    def test_failed_publication_retains_state_and_next_run_reuses_it_with_fresh_auth(self):
        first, run1 = self.start("first", CACHE_TEST_EXIT="27")
        self.finish(first, 27)
        self.assertFalse((run1 / "auth").exists())
        self.assertFalse((run1 / "build").exists())
        self.assertEqual((self.cache / "registry/retained").read_text(), "dependency")
        first_create = next(item for item in self.events() if item["args"][:2] == ["buildx", "create"])
        args = first_create["args"]
        node, builder = args[args.index("--node") + 1], args[args.index("--name") + 1]
        self.assertEqual((self.state / (node + "_state/uses")).read_text(), "1")
        # Model a daemon left by a later ungraceful cancellation.
        (self.state / ("buildx_buildkit_" + node)).write_text(builder)
        second, run2 = self.start("second")
        self.finish(second)
        creates = [item for item in self.events() if item["args"][:2] == ["buildx", "create"]]
        self.assertEqual(creates[0]["args"][2:6], creates[1]["args"][2:6])
        self.assertNotEqual(creates[0]["auth"], creates[1]["auth"])
        self.assertNotEqual(creates[0]["buildx"], creates[1]["buildx"])
        self.assertEqual((self.state / (node + "_state/uses")).read_text(), "2")
        self.assertFalse((run2 / "auth").exists())
        self.assertTrue(any(item["args"][:3] == ["container", "rm", "--force"] for item in self.events()))
        removals = [item["args"] for item in self.events() if item["args"][:2] == ["buildx", "rm"]]
        self.assertEqual(removals, [["buildx", "rm", "--keep-state", builder]] * 2)

    def test_bootstrap_failure_cleans_up_preserving_state_and_releasing_lock(self):
        process, run = self.start("bootstrap-failed", CACHE_TEST_BOOTSTRAP_EXIT="23")
        self.finish(process, 23)
        self.assertFalse((run / "auth").exists())
        self.assertEqual(len(list(self.state.glob("*_state"))), 1)
        self.assertFalse(list(self.state.glob("buildx_buildkit_*")))
        lock = next((self.cache / "locks").glob("*.lock"))
        with lock.open("a") as stream:
            fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)
            fcntl.flock(stream, fcntl.LOCK_UN)

    @unittest.skipUnless(shutil.which("flock"), "Host flock is required")
    def test_same_worker_waits_until_previous_cleanup_finishes(self):
        first, run1 = self.start("locked-first", CACHE_TEST_HOLD="true")
        self.wait_prepared(first, run1)
        second, run2 = self.start("locked-second")
        try:
            time.sleep(0.25)
            self.assertIsNone(second.poll())
            self.assertFalse(any(item["run"] == str(run2) for item in self.events()))
        finally:
            (run1 / "release").touch()
        self.finish(first)
        self.finish(second)
        events = self.events()
        first_cleanup = next(index for index, item in enumerate(events)
                             if item["run"] == str(run1) and item["args"][:2] == ["buildx", "rm"])
        second_start = next(index for index, item in enumerate(events) if item["run"] == str(run2))
        self.assertLess(first_cleanup, second_start)

    def test_relative_and_disposable_cache_roots_fail_before_docker(self):
        for name, cache in (("relative", "relative-cache"),
                            ("disposable", str(self.root / "disposable/build/cache"))):
            with self.subTest(name=name):
                process, run = self.start(name, DSX_CARGO_CACHE_ROOT=cache)
                self.finish(process, 1)
                self.assertFalse(self.log.exists())
                self.assertFalse((run / "build/cache").exists())


class NonBuildCacheTests(unittest.TestCase):
    setUp = lifecycle.PublicationTests.setUp
    make_mocks = lifecycle.PublicationTests.make_mocks
    python_script = staticmethod(lifecycle.PublicationTests.python_script)
    run_job = lifecycle.PublicationTests.run_job

    def test_inventory_does_not_initialize_cache_even_with_invalid_build_setting(self):
        result, events, _ = self.run_job("images", "images-inventory-all", DSX_CARGO_CACHE_ROOT="unused-relative")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(any(item["tool"] == "docker" for item in events))

    def test_charts_do_not_initialize_cargo_cache(self):
        cache = self.root / "unused-cache"
        result, events, _ = self.run_job("charts", "charts-publish", DSX_CARGO_CACHE_ROOT=str(cache))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(cache.exists())
        self.assertFalse(any(item["tool"] == "docker" for item in events))


if __name__ == "__main__":
    unittest.main()
