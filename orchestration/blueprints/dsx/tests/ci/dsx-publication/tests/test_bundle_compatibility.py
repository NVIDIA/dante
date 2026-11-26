# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import unittest


SPEC = importlib.util.spec_from_file_location(
    "bundle_compatibility", Path(__file__).resolve().parents[1] / "bundle-compatibility.py")
C = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(C)


class CompatibilityTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.git("init", "-q")
        self.git("config", "user.name", "Bundle fixture")
        self.git("config", "user.email", "fixture@example.invalid")
        self.write("README.md", "fixture\n")
        self.base = {"publisher_commit": self.commit()}

    def git(self, *arguments):
        return subprocess.run(["git", "-C", str(self.root), *arguments], check=True,
                              capture_output=True, text=True).stdout.strip()

    def write(self, name, value="changed\n"):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(value)

    def commit(self):
        self.git("add", ".")
        self.git("-c", "core.hooksPath=/dev/null", "commit", "-qm", "fixture")
        return self.git("rev-parse", "HEAD")

    def validate(self, nico=False, vmctl=False):
        C.validate(self.root, self.base, {"build_vm_images": nico, "build_vmctl": vmctl})

    def test_unrelated_source_changes_allow_inheritance(self):
        self.write("src/dante/tasks/dsx/deploy_launch_layer/lib.go")
        self.commit()
        self.validate()

    def test_vmctl_cli_changes_require_vmctl_but_not_nico(self):
        self.write("src/vm/internal/cli/status.go")
        self.commit()
        with self.assertRaisesRegex(ValueError, "select vmctl .*status.go"):
            self.validate()
        self.validate(vmctl=True)

    def test_nico_recipe_changes_require_nico_but_not_vmctl(self):
        self.write(C.NICO_DPF + "assets/dpu/Image.pkr.hcl")
        self.commit()
        with self.assertRaisesRegex(ValueError, "select nico .*Image.pkr.hcl"):
            self.validate(vmctl=True)
        self.validate(nico=True)

    def test_vm_disk_format_changes_require_both_components(self):
        self.write("src/vm/internal/imageartifact/artifact.go")
        self.commit()
        with self.assertRaisesRegex(ValueError, "select nico,vmctl"):
            self.validate()
        with self.assertRaisesRegex(ValueError, "select nico "):
            self.validate(vmctl=True)
        self.validate(nico=True, vmctl=True)

    def test_shared_helper_changes_require_vmctl_even_with_nico_selected(self):
        for path in (C.REFERENCE + "examples/nico-local-dpf/src/bmc-proxy/main.go.txt",
                     C.NICO_VM + "assets/adapter/helper-cache.sh",
                     C.NICO_DPF + "assets/host/Image.pkr.hcl"):
            self.write(path)
        self.commit()
        with self.assertRaisesRegex(ValueError, "select vmctl "):
            self.validate(nico=True)

    def test_blueprint_owned_inputs_require_rebuild(self):
        self.write("blueprints/dsx/lib/nico_vm/assets/adapter/helper-cache.sh")
        self.write("blueprints/dsx/assets/vm/internal/image/cache.go")
        self.commit()
        with self.assertRaisesRegex(ValueError, "select nico,vmctl"):
            self.validate()
        self.validate(nico=True, vmctl=True)

    def test_blueprint_manifest_changes_invalidate_inherited_inputs(self):
        self.write("blueprints/dsx/blueprint.yaml", "{}")
        self.commit()
        with self.assertRaisesRegex(ValueError, "select nico,vmctl"):
            self.validate()

    def test_snapshot_manifest_resolves_from_nested_staging_directory(self):
        path = "blueprints/dsx/lib/nico_vm/assets/reference/manifest.json"
        self.write(path, json.dumps({"files": [{"path": "go.mod", "storage": "go.mod.txt", "sha256": "a" * 64}]}))
        revision = self.commit()
        stage = self.root / ".build/dsx"
        stage.mkdir(parents=True)
        self.assertEqual(C.snapshot_inputs(stage, revision), {"go.mod": ("go.mod.txt", "a" * 64)})

    def test_tests_and_docs_do_not_require_component_rebuilds(self):
        for path in ("src/vm/internal/image/cache_test.go", "src/vm/docs/cache.md",
                     C.NICO_VM + "client_test.go", C.NICO_VM + "README.md",
                     C.NICO_VM + "dpf_test_assets/test_runtime.py",
                     "ci/vmctl-artifacts/tests/test_build.py",
                     C.REFERENCE + "pkg/device/device_test.go.txt"):
            self.write(path)
        self.commit()
        self.validate()

    def test_deleted_input_is_also_rejected(self):
        path = "src/vm/internal/imageartifact/artifact.go"
        self.write(path)
        self.base["publisher_commit"] = self.commit()
        (self.root / path).unlink()
        self.commit()
        with self.assertRaisesRegex(ValueError, "select nico "):
            self.validate(vmctl=True)

    def test_snapshot_manifest_only_checks_consumed_vmctl_inputs(self):
        recipe = {"path": "examples/nico-local-dpf/dpu/Image.pkr.hcl",
                  "storage": "_dpf/dpu/Image.pkr.hcl", "sha256": "a" * 64}
        helper = {"path": "examples/nico-local-dpf/src/helper/main.go",
                  "storage": "examples/nico-local-dpf/src/helper/main.go.txt", "sha256": "b" * 64}
        self.write(C.MANIFEST, json.dumps({"files": [recipe, helper]}))
        self.base["publisher_commit"] = self.commit()
        recipe["sha256"] = "c" * 64
        self.write(C.MANIFEST, json.dumps({"files": [recipe, helper]}))
        self.commit()
        self.validate(nico=True)
        helper["sha256"] = "d" * 64
        self.write(C.MANIFEST, json.dumps({"files": [recipe, helper]}))
        self.commit()
        with self.assertRaisesRegex(ValueError, "select vmctl .*manifest.json"):
            self.validate(nico=True)

    def test_missing_base_commit_requests_full_history(self):
        self.base["publisher_commit"] = "f" * 40
        with self.assertRaisesRegex(ValueError, "unavailable locally; fetch the full source history"):
            self.validate(vmctl=True)

    def test_same_commit_needs_no_rebuilds(self):
        self.validate()

    def test_selection_requires_boolean_flags(self):
        with self.assertRaisesRegex(ValueError, "boolean build_vm_images"):
            C.validate(self.root, self.base, {"build_vm_images": "false", "build_vmctl": False})


if __name__ == "__main__":
    unittest.main()
