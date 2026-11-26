// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ociregistry

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	registrytransport "github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/nvidia/dante/src/vm/internal/buildinput"
	"github.com/nvidia/dante/src/vm/internal/domain"
	vmimage "github.com/nvidia/dante/src/vm/internal/image"
	"github.com/nvidia/dante/src/vm/internal/imageartifact"
)

type cacheTransport struct {
	metadata   Metadata
	bundle     imageartifact.Bundle
	inspectErr error
	pullErr    error
	pulled     string
	pushes     int
}

func (t *cacheTransport) Inspect(context.Context, name.Reference) (Metadata, error) {
	return t.metadata, t.inspectErr
}
func (t *cacheTransport) PullBundle(_ context.Context, ref name.Reference, _ string) (imageartifact.Bundle, Metadata, error) {
	t.pulled = ref.Name()
	return t.bundle, t.metadata, t.pullErr
}
func (t *cacheTransport) PushBundle(context.Context, name.Reference, imageartifact.Bundle, string, bool) (Metadata, error) {
	t.pushes++
	return t.metadata, nil
}

type cacheImages struct {
	image    domain.Image
	imported int
	export   imageartifact.Bundle
}

func (i *cacheImages) ResolveExportBundle(context.Context, string) (imageartifact.Bundle, error) {
	return i.export, nil
}
func (i *cacheImages) ImportBundle(_ context.Context, request vmimage.BundleImportRequest) (domain.Image, error) {
	i.imported++
	i.image = request.Bundle.Image
	i.image.Tag = request.Tag
	return i.image, nil
}

func imageCacheFixture(t *testing.T) (ImageBuildCache, *cacheTransport, *cacheImages, name.Tag, buildinput.Metadata) {
	t.Helper()
	inputs, err := buildinput.Calculate(context.Background(), buildinput.Request{Arguments: map[string]string{"vm_cache_arch": "aarch64"}})
	if err != nil {
		t.Fatal(err)
	}
	image := domain.Image{Hash: "sha256:" + strings.Repeat("a", 64), Arch: "aarch64", BuildInput: &inputs}
	transport := &cacheTransport{metadata: Metadata{VMHash: image.Hash, Arch: image.Arch, ManifestDigest: "sha256:" + strings.Repeat("b", 64), BuildInput: &inputs}, bundle: imageartifact.Bundle{Image: image}}
	images := &cacheImages{export: transport.bundle}
	transfer := NewTransferService(t.TempDir(), images)
	transfer.newTransport = func() (Transport, error) { return transport, nil }
	reference, err := name.NewTag("nvcr.io/test/cache:inputs")
	if err != nil {
		t.Fatal(err)
	}
	return NewImageBuildCache(transfer), transport, images, reference, inputs
}

func TestImageBuildCachePinsInspectedDigestBeforeImport(t *testing.T) {
	cache, transport, images, reference, inputs := imageCacheFixture(t)
	image, hit, err := cache.Restore(context.Background(), reference, inputs, "local/image")
	if err != nil || !hit {
		t.Fatalf("restore failed: hit=%v err=%v", hit, err)
	}
	if transport.pulled != reference.Context().Name()+"@"+transport.metadata.ManifestDigest || images.imported != 1 || image.Tag != "local/image" {
		t.Fatalf("restore was not pinned/imported: ref=%s imports=%d image=%+v", transport.pulled, images.imported, image)
	}
}

func TestImageBuildCacheOnlyAbsentManifestIsMiss(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		miss bool
	}{
		{"absent manifest", &MissingManifestError{Cause: &registrytransport.Error{StatusCode: 404}}, true},
		{"missing config", &registrytransport.Error{StatusCode: 404}, false},
		{"unauthorized", &registrytransport.Error{StatusCode: 401}, false},
		{"forbidden", &registrytransport.Error{StatusCode: 403}, false},
		{"timeout", errors.New("timeout"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			cache, transport, images, reference, inputs := imageCacheFixture(t)
			transport.inspectErr = test.err
			_, hit, err := cache.Restore(context.Background(), reference, inputs, "local")
			if hit || (err == nil) != test.miss || transport.pulled != "" || images.imported != 0 {
				t.Fatalf("incorrect miss handling: hit=%v err=%v", hit, err)
			}
		})
	}
}

