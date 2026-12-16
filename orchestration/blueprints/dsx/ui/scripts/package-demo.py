#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Package the freshly built UI, portable runtime and complete DSX plugin."""

import argparse
import hashlib
import json
from pathlib import Path
import zipfile


DSX = Path(__file__).resolve().parent.parent
PLUGIN_NAME = "dsx-codex-plugin"


def plugin_files(root):
    # Deliberately include source/documentation, never local connection registries,
    # developer caches, environment files or credentials from a user's home.
    paths = [root / name for name in ("README.md", "AGENTS.md")]
    extensions = {".py", ".md", ".json", ".yaml", ".yml", ".html", ".license", ".cjs", ".js", ".css"}
    for directory in (".codex-plugin", "skills", "scripts", "docs", "tests", "evals"):
        for path in sorted((root / directory).rglob("*")):
            if "__pycache__" in path.parts or path.suffix == ".pyc":
                continue
            if path.is_symlink() or (path.is_file() and path.suffix not in extensions):
                raise SystemExit(f"Unexpected plugin file: {path.relative_to(root)}")
            if path.is_file():
                paths.append(path)
    files = {path.relative_to(root).as_posix(): path.read_bytes() for path in sorted(paths)}
    license_path = root / "LICENSE"
    files["LICENSE"] = (license_path if license_path.is_file() else legal_root() / "LICENSE").read_bytes()
    manifest_name = ".codex-plugin/plugin.json"
    manifest = json.loads(files[manifest_name])
    if manifest.get("name") != PLUGIN_NAME or not any(name.endswith("/SKILL.md") for name in files):
        raise SystemExit("DSX plugin manifest or skills are missing.")
    digest = hashlib.sha256()
    for name, content in sorted(files.items()):
        digest.update(name.encode() + b"\0" + content + b"\0")
    # An artifact content identifier keeps rebuilds reproducible while ensuring
    # Codex refreshes its versioned cache when bundled plugin contents change.
    manifest["version"] = manifest["version"].split("+", 1)[0] + "+codex.demo." + digest.hexdigest()[:20]
    files[manifest_name] = (json.dumps(manifest, indent=2) + "\n").encode()
    return files


def legal_root():
    # Both a source checkout and an assembled blueprint carry these files together.
    for parent in DSX.parents:
        if (parent / "LICENSE").is_file() and (parent / "THIRD_PARTY_NOTICE").is_file():
            return parent
    raise SystemExit("Missing DSX license and third-party notice.")


def package(output, hq_config=None):
    ui = DSX / "nico-ui"
    dist = ui / "dist"
    if not (dist / "index.html").is_file():
        raise SystemExit("Run src/dsx/make-dsx-demo-installer to build the web client first.")
    files = {}
    for path in sorted(dist.rglob("*")):
        relative = path.relative_to(dist)
        if path.is_symlink() or (path.is_file() and ((path.suffix not in (".js", ".html", ".css", ".svg", ".png", ".license", ".txt") and not path.name.endswith("-LICENSE")) or any(part.startswith(".") for part in relative.parts))):
            raise SystemExit("Unexpected file in dist; rebuild it before packaging.")
        if path.is_file():
            files["web/" + relative.as_posix()] = path.read_bytes()
    for name in ("run.sh", "demo-env.sh", "server.py", "kubernetes.py", "terminal.py", "pty_child.py", "README.md", "SETUP.md", "HQ.md", "CONFIGURATION.md", "STATION.md", "demo.env.example",
                 "install-codex-plugin.sh", "install-codex-plugin.py", "launch-codex.sh", "codex_nvcf.py", "codex_demo_access.py", "codex_nvcf_compat.py", "QWEN.md", "NVCF.md"):
        files[name] = (ui / "portable" / name).read_bytes()
    # Always generate the editable file from the public template, never a local
    # deployment's demo.env with credentials.
    files["demo.env"] = files["demo.env.example"]
    vendor = ui / "portable/vendor"
    for path in sorted(vendor.rglob("*")):
        if "__pycache__" in path.parts or path.suffix == ".pyc":
            continue
        if path.is_symlink() or (path.is_file() and path.suffix not in (".py", ".txt") and path.name not in ("LICENSE", "py.typed")):
            raise SystemExit("Unexpected file in portable/vendor.")
        if path.is_file():
            files["vendor/" + path.relative_to(vendor).as_posix()] = path.read_bytes()
    for name in ("LICENSE", "THIRD_PARTY_NOTICE"):
        files[name] = (legal_root() / name).read_bytes()
    files["codex-marketplace/.agents/plugins/marketplace.json"] = (ui / "portable/marketplace.json").read_bytes()
    files["codex-marketplace/.agents/plugins/marketplace.json.license"] = (ui / "portable/marketplace.json.license").read_bytes()
    for name, content in plugin_files(DSX / PLUGIN_NAME).items():
        files[f"codex-marketplace/plugins/{PLUGIN_NAME}/{name}"] = content
    if hq_config is not None:
        # The organizer explicitly supplies these nonsecret settings. Never
        # recursively copy a deployment directory or any generated credentials.
        for name in ("hq.env", "hq-profile-template.json"):
            path = Path(hq_config) / name
            if path.is_symlink() or not path.is_file():
                raise SystemExit(f"HQ configuration requires a regular {name} file.")
            files[name] = path.read_bytes()
        for name in ("setup-hq.sh", "prepare-hq.py", "launch-hq.sh", "hq-token.py"):
            files[name] = (ui / "portable/hq" / name).read_bytes()
    output = Path(output).resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    temporary = output.with_suffix(output.suffix + ".tmp")
    with zipfile.ZipFile(temporary, "w", zipfile.ZIP_DEFLATED) as archive:
        for name, content in sorted(files.items()):
            info = zipfile.ZipInfo("dsx-demo/" + name)
            info.create_system = 3
            mode = 0o100600 if name in ("demo.env", "hq.env") else 0o100755 if name in ("run.sh", "install-codex-plugin.sh", "launch-codex.sh", "setup-hq.sh", "launch-hq.sh") else 0o100644
            info.external_attr = mode << 16
            info.compress_type = zipfile.ZIP_DEFLATED
            archive.writestr(info, content)
    temporary.replace(output)
    digest = hashlib.sha256(output.read_bytes()).hexdigest()
    output.with_suffix(output.suffix + ".sha256").write_text(digest + "  " + output.name + "\n")
    print(f"Packaged {len(files)} files: {output}")
    print("Web runtime: Bash + Python 3.10+, OpenSSH for remote hosts, and kubectl where Kubernetes collection runs. Plugin installation also needs the Codex CLI.")
    print("No DANTE or deployment credentials included.")
    if hq_config is not None:
        print("HQ settings included; run bash launch-hq.sh to install, check and open the demo.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=DSX / "artifacts/dsx-demo-installer.zip")
    parser.add_argument("--hq-config", type=Path,
                        help="Private directory containing nonsecret hq.env and hq-profile-template.json")
    args = parser.parse_args()
    package(args.output, args.hq_config)
