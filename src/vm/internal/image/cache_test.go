// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package image

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/nvidia/dante/src/vm/internal/artifactcache"
	"github.com/nvidia/dante/src/vm/internal/buildinput"
	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/identifier"
	"github.com/nvidia/dante/src/vm/internal/identity"
	"github.com/nvidia/dante/src/vm/internal/invocation"
)

type cacheStore struct {
	Store
	dir          string
	image        domain.Image
	publications int
}

func (s *cacheStore) Dir() string { return s.dir }
func (s *cacheStore) ResolveImage(context.Context, string) (domain.Image, error) {
	if s.image.Hash == "" {
		return domain.Image{}, identifier.ErrNotFound
	}
	return s.image, nil
}
func (s *cacheStore) ResolveImageChain(_ context.Context, image domain.Image) ([]domain.Image, error) {
	return []domain.Image{image}, nil
}
func (s *cacheStore) VerifyImageContext(context.Context, domain.Image) error { return nil }
func (s *cacheStore) CheckImageBuild(context.Context, string) error          { return nil }
func (s *cacheStore) PublishImage(_ context.Context, image domain.Image) (domain.Image, error) {
	s.image = image
	s.publications++
	return image, nil
}

type cacheBuilder struct {
	calls       int
	recipe      domain.ImageRecipe
	variables   map[string]string
	duringBuild func()
}

func (b *cacheBuilder) Inspect(context.Context, string, map[string]string) (domain.ImageRecipe, error) {
	return b.recipe, nil
}
func (b *cacheBuilder) Build(_ context.Context, _ string, variables map[string]string, _ *domain.Image, _ domain.ImageRecipe) (domain.Image, error) {
	b.calls++
	b.variables = variables
	if b.duringBuild != nil {
		b.duringBuild()
	}
	return domain.Image{Hash: "sha256:" + strings.Repeat("a", 64), Managed: true, Arch: "aarch64"}, nil
}

type cacheRegistry struct {
	restores, publications int
	image                  domain.Image
	err                    error
	keys                   []string
}

func (r *cacheRegistry) Restore(_ context.Context, _ name.Tag, inputs buildinput.Metadata, tag string) (domain.Image, bool, error) {
	r.restores++
	r.keys = append(r.keys, inputs.Hash)
	if r.err != nil {
		return domain.Image{}, false, r.err
	}
	if r.image.BuildInput == nil || r.image.BuildInput.Hash != inputs.Hash {
		return domain.Image{}, false, nil
	}
	image := r.image
	image.Tag = tag
	return image, true, nil
}
func (r *cacheRegistry) Publish(_ context.Context, _ name.Tag, image domain.Image) error {
	r.publications++
	r.image = image
	return r.err
}

func newCacheBuild(t *testing.T, directory, key string, registry *cacheRegistry, portable bool) (ImageService, *cacheBuilder, BuildRequest) {
	t.Helper()
	store := &cacheStore{dir: t.TempDir()}
	builder := &cacheBuilder{recipe: domain.ImageRecipe{Arch: "aarch64"}}
	if portable {
		builder.recipe.SSHIdentity = "instance"
	}
	service := NewImageService(store, nil, builder)
	service.ArtifactCache = artifactcache.Config{Repository: "nvcr.io/test/cache", Publish: true}
	service.RegistryCache = registry
	service.ensureIdentity = func(context.Context, string) (identity.Identity, error) {
		return identity.Identity{PublicKey: key, PrivateKeyPath: filepath.Join(store.dir, "private")}, nil
	}
	return service, builder, BuildRequest{Tag: "test/image", Directory: directory}
}
func cacheRecipe(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "Image.pkr.hcl"), []byte("recipe"), 0600); err != nil {
		t.Fatal(err)
	}
	return directory
}

