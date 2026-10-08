// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestBMCBuildIdentityTracksOnlySourcePatchAndRecipe(t *testing.T) {
	assets := fstest.MapFS{
		bmcRuntimePatchPath: &fstest.MapFile{Data: []byte("pinned patch")},
		bmcBuildRecipePath:  &fstest.MapFile{Data: []byte("build recipe")},
	}
	repository, revision := DefaultBMCSourceRepository, DefaultBMCSourceRevision
	original, err := bmcBuildInputDigest(assets, repository, revision)
	if err != nil || len(original) != 64 {
		t.Fatalf("invalid BMC input digest: %s %v", original, err)
	}
	for _, name := range []string{bmcRuntimePatchPath, bmcBuildRecipePath} {
		before := assets[name].Data
		assets[name].Data = append(append([]byte{}, before...), []byte(" changed")...)
		changed, err := bmcBuildInputDigest(assets, repository, revision)
		assets[name].Data = before
		if err != nil || changed == original {
			t.Fatalf("changed %s with the same git revision retained stale identity: %s %v", name, changed, err)
		}
	}
	for _, source := range [][2]string{{repository + "-fork", revision}, {repository, strings.Repeat("a", 40)}} {
		changed, err := bmcBuildInputDigest(assets, source[0], source[1])
		if err != nil || changed == original {
			t.Fatalf("changed source retained stale identity: %v %s %v", source, changed, err)
		}
	}
	assets["assets/adapter/unrelated-runtime.sh"] = &fstest.MapFile{Data: []byte("changed runtime")}
	unchanged, err := bmcBuildInputDigest(assets, repository, revision)
	if err != nil || unchanged != original {
		t.Fatalf("unrelated runtime changed BMC identity: %s %v", unchanged, err)
	}
	delete(assets, bmcBuildRecipePath)
	if _, err := bmcBuildInputDigest(assets, repository, revision); err == nil {
		t.Fatal("accepted a missing build recipe")
	}
}

func TestDPFBMCCacheReferencesAgreeAndPreserveExplicitAliases(t *testing.T) {
	digest, err := BMCBuildInputDigest(DefaultBMCSourceRepository, DefaultBMCSourceRevision)
	if err != nil {
		t.Fatal(err)
	}
	canonical := "nvcr.io/org/team/bmc-mock:nico-local-" + DefaultBMCSourceRevision[:12] + "-vm-inputs" + digest
	for _, tc := range []struct {
		name   string
		config cachetypes.Config
		tag    string
		want   string
	}{
		{"canonical", cachetypes.Config{Repository: "nvcr.io/org/team"}, "", canonical},
		{"common selection", cachetypes.Config{Repository: "nvcr.io/org/team", Tag: "selected.1"}, "", "nvcr.io/org/team/bmc-mock:selected.1"},
		{"generic source tag", cachetypes.Config{Repository: "nvcr.io/org/team"}, "source", canonical},
		{"generic PXE tag", cachetypes.Config{Repository: "nvcr.io/org/team"}, "0.0.1", canonical},
		{"bundle alias", cachetypes.Config{Repository: "nvcr.io/org/team", Images: map[string]cachetypes.Reference{
			"nico-dpf-bmc-mock": {Repository: "nvcr.io/org/other", Path: "selected-bmc", Tag: "nico-local-921fe91f7826-vm-bundle-2.0.2"},
		}}, "", "nvcr.io/org/other/selected-bmc:nico-local-921fe91f7826-vm-bundle-2.0.2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inventory, err := DPFSupportImageInventory(DPFBuildSupportImagesRequest{ImageRegistry: tc.config, Tag: tc.tag})
			if err != nil || inventory[0].Reference != tc.want {
				t.Fatalf("unexpected BMC inventory: %+v %v", inventory, err)
			}
			environment, err := DPFImageCacheEnvironment(tc.config, tc.tag)
			if err != nil || environment["DANTE_DPF_BMC_CACHE_IMAGE"] != tc.want {
				t.Fatalf("runtime and inventory diverged: %v %v", environment, err)
			}
			labels, err := DPFBMCExpectedLabels()
			if err != nil || environment["DANTE_DPF_BMC_SOURCE_REVISION"] != labels["org.opencontainers.image.revision"] ||
				environment["DANTE_DPF_BMC_PATCH_SHA256"] != labels["io.dante.bmc.runtime-patch.sha256"] {
				t.Fatalf("runtime and publisher expected different labels: %v %v", labels, err)
			}
		})
	}
	patch, err := managedHostAssets.ReadFile(bmcRuntimePatchPath)
	if err != nil {
		t.Fatal(err)
	}
	labels, err := BMCExpectedLabels(strings.Repeat("b", 40))
	if err != nil || labels["org.opencontainers.image.revision"] != strings.Repeat("b", 40) ||
		labels["io.dante.bmc.runtime-patch.sha256"] != fmt.Sprintf("%x", sha256.Sum256(patch)) {
		t.Fatalf("custom source labels lost the patched recipe: %v %v", labels, err)
	}
}

