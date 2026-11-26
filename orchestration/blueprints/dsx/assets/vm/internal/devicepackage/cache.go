// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package devicepackage

import (
	"context"
	"errors"
	"slices"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/nvidia/dante/src/vm/internal/clients/qemu/native"
	"github.com/nvidia/dante/src/vm/internal/deviceartifact"
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
)

// A missing tag is the only remote failure that permits compilation. In
// particular, permission, transport, platform and integrity errors are fatal.
func (s *Service) remoteBuild(ctx context.Context, key string, ref name.Reference) (deviceartifact.Entry, bool, error) {
	if !s.Cache.Enabled() {
		return deviceartifact.Entry{}, false, nil
	}
	remote, err := s.Cache.Reference("devices", key)
	if err != nil {
		return deviceartifact.Entry{}, false, err
	}
	if s.Registry == nil {
		return deviceartifact.Entry{}, false, localError("device registry is unavailable", "", nil)
	}
	b, err := s.Registry.Pull(ctx, remote, s.Platform)
	if err != nil {
		if primary := diagnostic.Primary(err); primary != nil && primary.Code == diagnostic.CodeNotFound {
			return deviceartifact.Entry{}, false, nil
		}
		return deviceartifact.Entry{}, false, err
	}
	entry, err := s.recordBuild(ctx, key, b, ref)
	return entry, err == nil, err
}

func (s *Service) validateBuildBundle(b deviceartifact.Bundle, key string) (deviceartifact.Bundle, error) {
	// Decode the authenticated config rather than trusting the convenience
	// Metadata field supplied by a Registry implementation.
	b, err := deviceartifact.ValidateCached(b.Config, b.Manifest, b.Library, b.Digest)
	if err != nil {
		return deviceartifact.Bundle{}, err
	}
	if b.Metadata.BuildInputHash != key {
		return deviceartifact.Bundle{}, deviceartifact.Invalid("cached device does not match the requested build inputs", nil)
	}
	if err := deviceartifact.CheckHost(b.Metadata, s.Platform.OS, s.Platform.Architecture); err != nil {
		return deviceartifact.Bundle{}, err
	}
	if b.Metadata.Platform != s.Platform || !slices.Contains(b.Metadata.Runtime.QEMU, native.QEMUVersion) {
		return deviceartifact.Bundle{}, deviceartifact.Invalid("cached device runtime is incompatible with this builder", nil)
	}
	return b, nil
}

func (s *Service) recordBuild(ctx context.Context, key string, b deviceartifact.Bundle, ref name.Reference) (_ deviceartifact.Entry, returnErr error) {
	b, err := s.validateBuildBundle(b, key)
	if err != nil {
		return deviceartifact.Entry{}, err
	}
	release, err := s.lock(ctx)
	if err != nil {
		return deviceartifact.Entry{}, err
	}
	defer func() { returnErr = errors.Join(returnErr, release()) }()
	if err := s.install(ctx, b); err != nil {
		return deviceartifact.Entry{}, err
	}
	builds, err := s.index(buildsFile, buildsSubject)
	if err != nil {
		return deviceartifact.Entry{}, err
	}
	builds[key] = b.Digest
	if err := s.saveIndex(buildsFile, buildsSubject, builds); err != nil {
		return deviceartifact.Entry{}, err
	}
	return s.entry(b.Digest, b.Metadata, ref)
}

func (s *Service) publishBuild(ctx context.Context, key string, entry deviceartifact.Entry, ref name.Reference) (deviceartifact.Entry, error) {
	if !s.Cache.Enabled() || !s.Cache.Publish {
		return entry, nil
	}
	// A valid artifact already published for these inputs is authoritative,
	// even if a concurrent compiler produced different bytes for the same key.
	if remote, found, err := s.remoteBuild(ctx, key, ref); err != nil || found {
		return remote, err
	}
	tag, err := s.Cache.Reference("devices", key)
	if err != nil {
		return deviceartifact.Entry{}, err
	}
	digest, err := s.Push(ctx, entry.Digest, tag, false)
	if err != nil {
		if primary := diagnostic.Primary(err); primary != nil && primary.Code == diagnostic.CodeConflict {
			if remote, found, pullErr := s.remoteBuild(ctx, key, ref); pullErr != nil || found {
				return remote, pullErr
			}
		}
		return deviceartifact.Entry{}, err
	}
	if digest != entry.Digest {
		return deviceartifact.Entry{}, deviceartifact.Invalid("published device cache digest does not match the local package", nil)
	}
	return entry, nil
}
