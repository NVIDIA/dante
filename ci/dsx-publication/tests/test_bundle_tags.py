# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify user bundle identities survive component tag length constraints."""

import importlib.util
from pathlib import Path
import unittest


spec = importlib.util.spec_from_file_location("bundle_tags", Path(__file__).resolve().parents[1] / "bundle-tags.py")
tags = importlib.util.module_from_spec(spec)
spec.loader.exec_module(tags)


class BundleTagTests(unittest.TestCase):
    def test_accepts_complete_oci_grammar_without_normalizing_user_identity(self):
        for value in ("gg-test-1.0.0", "1", "001", "UPPER", "_", "under_score", "two..dots", "trailing.",
                      "release.01", "a" * 128):
            with self.subTest(value=value):
                self.assertEqual(tags.validate_tag(value), value)

    def test_rejects_invalid_or_non_ascii_bundle_tags(self):
        for value in ("", "a" * 129, "path/tag", "name:tag", "name+build", "white space", "tag\n",
                      "\ntag", ".leading", "-leading", "rélease", None, 1):
            with self.subTest(value=value), self.assertRaises(ValueError):
                tags.validate_tag(value)

    def test_readable_image_suffixes_preserve_existing_names(self):
        for suffix in ("demo", "gg-test-1.0.0", "123", "UPPER", "under_score", "two..dots", "trailing."):
            self.assertEqual(tags.image_tag("original", suffix), "original-" + suffix)
        self.assertEqual(tags.image_tag("a" * 120, "b" * 7), "a" * 120 + "-" + "b" * 7)

    def test_compact_names_fit_derived_and_native_limits_and_retain_complete_identity(self):
        original = "a" * 128
        bundle = "b" * 128
        results = []
        for limit in (52, 57, 122, 128):
            with self.subTest(limit=limit):
                result = tags.image_tag(original, bundle, limit)
                self.assertEqual(len(result), limit)
                self.assertRegex(result, tags.IMAGE_TAG)
                self.assertRegex(result, r"-b[0-9a-f]{32}$")
                self.assertEqual(tags.image_tag(original, bundle, limit), result)
                self.assertNotEqual(tags.image_tag(original[:-1] + "c", bundle, limit), result)
                self.assertNotEqual(tags.image_tag(original, bundle[:-1] + "c", limit), result)
                results.append(result)
        self.assertEqual(len({result.rsplit("-b", 1)[1] for result in results}), 1)

    def test_hash_identity_is_unambiguous_and_preserves_case(self):
        pairs = (("a-b", "c"), ("a", "b-c"), ("a", "B-c"), ("a", "b_c"), ("a", "b.c"))
        self.assertEqual(len({tags.component_digest(*pair) for pair in pairs}), len(pairs))

    def test_rejects_invalid_originals_and_limits_without_truncating_identity(self):
        for original in ("", "a" * 129, ".bad", "name:tag", "name+build"):
            with self.subTest(original=original), self.assertRaises(ValueError):
                tags.image_tag(original, "demo")
        for limit in (0, 34, 129, "52"):
            with self.subTest(limit=limit), self.assertRaises(ValueError):
                tags.image_tag("a" * 128, "b" * 128, limit)


if __name__ == "__main__":
    unittest.main()
