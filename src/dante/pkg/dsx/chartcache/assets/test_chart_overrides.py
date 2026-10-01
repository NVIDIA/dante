# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Source chart overrides must retain each explicitly selected child's policy."""

import importlib.util
import io
import json
import os
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import yaml


spec = importlib.util.spec_from_file_location("chart_cache", Path(__file__).with_name("chart-cache.py"))
cache = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cache)


def archive(path, files):
    with tarfile.open(path, "w:gz") as output:
        for name, raw in files.items():
            raw = raw.encode() if isinstance(raw, str) else raw
            entry = tarfile.TarInfo(name)
            entry.size = len(raw)
            output.addfile(entry, io.BytesIO(raw))
    return path


class ChartOverrides(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.source = self.root / "source"
        self.child = self.source / "charts/child"
        self.child.mkdir(parents=True)
        (self.source / "Chart.yaml").write_text("apiVersion: v2\nname: parent\nversion: 1.0.0\n")
        (self.child / "Chart.yaml").write_text("apiVersion: v2\nname: child\nversion: 1.0.0\n")
        (self.child / "values.yaml").write_text("pristine: true\n")
        self.parent_meta, self.child_meta = cache.metadata(self.source), cache.metadata(self.child)
        self.parent_package = archive(self.root / "parent.tgz", {
            "parent/Chart.yaml": yaml.safe_dump({"apiVersion": "v2", "name": "parent", "version": self.parent_meta["version"],
                                                "annotations": {cache.SOURCE_DIGEST: self.parent_meta["source_digest"]}}),
            "parent/charts/child/Chart.yaml": "apiVersion: v2\nname: child\nversion: 1.0.0\n",
            "parent/charts/child/values.yaml": "from_parent: true\n",
        })

    def configuration(self, child):
        return patch.dict(os.environ, {"DANTE_CHART_CONFIG": json.dumps({"repository": "nvcr.io/org/team", "charts": {"child": child}})})

    def test_child_opt_out_keeps_pristine_subtree_on_parent_hit(self):
        with self.configuration({"enabled": False}), patch.object(cache, "pull_reference", return_value=self.parent_package) as pull:
            cache.hydrate(self.source)
        self.assertEqual(pull.call_count, 1)
        self.assertEqual((self.child / "values.yaml").read_text(), "pristine: true\n")

    def test_child_repository_override_is_resolved_after_parent_hit(self):
        child_package = archive(self.root / "child.tgz", {
            "child/Chart.yaml": yaml.safe_dump({"apiVersion": "v2", "name": "child", "version": self.child_meta["version"],
                                               "annotations": {cache.SOURCE_DIGEST: self.child_meta["source_digest"]}}),
            "child/values.yaml": "pristine: true\n", "child/selected-child-cache": "yes\n",
        })
        references = []
        def pull(reference, version, destination):
            references.append(reference)
            self.assertEqual((self.child / "values.yaml").read_text(), "pristine: true\n")
            return self.parent_package if reference.endswith("/parent") else child_package
        with self.configuration({"repository": "registry.example/child-team"}), patch.object(cache, "pull_reference", side_effect=pull):
            cache.hydrate(self.source)
        self.assertEqual(references, ["oci://nvcr.io/org/team/parent", "oci://registry.example/child-team/child"])
        self.assertTrue((self.child / "selected-child-cache").exists())
        self.assertEqual(yaml.safe_load((self.child / "Chart.yaml").read_text())["version"], "1.0.0")

    def test_explicit_version_uses_selected_package_metadata(self):
        child_package = archive(self.root / "child.tgz", {
            "child/Chart.yaml": "apiVersion: v2\nname: child\nversion: 2.0.0\nappVersion: selected\n",
            "child/values.yaml": "selected_version: true\n",
        })
        with self.configuration({"version": "2.0.0"}), patch.object(cache, "pull_reference", side_effect=[self.parent_package, child_package]) as pull:
            cache.hydrate(self.source)
        self.assertEqual(pull.call_args_list[1].args[1], "2.0.0")
        self.assertEqual(yaml.safe_load((self.child / "Chart.yaml").read_text())["version"], "2.0.0")
        self.assertEqual((self.child / "values.yaml").read_text(), "selected_version: true\n")

    def test_repository_only_override_still_checks_original_identity(self):
        bad_child = archive(self.root / "child.tgz", {
            "child/Chart.yaml": "apiVersion: v2\nname: child\nversion: 1.0.0\n",
            "child/values.yaml": "wrong_source: true\n",
        })
        with self.configuration({"repository": "registry.example/child-team"}), \
                patch.object(cache, "pull_reference", side_effect=[self.parent_package, bad_child]):
            with self.assertRaisesRegex(cache.ChartError, "provenance"):
                cache.hydrate(self.source)
        self.assertEqual((self.child / "values.yaml").read_text(), "pristine: true\n")

    def test_version_override_removes_obsolete_payload_but_keeps_ignored_paths(self):
        (self.child / "templates").mkdir()
        (self.child / "templates/removed.yaml").write_text("obsolete deployment\n")
        (self.child / "charts/retired").mkdir(parents=True)
        (self.child / "charts/retired/Chart.yaml").write_text("name: retired\nversion: 1.0.0\n")
        (self.child / ".helmignore").write_text("build/\n")
        (self.child / "build").mkdir()
        (self.child / "build/keep").write_text("ignored build output\n")
        # The parent identity changes with its child's pristine source, so its
        # package annotation must represent that exact input before the lookup.
        parent_meta = cache.metadata(self.source)
        parent_package = archive(self.root / "updated-parent.tgz", {
            "parent/Chart.yaml": yaml.safe_dump({"name": "parent", "version": parent_meta["version"],
                                                "annotations": {cache.SOURCE_DIGEST: parent_meta["source_digest"]}}),
            "parent/charts/child/Chart.yaml": "name: child\nversion: 1.0.0\n",
        })
        child_package = archive(self.root / "new-child.tgz", {
            "child/Chart.yaml": "name: child\nversion: 2.0.0\n",
            "child/values.yaml": "new: true\n",
            "child/templates/new.yaml": "new deployment\n",
        })
        with self.configuration({"version": "2.0.0"}), \
                patch.object(cache, "pull_reference", side_effect=[parent_package, child_package]) as pull:
            cache.hydrate(self.source)
        self.assertEqual(pull.call_count, 2, "removed old child dependencies must not be restored independently")
        self.assertFalse((self.child / "templates/removed.yaml").exists())
        self.assertFalse((self.child / "charts/retired").exists())
        self.assertEqual((self.child / "templates/new.yaml").read_text(), "new deployment\n")
        self.assertEqual((self.child / "build/keep").read_text(), "ignored build output\n")


if __name__ == "__main__":
    unittest.main()