func TestValidateBMCImageRejectsStaleLabelsAndWrongPlatform(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "standard"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	for _, tc := range []struct {
		name, architecture, revision, patch, diagnostic string
		modern, invalidJSON                             bool
	}{
		{name: "correct ARM64 sibling", architecture: "arm64", modern: true},
		{name: "legacy daemon", architecture: "arm64"},
		{name: "wrong sibling", architecture: "amd64", modern: true, diagnostic: "has platform linux/amd64; expected linux/arm64"},
		{name: "old runtime patch", architecture: "arm64", patch: "f22f23f213bcda580eb17c29e0995edc152371d23e320fdfe85dafde7d871256", diagnostic: "runtime-patch.sha256="},
		{name: "wrong source", architecture: "arm64", revision: strings.Repeat("c", 40), diagnostic: "image.revision="},
		{name: "missing labels", architecture: "arm64", patch: "absent", diagnostic: `runtime-patch.sha256=""`},
		{name: "invalid metadata", architecture: "arm64", invalidJSON: true, diagnostic: "decode BMC image"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			labels, err := DPFBMCExpectedLabels()
			if err != nil {
				t.Fatal(err)
			}
			if tc.revision != "" {
				labels["org.opencontainers.image.revision"] = tc.revision
			}
			if tc.patch != "" {
				labels["io.dante.bmc.runtime-patch.sha256"] = tc.patch
			}
			if tc.patch == "absent" {
				delete(labels, "io.dante.bmc.runtime-patch.sha256")
			}
			metadata, err := json.Marshal(map[string]any{"Os": "linux", "Architecture": tc.architecture, "Config": map[string]any{"Labels": labels}})
			if err != nil {
				t.Fatal(err)
			}
			if tc.invalidJSON {
				metadata = []byte("invalid JSON")
			}
			if err := os.WriteFile(filepath.Join(dir, "metadata.json"), metadata, 0600); err != nil {
				t.Fatal(err)
			}
			fake := `#!/bin/sh
printf '%s\n' "$*" >>"$BMC_TEST_ROOT/calls"
case "$1 $2 $3" in
  'image inspect --help') [ "$BMC_TEST_MODERN" != true ] || echo ' --platform string'; exit 0 ;;
  'version --format '*) echo '1.56 1.56'; exit 0 ;;
  'image inspect --platform'|'image inspect --format') cat "$BMC_TEST_ROOT/metadata.json"; exit 0 ;;
  *) echo 'unexpected Docker operation' >&2; exit 99 ;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			t.Setenv("BMC_TEST_ROOT", dir)
			t.Setenv("BMC_TEST_MODERN", fmt.Sprint(tc.modern))
			ref := "nvcr.io/org/team/bmc-mock:explicit-bundle-alias"
			err = ValidateDPFBMCImage(context.Background(), ref, "linux/arm64")
			if (err != nil) != (tc.diagnostic != "") || err != nil && !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("unexpected validation result: %v", err)
			}
			calls, err := os.ReadFile(filepath.Join(dir, "calls"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(calls), "inspect --platform linux/arm64") != tc.modern ||
				!strings.Contains(string(calls), ref) || strings.Contains(string(calls), "pull ") || strings.Contains(string(calls), "push ") {
				t.Fatalf("validation changed the selected image or inspected the wrong platform: %s", calls)
			}
		})
	}
}

func TestValidateBMCImageHonorsCancellationAndDryRun(t *testing.T) {
	previous := danteexec.DefaultExecMode
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ValidateDPFBMCImage(ctx, "nvcr.io/org/team/bmc:explicit", "linux/arm64"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled validation continued: %v", err)
	}
	danteexec.DefaultExecMode = "dry-run"
	t.Setenv("PATH", t.TempDir())
	if err := ValidateDPFBMCImage(context.Background(), "nvcr.io/org/team/bmc:explicit", "linux/arm64"); err != nil {
		t.Fatalf("dry-run required Docker: %v", err)
	}
}
