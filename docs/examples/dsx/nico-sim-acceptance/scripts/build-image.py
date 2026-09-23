# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Build the prepared QA image and verify exact offline collection, without pushing."""
import argparse
from collections import Counter
import json
from pathlib import Path
import subprocess

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--directory", type=Path, required=True)
args = parser.parse_args()
root = args.directory.resolve()
proof = json.loads((root / "build-inputs.json").read_text())
config = proof["config"]
image = config["qa_image"]
assert "REPLACE" not in image
subprocess.run(["docker", "build", "--platform=linux/arm64", "--build-arg",
                "NICO_BASE_IMAGE=" + config["nico_base_image"], "-f", "Dockerfile.qa", "-t", image, "."],
               cwd=root / "qa", check=True)
code = "from pathlib import Path;import subprocess;raise SystemExit(subprocess.call(['uv','run','pytest',*Path('nico-acceptance-tests.txt').read_text().splitlines(),'--collect-only','-q','--color=no']))"
result = subprocess.run(["docker", "run", "--rm", "--network=none", "-e", "HOME=/tmp/qa-home",
                         "-e", "CI=true", "-e", "FORGE_SITE=" + config["site"],
                         "-e", "NICO_TEST_NETWORK_MODEL=fnn", "--entrypoint", "uv", image,
                         "run", "python", "-c", code], capture_output=True, text=True)
(root / "collection.log").write_text(result.stdout + result.stderr)
assert result.returncode == 0, "Offline collection failed; see collection.log"
actual = [line.strip() for line in result.stdout.splitlines() if line.startswith("tests/")]
expected = (root / "qa/nico-acceptance-tests.txt").read_text().splitlines()
assert Counter(actual) == Counter(expected), "Offline collection membership mismatch"
proof.update(built_image=True, image=image, collection_count=len(actual), exact_offline_collection=True,
             acceptance_executed=False)
(root / "build-proof.json").write_text(json.dumps(proof, indent=2) + "\n")
print(json.dumps({"image": image, "collection_count": len(actual), "acceptance_executed": False}))
