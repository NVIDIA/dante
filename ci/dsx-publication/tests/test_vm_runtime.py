# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import importlib.util
import json
from pathlib import Path
import subprocess
import struct
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import yaml

SPEC = importlib.util.spec_from_file_location("vm_runtime", Path(__file__).resolve().parents[1] / "publish-vm-runtime.py")
M = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(M)
REPO = "nvcr.io/example/team"
TAG = "bundle-1.0.3"


def digest(number):
    return "sha256:" + format(number, "064x")


def fixture(root, architecture="arm64"):
    working = root / "build/vms"
    runtime, cache = working / "dpf/runtime", working / "dpf/cache"
    for path in (runtime, cache):
        path.mkdir(parents=True)
        (path / ".dante-owned").write_text(str(path) + "\n")
    receipts = {}
    for name in sorted(M.PAYLOAD_FILES):
        category, relative = name.split("/", 1)
        target = cache / "artifacts" / ("a" * 64) / category
        target.mkdir(parents=True, exist_ok=True)
        if not (runtime / category).is_symlink():
            (runtime / category).symlink_to(target, target_is_directory=True)
        path = target / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        if name.startswith("bin/") or name in ("boot-artifacts/nico-local-tftpd", "boot-artifacts/firmware-installer", "boot-artifacts/host-firmware-installer"):
            machine = 183 if architecture == "arm64" or name.endswith("firmware-installer") else 62
            path.write_bytes(b"\x7fELF\x02\x01" + b"\0" * 12 + struct.pack("<H", machine))
        else:
            path.write_text("portable bytes: " + name)
        receipts[name] = M.VMCTL.file_digest(path)
    (runtime / "config.json").write_text('private host config and credentials')
    (runtime / "environment").write_text('PRIVATE_TOKEN=do-not-package')
    (runtime / "runtime-artifacts.json").write_text(json.dumps({"version": "v1", "sha256": receipts}))
    state = working / "state"
    state.mkdir()
    (state / "id_ed25519").write_text('private-key-not-in-payload')
    images, local, wanted = [], [], []
    for index, (name, image) in enumerate(M.vm_image_names(architecture).items(), 1):
        reference = M.image_destination(REPO, name, TAG, architecture)
        guest_arch = M.image_architecture(name, architecture)
        build_input = {"hash": digest(index), "manifest": {"schema": "vm.image.build-input/v1", "inputs": []}}
        images.append({"image": image, "reference": reference, "digest": digest(index + 10), "vm_hash": digest(index + 20), "architecture": guest_arch, "build_input": build_input})
        local.append({"tag": image, "hash": digest(index + 20), "arch": "aarch64" if guest_arch == "arm64" else "x86_64", "current": True, "build_input": build_input})
        wanted.append({"image": image, "destination": reference})
    # An intermediate parent must also get a bundle alias.
    local.append({"tag": "ubuntu26.04-native", "hash": digest(80), "arch": "aarch64", "current": True, "build_input": {"hash": digest(81)}})
    refs = {key: REPO + "/runtime:" + key + "-inputs" + "f" * width for key, width in M.RUNTIME_INPUTS.items()}
    report = {"report_version": 2, "complete": True, "planned": False, "error": "", "nico_source_revision": "b" * 40,
              "vm_images": images, "runtime": {"complete": True, "working_directory": str(working), "receipt_path": str(runtime / "runtime-artifacts.json"), "cache_images": refs}, "image_state_directory": str(state)}
    config = {"global": {"image_registry": {"repository": REPO, "artifact_publish": True}},
              "tasks": {"publish-nico-vm-images": {"images": wanted}, "build-nico-vm-images": {"image_tag": "b" * 40, "architecture": architecture}}}
    (root / "reports").mkdir()
    M.write_json(root / "reports/build-bundle.json", report)
    M.write_json(root / "reports/source.json", {"bundle_tag": TAG, "publisher_commit": "c" * 40})
    (root / "bundle.yaml").write_text(yaml.safe_dump(config))
    return report, config, local, runtime, cache


