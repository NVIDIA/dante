#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Adapt the reviewed native disk recipes to native offline provisioning.

python-hcl2 supplies syntax spans only. Packer evaluates every original HCL
expression, including nested templates and heredocs, when writing the plan.
"""

import argparse
import json
import os
from pathlib import Path
import re
import shlex

import hcl2


RECIPES = (
    "library/roots/ubuntu-24.04-arm64/build",
    "library/roots/ubuntu-26.04-arm64/build",
    "library/network/tor/arm64/build",
    "library/roots/ubuntu-26.04-amd64/build",
    "library/network/tor/amd64/build",
    "examples/nico-local-dpf/fabric",
    "examples/nico-local-dpf/host-os",
    "examples/nico-local/bmc",
    "library/dpu/build",
    "examples/nico-local-dpf/dpu",
)
IMPLEMENTATIONS = ("native-image-recipes.py", "native-image-builder.py", "native-image-container.sh", "native-image.Dockerfile")
IMAGE_ID = re.compile(r"(?:[A-Za-z0-9][A-Za-z0-9._:/-]*@)?sha256:[0-9a-f]{64}\Z")
SOURCE_FIELDS = {
    "iso_url", "iso_checksum", "disk_size", "output_directory", "vm_name",
    "use_backing_file", "format", "ssh_username", "cd_content",
}
# The omitted fields describe guest boot and SSH transport, which this adapter
# replaces. A new source option must be reviewed rather than silently ignored.
QEMU_FIELDS = SOURCE_FIELDS | {
    "disk_image", "qemu_binary", "accelerator", "machine_type", "cpu_model",
    "efi_boot", "efi_firmware_code", "efi_firmware_vars", "efi_drop_efivars",
    "headless", "skip_compaction", "disk_discard", "disk_detect_zeroes", "memory",
    "cpus", "ssh_private_key_file", "ssh_timeout", "shutdown_command", "shutdown_timeout", "cd_label",
    "qemuargs", "disk_interface", "cdrom_interface", "net_device",
}


def text_span(text, node):
    return text[node.meta.start_pos:node.meta.end_pos]


def body(block):
    return block.children[-1]


def blocks(node):
    return [child for child in node.children if getattr(child, "data", "") == "block"]


def block_name(node):
    return str(node.children[0].children[0])


def labels(text, block):
    # Block labels in these recipes must be literal JSON strings, not templates.
    try:
        values = [json.loads(text_span(text, child)) for child in block.children[1:-1]]
    except (ValueError, TypeError) as error:
        raise ValueError("Native recipe requires literal block labels") from error
    if any(not isinstance(value, str) or "${" in value or "%{" in value for value in values):
        raise ValueError("Native recipe requires literal block labels")
    return values


def attributes(text, node):
    result = {}
    for child in node.children:
        kind = getattr(child, "data", "")
        if kind == "attribute":
            name = str(child.children[0].children[0])
            if name in result:
                raise ValueError("Repeated native recipe attribute: " + name)
            result[name] = child.children[-1]
        elif kind not in ("block", "new_line_or_comment"):
            raise ValueError("Unsupported native recipe syntax: " + str(kind))
    return result


def object_expression(fields):
    # Put expression boundaries on separate lines: heredoc terminators must
    # remain alone, and expression comments must not consume the next field.
    return "{\n" + "\n".join(json.dumps(key) + " = " + value + "\n" for key, value in fields.items()) + "}"


def transform(text, recipe, implementation_paths, builder_image):
    if recipe not in RECIPES:
        raise ValueError("Unsupported native image recipe: " + recipe)
    if not IMAGE_ID.fullmatch(builder_image):
        raise ValueError("Native builder image must be an immutable sha256 image ID or digest reference")
    tree = hcl2.parses(text)
    top = tree.children[0]
    top_blocks = blocks(top)
    if attributes(text, top):
        raise ValueError("Unexpected top-level native recipe attributes")
    if any(block_name(item) not in ("packer", "variable", "locals", "source", "build") for item in top_blocks):
        raise ValueError("Unsupported top-level native recipe block")
    sources = [item for item in top_blocks if block_name(item) == "source"]
    builds = [item for item in top_blocks if block_name(item) == "build"]
    packers = [item for item in top_blocks if block_name(item) == "packer"]
    if len(sources) != 1 or len(builds) != 1 or len(packers) != 1:
        raise ValueError("Native recipe requires exactly one source, build and packer block")
    source, build, packer = sources[0], builds[0], packers[0]
    source_labels = labels(text, source)
    if len(source_labels) != 2 or source_labels[0] != "qemu":
        raise ValueError("Native adapter only replaces one QEMU source")
    source_attrs = attributes(text, body(source))
    if blocks(body(source)) or set(source_attrs) - QEMU_FIELDS:
        raise ValueError("Unsupported QEMU source fields: " + str(sorted(set(source_attrs) - QEMU_FIELDS)))
    for name in ("iso_url", "iso_checksum", "output_directory", "vm_name", "ssh_username"):
        if name not in source_attrs:
            raise ValueError("Missing native source field: " + name)
    for name, expected in (("format", '"qcow2"'), ("disk_image", "true")):
        if name not in source_attrs or text_span(text, source_attrs[name]) != expected:
            raise ValueError("Native adapter requires qcow2 disk-image recipes")
    build_attrs = attributes(text, body(build))
    if set(build_attrs) != {"sources"}:
        raise ValueError("Unsupported native build attributes")
    if hcl2.loads("sources = " + text_span(text, build_attrs["sources"]))["sources"] != ["source.qemu." + source_labels[1]]:
        raise ValueError("Native build must select its single QEMU source")
    steps = []
    for step in blocks(body(build)):
        step_labels = labels(text, step)
        if block_name(step) != "provisioner" or len(step_labels) != 1 or blocks(body(step)):
            raise ValueError("Unsupported native build provisioner/block")
        kind = step_labels[0]
        attrs = attributes(text, body(step))
        if kind == "file":
            # Packer's generated=true delays source-file existence checks until
            # build time. The native executor always checks at that same stage.
            if "generated" in attrs:
                if text_span(text, attrs.pop("generated")) != "true":
                    raise ValueError("Unsupported generated file provisioner flag")
            allowed = {"source", "content", "destination"}
            required = "destination" in attrs and len({"source", "content"} & attrs.keys()) == 1
        elif kind == "shell":
            allowed = {"script", "inline", "environment_vars", "execute_command"}
            required = len({"script", "inline"} & attrs.keys()) == 1
        else:
            raise ValueError("Unsupported native provisioner: " + kind)
        if not required or set(attrs) - allowed:
            raise ValueError("Unsupported native " + kind + " provisioner fields")
        fields = {"type": json.dumps(kind), **{name: text_span(text, value) for name, value in attrs.items()}}
        if kind == "shell":
            fields.setdefault("environment_vars", "[]")
            fields.setdefault("execute_command", '""')
        steps.append(object_expression(fields))
    if not steps:
        raise ValueError("Native recipe has no provisioning steps")
    native_source = {name: text_span(text, source_attrs[name]) for name in sorted(SOURCE_FIELDS) if name in source_attrs}
    native_source.setdefault("use_backing_file", "false")
    native_source.setdefault("disk_size", '""')
    native_source.setdefault("cd_content", "{}")
    plan = object_expression({"schema_version": "1", "recipe": json.dumps(recipe),
                              "builder_image": "var.vm_native_builder_image",
                              "source": object_expression(native_source), "steps": "[\n" + ",\n".join(steps) + "\n]"})
    replacements = []
    cache_inputs = []
    for block in top_blocks:
        if block_name(block) == "variable" and labels(text, block) == ["vm_native_builder_image"]:
            raise ValueError("Native recipe was already adapted")
        if block_name(block) == "locals":
            attrs = attributes(text, body(block))
            if any(name.startswith("dante_native_") for name in attrs):
                raise ValueError("Native recipe was already adapted")
            if "vm_cache_inputs" in attrs:
                cache_inputs.append(attrs["vm_cache_inputs"])
    if len(cache_inputs) > 1:
        raise ValueError("Repeated vm_cache_inputs declaration")
    extra = json.dumps(implementation_paths)
    if cache_inputs:
        original = cache_inputs[0]
        replacements.append((original.meta.start_pos, original.meta.end_pos,
                             "jsonencode(concat(jsondecode(" + text_span(text, original) + "), " + extra + "))"))
        extra_local = ""
    else:
        extra_local = "\nlocals { vm_cache_inputs = jsonencode(" + extra + ") }\n"
    requirements = attributes(text, body(packer))
    if set(requirements) != {"required_version"} or any(block_name(item) != "required_plugins" for item in blocks(body(packer))):
        raise ValueError("Unsupported Packer requirements")
    replacements.append((packer.meta.start_pos, packer.meta.end_pos,
                         "packer { required_version = " + text_span(text, requirements["required_version"]) + " }"))
    replacements.append((source.meta.start_pos, source.meta.end_pos, '''source "file" "dante_native" {
  // The file builder applies Go templates to content. Preserve shell-provisioner
  // placeholders and literal template text until the native executor reads them.
  content = base64encode(jsonencode(local.dante_native_image_plan))
  target = "output/native-plan.json.b64"
}'''))
    executor = implementation_paths[IMPLEMENTATIONS.index("native-image-builder.py")]
    # vmctl invokes Packer with -force. The file builder only replaces the plan;
    # the native post-processor must also permit rebuilding its disk output.
    command = "python3 " + shlex.quote(executor) + " --force --encoded-plan output/native-plan.json.b64"
    replacements.append((build.meta.start_pos, build.meta.end_pos, '''build {
  sources = ["source.file.dante_native"]
  post-processors {
    post-processor "shell-local" { inline = [''' + json.dumps(command) + '''] }
    post-processor "artifice" {
      files = ["${local.dante_native_image_plan.source.output_directory}/${local.dante_native_image_plan.source.vm_name}"]
    }
  }
}'''))
    for start, end, value in sorted(replacements, reverse=True):
        text = text[:start] + value + text[end:]
    text += '''
variable "vm_native_builder_image" {
  type = string
  default = ''' + json.dumps(builder_image) + '''
  validation {
    condition = can(regex("^([A-Za-z0-9][A-Za-z0-9._:/-]*@)?sha256:[0-9a-f]{64}$", var.vm_native_builder_image))
    error_message = "Native builder must use an immutable image ID or digest."
  }
}
locals {
  dante_native_image_plan = ''' + plan + "\n}\n" + extra_local
    hcl2.parses(text)  # Reject malformed output before any recipe is replaced.
    return text


def configure(source, builder_image):
    source = Path(source).resolve()
    implementations = [source / "dante" / name for name in IMPLEMENTATIONS]
    for path in implementations:
        if path.is_symlink() or not path.is_file() or not path.resolve().is_relative_to(source):
            raise ValueError("Missing regular native builder implementation: " + str(path))
    prepared = []
    for name in RECIPES:
        recipe = source / name / "Image.pkr.hcl"
        if recipe.is_symlink() or not recipe.is_file() or not recipe.resolve().is_relative_to(source):
            raise ValueError("Missing regular native recipe: " + name)
        inputs = [os.path.relpath(path, recipe.parent) for path in implementations]
        prepared.append((recipe, transform(recipe.read_text(), name, inputs, builder_image)))
    for recipe, content in prepared:
        recipe.write_text(content)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("builder_image")
    arguments = parser.parse_args()
    configure(arguments.source, arguments.builder_image)