func TestOnlyManifestRequest404IsCacheMiss(t *testing.T) {
	reference, err := name.NewTag("nvcr.io/test/cache:inputs")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path    string
		missing bool
	}{
		{"/v2/test/cache/manifests/inputs", true}, {"/v2/", false}, {"/token", false},
		{"/v2/test/cache/blobs/sha256:missing", false}, {"/v2/test/cache/manifests/other", false},
	} {
		err := &registrytransport.Error{StatusCode: 404, Request: &http.Request{Method: http.MethodGet, URL: &url.URL{Path: test.path}}}
		if missingManifest(err, reference) != test.missing {
			t.Fatalf("incorrect missing classification for %s", test.path)
		}
	}
	if missingManifest(&registrytransport.Error{StatusCode: 404}, reference) {
		t.Fatal("unclassified404 became a miss")
	}
}

func TestImageBuildCacheRejectsWrongOrCorruptInputsBeforePull(t *testing.T) {
	for _, mode := range []string{"missing", "wrong", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			cache, transport, images, reference, inputs := imageCacheFixture(t)
			switch mode {
			case "missing":
				transport.metadata.BuildInput = nil
			case "wrong":
				other, err := buildinput.New(buildinput.Manifest{Schema: buildinput.Schema, AdditionalHash: "sha256:" + strings.Repeat("c", 64)})
				if err != nil {
					t.Fatal(err)
				}
				transport.metadata.BuildInput = &other
			case "corrupt":
				other := inputs
				other.Hash = "sha256:" + strings.Repeat("c", 64)
				transport.metadata.BuildInput = &other
			}
			if _, _, err := cache.Restore(context.Background(), reference, inputs, "local"); err == nil {
				t.Fatal("invalid cache accepted")
			}
			if transport.pulled != "" || images.imported != 0 {
				t.Fatal("invalid cache modified catalog")
			}
		})
	}
}

func TestImageBuildCacheRejectsChangedBundleBeforeImport(t *testing.T) {
	cache, transport, images, reference, inputs := imageCacheFixture(t)
	transport.bundle.Image.BuildInput = nil
	if _, _, err := cache.Restore(context.Background(), reference, inputs, "local"); err == nil {
		t.Fatal("changed bundle accepted")
	}
	if images.imported != 0 {
		t.Fatal("changed bundle imported")
	}
}

func TestImageBuildCacheRejectsWrongArchitectureBeforePull(t *testing.T) {
	cache, transport, images, reference, inputs := imageCacheFixture(t)
	transport.metadata.Arch = "x86_64"
	if _, _, err := cache.Restore(context.Background(), reference, inputs, "local"); err == nil {
		t.Fatal("wrong architecture accepted")
	}
	if transport.pulled != "" || images.imported != 0 {
		t.Fatal("wrong architecture reached local catalog")
	}
}

func TestImageBuildCachePublicationIsImmutable(t *testing.T) {
	cache, transport, _, reference, _ := imageCacheFixture(t)
	if err := cache.Publish(context.Background(), reference, transport.bundle.Image); err != nil {
		t.Fatal(err)
	}
	if transport.pushes != 0 {
		t.Fatal("existing matching image was uploaded again")
	}
	transport.metadata.VMHash = "sha256:" + strings.Repeat("c", 64)
	if err := cache.Publish(context.Background(), reference, transport.bundle.Image); err == nil {
		t.Fatal("conflicting immutable output accepted")
	}
	if transport.pushes != 0 {
		t.Fatal("conflicting tag overwritten")
	}
	transport.inspectErr = &MissingManifestError{Cause: &registrytransport.Error{StatusCode: 404}}
	if err := cache.Publish(context.Background(), reference, transport.bundle.Image); err != nil {
		t.Fatal(err)
	}
	if transport.pushes != 1 {
		t.Fatal("missing image not published")
	}
}