class RuntimePublicationTest(unittest.TestCase):
    def test_amd_profile_keeps_arm_dpu_disks_and_cni_with_native_host_outputs(self):
        with tempfile.TemporaryDirectory() as directory:
            report, config, local, directory, cache = fixture(Path(directory).resolve(), "amd64")
            sources = M.payload_sources(directory, cache)
            M.verify_payload_architecture(sources, "amd64")
            with self.assertRaisesRegex(ValueError, "wrong host or DPU architecture"):
                M.verify_payload_architecture(sources, "arm64")
            images = M.vm_inventory(report, config, REPO, TAG)
            self.assertEqual({entry["name"]: entry["architecture"] for entry in images},
                             {name: "arm64" if name in ("dpu-os", "dpu-target") else "amd64"
                              for name in M.vm_image_names("amd64")})
            self.assertTrue(all(":v2-amd64-" in entry["reference"] for entry in images))
            entries = M.cache_inventory(local, images, REPO, TAG)
            self.assertEqual({entry["architecture"] for entry in entries}, {"arm64", "amd64"})
            runtime, _ = M.runtime_inventory(report["runtime"]["cache_images"], REPO, TAG, "amd64")
            self.assertEqual({entry["key"]: entry["platform"] for entry in runtime},
                             {key: "linux/arm64" if key == "nico-dpf-ovs-cni" else "linux/amd64"
                              for key in M.RUNTIME_INPUTS})
            report["vm_images"][0]["architecture"] = "arm64"
            with self.assertRaises(ValueError):
                M.vm_inventory(report, config, REPO, TAG)

    def test_all_six_images_require_exact_bundle_and_build_identity(self):
        with tempfile.TemporaryDirectory() as directory:
            report, config, _, _, _ = fixture(Path(directory).resolve())
            images = M.vm_inventory(report, config, REPO, TAG)
            self.assertEqual(set(M.VM_IMAGES), {entry["name"] for entry in images})
            for change in ("missing", "wrong-tag", "wrong-arch", "no-inputs"):
                bad = copy.deepcopy(report)
                if change == "missing":
                    bad["vm_images"].pop()
                elif change == "wrong-tag":
                    bad["vm_images"][0]["reference"] += "-other"
                elif change == "wrong-arch":
                    bad["vm_images"][0]["architecture"] = "amd64"
                else:
                    bad["vm_images"][0]["build_input"] = None
                with self.assertRaises(ValueError, msg=change):
                    M.vm_inventory(bad, config, REPO, TAG)

    def test_runtime_alias_preserves_resolver_inputs_for_maximum_tag(self):
        refs = {key: REPO + "/runtime:" + key + "-inputs" + "a" * width for key, width in M.RUNTIME_INPUTS.items()}
        for tag in (TAG, "Release_" + "a" * 120):
            entries, selections = M.runtime_inventory(refs, REPO, tag)
            for entry in entries:
                selection = selections[entry["key"]]
                self.assertEqual(entry["reference"], REPO + "/" + selection["path"] + ":" + selection["tag"] + "-inputs" + entry["input_key"])
                self.assertLessEqual(len(entry["reference"].rsplit(":", 1)[1]), 128)
                self.assertLessEqual(len(entry["publication_reference"].rsplit(":", 1)[1]), 128)
        with self.assertRaises(ValueError):
            M.runtime_inventory(dict(refs, **{"nico-dpf-pxe-static": REPO + "/runtime:missing-inputs"}), REPO, TAG)

    def test_parent_cache_is_included_and_missing_selected_disk_is_fatal(self):
        with tempfile.TemporaryDirectory() as directory:
            report, config, local, _, _ = fixture(Path(directory).resolve())
            images = M.vm_inventory(report, config, REPO, TAG)
            entries = M.cache_inventory(local, images, REPO, TAG)
            self.assertEqual(7, len(entries))
            self.assertIn("ubuntu26.04-native", {entry["name"] for entry in entries})
            with self.assertRaises(ValueError):
                M.cache_inventory(local[1:], images, REPO, TAG)
            local.append(dict(local[0], hash=digest(99)))
            with self.assertRaises(ValueError):
                M.cache_inventory(local, images, REPO, TAG)

    def test_portable_archive_excludes_workspace_and_keys_and_is_deterministic(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            report, _, _, runtime, cache = fixture(root)
            self.assertEqual((runtime, cache), M.owned_runtime(report["runtime"]["working_directory"], report["runtime"]["receipt_path"], root))
            sources = M.payload_sources(runtime, cache)
            archive, files = M.package_payload(sources, {"publisher_commit": "a" * 40}, root / "payload")
            first = archive.read_bytes()
            archive, _ = M.package_payload(sources, {"publisher_commit": "a" * 40}, root / "payload")
            self.assertEqual(first, archive.read_bytes())
            with tarfile.open(archive) as tar:
                self.assertEqual(M.PAYLOAD_FILES | {"runtime-inputs.json"}, set(tar.getnames()))
                self.assertTrue(all(member.isfile() and member.uid == 0 and member.mtime == 0 for member in tar.getmembers()))
                self.assertNotIn(b"private-key", b"".join(tar.extractfile(member).read() for member in tar.getmembers()))
            self.assertEqual(set(files), M.PAYLOAD_FILES | {"runtime-inputs.json"})

    def canonical_inputs(self, report, config, tag=TAG):
        images = M.vm_inventory(report, config, REPO, TAG)
        for index, image in enumerate(images, 1):
            image["reference"] = REPO + "/nico-vm-" + image["name"] + ":" + M.TAGS.image_tag("v2-arm64", tag)
            image["cache_reference"] = REPO + "/vmctl-images:" + M.TAGS.image_tag("inputs-" + image["input_key"], tag)
            image["cache_digest"] = digest(100 + index)
        runtime, _ = M.runtime_inventory(report["runtime"]["cache_images"], REPO, tag)
        for index, entry in enumerate(runtime, 1):
            entry["digest"] = digest(200 + index)
        source = {"publisher_commit": "c" * 40, "bundle_tag": tag}
        return source, images, runtime

    def test_new_bundle_tag_preserves_canonical_metadata_and_exact_payload_bytes(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            report, config, _, runtime, cache = fixture(root)
            sources = M.payload_sources(runtime, cache)
            results = []
            for index, tag in enumerate((TAG, "Release_" + "a" * 120)):
                source, images, containers = self.canonical_inputs(report, config, tag)
                metadata = M.canonical_payload_metadata(source, report["nico_source_revision"], images, containers)
                archive, files = M.package_payload(sources, metadata, root / f"payload-{index}")
                self.assertNotIn(tag, json.dumps(metadata))
                self.assertTrue(all("@sha256:" in image["reference"] and "@sha256:" in image["cache_reference"]
                                    for image in metadata["vm_images"]))
                self.assertTrue(all("@sha256:" in entry["reference"] for entry in metadata["vm_runtime"]))
                results.append((metadata, archive.read_bytes(), files))
            self.assertEqual(results[0], results[1])

    def test_canonical_payload_changes_when_verified_source_or_artifact_inputs_change(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            report, config, _, runtime, cache = fixture(root)
            sources = M.payload_sources(runtime, cache)
            source, images, containers = self.canonical_inputs(report, config)
            revision = report["nico_source_revision"]

            def payload_digest(source, revision, images, containers, name):
                metadata = M.canonical_payload_metadata(source, revision, images, containers)
                archive, _ = M.package_payload(sources, metadata, root / name)
                return M.VMCTL.file_digest(archive)

            original = payload_digest(source, revision, images, containers, "original")
            for field in ("publisher", "nico", "disk", "disk-input", "cache", "container", "portable-file"):
                with self.subTest(field=field):
                    changed_source, changed_images, changed_containers = copy.deepcopy((source, images, containers))
                    changed_revision = revision
                    if field == "publisher":
                        changed_source["publisher_commit"] = "d" * 40
                    elif field == "nico":
                        changed_revision = "e" * 40
                    elif field == "disk":
                        changed_images[0]["digest"] = digest(901)
                    elif field == "disk-input":
                        changed_images[0]["build_input"]["hash"] = digest(902)
                        changed_images[0]["input_key"] = digest(902).removeprefix("sha256:")
                    elif field == "cache":
                        changed_images[0]["cache_digest"] = digest(903)
                    elif field == "container":
                        changed_containers[0]["digest"] = digest(904)
                    else:
                        sources["bin/bmc-proxy"].write_bytes(b"new verified portable binary")
                    self.assertNotEqual(original, payload_digest(changed_source, changed_revision,
                                                                 changed_images, changed_containers, field))

    def test_payload_rejects_changed_receipt_and_unowned_or_nested_links(self):
        for mode in ("changed", "truncated-cni", "unrecorded-boot", "deleted-boot", "nested-link", "outside-cache"):
            with self.subTest(mode=mode), tempfile.TemporaryDirectory() as directory:
                root = Path(directory).resolve()
                _, _, _, runtime, cache = fixture(root)
                path = runtime / "bin/bmc-proxy"
                if mode == "changed":
                    path.write_text("changed since verified build")
                elif mode == "truncated-cni":
                    (runtime / "cni/cni-image.tar.gz").write_bytes(b"truncated")
                elif mode == "unrecorded-boot":
                    (runtime / "boot-artifacts/extra.efi").write_bytes(b"unverified")
                elif mode == "deleted-boot":
                    receipt_path = runtime / "runtime-artifacts.json"
                    receipt = json.loads(receipt_path.read_text())
                    boot_file = runtime / "boot-artifacts/removed.efi"
                    boot_file.write_bytes(b"recorded EFI bytes")
                    receipt["sha256"]["boot-artifacts/removed.efi"] = M.VMCTL.file_digest(boot_file)
                    receipt_path.write_text(json.dumps(receipt))
                    boot_file.unlink()
                elif mode == "nested-link":
                    path.unlink()
                    path.symlink_to(runtime / "config.json")
                else:
                    (runtime / "bin").unlink()
                    (runtime / "bin").symlink_to(root, target_is_directory=True)
                with self.assertRaises(ValueError):
                    M.payload_sources(runtime, cache)

    def test_report_round_trip_verifies_images_aliases_parents_and_runtime(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            report, config, local, _, _ = fixture(root)
            images = M.vm_inventory(report, config, REPO, TAG)
            cache = M.cache_inventory(local, images, REPO, TAG)
            metadata, digests = {}, {}
            for entry in [*images, *cache]:
                ref = entry.get("canonical_reference", entry["reference"])
                digest_value = entry.get("digest", digest(500 + int(entry["input_key"], 16)))
                digests[ref] = digest_value
                metadata[M.pinned(ref, digest_value)] = {"manifest_digest": digest_value, "vm_hash": entry["vm_hash"], "arch": "aarch64", "build_input": entry["build_input"]}
            for reference in report["runtime"]["cache_images"].values():
                digests[reference] = digest(90)
            aliases = []

            class FakeRegistry:
                def __init__(self, authfile):
                    pass

                def resolve(self, reference):
                    return digests.get(reference)

                def alias(self, entry):
                    result = dict(entry, digest=digests[entry["canonical_reference"]])
                    aliases.append(result)
                    digests[result["reference"]] = result["digest"]
                    return result

                def verify_arm64(self, reference, expected):
                    if digests[reference] != expected:
                        raise ValueError("wrong platform digest")

                def publish_payload(self, reference, archive):
                    digests[reference] = digest(91)
                    return digest(91)

            def command(args, **kwargs):
                self.assertEqual(["image", "list", "--json"], args[-3:])
                return subprocess.CompletedProcess(args, 0, stdout=json.dumps(local).encode())

            with patch.object(M, "Registry", FakeRegistry), patch.object(M, "inspect_vm", side_effect=lambda binary, state, ref: metadata[ref]), patch.object(M.subprocess, "run", side_effect=command):
                result = M.publish(root, REPO, TAG, root / "auth.json")
            self.assertTrue(result["complete"])
            self.assertEqual(6, len(result["vm_images"]))
            self.assertEqual(7, len(result["vm_image_cache"]))
            self.assertEqual(4, len(result["vm_runtime"]))
            self.assertEqual(14, len(aliases))  # seven disks, six runtime aliases and the canonical payload
            self.assertNotIn(str(root), json.dumps(result))
            self.assertTrue((root / "reports/vm-images.json").is_file())
            spec = importlib.util.spec_from_file_location("bundle_runtime_test", Path(__file__).resolve().parents[1] / "bundle.py")
            bundle = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(bundle)
            bundle.validate_vm_catalog(dict(result, tag=TAG, vm_profile={key: result[key] for key in ("nico_source_revision", "runtime_image_registry")}))

    def test_wrong_remote_disk_identity_never_claims_complete(self):
        image = {"digest": digest(1), "vm_hash": digest(2), "build_input": {"hash": digest(3)}}
        for metadata in ({}, {"manifest_digest": digest(1), "vm_hash": digest(2), "arch": "x86_64", "build_input": image["build_input"]}):
            with self.assertRaises(ValueError):
                M.verify_vm(metadata, image)


if __name__ == "__main__":
    unittest.main()
