#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check native recipe conversion and Packer's evaluated provisioning plans."""

import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

import hcl2


ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("native_recipes", ROOT / "assets/adapter/native-image-recipes.py")
ADAPTER = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ADAPTER)
executor_spec = importlib.util.spec_from_file_location("native_executor", ROOT / "assets/adapter/native-image-builder.py")
EXECUTOR = importlib.util.module_from_spec(executor_spec)
executor_spec.loader.exec_module(EXECUTOR)
IMAGE = "sha256:" + "a" * 64
PACKER = os.environ.get("DANTE_TEST_PACKER") or shutil.which("packer")


def original_recipes(recipes=ADAPTER.RECIPES):
    reference = ROOT / "assets/reference"
    manifest = json.loads((reference / "manifest.json").read_text())
    entries = {entry["path"]: entry["storage"] for entry in manifest["files"]}
    results = {}
    for recipe in recipes:
        storage = entries.get(recipe + "/Image.pkr.hcl")
        if storage is None and recipe == "examples/nico-local/bmc":
            path = ROOT / "assets/nico-local/bmc/Image.pkr.hcl"
        elif storage is None:
            raise ValueError("Missing recipe in source manifest: " + recipe)
        elif storage.startswith("_dpf/"):
            path = ROOT.parent / "nico_dpf/assets" / storage.removeprefix("_dpf/")
        else:
            path = reference / storage
        results[recipe] = path.read_text()
    return results


class NativeRecipeTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="dante-native-recipes-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.recipes = original_recipes()
        for recipe, content in self.recipes.items():
            path = self.root / recipe / "Image.pkr.hcl"
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(content)
        (self.root / "dante").mkdir()
        for name in ADAPTER.IMPLEMENTATIONS:
            (self.root / "dante" / name).write_text("# reviewed native implementation fixture\n")

    def prior_adapters(self):
        # Execute the same acceleration/cache transformations that configure.py
        # applies before native conversion, including their additional recipes.
        additional = ("library/network/tor/amd64/build", "library/roots/ubuntu-26.04-amd64/build",
                      "examples/nico-local-dpf/host", "examples/nico-local-dpf/dpu-target")
        for recipe, content in original_recipes(additional).items():
            path = self.root / recipe / "Image.pkr.hcl"
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(content)
        modules = {}
        for name in ("configure", "configure-vm-cache"):
            spec = importlib.util.spec_from_file_location(name, ROOT / "assets/adapter" / (name + ".py"))
            modules[name] = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(modules[name])
        modules["configure"].configure_image_build_acceleration(self.root)
        with mock.patch.dict(os.environ, DANTE_VM_ARTIFACT_REGISTRY="", DANTE_VM_ARTIFACT_PUBLISH="false", DANTE_VM_ARTIFACT_TAG=""):
            modules["configure-vm-cache"].configure(self.root, self.root / "state", "dpf")

    def test_native_conversion_follows_real_accelerator_and_cache_adapters(self):
        self.prior_adapters()
        for recipe in ADAPTER.RECIPES:
            self.assertIn("shutdown_timeout", (self.root / recipe / "Image.pkr.hcl").read_text())
        ADAPTER.configure(self.root, IMAGE)
        for recipe in ADAPTER.RECIPES:
            result = (self.root / recipe / "Image.pkr.hcl").read_text()
            self.assertIn('vm_ssh_identity = "instance"', result)
            self.assertIn("jsonencode(concat(jsondecode(", result)
            self.assertNotIn("shutdown_timeout", result)
        dpu = (self.root / "examples/nico-local-dpf/dpu/Image.pkr.hcl").read_text()
        self.assertIn("/usr/local/libexec/vm-library-authorize-key", dpu)

    def test_all_host_and_guest_recipes_preserve_metadata_and_ordered_provisioning(self):
        ADAPTER.configure(self.root, IMAGE)
        for recipe, original in self.recipes.items():
            with self.subTest(recipe=recipe):
                converted = (self.root / recipe / "Image.pkr.hcl").read_text()
                before, after = hcl2.loads(original), hcl2.loads(converted)
                self.assertEqual(before["variable"], after["variable"][:-1])
                self.assertEqual(before["locals"], after["locals"][:len(before["locals"])])
                self.assertEqual(list(after["source"][0]), ["file"])
                self.assertNotIn("required_plugins", after["packer"][0])
                self.assertEqual(after["build"][0]["sources"], ["source.file.dante_native"])
                # Original expressions and entire nested heredocs remain bytes
                # in the generated plan; no Python template evaluation occurs.
                old_tree = hcl2.parses(original)
                old_build = next(block for block in ADAPTER.blocks(old_tree.children[0]) if ADAPTER.block_name(block) == "build")
                positions = []
                for block in ADAPTER.blocks(ADAPTER.body(old_build)):
                    attributes = ADAPTER.attributes(original, ADAPTER.body(block))
                    for field in ("content", "script", "inline"):
                        if field in attributes:
                            value = ADAPTER.text_span(original, attributes[field])
                            self.assertIn(value, converted)
                    destination = attributes.get("destination")
                    if destination is not None:
                        positions.append(converted.index('"destination" = ' + ADAPTER.text_span(original, destination)))
                self.assertEqual(positions, sorted(positions))
                for name in ADAPTER.IMPLEMENTATIONS:
                    self.assertIn(name, converted)

    def test_existing_cache_inputs_are_extended_and_paths_are_relocatable(self):
        recipe = ADAPTER.RECIPES[0]
        path = self.root / recipe / "Image.pkr.hcl"
        path.write_text(path.read_text() + '\nlocals { vm_cache_inputs = jsonencode(["../provision.sh"]) }\n')
        ADAPTER.configure(self.root, IMAGE)
        converted = path.read_text()
        self.assertIn('jsonencode(concat(jsondecode(jsonencode(["../provision.sh"])),', converted)
        self.assertNotIn(str(self.root), converted)
        self.assertIn('"../../../../dante/native-image-builder.py"', converted)
        self.assertIn('default = "' + IMAGE + '"', converted)

    def test_unknown_recipe_provisioner_source_option_and_mutable_image_fail(self):
        recipe = ADAPTER.RECIPES[0]
        text = self.recipes[recipe]
        paths = ["../dante/" + name for name in ADAPTER.IMPLEMENTATIONS]
        bad = [
            (text, "library/not-reviewed", IMAGE),
            (text.replace('provisioner "file"', 'provisioner "ansible"', 1), recipe, IMAGE),
            (text.replace('  disk_image   = true', '  disk_image   = true\n  http_directory = "secrets"', 1), recipe, IMAGE),
            (text.replace('    script          = "../provision.sh"', '    script          = "../provision.sh"\n    pause_before = "10s"', 1), recipe, IMAGE),
            (text, recipe, "native-builder:latest"),
        ]
        for content, name, image in bad:
            with self.subTest(name=name, image=image), self.assertRaises(ValueError):
                ADAPTER.transform(content, name, paths, image)

    def test_all_recipes_validate_before_any_write_and_repeated_adaptation_fails(self):
        last = self.root / ADAPTER.RECIPES[-1] / "Image.pkr.hcl"
        last.write_text(last.read_text().replace('provisioner "shell"', 'provisioner "ansible"', 1))
        with self.assertRaisesRegex(ValueError, "Unsupported native provisioner"):
            ADAPTER.configure(self.root, IMAGE)
        self.assertEqual((self.root / ADAPTER.RECIPES[0] / "Image.pkr.hcl").read_text(), self.recipes[ADAPTER.RECIPES[0]])
        last.write_text(self.recipes[ADAPTER.RECIPES[-1]])
        ADAPTER.configure(self.root, IMAGE)
        first = (self.root / ADAPTER.RECIPES[0] / "Image.pkr.hcl").read_text()
        with self.assertRaises(ValueError):
            ADAPTER.configure(self.root, IMAGE)
        self.assertEqual((self.root / ADAPTER.RECIPES[0] / "Image.pkr.hcl").read_text(), first)

    def test_rejects_missing_or_symlinked_executor(self):
        executor = self.root / "dante/native-image-builder.py"
        executor.unlink()
        with self.assertRaisesRegex(ValueError, "Missing regular native builder"):
            ADAPTER.configure(self.root, IMAGE)
        executor.symlink_to(ROOT / "assets/adapter/native-image-recipes.py")
        with self.assertRaisesRegex(ValueError, "Missing regular native builder"):
            ADAPTER.configure(self.root, IMAGE)

    def recording_executor(self):
        # Use the production plan decoder/validator at the real Packer boundary;
        # only disk provisioning is replaced with a tiny output artifact.
        executor = self.root / "dante/native-image-builder.py"
        executor.write_text('''import importlib.util, pathlib, sys
sys.dont_write_bytecode = True
spec=importlib.util.spec_from_file_location("native_executor", ''' +
                           repr(str(ROOT / "assets/adapter/native-image-builder.py")) + ''')
module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
assert sys.argv[1:3] == ["--force", "--encoded-plan"] and len(sys.argv) == 4, sys.argv
plan=module.load_plan(pathlib.Path(sys.argv[3]), encoded=True)
out=pathlib.Path(plan["source"]["output_directory"])/plan["source"]["vm_name"]
out.parent.mkdir(parents=True,exist_ok=True);out.write_bytes(b"native-artifact-fixture")
''')

    def render_plan(self, recipe):
        binary = self.root / "staged-helper"
        binary.write_bytes(b"fixture helper")
        path = self.root / recipe
        document = hcl2.loads((path / "Image.pkr.hcl").read_text())
        env = {key: value for key, value in os.environ.items() if not key.startswith("PKR_VAR_")}
        env["CHECKPOINT_DISABLE"] = "1"
        env["PYTHONDONTWRITEBYTECODE"] = "1"
        env["PATH"] = str(Path(sys.executable).parent) + os.pathsep + env.get("PATH", "")
        for item in document["variable"]:
            name, declaration = next(iter(item.items()))
            if "default" not in declaration:
                value = str(binary) if name.endswith(("_binary", "_file")) else "fixture"
                if name == "vm_parent_url": value = str(self.root / "parent.qcow2")
                if name == "vm_parent_checksum": value = "sha256:" + "b" * 64
                if name == "vm_parent_virtual_size_bytes": value = "8589934592"
                env["PKR_VAR_" + name] = value
        for name in ("nico_host_arch", "nico_bmc_arch", "nico_fabric_arch"):
            env["PKR_VAR_" + name] = "aarch64"
        result = subprocess.run([PACKER, "build", "-color=false", "Image.pkr.hcl"], cwd=path, env=env,
                                capture_output=True, text=True, timeout=90)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertFalse((path / "output/native-plan.json").exists())
        plan = EXECUTOR.load_plan(path / "output/native-plan.json.b64", encoded=True)
        self.assertTrue((path / plan["source"]["output_directory"] / plan["source"]["vm_name"]).is_file())
        return plan

    @unittest.skipUnless(PACKER, "Packer validates evaluated plans when installed")
    def test_real_packer_renders_every_recipe_plan_without_building_guests(self):
        # Actual Packer evaluates the complete original expression/template
        # surface, including DPU heredocs and literal Go template markers.
        self.recording_executor()
        self.prior_adapters()
        expected_commands = {}
        for recipe in ADAPTER.RECIPES:
            original = hcl2.loads((self.root / recipe / "Image.pkr.hcl").read_text())
            expected_commands[recipe] = [step["shell"].get("execute_command", "")
                                         for step in original["build"][0]["provisioner"] if "shell" in step]
        ADAPTER.configure(self.root, IMAGE)
        for recipe in ADAPTER.RECIPES:
            with self.subTest(recipe=recipe):
                plan = self.render_plan(recipe)
                self.assertEqual(plan["schema_version"], 1)
                self.assertEqual(plan["recipe"], recipe)
                self.assertEqual(plan["builder_image"], IMAGE)
                self.assertEqual(plan["source"]["ssh_username"], "vm")
                self.assertEqual(plan["source"]["format"], "qcow2")
                self.assertNotIn("ssh_private_key_file", plan["source"])
                self.assertTrue(plan["steps"])
                self.assertEqual([step["execute_command"] for step in plan["steps"] if step["type"] == "shell"],
                                 expected_commands[recipe])
                for step in plan["steps"]:
                    if step["type"] == "shell":
                        self.assertIsInstance(step["environment_vars"], list)
                        if "inline" in step: self.assertIsInstance(step["inline"], list)

    @unittest.skipUnless(PACKER, "Packer validates evaluated plans when installed")
    def test_real_packer_preserves_literal_templates_through_actual_executor_decoder(self):
        recipe = ADAPTER.RECIPES[0]
        path = self.root / recipe / "Image.pkr.hcl"
        text = path.read_text()
        tree = hcl2.parses(text)
        build = next(block for block in ADAPTER.blocks(tree.children[0]) if ADAPTER.block_name(block) == "build")
        marker = '{{ .Path }} | {{ .Vars }} | {{ .Unknown }} | "quoted" | \\ | snowman ☃'
        command = "chmod +x '{{ .Path }}'; {{ .Vars }} sudo -E '{{ .Path }}'"
        content = "#!/bin/sh\n# " + marker + "\nprintf '%s\\n' '{{ .Path }}'\n"
        environment = ["LITERAL=" + marker]
        inline = ["printf '%s\\n' " + json.dumps(marker)]
        additions = '''
  provisioner "file" {
    content = %s
    destination = "/tmp/literal-templates"
  }
  provisioner "shell" {
    execute_command = %s
    environment_vars = %s
    inline = %s
  }
''' % tuple(json.dumps(value) for value in (content, command, environment, inline))
        text = text[:build.meta.end_pos - 1] + additions + text[build.meta.end_pos - 1:]
        self.assertIn("    CLOUD\n", text)
        text = text.replace("    CLOUD\n", "      # " + marker + "\n    CLOUD\n", 1)
        path.write_text(text)
        self.recording_executor()
        self.prior_adapters()
        ADAPTER.configure(self.root, IMAGE)
        plan = self.render_plan(recipe)
        self.assertEqual(plan["steps"][-2], {"type": "file", "content": content, "destination": "/tmp/literal-templates"})
        self.assertEqual(plan["steps"][-1], {"type": "shell", "execute_command": command,
                                             "environment_vars": environment, "inline": inline})
        self.assertIn(marker, plan["source"]["cd_content"]["user-data"])
        self.assertIn("{{ .Path }}", plan["steps"][-1]["execute_command"])
        self.assertIn("{{ .Vars }}", plan["steps"][-1]["execute_command"])

    @unittest.skipUnless(PACKER, "Packer validates repeated native output when installed")
    def test_real_packer_rebuild_replaces_output_only_after_success(self):
        # Exercise actual Packer, its generated command, and execute()/CLI.
        # Only Docker's disk producer is replaced: no guest, image pull, or
        # Docker daemon is needed to validate this repeated-output boundary.
        architecture = EXECUTOR.native_architecture()
        recipe = "library/roots/ubuntu-26.04-" + architecture + "/build"
        directory = self.root / recipe
        parent = self.root / "source.qcow2"
        parent.write_bytes(b"source disk fixture")
        for name in ADAPTER.IMPLEMENTATIONS:
            shutil.copy2(ROOT / "assets/adapter" / name, self.root / "dante" / name)
        source = '''
packer { required_version = ">= 1.14.0" }
source "qemu" "repeat" {
  iso_url = %s
  iso_checksum = %s
  disk_image = true
  format = "qcow2"
  ssh_username = "vm"
  output_directory = "output/disk"
  vm_name = "disk.qcow2"
}
build {
  sources = ["source.qemu.repeat"]
  provisioner "shell" { inline = ["true"] }
}
''' % (json.dumps(parent.as_uri()), json.dumps("sha256:" + EXECUTOR.digest(parent)))
        paths = [os.path.relpath(self.root / "dante" / name, directory) for name in ADAPTER.IMPLEMENTATIONS]
        (directory / "Image.pkr.hcl").write_text(ADAPTER.transform(source, recipe, paths, IMAGE))
        output = directory / "output/disk/disk.qcow2"
        bin_dir = self.root / "fake-bin"
        bin_dir.mkdir()
        docker = bin_dir / "docker"
        docker.write_text("#!" + sys.executable + "\n" + '''
import json, os, pathlib, platform, sys
args = sys.argv[1:]
if args[0] == "info":
    # The disk producer is fake; production still validates that Docker and
    # the caller have the same native architecture on ARM and AMD runners.
    print(platform.machine())
elif args[0] == "rm":
    pass
elif args[0] == "run" and args[args.index("--entrypoint") + 1] == "qemu-img":
    assert args[-5:-1] == ["info", "--output=json", "-f", "qcow2"]
    print(json.dumps({"format": "qcow2"}))
elif args[0] == "run" and args[args.index("--entrypoint") + 1] == "/bin/bash":
    architecture = {"aarch64": "arm64", "arm64": "arm64", "x86_64": "amd64", "amd64": "amd64"}[platform.machine()]
    assert args[args.index("--platform") + 1] == "linux/" + architecture
    mounts = [args[i + 1] for i, value in enumerate(args) if value == "--mount"]
    work = next(pathlib.Path(value.split("src=", 1)[1].split(",", 1)[0])
                for value in mounts if value.endswith(",dst=/work"))
    output = pathlib.Path(os.environ["NATIVE_TEST_OUTPUT"])
    previous = os.environ.get("NATIVE_TEST_PREVIOUS_VALUE")
    if previous is None:
        assert not output.exists(), "Unexpected initial output"
    else:
        assert output.read_bytes() == previous.encode(), "Prior output removed before replacement completed"
    (work / "result.qcow2").write_bytes(os.environ["NATIVE_TEST_BUILD_VALUE"].encode())
    if os.environ.get("NATIVE_TEST_FAIL") == "1":
        raise SystemExit(17)
    (work / "complete.json").write_text(json.dumps({"schema_version": 1, "complete": True}))
else:
    raise AssertionError("Unexpected Docker boundary invocation: " + str(args))
''')
        docker.chmod(0o755)
        env = {key: value for key, value in os.environ.items()
               if not key.startswith(("PKR_VAR_", "NATIVE_TEST_"))}
        env.update(CHECKPOINT_DISABLE="1", PYTHONDONTWRITEBYTECODE="1", NATIVE_TEST_OUTPUT=str(output),
                   PATH=os.pathsep.join((str(bin_dir), str(Path(sys.executable).parent), env.get("PATH", ""))))

        def build(value, previous=None, fail=False):
            attempt = dict(env, NATIVE_TEST_BUILD_VALUE=value, NATIVE_TEST_FAIL="1" if fail else "0")
            if previous is not None:
                attempt["NATIVE_TEST_PREVIOUS_VALUE"] = previous
            result = subprocess.run([PACKER, "build", "-force", "-color=false", "Image.pkr.hcl"],
                                    cwd=directory, env=attempt, capture_output=True, text=True, timeout=30)
            if not fail:
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual(output.read_bytes(), value.encode())
            else:
                self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertIn("failed (17)", result.stdout + result.stderr)
                self.assertEqual(output.read_bytes(), previous.encode())
            self.assertFalse(list(output.parent.glob("dante-native-image-*")))

        build("first completed disk")
        build("second completed disk", "first completed disk")
        build("incomplete replacement", "second completed disk", fail=True)
        self.assertEqual(parent.read_bytes(), b"source disk fixture")


if __name__ == "__main__":
    unittest.main()