func TestPortableImageRemoteHitAcrossSSHStatesSkipsBuild(t *testing.T) {
	ctx := context.Background()
	registry := &cacheRegistry{}
	directory := cacheRecipe(t)
	first, builder, request := newCacheBuild(t, directory, "first-public-key", registry, true)
	if _, err := first.Build(ctx, request); err != nil {
		t.Fatal(err)
	}
	if builder.calls != 1 || registry.publications != 1 {
		t.Fatalf("missing build/publication: %+v %+v", builder, registry)
	}
	second, other, request := newCacheBuild(t, directory, "second-public-key", registry, true)
	image, err := second.Build(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if other.calls != 0 || image.Hash != registry.image.Hash || registry.keys[0] != registry.keys[1] {
		t.Fatalf("remote reuse failed: builds=%d keys=%v", other.calls, registry.keys)
	}
}

func TestPortableImageIgnoresOnlyUndeclaredInheritedVariables(t *testing.T) {
	registry := &cacheRegistry{}
	directory := cacheRecipe(t)
	declared := []string{"ubuntu_image_url", "vm_cpu_model", "vm_ssh_authorized_key", "vm_ssh_private_key_file"}
	build := func(environment []string, explicit map[string]string) *cacheBuilder {
		service, builder, request := newCacheBuild(t, directory, "key", registry, true)
		builder.recipe.DeclaredVariables = declared
		request.Arguments = explicit
		ctx := invocation.WithProcessState(context.Background(), directory, environment)
		if _, err := service.Build(ctx, request); err != nil {
			t.Fatal(err)
		}
		return builder
	}
	base := []string{"PKR_VAR_ubuntu_image_url=https://example.test/ubuntu.img", "PKR_VAR_vm_cpu_model=cortex-a72"}
	if build(base, nil).calls != 1 {
		t.Fatal("first image was not built")
	}
	withHelpers := append(append([]string{}, base...), "PKR_VAR_nico_local_mft_package=/other/run/mft.deb", "PKR_VAR_nico_scout_binary=/other/run/scout")
	if build(withHelpers, nil).calls != 0 {
		t.Fatal("unused sibling helper variables prevented remote reuse")
	}
	if registry.keys[0] != registry.keys[1] {
		t.Fatal("unused inherited variables changed the cache key")
	}
	changed := []string{"PKR_VAR_ubuntu_image_url=https://example.test/new-ubuntu.img", "PKR_VAR_vm_cpu_model=cortex-a72"}
	if build(changed, nil).calls != 1 || registry.keys[1] == registry.keys[2] {
		t.Fatal("declared variable change did not invalidate the key")
	}
	explicit := map[string]string{"explicit_option": "still-passed-to-builder"}
	builder := build(changed, explicit)
	if builder.calls != 1 || builder.variables["explicit_option"] != explicit["explicit_option"] || registry.keys[2] == registry.keys[3] {
		t.Fatal("explicit arguments were dropped by inherited-variable filtering")
	}
}

func TestDeclaredInheritedFileContentsRemainImageInputs(t *testing.T) {
	registry := &cacheRegistry{}
	directory := cacheRecipe(t)
	helper := filepath.Join(t.TempDir(), "helper")
	for _, contents := range []string{"first helper", "second helper"} {
		if err := os.WriteFile(helper, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
		service, builder, request := newCacheBuild(t, directory, "key", registry, true)
		builder.recipe.DeclaredVariables = []string{"helper"}
		ctx := invocation.WithProcessState(context.Background(), directory, []string{"PKR_VAR_helper=" + helper})
		if _, err := service.Build(ctx, request); err != nil {
			t.Fatal(err)
		}
		if builder.calls != 1 || builder.variables["helper"] != helper {
			t.Fatal("declared helper input was ignored")
		}
	}
	if registry.keys[0] == registry.keys[1] {
		t.Fatal("changed declared helper contents did not invalidate the cache key")
	}
}

func TestImageCacheErrorsNeverFallBackToBuild(t *testing.T) {
	for _, message := range []string{"unauthorized", "invalid remote manifest", "transport timeout"} {
		t.Run(message, func(t *testing.T) {
			registry := &cacheRegistry{err: errors.New(message)}
			service, builder, request := newCacheBuild(t, cacheRecipe(t), "key", registry, true)
			if _, err := service.Build(context.Background(), request); !errors.Is(err, registry.err) {
				t.Fatalf("wanted registry failure, got %v", err)
			}
			if builder.calls != 0 {
				t.Fatal("registry failure started builder")
			}
		})
	}
}

func TestChangingRecipeDuringBuildPreventsPublication(t *testing.T) {
	registry := &cacheRegistry{}
	service, builder, request := newCacheBuild(t, cacheRecipe(t), "key", registry, true)
	builder.duringBuild = func() {
		if err := os.WriteFile(filepath.Join(request.Directory, "Image.pkr.hcl"), []byte("changed recipe"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Build(context.Background(), request); err == nil || !strings.Contains(err.Error(), "inputs changed") {
		t.Fatalf("expected input change error, got %v", err)
	}
	if builder.calls != 1 || service.Store.(*cacheStore).publications != 0 || registry.publications != 0 {
		t.Fatal("image built from changing inputs was published")
	}
}

func TestLocalImageHitStillPublishesAndNoCacheBuilds(t *testing.T) {
	registry := &cacheRegistry{}
	service, builder, request := newCacheBuild(t, cacheRecipe(t), "key", registry, true)
	for range 2 {
		if _, err := service.Build(context.Background(), request); err != nil {
			t.Fatal(err)
		}
	}
	if builder.calls != 1 || registry.restores != 1 || registry.publications != 2 {
		t.Fatalf("wrong cache order: builder=%d restores=%d publish=%d", builder.calls, registry.restores, registry.publications)
	}
	request.NoCache = true
	if _, err := service.Build(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if builder.calls != 2 || registry.restores != 1 {
		t.Fatal("no-cache did not bypass local and remote cache")
	}
}

func TestUnmarkedRecipeKeepsLocalIdentityAndNeverShares(t *testing.T) {
	registry := &cacheRegistry{}
	directory := cacheRecipe(t)
	first, _, request := newCacheBuild(t, directory, "first-key", registry, false)
	a, err := first.Build(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	second, _, request := newCacheBuild(t, directory, "second-key", registry, false)
	b, err := second.Build(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if a.BuildInput.Hash == b.BuildInput.Hash || registry.restores != 0 || registry.publications != 0 {
		t.Fatal("unmarked recipe lost private identity isolation")
	}
}

func TestBuildInputTracksExternalContentsAndEnvironment(t *testing.T) {
	ctx := context.Background()
	directory := cacheRecipe(t)
	external := t.TempDir()
	input := filepath.Join(external, "shim")
	if err := os.WriteFile(input, []byte("one"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PKR_VAR_external_binary", input)
	t.Setenv("PKR_VAR_revision", "one")
	registry := &cacheRegistry{}
	service, _, request := newCacheBuild(t, directory, "key", registry, true)
	a, err := service.Build(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, []byte("two"), 0755); err != nil {
		t.Fatal(err)
	}
	b, err := service.Build(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PKR_VAR_revision", "two")
	c, err := service.Build(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if a.BuildInput.Hash == b.BuildInput.Hash || b.BuildInput.Hash == c.BuildInput.Hash {
		t.Fatal("external input changes reused stale image")
	}
	for _, argument := range c.BuildInput.Manifest.Arguments {
		if argument.Name == "vm_ssh_private_key_file" {
			t.Fatal("private identity leaked into input metadata")
		}
	}
}

func TestBuildInputRelocationDeclaredInputsAndOutputExclusions(t *testing.T) {
	ctx := context.Background()
	registry := &cacheRegistry{}
	directory := cacheRecipe(t)
	service, builder, request := newCacheBuild(t, directory, "key", registry, true)
	external := filepath.Join(filepath.Dir(directory), filepath.Base(directory)+"-provision.sh")
	if err := os.WriteFile(external, []byte("initial"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(external) })
	builder.recipe.CacheInputs = []string{"../" + filepath.Base(external)}
	firmware := filepath.Join(t.TempDir(), "firmware.fd")
	if err := os.WriteFile(firmware, []byte("firmware"), 0600); err != nil {
		t.Fatal(err)
	}
	builder.recipe.CacheInputs = append(builder.recipe.CacheInputs, firmware)
	builder.recipe.CacheIgnoreVariables = []string{"serial_log"}
	t.Setenv("PKR_VAR_serial_log", filepath.Join(directory, "output", "serial.log"))
	a, err := service.Build(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(directory, "output"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "output", "serial.log"), []byte("volatile output"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := service.Build(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if a.BuildInput.Hash != b.BuildInput.Hash {
		t.Fatal("output state invalidated cache")
	}
	if err := os.WriteFile(external, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := service.Build(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if b.BuildInput.Hash == c.BuildInput.Hash {
		t.Fatal("declared provisioner change did not invalidate cache")
	}
	if err := os.WriteFile(firmware, []byte("new firmware"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := service.Build(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if c.BuildInput.Hash == d.BuildInput.Hash {
		t.Fatal("declared absolute firmware change did not invalidate cache")
	}
}

func TestBuildInputsUseInvocationEnvironmentAndRelocatableFiles(t *testing.T) {
	t.Setenv("PKR_VAR_daemon_only", "must-not-enter-client-build")
	directory := cacheRecipe(t)
	first := filepath.Join(t.TempDir(), "shim")
	second := filepath.Join(t.TempDir(), "shim")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("same bytes"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	ctx := invocation.WithProcessState(context.Background(), directory, []string{"PKR_VAR_shim=" + first, "PKR_VAR_revision=client"})
	arguments := inheritedBuildArguments(ctx, map[string]string{"revision": "explicit"})
	if arguments["revision"] != "explicit" || arguments["daemon_only"] != "" {
		t.Fatalf("wrong effective environment: %v", arguments)
	}
	service, _, _ := newCacheBuild(t, directory, "key", &cacheRegistry{}, true)
	recipe := domain.ImageRecipe{SSHIdentity: "instance", Arch: "aarch64"}
	a, err := service.calculateBuildInputs(ctx, directory, arguments, recipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	arguments["shim"] = second
	b, err := service.calculateBuildInputs(ctx, directory, arguments, recipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Hash != b.Hash {
		t.Fatal("relocating identical external file invalidated cache")
	}
	recipe.Arch = "x86_64"
	c, err := service.calculateBuildInputs(ctx, directory, arguments, recipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b.Hash == c.Hash {
		t.Fatal("architecture change reused cache")
	}
	parent := &domain.Image{Hash: "sha256:" + strings.Repeat("b", 64)}
	d, err := service.calculateBuildInputs(ctx, directory, arguments, recipe, parent)
	if err != nil {
		t.Fatal(err)
	}
	if c.Hash == d.Hash {
		t.Fatal("parent change reused cache")
	}
}
