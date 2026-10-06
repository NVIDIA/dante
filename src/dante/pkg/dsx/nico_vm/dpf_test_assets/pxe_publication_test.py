#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise cold publication and cache restore with changing transport identities."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ADAPTER = Path(sys.argv.pop(1)).resolve()

# Model the observed Docker/containerd transport: the source staging manifest
# imports as one daemon identity; re-export and re-import produce another.
# This intentionally keeps content constant while transport identity changes.
HARNESS = r'''
set -eu
source "$TEST_ADAPTER"
dante_dpf_native_platform() { echo linux/arm64; }
dante_dpf_prepare_pxe_builder() { return 0; }
dante_dpf_restore_installer_template() { return 0; }
dante_dpf_input_digest() {
  if [[ $1 == static ]]; then echo static-key; else echo "$2"; fi
}
dante_dpf_pull_platform_image() {
  echo pull >>"$TEST_ROOT/calls"
  [[ $TEST_FAILURE != pull ]] || return 41
  if [[ $1 != "$artifact_base_image" ]]; then return 0; fi
  case $(cat "$TEST_ROOT/staging") in
    source-manifest) echo imported-source >"$TEST_ROOT/daemon" ;;
    imported-source) echo imported-cache >"$TEST_ROOT/daemon" ;;
    *) return 99 ;;
  esac
}
dante_dpf_push_image() {
  echo staging-push >>"$TEST_ROOT/calls"
  [[ $TEST_FAILURE != push ]] || return 42
  cp "$TEST_ROOT/daemon" "$TEST_ROOT/staging"
}
dante_publish_cached_image() {
  echo cache-publish >>"$TEST_ROOT/calls"
  [[ $TEST_FAILURE != publish ]] || return 43
  cp "$TEST_ROOT/daemon" "$TEST_ROOT/cache"
}
dante_pull_cached_image() {
  if [[ $1 == "$DANTE_DPF_PXE_STATIC_CACHE_IMAGE"-inputs* ]]; then
    cp "$TEST_ROOT/cache" "$TEST_ROOT/daemon"
    return 0
  fi
  printf '%s\n' "$1" >"$TEST_ROOT/selected-final"
  return 3
}
docker() {
  [[ $# == 5 && $1 == image && $2 == inspect && $3 == --format && $4 == '{{.Id}}' ]] || return 98
  if [[ $5 == builder ]]; then echo builder-id; else cat "$TEST_ROOT/daemon"; fi
}
builder_image=builder
builder_base_image=ubuntu:26.04
artifact_base_image=staging.example/static:source
artifact_image=staging.example/final:source
dpu_image_as_bfb=true
metadata_root=$TEST_ROOT/metadata
DANTE_DPF_PXE_STATIC_CACHE_IMAGE=nvcr.io/test/static:source
DANTE_DPF_PXE_FINAL_CACHE_IMAGE=nvcr.io/test/final:source
DANTE_DPF_STATIC_CACHE_REFERENCE=$DANTE_DPF_PXE_STATIC_CACHE_IMAGE-inputsstatic-key
DANTE_DPF_SCOUT=/scout
if [[ $TEST_MODE == cold ]]; then
  if dante_dpf_publish_static "$artifact_base_image" arm64; then :; else exit "$?"; fi
else
  if dante_dpf_restore_static "$artifact_base_image" builder /source /assets arm64; then :; else exit "$?"; fi
fi
if dante_dpf_restore_final /input/dpu.vmi; then exit 97; else
  status=$?
  [[ $status == 3 ]] || exit "$status"
fi
'''


class StaticPublication(unittest.TestCase):
    def invoke(self, root, mode, failure=""):
        return subprocess.run(
            ["bash", "-c", HARNESS], capture_output=True, text=True,
            env={**os.environ, "TEST_ROOT": str(root), "TEST_MODE": mode,
                 "TEST_FAILURE": failure, "TEST_ADAPTER": str(ADAPTER)},
            timeout=10,
        )

    def test_cold_publish_and_restore_select_same_final_cache_key(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "staging").write_text("source-manifest\n")
            cold = self.invoke(root, "cold")
            self.assertEqual(cold.returncode, 0, cold.stderr)
            cold_key = (root / "selected-final").read_text()
            # Remove local transport state, retaining only the remote cache.
            (root / "daemon").unlink()
            (root / "staging").unlink()
            (root / "selected-final").unlink()
            restored = self.invoke(root, "restore")
            self.assertEqual(restored.returncode, 0, restored.stderr)
            self.assertEqual(cold_key, (root / "selected-final").read_text())
            self.assertIn("DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-static", cold.stdout)
            self.assertIn("DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-static", restored.stdout)

    def test_failed_transport_cannot_report_success_or_select_final(self):
        for failure in ("pull", "publish", "push"):
            with self.subTest(failure=failure), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root / "staging").write_text("source-manifest\n")
                result = self.invoke(root, "cold", failure)
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("DANTE_DPF_PXE_IMAGE=", result.stdout)
                self.assertFalse((root / "selected-final").exists())
                calls = (root / "calls").read_text().splitlines()
                if failure == "pull":
                    self.assertEqual(calls, ["pull"])
                elif failure == "publish":
                    self.assertEqual(calls, ["pull", "cache-publish"])
                else:
                    self.assertEqual(calls, ["pull", "cache-publish", "staging-push"])


if __name__ == "__main__":
    unittest.main()
