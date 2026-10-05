// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ociregistry

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/nvidia/dante/src/vm/internal/buildinput"
	"github.com/nvidia/dante/src/vm/internal/domain"
	vmimage "github.com/nvidia/dante/src/vm/internal/image"
)

// ImageBuildCache connects image builds to the existing verified OCI transfer.
type ImageBuildCache struct{ Transfer TransferService }

var _ vmimage.RegistryCache = ImageBuildCache{}

func NewImageBuildCache(transfer TransferService) ImageBuildCache {
	return ImageBuildCache{Transfer: transfer}
}

func (c ImageBuildCache) Restore(ctx context.Context, reference name.Tag, expected buildinput.Metadata, tag string) (domain.Image, bool, error) {
	if err := buildinput.Validate(expected); err != nil {
		return domain.Image{}, false, err
	}
	metadata, err := c.Transfer.Inspect(ctx, InspectRequest{Reference: reference})
	if err != nil {
		var absent *MissingManifestError
		if errors.As(err, &absent) {
			return domain.Image{}, false, nil
		}
		return domain.Image{}, false, err
	}
	if err := validateCachedBuild(metadata, expected); err != nil {
		return domain.Image{}, false, err
	}
	pinned, err := name.NewDigest(reference.Context().Name() + "@" + metadata.ManifestDigest)
	if err != nil {
		return domain.Image{}, false, fmt.Errorf("invalid image cache digest: %w", err)
	}
	result, err := c.Transfer.Pull(ctx, PullRequest{
		Reference: pinned, Tag: tag, Replace: true,
		ExpectedBuildInputHash: expected.Hash, ExpectedVMHash: metadata.VMHash, ExpectedManifestDigest: metadata.ManifestDigest,
	})
	if err != nil {
		return domain.Image{}, false, err
	}
	return result.Image, true, nil
}

func (c ImageBuildCache) Publish(ctx context.Context, reference name.Tag, image domain.Image) error {
	if image.BuildInput == nil {
		return fmt.Errorf("image has no build inputs for publication")
	}
	if err := buildinput.Validate(*image.BuildInput); err != nil {
		return err
	}
	metadata, err := c.Transfer.Inspect(ctx, InspectRequest{Reference: reference})
	if err == nil {
		if err := validateCachedBuild(metadata, *image.BuildInput); err != nil {
			return err
		}
		if metadata.VMHash != image.Hash {
			return fmt.Errorf("immutable image cache tag already contains different output")
		}
		return nil
	}
	var absent *MissingManifestError
	if !errors.As(err, &absent) {
		return err
	}
	_, err = c.Transfer.Push(ctx, PushRequest{Target: image.Hash, Reference: reference})
	return err
}

func validateCachedBuild(metadata Metadata, expected buildinput.Metadata) error {
	if metadata.BuildInput == nil {
		return fmt.Errorf("remote image cache entry has no build inputs")
	}
	if err := buildinput.Validate(*metadata.BuildInput); err != nil {
		return fmt.Errorf("invalid remote image cache inputs: %w", err)
	}
	if metadata.BuildInput.Hash != expected.Hash {
		return fmt.Errorf("remote image cache inputs do not match the requested build")
	}
	if metadata.VMHash == "" || metadata.ManifestDigest == "" {
		return fmt.Errorf("remote image cache entry has no verified identity")
	}
	architecture := metadata.Arch
	switch architecture {
	case "arm64":
		architecture = "aarch64"
	case "amd64":
		architecture = "x86_64"
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(architecture)))
	for _, argument := range expected.Manifest.Arguments {
		if argument.Name == "vm_cache_arch" && argument.Hash != digest {
			return fmt.Errorf("remote image cache architecture does not match the requested build")
		}
	}
	return nil
}
