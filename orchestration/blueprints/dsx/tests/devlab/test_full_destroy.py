# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("full_destroy", Path(__file__).resolve().parents[2] / "lib/devlab/assets/full_destroy.py")
cleanup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cleanup)


class FullDestroyTest(unittest.TestCase):
    def test_legacy_native_inputs_and_partial_attempt(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(Path, "home", return_value=Path(temp).resolve()):
            old = Path.home() / ".cache/dsx/devlab-rack"
            revision, recipe, source, squashfs = "b" * 40, "c" * 64, "d" * 64, "e" * 64
            repo = "registry:5000/nico/devlab"
            runtime = {"source": source, "repository": repo, "digest": "sha256:" + "1" * 64}
            selected = {}

            def add_role(role, parent, fingerprint, **fields):
                repository = repo + "-" + role
                inputs = json.dumps([repository, revision, parent, recipe, None]).encode()
                path = old / hashlib.sha256(inputs).hexdigest()
                path.mkdir(parents=True)
                image = repository + "@sha256:" + fingerprint
                (path / "receipt.json").write_text(json.dumps(dict(role=role, checkout=recipe,
                    fingerprint=fingerprint, publishedImage=image, **fields)))
                return {"fingerprint": fingerprint, "image": image}

            selected["host-os"] = add_role("host-os", squashfs, "2" * 64, properties={
                "dsx.role": "host-os", "dsx.nico.revision": revision, "dsx.source.squashfs.sha256": squashfs})
            partial = add_role("dpu-os", repo + "@" + runtime["digest"], "3" * 64)
            scout = old / ("scout-" + revision + "-" + recipe)
            scout.mkdir()
            (scout / "receipt.json").write_text(json.dumps({"role": "host-os-discovery",
                "nicoRevision": revision, "squashfsSHA256": squashfs}))
            other_scout = old / ("scout-" + revision + "-" + "4" * 64)
            other_scout.mkdir()
            (other_scout / "receipt.json").write_bytes((scout / "receipt.json").read_bytes())
            receipt = old / ("source-" + source + ".json")
            archive = old / ("runtime-" + source + ".tar")
            receipt.write_text(json.dumps(runtime))
            archive.touch()
            other = old / ("source-" + "5" * 64 + ".json")
            other.write_text(json.dumps({**runtime, "source": "5" * 64, "digest": "sha256:" + "6" * 64}))
            with patch.object(cleanup, "prune_images") as prune:
                cleanup.retire_cache("dante-lab", selected, "fleet", [partial["fingerprint"]])
                self.assertIn(partial["fingerprint"], prune.call_args.args[0])
                cleanup.retire_cache("dante-lab", selected, "fleet", [partial["fingerprint"]])
            self.assertEqual({p.name for p in old.iterdir()}, {".lock", other_scout.name, other.name})

    def test_matching_legacy_receipt_only(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(Path, "home", return_value=Path(temp).resolve()):
            old = Path.home() / ".cache/dsx/devlab-rack"
            fingerprint = "f" * 64
            ref = "spark:5000/nico/devlab-host-bmc@sha256:" + "a" * 64
            for key, image in (("a", ref), ("b", ref.replace("host-bmc", "dpu-bmc"))):
                path = old / (key * 64)
                path.mkdir(parents=True)
                (path / "receipt.json").write_text(json.dumps(dict(fingerprint=fingerprint, publishedImage=image)))
            selected = {"host-bmc": dict(fingerprint=fingerprint, image=ref)}
            discovery = old / ("scout-" + "c" * 40 + "-" + "d" * 64)
            discovery.mkdir()
            (discovery / "receipt.json").write_text(json.dumps({"role": "host-os-discovery"}))
            with patch.object(cleanup, "prune_images") as prune:
                cleanup.retire_cache("dante-lab", selected, "fleet")
                prune.assert_called_once_with({fingerprint: "host-bmc"}, "fleet", {"spark:5000/nico"}, ())
                cleanup.retire_cache("dante-lab", selected, "fleet")
            self.assertFalse((old / ("a" * 64)).exists())
            self.assertTrue((old / ("b" * 64)).exists())
            self.assertTrue(discovery.exists())

    def test_in_use_role_blocks_deletion(self):
        fp = "a" * 64
        image = dict(fingerprint=fp, properties={"dsx.role": "dpu-os"}, aliases=[])
        with patch.object(cleanup, "incus", return_value=json.dumps([image])) as incus, \
                patch.object(cleanup, "run", return_value=json.dumps([{"config": {"volatile.base_image": fp}}])):
            with self.assertRaisesRegex(ValueError, "still referenced"):
                cleanup.prune_images({fp: "dpu-os"}, "fleet", {"spark:5000/nico"})
            incus.assert_called_once_with("image", "list", "--format=json")

    def test_retire_site_images_matches_full_pins_and_ignores_absent(self):
        pins = [c * 64 for c in "abc"]
        images = [{"fingerprint": fp, "aliases": [{"name": "site-" + fp[:8]}]} for fp in pins[:2]]
        with patch.object(cleanup.shutil, "which", return_value="/usr/bin/incus"), \
                patch.object(cleanup, "incus", side_effect=[json.dumps(images), ""]) as incus, \
                patch.object(cleanup, "run", return_value="[]"):
            cleanup.prune_images({}, None, set(), [pins[1], pins[2], pins[1]])
            self.assertEqual([c.args for c in incus.call_args_list],
                             [("image", "list", "--format=json"), ("image", "delete", pins[1])])

    def test_image_consumers_block_all_selected_site_images(self):
        pins = [c * 64 for c in "ab"]
        for location in ("instance", "snapshot", "used_by"):
            with self.subTest(location=location):
                images = [{"fingerprint": fp} for fp in pins]
                instance = {"config": {}, "snapshots": [], "project": "other"}
                if location == "used_by":
                    images[1]["used_by"] = ["/1.0/profiles/other"]
                elif location == "snapshot":
                    instance["snapshots"].append({"config": {"volatile.base_image": pins[1]}})
                else:
                    instance["config"]["volatile.base_image"] = pins[1]
                with patch.object(cleanup.shutil, "which", return_value="/usr/bin/incus"), \
                        patch.object(cleanup, "incus", return_value=json.dumps(images)) as incus, \
                        patch.object(cleanup, "run", return_value=json.dumps([instance])):
                    with self.assertRaisesRegex(ValueError, "still referenced"):
                        cleanup.prune_images({}, None, set(), pins)
                    incus.assert_called_once_with("image", "list", "--format=json")

    def test_foreign_path_and_staging_marker_fail_before_cleaning(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(Path, "home", return_value=Path(temp).resolve()):
            root = Path.home() / "nico/lab"
            cfg = {"root": str(root), "builder": "dante-lab"}
            with self.assertRaisesRegex(ValueError, "dedicated"):
                cleanup.finalize({**cfg, "root": str(root.parent)})
            staged = root / "config/dpf"
            staged.mkdir(parents=True)
            (staged / ".dante-full-deploy-inputs").write_text("another lab")
            with self.assertRaisesRegex(ValueError, "ownership"):
                cleanup.finalize(cfg)
            self.assertTrue(staged.exists())
