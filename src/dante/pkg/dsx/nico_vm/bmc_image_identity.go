// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// bmcAdapterInputsDir holds the vm-bmc-mock adapter crate, its lock update, the
// patch still carried on bmc-mock and the Containerfile. source.env only names
// the source, which the identity records separately.
const bmcAdapterInputsDir = "assets/nico-local/bmc-mock"
const bmcAdapterSourcePin = bmcAdapterInputsDir + "/source.env"
const bmcBuildRecipePath = "assets/nico-local/build-bmc-mock.sh"

// BMCImageCacheIdentityVersion identifies qualified cache tags and label validation.
const BMCImageCacheIdentityVersion = 1

var bmcRevisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// bmcAdapterInputsDigest matches build-bmc-mock.sh: the SHA-256 of
// `sha256sum` lines for every adapter input, sorted by path.
func bmcAdapterInputsDigest(assets fs.FS) (string, error) {
	var names []string
	err := fs.WalkDir(assets, bmcAdapterInputsDir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && name != bmcAdapterSourcePin {
			names = append(names, strings.TrimPrefix(name, bmcAdapterInputsDir+"/"))
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("list BMC adapter inputs: %w", err)
	}
	if len(names) == 0 {
		return "", fmt.Errorf("BMC adapter inputs are missing")
	}
	sort.Strings(names)
	manifest := sha256.New()
	for _, name := range names {
		data, err := fs.ReadFile(assets, bmcAdapterInputsDir+"/"+name)
		if err != nil {
			return "", fmt.Errorf("read BMC adapter input %s: %w", name, err)
		}
		fmt.Fprintf(manifest, "%x  %s\n", sha256.Sum256(data), name)
	}
	return fmt.Sprintf("%x", manifest.Sum(nil)), nil
}

// BMCBuildInputDigest identifies the source, the adapter inputs and the build recipe.
// Unrelated VM and runtime assets do not invalidate this container cache.
func BMCBuildInputDigest(repository, revision string) (string, error) {
	return bmcBuildInputDigest(managedHostAssets, repository, revision)
}

func bmcBuildInputDigest(assets fs.FS, repository, revision string) (string, error) {
	if repository == "" || !bmcRevisionPattern.MatchString(revision) {
		return "", fmt.Errorf("BMC cache identity requires a source repository and full lowercase commit")
	}
	hash := sha256.New()
	for _, input := range []struct {
		name string
		data []byte
	}{{"schema", []byte("dante-bmc-image-inputs-v2")}, {"repository", []byte(repository)}, {"revision", []byte(revision)}} {
		fmt.Fprintf(hash, "%d:%s%d:", len(input.name), input.name, len(input.data))
		hash.Write(input.data)
	}
	inputs, err := bmcAdapterInputsDigest(assets)
	if err != nil {
		return "", err
	}
	recipe, err := fs.ReadFile(assets, bmcBuildRecipePath)
	if err != nil {
		return "", fmt.Errorf("read BMC cache input %s: %w", bmcBuildRecipePath, err)
	}
	for _, input := range []struct {
		name string
		data []byte
	}{{bmcAdapterInputsDir, []byte(inputs)}, {bmcBuildRecipePath, recipe}} {
		fmt.Fprintf(hash, "%d:%s%d:", len(input.name), input.name, len(input.data))
		hash.Write(input.data)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// BMCExpectedLabels returns the provenance required for the selected BMC source.
func BMCExpectedLabels(revision string) (map[string]string, error) {
	if !bmcRevisionPattern.MatchString(revision) {
		return nil, fmt.Errorf("BMC cache labels require a full lowercase source commit")
	}
	inputs, err := bmcAdapterInputsDigest(managedHostAssets)
	if err != nil {
		return nil, err
	}
	// The label keeps its name for cache and publication compatibility; it now
	// carries the adapter input digest rather than one runtime patch's digest.
	return map[string]string{
		"org.opencontainers.image.revision": revision,
		"io.dante.bmc.runtime-patch.sha256": inputs,
	}, nil
}

// DPFBMCExpectedLabels describes the pinned BMC used by DPF image builds.
func DPFBMCExpectedLabels() (map[string]string, error) {
	return BMCExpectedLabels(DefaultBMCSourceRevision)
}

func dpfBMCCacheTag() (string, error) {
	digest, err := BMCBuildInputDigest(DefaultBMCSourceRepository, DefaultBMCSourceRevision)
	if err != nil {
		return "", err
	}
	return "nico-local-" + DefaultBMCSourceRevision[:12] + "-vm-inputs" + digest, nil
}

// ValidateBMCImage verifies an already-pulled image; it never builds or pushes.
func ValidateBMCImage(ctx context.Context, reference, platform, revision string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if reference == "" || (platform != "linux/amd64" && platform != "linux/arm64") {
		return fmt.Errorf("BMC validation requires an image reference and supported Linux platform")
	}
	expected, err := BMCExpectedLabels(revision)
	if err != nil {
		return err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("validate BMC image provenance", map[string]any{
			"reference": reference, "platform": platform, "labels": expected,
		})
	}
	// A containerd image store can retain both architectures under one tag.
	// Select the pulled variant when supported by both CLI and daemon.
	script := imagecache.ShellHelpers() + "\ndante_detect_platform_inspect || exit $?\n" +
		"if [ \"$_dante_platform_inspect_supported\" = true ]; then\n" +
		"  docker image inspect --platform " + imagecache.Quote(platform) + " --format '{{json .}}' " + imagecache.Quote(reference) + "\n" +
		"else\n  docker image inspect --format '{{json .}}' " + imagecache.Quote(reference) + "\nfi\n"
	command := danteexec.CommandContext(ctx, "bash", "-c", script)
	var diagnostic bytes.Buffer
	command.Stderr = &diagnostic
	output, err := command.Output()
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}
	if err != nil {
		return fmt.Errorf("inspect BMC image %s: %w: %s", reference, err, strings.TrimSpace(diagnostic.String()))
	}
	var image struct {
		OS           string `json:"Os"`
		Architecture string
		Config       struct{ Labels map[string]string }
	}
	if err := json.Unmarshal(output, &image); err != nil {
		return fmt.Errorf("decode BMC image %s metadata: %w", reference, err)
	}
	if actual := image.OS + "/" + image.Architecture; actual != platform {
		return fmt.Errorf("BMC image %s has platform %s; expected %s", reference, actual, platform)
	}
	for _, label := range []string{"org.opencontainers.image.revision", "io.dante.bmc.runtime-patch.sha256"} {
		if actual := image.Config.Labels[label]; actual != expected[label] {
			return fmt.Errorf("BMC image %s has %s=%q; expected %q", reference, label, actual, expected[label])
		}
	}
	return nil
}

// ValidateDPFBMCImage applies the pinned DPF BMC provenance to a cache hit.
func ValidateDPFBMCImage(ctx context.Context, reference, platform string) error {
	return ValidateBMCImage(ctx, reference, platform, DefaultBMCSourceRevision)
}
