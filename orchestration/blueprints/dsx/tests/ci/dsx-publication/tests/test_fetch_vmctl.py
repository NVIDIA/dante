# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify pinned vmctl downloads, strict artifact parsing and atomic output."""

import copy
import gzip
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import struct
import subprocess
import tarfile
import tempfile
import unittest
from unittest import mock

from test_bundle_manifest import vm_report


SPEC = importlib.util.spec_from_file_location("fetch_vmctl", Path(__file__).resolve().parents[1] / "fetch-vmctl.py")
fetcher = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(fetcher)
REPOSITORY = "nvcr.io/example/team"
COMMIT = "a" * 40
KEY = "b" * 64


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def elf(architecture):
    result = bytearray(128)
    result[:7] = b"\x7fELF\x02\x01\x01"
    struct.pack_into("<H", result, 18, {"amd64": 62, "arm64": 183}[architecture])
    return bytes(result)


def fixture(architecture="arm64", members=None, config_change=None, trailer=b"", binary_arch=None):
    executables = {"vm": elf(binary_arch or architecture), "vm-library": elf(binary_arch or architecture) + b"library"}
    archive = io.BytesIO()
    with tarfile.open(fileobj=archive, mode="w", format=tarfile.PAX_FORMAT) as tar:
        for name, kind in members if members is not None else [(name, tarfile.REGTYPE) for name in executables]:
            info = tarfile.TarInfo(name)
            info.type, info.mode = kind, 0o755
            data = executables.get(name, b"extra")
            if kind == tarfile.REGTYPE:
                info.size = len(data)
                tar.addfile(info, io.BytesIO(data))
            else:
                info.linkname = "../outside"
                tar.addfile(info)
    raw = archive.getvalue() + trailer
    compressed = gzip.compress(raw, mtime=0)
    config = {"os": "linux", "architecture": architecture,
              "config": {"Labels": {"io.vm.artifact.schema": "vm.directory/registry/v1",
                         "io.vm.artifact.kind": "cli", "io.vm.artifact.inputs": KEY,
                         "io.vm.archive.sha256": digest(raw)[7:]}},
              "rootfs": {"type": "layers", "diff_ids": [digest(raw)]}}
    if config_change:
        config_change(config)
    config_bytes = json.dumps(config).encode()
    image = {"schemaVersion": 2, "mediaType": fetcher.OCI + "manifest.v1+json",
             "config": {"mediaType": fetcher.OCI + "config.v1+json", "size": len(config_bytes), "digest": digest(config_bytes)},
             "layers": [{"mediaType": fetcher.OCI + "layer.v1.tar+gzip", "size": len(compressed), "digest": digest(compressed)}]}
    entry = {"kind": "cli", "input_key": "sha256:" + KEY, "platform": "linux/" + architecture,
             "reference": REPOSITORY + "/vmctl-cli:" + fetcher.BUNDLE.VMCTL.TAGS.image_tag("inputs-" + KEY, "bundle-1.0.3"),
             "digest": digest(json.dumps(image).encode()),
             "executables": [{"path": "bin/" + name, "architecture": architecture, "sha256": digest(data)[7:]}
                             for name, data in executables.items()]}
    bundle = {"schema_version": 1, "complete": True, "publisher_commit": COMMIT, "tag": "bundle-1.0.3",
              "repository": REPOSITORY, "images": [{}], "charts": [{}], "vmctl": [entry]}
    return bundle, image, {digest(config_bytes): config_bytes, digest(compressed): compressed}, executables


class FetchTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        self.bundle = self.root / "bundle.json"
        self.output = self.root / "download"
        self.source = self.root / "source"
        self.source.mkdir()

    def prepare(self, *args, **kwargs):
        bundle, self.image, self.blobs, self.executables = fixture(*args, **kwargs)
        self.bundle.write_text(json.dumps(bundle))
        self.registry = mock.Mock()
        self.registry.resolve.return_value = bundle["vmctl"][0]["digest"]
        self.registry.manifest.return_value = self.image
        self.registry.blob.side_effect = lambda reference, path: path.write_bytes(self.blobs[reference.rpartition("@")[2]])
        return bundle

    def run_fetch(self, architecture="arm64"):
        with mock.patch.object(fetcher, "check_source") as source:
            result = fetcher.fetch(self.bundle, architecture, self.output, self.source, "auth.json", self.registry)
        source.assert_called_once_with(self.source, COMMIT)
        return result

    def test_publication_layout_round_trip(self):
        bundle = self.prepare()
        for name, data in self.executables.items():
            (self.source / name).write_bytes(data)
        layout = self.root / "layout"
        manifest = fetcher.BUNDLE.VMCTL.directory_layout(self.source, layout, "cli", KEY, "arm64")
        blobs = layout / "blobs/sha256"
        self.blobs = {"sha256:" + path.name: path.read_bytes() for path in blobs.iterdir()}
        self.registry.manifest.return_value = json.loads(self.blobs[manifest])
        self.registry.resolve.return_value = manifest
        bundle["vmctl"][0]["digest"] = manifest
        self.bundle.write_text(json.dumps(bundle))
        self.run_fetch()
        for name, data in self.executables.items():
            self.assertEqual((self.output / name).read_bytes(), data)

    def test_full_bundle_accepts_cli_and_requires_its_complete_vm_catalog(self):
        manifest, _, _, _ = fixture()
        vm = vm_report(manifest["tag"])
        manifest.update(schema_version=2, vm_profile={key: vm[key] for key in ("nico_source_revision", "runtime_image_registry")})
        manifest.update({key: vm[key] for key in ("vm_images", "vm_runtime", "vm_image_cache")})
        self.assertEqual(fetcher.select(manifest, "arm64"), manifest["vmctl"][0])
        manifest["vm_images"].pop()
        with self.assertRaisesRegex(ValueError, "five"):
            fetcher.select(manifest, "arm64")

    def assert_absent(self):
        self.assertFalse(self.output.exists())
        self.assertFalse(list(self.root.glob(".dante-vmctl-*")))

    def test_both_architectures_are_pinned_verified_and_installed_with_receipt(self):
        for architecture in ("amd64", "arm64"):
            with self.subTest(architecture=architecture):
                bundle = self.prepare(architecture)
                self.output = self.root / architecture
                result = self.run_fetch(architecture)
                entry = bundle["vmctl"][0]
                self.registry.manifest.assert_called_once_with(REPOSITORY + "/vmctl-cli@" + entry["digest"])
                self.assertTrue(all(call.args[0].startswith(REPOSITORY + "/vmctl-cli@sha256:")
                                    for call in self.registry.blob.call_args_list))
                receipt = json.loads((self.output / "selection.json").read_text())
                self.assertEqual(receipt["executables"], entry["executables"])
                self.assertEqual(receipt["input_key"], entry["input_key"])
                self.assertEqual(receipt["tag"], "bundle-1.0.3")
                self.assertEqual(result["local_vm_binary_path"], str(self.output / "vm"))
                for name, data in self.executables.items():
                    self.assertEqual((self.output / name).read_bytes(), data)
                    self.assertEqual((self.output / name).stat().st_mode & 0o777, 0o755)
                self.assertEqual({path.name for path in self.output.iterdir()}, {"vm", "vm-library", "selection.json"})

    def test_invalid_bundle_selection_rejected_before_registry_access(self):
        changes = [lambda b: b.update(complete=False), lambda b: b["vmctl"].append(copy.deepcopy(b["vmctl"][0])),
                   lambda b: b["vmctl"][0].update(platform="linux/amd64"),
                   lambda b: b["vmctl"][0].update(input_key="sha256:wrong"),
                   lambda b: b["vmctl"][0].update(reference=REPOSITORY + "/other:bundle-1.0.3"),
                   lambda b: b["vmctl"][0].update(digest="missing"),
                   lambda b: b["vmctl"][0]["executables"].pop(),
                   lambda b: b["vmctl"][0]["executables"][0].update(path="../vm"),
                   lambda b: b["vmctl"][0]["executables"][0].update(architecture="amd64")]
        for change in changes:
            with self.subTest(change=change):
                data = self.prepare(); change(data); self.bundle.write_text(json.dumps(data))
                with self.assertRaises(ValueError): self.run_fetch()
                self.assertFalse(self.registry.mock_calls)
                self.assert_absent()

    def test_changed_or_missing_alias_aborts_without_download(self):
        for value in (None, "sha256:" + "f" * 64):
            self.prepare(); self.registry.resolve.return_value = value
            with self.assertRaisesRegex(ValueError, "missing or its digest changed"): self.run_fetch()
            self.registry.blob.assert_not_called(); self.assert_absent()

    def test_schema_platform_inputs_and_diff_id_are_checked(self):
        changes = [lambda c: c.update(os="darwin"), lambda c: c.update(architecture="amd64"),
                   lambda c: c["config"]["Labels"].update({"io.vm.artifact.schema": "unsupported"}),
                   lambda c: c["config"]["Labels"].update({"io.vm.artifact.kind": "helpers"}),
                   lambda c: c["config"]["Labels"].update({"io.vm.artifact.inputs": "c" * 64}),
                   lambda c: c["rootfs"].update(diff_ids=["sha256:" + "f" * 64])]
        for change in changes:
            with self.subTest(change=change):
                self.prepare(config_change=change)
                with self.assertRaisesRegex(ValueError, "schema, build inputs"): self.run_fetch()
                self.assertEqual(self.registry.blob.call_count, 1); self.assert_absent()

    def test_config_and_compressed_layer_hashes_and_sizes_are_verified(self):
        for part in ("config", "layer"):
            with self.subTest(part=part):
                self.prepare()
                item = self.image["config"] if part == "config" else self.image["layers"][0]
                raw = self.blobs[item["digest"]]
                self.blobs[item["digest"]] = b"!" + raw[1:]
                with self.assertRaisesRegex(ValueError, "blob digest or size"): self.run_fetch()
                self.assert_absent()

    def test_unsupported_manifest_and_external_or_unbounded_descriptors_are_rejected(self):
        for field, value in [("mediaType", "application/zip"), ("size", 0), ("size", True),
                             ("size", fetcher.MAX_ARCHIVE + 1), ("urls", ["https://other.example/blob"]),
                             ("digest", "sha256:invalid")]:
            with self.subTest(field=field, value=value):
                self.prepare(); self.image["layers"][0][field] = value
                with self.assertRaisesRegex(ValueError, "descriptor"): self.run_fetch()
                self.registry.blob.assert_not_called(); self.assert_absent()
        self.prepare(); self.image["layers"].append(copy.deepcopy(self.image["layers"][0]))
        with self.assertRaisesRegex(ValueError, "unsupported OCI"): self.run_fetch()
        self.assert_absent()

    def test_uncompressed_hash_and_archive_limit_are_verified(self):
        def change(c):
            c["config"]["Labels"]["io.vm.archive.sha256"] = "f" * 64
            c["rootfs"]["diff_ids"] = ["sha256:" + "f" * 64]
        self.prepare(config_change=change)
        with self.assertRaisesRegex(ValueError, "Uncompressed"): self.run_fetch()
        self.assert_absent()
        self.prepare()
        with mock.patch.object(fetcher, "MAX_ARCHIVE", self.image["layers"][0]["size"] + 1):
            with self.assertRaisesRegex(ValueError, "archive exceeds"): self.run_fetch()
        self.assert_absent()

    def test_unsafe_duplicate_missing_and_trailing_tar_entries_are_rejected(self):
        for name, kind in [("../vm", tarfile.REGTYPE), ("/vm", tarfile.REGTYPE),
                           ("./vm", tarfile.REGTYPE), ("vm", tarfile.REGTYPE),
                           ("vm", tarfile.SYMTYPE), ("vm-library", tarfile.LNKTYPE), ("other", tarfile.REGTYPE)]:
            with self.subTest(name=name, kind=kind):
                self.prepare(members=[("vm", tarfile.REGTYPE), (name, kind)])
                with self.assertRaisesRegex(ValueError, "unsafe entry"): self.run_fetch()
                self.assert_absent()
        self.prepare(members=[("vm", tarfile.REGTYPE)])
        with self.assertRaisesRegex(ValueError, "missing a CLI"): self.run_fetch()
        self.prepare(trailer=b"hidden archive")
        with self.assertRaisesRegex(ValueError, "trailing entries"): self.run_fetch()
        self.assert_absent()

    def test_executable_hash_and_elf_architecture_are_checked(self):
        self.prepare(binary_arch="amd64")
        with self.assertRaisesRegex(ValueError, "ELF architecture"): self.run_fetch()
        data = self.prepare(); data["vmctl"][0]["executables"][0]["sha256"] = "f" * 64
        self.bundle.write_text(json.dumps(data))
        with self.assertRaisesRegex(ValueError, "executable digest"): self.run_fetch()
        self.assert_absent()

    def test_existing_output_and_source_tree_are_preserved(self):
        self.prepare(); self.output.mkdir(); (self.output / "keep").write_text("original")
        with self.assertRaisesRegex(ValueError, "new directory"): self.run_fetch()
        self.assertEqual((self.output / "keep").read_text(), "original")
        self.output = self.source / "output"
        with self.assertRaisesRegex(ValueError, "outside the clean source"): self.run_fetch()
        self.output = self.root / "link"; self.output.symlink_to(self.root / "absent")
        with self.assertRaisesRegex(ValueError, "new directory"): self.run_fetch()
        self.registry.blob.assert_not_called()

    def test_registry_errors_propagate_and_leave_no_partial_output(self):
        self.prepare(); self.registry.blob.side_effect = subprocess.CalledProcessError(1, ["oras"])
        with self.assertRaises(subprocess.CalledProcessError): self.run_fetch()
        self.assert_absent()


