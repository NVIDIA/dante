# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise bundle cache policy at the actual shared shell-helper boundary."""

import importlib.util
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("require_private_images", ROOT / "require-private-images.py")
required = importlib.util.module_from_spec(spec)
spec.loader.exec_module(required)
SOURCE = (ROOT.parents[1] / required.SHELL_FILE).read_text()


def shell_helpers(content):
    return content.split("const shellHelpers = `\n", 1)[1].split("\n`\n", 1)[0]


class RequiredPrivateImagesTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="dante-private-images-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.calls = self.root / "calls"
        docker = self.root / "docker"
        docker.write_text('''#!/bin/bash
printf '%s\\n' "$*" >> "$PRIVATE_TEST_CALLS"
case "$1 $2" in
  'manifest inspect')
    printf '%s' "$PRIVATE_TEST_ERROR" >&2
    exit "$PRIVATE_TEST_INSPECT_STATUS" ;;
  'pull --platform') exit "$PRIVATE_TEST_PULL_STATUS" ;;
  'image inspect')
    if [ "$3" = --help ]; then printf '  --format string\\n';
    else printf '%s\\n' "$PRIVATE_TEST_ACTUAL_PLATFORM"; fi ;;
  'tag '*) exit 0 ;;
  *) exit 91 ;;
esac
''')
        docker.chmod(0o700)
        git = self.root / "git"
        git.write_text('#!/bin/bash\nprintf "source fallback\\n" >> "$PRIVATE_TEST_CALLS"\nexit 0\n')
        git.chmod(0o700)

    def pull(self, image, *, platform="linux/amd64", source=SOURCE, guarded=True,
             inspect_status=1, diagnostic="manifest unknown", pull_status=0, actual_platform=None):
        self.calls.unlink(missing_ok=True)
        helpers = shell_helpers(required.transform(source) if guarded else source)
        script = helpers + "\nsleep() { :; }\n" + (
            "if dante_pull_cached_image " + shlex.quote(image) + " " + shlex.quote(platform) + " local:cached; then\n"
            "  exit 0\nelse\n  status=$?\n"
            # Match all production consumers: only status 3 permits a source build.
            "  if [ \"$status\" -eq 3 ]; then git clone private-source; fi\n"
            "  exit \"$status\"\nfi\n"
        )
        result = subprocess.run(["bash", "-c", script], text=True, capture_output=True, check=False,
                                env={**os.environ, "PATH": str(self.root) + os.pathsep + os.environ["PATH"],
                                     "PRIVATE_TEST_CALLS": str(self.calls),
                                     "PRIVATE_TEST_ERROR": diagnostic,
                                     "PRIVATE_TEST_INSPECT_STATUS": str(inspect_status),
                                     "PRIVATE_TEST_PULL_STATUS": str(pull_status),
                                     "PRIVATE_TEST_ACTUAL_PLATFORM": actual_platform or platform})
        return result, self.calls.read_text()

    def test_all_private_images_fail_before_source_fallback_on_both_architectures(self):
        self.assertEqual(len(required.PRIVATE_IMAGE_KEYS), 19)
        for key in sorted(required.PRIVATE_IMAGE_KEYS):
            for architecture in ("amd64", "arm64"):
                with self.subTest(key=key, architecture=architecture):
                    reference = f"nvcr.io/team/nested/{key}:ma2-inputs-{architecture}"
                    result, calls = self.pull(reference, platform="linux/" + architecture)
                    self.assertEqual(result.returncode, 1, result.stderr)
                    self.assertIn("Publish the private images to NGC manually", result.stderr)
                    self.assertIn(reference, result.stderr)
                    self.assertEqual(calls, f"manifest inspect {reference}\n")

    def test_public_misses_still_allow_source_builds_in_mixed_groups(self):
        for key in ("rms", "rms-test-service", "rms-test-runner", "dante-local-run",
                    "nico-fleet-network", "auth-callout", "mono-new-public-component", "stratumsim-extra"):
            with self.subTest(key=key):
                result, calls = self.pull(f"nvcr.io/team/{key}:ma2-inputs-amd64")
                self.assertEqual(result.returncode, 3, result.stderr)
                self.assertIn("source fallback", calls)
                self.assertNotIn("private source builds are disabled", result.stderr)

    def test_existing_private_images_keep_platform_validation_and_local_aliases(self):
        for architecture in ("amd64", "arm64"):
            with self.subTest(architecture=architecture):
                image = f"nvcr.io/team/stratumsim:ma2-inputs-{architecture}"
                result, calls = self.pull(image, platform="linux/" + architecture,
                                          inspect_status=0, diagnostic="")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn(f"pull --platform linux/{architecture} {image}", calls)
                self.assertIn(f"tag {image} local:cached", calls)
                self.assertNotIn("source fallback", calls)

    def test_registry_errors_platform_mismatches_and_cancellation_do_not_become_misses(self):
        cases = (
            ({"diagnostic": "unauthorized: manifest unknown"}, 1),
            ({"diagnostic": "HTTP 503: manifest unknown"}, 1),
            ({"inspect_status": 143, "diagnostic": "cancelled"}, 143),
            ({"inspect_status": 0, "diagnostic": "", "actual_platform": "linux/arm64"}, 1),
            ({"inspect_status": 0, "diagnostic": "", "pull_status": 143}, 143),
        )
        for key in ("stratumsim", "rms"):
            for options, expected in cases:
                with self.subTest(key=key, options=options):
                    result, calls = self.pull(f"nvcr.io/team/{key}:tag", **options)
                    self.assertEqual(result.returncode, expected, result.stderr)
                    self.assertNotIn("source fallback", calls)
                    self.assertNotIn("Publish the private images to NGC manually", result.stderr)

    def test_exact_basename_match_handles_registry_ports_and_digest_references(self):
        for image in ("registry.example:5000/nested/stratumsim:tag",
                      "registry.example:5000/nested/stratumsim@sha256:" + "a" * 64):
            with self.subTest(image=image):
                result, calls = self.pull(image)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertNotIn("source fallback", calls)
        result, calls = self.pull("registry.example:5000/stratumsim/public-image:tag")
        self.assertEqual(result.returncode, 3, result.stderr)
        self.assertIn("source fallback", calls)

    def test_manual_publication_without_overlay_can_build_private_images(self):
        result, calls = self.pull("nvcr.io/team/stratumsim:manual", guarded=False)
        self.assertEqual(result.returncode, 3, result.stderr)
        self.assertIn("source fallback", calls)

    def test_transform_is_idempotent_and_does_not_mutate_other_helpers(self):
        transformed = required.transform(SOURCE)
        self.assertEqual(required.transform(transformed), transformed)
        self.assertEqual(transformed.replace(required.REPLACEMENT, required.ORIGINAL), SOURCE)

    def test_unknown_and_partial_cache_helpers_fail_closed(self):
        transformed = required.transform(SOURCE)
        for content in (SOURCE.replace(required.START, "changed_pull() {\n"),
                        SOURCE.replace(required.ORIGINAL, "changed cache miss"),
                        transformed.replace("return 1\n          ;;", "return 3\n          ;;"),
                        SOURCE + "\n" + required.MARKER):
            with self.subTest(content=content[-100:]), self.assertRaises(ValueError):
                required.transform(content)


if __name__ == "__main__":
    unittest.main()
