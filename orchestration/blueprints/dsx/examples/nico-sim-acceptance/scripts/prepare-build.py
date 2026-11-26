# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Prepare pinned source and build nicocli; never deploy or run acceptance tests."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import uuid

PACKAGE = Path(__file__).resolve().parents[1]


def run(args, **kwargs):
    return subprocess.check_output(args, text=True, **kwargs).strip()


def render_patch(config):
    site = config["site"]
    assert re.fullmatch(r"[A-Za-z0-9_.-]+", site) and "REPLACE" not in site
    os_id = str(uuid.UUID(config["operating_system_id"]))
    assert int(uuid.UUID(os_id)) != 0, "Supply the verified tenant-visible QA OS ID"
    lo, hi, auto = [config[key] for key in ("explicit_vni_min", "explicit_vni_max", "auto_only_vni")]
    assert all(isinstance(v, int) and 0 < v < 2**24 for v in (lo, hi, auto))
    assert lo <= hi and not lo <= auto <= hi
    patch = (PACKAGE / "patches/qa-r14.patch.in").read_text()
    for token, value in {"SITE_JSON": json.dumps(site), "OS_ID_JSON": json.dumps(os_id),
                         "VNI_MIN": str(lo), "VNI_MAX": str(hi), "AUTO_VNI": str(auto)}.items():
        patch = patch.replace("@" + token + "@", value)
    assert not re.search(r"@[A-Z_]+@", patch)
    return patch


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", type=Path, required=True, help="New output directory; existing paths are rejected")
    parser.add_argument("--config", type=Path, required=True)
    parser.add_argument("--qa-overlay", choices=["r14", "r15-candidate"], default="r14")
    parser.add_argument("--scope", choices=["retained-165", "original-193"], default="retained-165",
                        help="Explicit acceptance allowlist; original-193 restores every original case")
    args = parser.parse_args()
    config = json.loads(args.config.read_text())
    patch = render_patch(config)
    lock = json.loads((PACKAGE / "sources.lock.json").read_text())
    assert hashlib.sha256((PACKAGE / lock["qa"]["patch_template"]).read_bytes()).hexdigest() == lock["qa"]["patch_template_sha256"]
    assert platform.system() == "Linux" and platform.machine() in {"aarch64", "arm64"}, "Build on a Linux ARM64 worker"
    assert run(["go", "version"]).split()[2] == lock["nico_cli"]["go_version"]
    assert re.fullmatch(r"[^\s]+@sha256:[a-f0-9]{64}", config["nico_base_image"]), "Pin the NICo base image by digest"
    directory = args.directory.resolve()
    directory.mkdir(parents=True, exist_ok=False)
    for component, folder in [("qa", "qa"), ("nico_cli", "nico")]:
        source = directory / folder
        spec = lock[component]
        subprocess.run(["git", "clone", "--no-checkout", spec["repository"], str(source)], check=True)
        subprocess.run(["git", "-C", str(source), "checkout", "--detach", spec["commit"]], check=True)
        assert run(["git", "-C", str(source), "rev-parse", "HEAD"]) == spec["commit"]
    qa, nico = directory / "qa", directory / "nico"
    subprocess.run(["git", "-C", str(qa), "apply", "--check", "-"], input=patch, text=True, check=True)
    subprocess.run(["git", "-C", str(qa), "apply", "-"], input=patch, text=True, check=True)
    (directory / "applied-qa.patch").write_text(patch)
    if args.qa_overlay == "r15-candidate":
        candidate = PACKAGE / lock["r15_candidate"]["patch"]
        assert hashlib.sha256(candidate.read_bytes()).hexdigest() == lock["r15_candidate"]["patch_sha256"]
        subprocess.run(["git", "-C", str(qa), "apply", "--check", str(candidate)], check=True)
        subprocess.run(["git", "-C", str(qa), "apply", str(candidate)], check=True)
        for name, digest in lock["r15_candidate"]["source_hashes"].items():
            assert hashlib.sha256((qa / name).read_bytes()).hexdigest() == digest
    for fixture_name in ("machine_filter_fixture", "rack_group_fixture"):
        fixture = lock[fixture_name]
        fixture_patch = PACKAGE / fixture["patch"]
        fixture_source = qa / fixture["source_path"]
        assert hashlib.sha256(fixture_patch.read_bytes()).hexdigest() == fixture["patch_sha256"]
        assert hashlib.sha256(fixture_source.read_bytes()).hexdigest() == fixture["before_sha256"]
        subprocess.run(["git", "-C", str(qa), "apply", "--check", str(fixture_patch)], check=True)
        subprocess.run(["git", "-C", str(qa), "apply", str(fixture_patch)], check=True)
        assert hashlib.sha256(fixture_source.read_bytes()).hexdigest() == fixture["after_sha256"]
    cleanup = lock["bootstrap_cleanup_budget"]
    cleanup_patch = PACKAGE / cleanup["patch"]
    assert hashlib.sha256(cleanup_patch.read_bytes()).hexdigest() == cleanup["patch_sha256"]
    for name, hashes in cleanup["files"].items():
        assert hashlib.sha256((qa / name).read_bytes()).hexdigest() == hashes["before_sha256"][args.qa_overlay]
    subprocess.run(["git", "-C", str(qa), "apply", "--check", str(cleanup_patch)], check=True)
    subprocess.run(["git", "-C", str(qa), "apply", str(cleanup_patch)], check=True)
    for name, hashes in cleanup["files"].items():
        assert hashlib.sha256((qa / name).read_bytes()).hexdigest() == hashes["after_sha256"][args.qa_overlay]
    for name, digest in cleanup["new_files"].items():
        assert hashlib.sha256((qa / name).read_bytes()).hexdigest() == digest
    shutil.copyfile(PACKAGE / "scripts/run-acceptance.py", qa / "run-acceptance.py")
    manifest = PACKAGE / "manifests" / (args.scope + ".txt")
    cases = manifest.read_text().splitlines()
    assert len(cases) == len(set(cases)) == int(args.scope.rsplit("-", 1)[1])
    scope = {"name": args.scope, "count": len(cases),
             "sha256": hashlib.sha256(manifest.read_bytes()).hexdigest()}
    shutil.copyfile(manifest, qa / "nico-acceptance-tests.txt")
    (qa / "nico-acceptance-scope.json").write_text(json.dumps(scope, indent=2) + "\n")
    shutil.copyfile(PACKAGE / "Dockerfile.qa", qa / "Dockerfile.qa")
    (qa / ".dockerignore").write_text(".git\n.venv\n**/__pycache__\n.pytest_cache\n.env*\n*.pem\n*.key\n")
    env = {**os.environ, "CGO_ENABLED": "1", "GOOS": "linux", "GOARCH": "arm64"}
    subprocess.run(["go", "build", "-o", str(qa / "nicocli"), "./cli/cmd/cli"], cwd=nico / "rest-api", env=env, check=True)
    build_info = run(["go", "version", "-m", str(qa / "nicocli")])
    assert "vcs.revision=" + lock["nico_cli"]["commit"] in build_info
    assert "vcs.modified=false" in build_info
    proof = {"source_lock": lock, "config": config, "qa_overlay": args.qa_overlay, "scope": scope, "nicocli_build_info": build_info,
             "nicocli_sha256": hashlib.sha256((qa / "nicocli").read_bytes()).hexdigest(),
             "rendered_patch_sha256": hashlib.sha256(patch.encode()).hexdigest(),
             "built_image": False, "acceptance_executed": False}
    (directory / "build-inputs.json").write_text(json.dumps(proof, indent=2) + "\n")
    print(json.dumps({"context": str(qa), "build_inputs": str(directory / "build-inputs.json")}, indent=2))


if __name__ == "__main__":
    main()
