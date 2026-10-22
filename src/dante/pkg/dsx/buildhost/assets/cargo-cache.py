#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Apply the bundle's Cargo cache policy to an audited Dockerfile copy.

Download caches are shared by every recipe on a builder. Compiled artifacts are
isolated by recipe and target architecture. Cache mounts are deliberately below
CARGO_HOME: mounting the entire directory hides tools installed by base images.
"""

import argparse
from pathlib import Path
import re


MARKER = "# dante-cargo-cache: v1 "
BUILDERS = {
    "dev/docker/Dockerfile.build-container-x86_64",
    "dev/docker/Dockerfile.build-container-aarch64",
}
RELEASES = {
    "dev/docker/Dockerfile.release-container-sa-x86_64": "nico-services-amd64",
    "dev/docker/Dockerfile.release-container-aarch64": "nico-services-arm64",
}
CROSS = {
    "crates/machine-a-tron/Dockerfile": ("nico-mat-cross", "machine-a-tron"),
    "crates/bmc-mock/Dockerfile": ("nico-bmc-mock-cross", "bmc-mock"),
}
RMS = {"nv-rms/Dockerfile", "rms-test/Dockerfile.rms"}
DEVICE = "rms-test/Dockerfile.device-environment"
PXE = "dev/docker/Dockerfile.pxe-build-container"
RECIPES = BUILDERS | RELEASES.keys() | CROSS.keys() | RMS | {DEVICE, PXE}


def _require(condition, message):
    if not condition:
        raise ValueError("Unsupported Cargo recipe shape: " + message)


def _replace(text, old, new, count=1):
    _require(text.count(old) == count, "expected %d occurrence(s) of %r" % (count, old))
    return text.replace(old, new)


def _runs(text):
    """Yield shell RUN instructions, retaining comments within continuations."""
    lines = text.splitlines(keepends=True)
    offset = 0
    index = 0
    while index < len(lines):
        start = offset
        line = lines[index]
        index += 1
        offset += len(line)
        if not re.match(r"^RUN\s", line):
            continue
        while line.rstrip().endswith("\\"):
            _require(index < len(lines), "unfinished RUN instruction")
            line = lines[index]
            index += 1
            offset += len(line)
            if not line.strip() or line.lstrip().startswith("#"):
                # Docker ignores comment and blank lines in a continuation.
                line = "\\"
        yield start, offset, text[start:offset]


def _cargo_run(block):
    return bool(re.search(r"\bcargo\s+(?:install|build|test|bench|make|xtask)\b", block))


def _mounts(home, scope=None, target=None):
    mounts = [
        "--mount=type=cache,id=dante-cargo-registry-v1,target=%s/registry,sharing=locked" % home,
        "--mount=type=cache,id=dante-cargo-git-v1,target=%s/git,sharing=locked" % home,
    ]
    if scope:
        mounts.append("--mount=type=cache,id=dante-cargo-target-%s-${TARGETARCH}-v1,target=%s,sharing=locked" % (scope, target))
    return " \\\n    ".join(mounts)


def _mount(block, home, scope=None, target=None):
    _require("dante-cargo-" not in block, "partially applied Cargo cache mounts")
    return "RUN " + _mounts(home, scope, target) + " \\\n    " + block[4:]


def _rewrite(text, callback):
    for start, end, block in reversed(list(_runs(text))):
        text = text[:start] + callback(block) + text[end:]
    return text


def _target_arg(text):
    builder = re.search(r"(?mi)^FROM[^\n]*\bas builder\s*\n", text)
    _require(builder is not None, "missing builder stage")
    next_from = re.search(r"(?mi)^FROM\s", text[builder.end():])
    end = builder.end() + next_from.start() if next_from else len(text)
    if not re.search(r"(?m)^ARG TARGETARCH(?:\s|=|$)", text[builder.end():end]):
        text = text[:builder.end()] + "ARG TARGETARCH\n" + text[builder.end():]
    return text


def _install_recipe(text, home, cleanup):
    blocks = [block for _, _, block in _runs(text) if _cargo_run(block)]
    _require(len(blocks) == 1 and "cargo install " in blocks[0], "expected one tool-install RUN")

    def patch(block):
        if not _cargo_run(block):
            return block
        # The downloaded sources now live only in cache mounts and do not add
        # image size. Deleting them would erase the shared cache for all builds.
        block = _replace(block, cleanup, "")
        return _mount(block, home)

    return _rewrite(text, patch)


def _release_recipe(text, scope):
    blocks = [block for _, _, block in _runs(text) if _cargo_run(block)]
    _require(len(blocks) == 1 and "cargo make " in blocks[0], "expected one service-build RUN")
    _require("find /carbide/target/release -maxdepth 1 -type f" in blocks[0], "missing service artifact staging")
    _require("COPY --from=builder" in text and "/carbide/target/bin/" in text, "missing service COPY outputs")
    # Output must escape the cache mount before RUN ends, so COPY can see it.
    text = text.replace("/carbide/target/bin", "/dante-artifacts/bin")
    text = _replace(text, "  rm -rf /carbide/target/debug && \\\n", "")
    text = _replace(text, "  rm -rf /carbide/target/release && \\\n", "")
    text = _replace(text, 'echo "$(date): Deleted artifacts"', 'echo "$(date): Staged artifacts"')
    text = _target_arg(text)
    return _rewrite(text, lambda block: _mount(block, "/usr/local/cargo", scope, "/carbide/target") if _cargo_run(block) else block)


def _cross_recipe(text, old_scope, binary):
    blocks = [block for _, _, block in _runs(text) if _cargo_run(block)]
    _require(len(blocks) == 1 and "cargo build " in blocks[0], "expected one cross-build RUN")
    _require('cp "/cargo-target/${rust_target}/release/%s" /artifacts/%s' % (binary, binary) in blocks[0], "missing cross-build artifact staging")
    _require("COPY --from=builder /artifacts/" + binary in text, "missing cross-build COPY")

    def patch(block):
        if not _cargo_run(block):
            return block
        block = _replace(block, "--mount=type=cache,id=%s-cargo-home,target=/cargo-home,sharing=locked \\\n    " % old_scope, "")
        block = _replace(block, "--mount=type=cache,id=%s-cargo-target,target=/cargo-target,sharing=locked \\\n    " % old_scope, "")
        return _mount(block, "/cargo-home", binary, "/cargo-target")

    return _rewrite(_target_arg(text), patch)


def _rms_recipe(text, recipe):
    blocks = [block for _, _, block in _runs(text) if _cargo_run(block)]
    builds = [block for block in blocks if "cargo build " in block]
    _require(len(builds) == 1 and "--workspace" in builds[0], "expected one RMS workspace build")
    _require(all(any(command in block for command in ("cargo install ", "cargo build ", "cargo test ")) for block in blocks), "unknown RMS Cargo operation")
    for binary in ("rackmanagementservice", "nvfwupd"):
        text = _replace(text, "COPY --from=builder /app/target/release/" + binary,
                        "COPY --from=builder /artifacts/" + binary)

    def patch(block):
        if not _cargo_run(block):
            return block
        if "cargo install " in block:
            return _mount(block, "/usr/local/cargo")
        if "cargo build " in block:
            block = block.rstrip() + " \\\n    && install -d /artifacts \\\n    && install -m 0755 /app/target/release/rackmanagementservice /app/target/release/nvfwupd /artifacts\n"
        scope = "nv-rms" if recipe == "nv-rms/Dockerfile" else "rms-test"
        return _mount(block, "/usr/local/cargo", scope, "/app/target")

    return _rewrite(_target_arg(text), patch)


def _device_recipe(text):
    text = _replace(text, "--mount=type=cache,target=/usr/local/cargo/registry,sharing=locked",
                    "--mount=type=cache,id=dante-cargo-registry-v1,target=/usr/local/cargo/registry,sharing=locked")
    text = _replace(text, "--mount=type=cache,target=/usr/local/cargo/git,sharing=locked",
                    "--mount=type=cache,id=dante-cargo-git-v1,target=/usr/local/cargo/git,sharing=locked")
    text = _replace(text, "--mount=type=cache,target=/source/target,sharing=locked",
                    "--mount=type=cache,id=dante-cargo-target-device-environment-${TARGETARCH}-v1,target=/source/target,sharing=locked")
    _require("install -m 0755 target/ci/stratumsim target/ci/stratumsimctl /artifacts" in text, "missing device artifacts")
    return _target_arg(text)


def _validate_patched(text, recipe):
    blocks = [block for _, _, block in _runs(text) if _cargo_run(block)]
    _require(bool(blocks), "missing Cargo RUN")
    for block in blocks:
        for cache in ("registry", "git"):
            _require("id=dante-cargo-%s-v1," % cache in block, "missing shared " + cache + " mount")
        _require("cargo cache -r" not in block, "shared cache cleanup")
        _require(not re.search(r"rm\s+-rf\s+[^\s;]*(?:/registry|/target(?:/release|/debug)?)\b", block), "shared cache deletion")
        if "cargo install " not in block:
            _require("id=dante-cargo-target-" in block and "${TARGETARCH}" in block, "missing architecture-scoped target cache")
    _require(MARKER + recipe in text, "wrong recipe marker")


def patch_recipe(text, recipe):
    """Return a patched copy; unrelated recipes are unchanged, drift fails shut."""
    if recipe not in RECIPES:
        return text
    if MARKER in text:
        _validate_patched(text, recipe)
        return text
    if recipe in BUILDERS:
        text = _install_recipe(text, "/usr/local/cargo", " && \\\n\tcargo cache -r registry-index,registry-sources")
    elif recipe == PXE:
        text = _install_recipe(text, "/root/.cargo", " && \\\n\trm -rf /root/.cargo/registry")
    elif recipe in RELEASES:
        text = _release_recipe(text, RELEASES[recipe])
    elif recipe in CROSS:
        text = _cross_recipe(text, *CROSS[recipe])
    elif recipe in RMS:
        text = _rms_recipe(text, recipe)
    else:
        text = _device_recipe(text)
    # Keep Docker's syntax directive as the first line.
    lines = text.splitlines(keepends=True)
    lines.insert(1 if lines and lines[0].startswith("# syntax=") else 0, MARKER + recipe + "\n")
    text = "".join(lines)
    _validate_patched(text, recipe)
    return text


def write_recipe(source, destination, recipe):
    source, destination = Path(source), Path(destination)
    if source.resolve() == destination.resolve():
        raise ValueError("Cargo cache recipes must preserve the original Dockerfile")
    content = patch_recipe(source.read_text(), recipe)
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_text(content)
    return destination


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--recipe", required=True)
    parser.add_argument("--input", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    try:
        write_recipe(args.input, args.output, args.recipe)
    except ValueError as error:
        parser.exit(1, str(error) + "\n")


if __name__ == "__main__":
    main()