class SourceAndTransportTests(unittest.TestCase):
    def test_source_requires_matching_clean_commit(self):
        for head, dirty in [("b" * 40, ""), (COMMIT, "?? extra")]:
            with mock.patch.object(fetcher.subprocess, "check_output", side_effect=[head, dirty]):
                with self.assertRaisesRegex(ValueError, "clean source"): fetcher.check_source("source", COMMIT)
        with mock.patch.object(fetcher.subprocess, "check_output", side_effect=[COMMIT, ""]):
            fetcher.check_source("source", COMMIT)

    def test_oras_fetches_manifests_and_blobs_by_digest_without_executing_payloads(self):
        raw = b'{"schemaVersion":2}'
        ref = REPOSITORY + "/vmctl-cli@" + digest(raw)
        def run(args, **kwargs):
            Path(args[args.index("--output") + 1]).write_bytes(raw)
        with tempfile.TemporaryDirectory() as temporary, mock.patch.object(fetcher.subprocess, "run", side_effect=run) as call:
            registry = fetcher.Registry("private-auth.json")
            self.assertEqual(registry.manifest(ref), {"schemaVersion": 2})
            registry.blob(ref, Path(temporary) / "blob")
            self.assertEqual([item.args[0][:3] for item in call.call_args_list], [["oras", "manifest", "fetch"], ["oras", "blob", "fetch"]])
            self.assertTrue(all(item.args[0][-1] == ref and item.kwargs["check"] for item in call.call_args_list))
            with self.assertRaisesRegex(ValueError, "manifest digest"): registry.manifest(REPOSITORY + "/vmctl-cli@sha256:" + "f" * 64)


if __name__ == "__main__":
    unittest.main()
