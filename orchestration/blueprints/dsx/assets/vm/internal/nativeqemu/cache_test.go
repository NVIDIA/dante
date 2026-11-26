// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nativeqemu

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/nvidia/dante/src/vm/internal/artifactbundle"
	"github.com/nvidia/dante/src/vm/internal/artifactcache"
)

type fixtureBuilder struct {
	builds, verifies int
	buildErr         error
}

func (b *fixtureBuilder) Build(_ context.Context, prefix, destination string) error {
	b.builds++
	if b.buildErr != nil {
		return b.buildErr
	}
	path := filepath.Join(destination, prefix, "bin")
	if err := os.MkdirAll(path, 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(path, "qemu"), []byte("verified runtime"), 0755)
}
func (b *fixtureBuilder) Verify(_ context.Context, prefix string) error {
	b.verifies++
	data, err := os.ReadFile(filepath.Join(prefix, "bin", "qemu"))
	if err != nil {
		return err
	}
	if string(data) != "verified runtime" {
		return errors.New("invalid runtime")
	}
	return nil
}
func fixtureInstaller(t *testing.T, config artifactcache.Config, builder *fixtureBuilder) Installer {
	t.Helper()
	return Installer{Root: t.TempDir(), Builder: builder, Cache: config, inputKey: func(context.Context, string) (string, error) { return strings.Repeat("a", 64), nil }}
}

func TestNativeCacheMissPublishesAndCleanHostRestores(t *testing.T) {
	server := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	defer server.Close()
	config := artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache", Publish: true}
	builder := &fixtureBuilder{}
	first := fixtureInstaller(t, config, builder)
	if err := first.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if builder.builds != 1 {
		t.Fatalf("miss builds=%d", builder.builds)
	}
	if err := first.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if builder.builds != 1 {
		t.Fatal("local hit rebuilt")
	}
	cleanBuilder := &fixtureBuilder{}
	clean := fixtureInstaller(t, config, cleanBuilder)
	if err := clean.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if cleanBuilder.builds != 0 || cleanBuilder.verifies != 1 {
		t.Fatalf("restore builds=%d verifies=%d", cleanBuilder.builds, cleanBuilder.verifies)
	}
	current, err := os.Readlink(filepath.Join(clean.Root, "current"))
	if err != nil || current != strings.Repeat("a", 64) {
		t.Fatalf("activation=%q %v", current, err)
	}
	info, err := os.Stat(filepath.Join(clean.Root, current))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("restored runtime traversal=%v %v", info, err)
	}
	// Republish of a restored local hit must retain deterministic tar modes.
	if err := clean.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestNativeBundleMissBuildsTheRequestedInputsWithoutPublication(t *testing.T) {
	requests := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("read-only bundle attempted %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path == "/v2/" {
			w.WriteHeader(http.StatusOK)
			return
		}
		requests <- r.URL.Path
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	config := artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache", Tag: "bundle-1.0.3"}
	for _, key := range []string{strings.Repeat("a", 64), strings.Repeat("b", 64)} {
		builder := &fixtureBuilder{}
		installer := fixtureInstaller(t, config, builder)
		installer.inputKey = func(context.Context, string) (string, error) { return key, nil }
		if err := installer.Install(t.Context()); err != nil || builder.builds != 1 || builder.verifies != 1 {
			t.Fatalf("bundle miss did not build and verify the requested inputs: builds=%d verifies=%d error=%v", builder.builds, builder.verifies, err)
		}
		select {
		case path := <-requests:
			if want := "/v2/cache/vmctl-native-qemu/manifests/inputs-" + key + "-bundle-1.0.3"; path != want {
				t.Fatalf("bundle lookup=%s, want %s", path, want)
			}
		default:
			t.Fatal("native QEMU build skipped the selected bundle lookup")
		}
	}
}

func TestNativeCacheLocalHitCanPublishLater(t *testing.T) {
	server := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	defer server.Close()
	config := artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache"}
	builder := &fixtureBuilder{}
	first := fixtureInstaller(t, config, builder)
	if err := first.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	first.Cache.Publish = true
	if err := first.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if builder.builds != 1 {
		t.Fatal("enabling publication rebuilt a local hit")
	}
	cleanBuilder := &fixtureBuilder{}
	clean := fixtureInstaller(t, config, cleanBuilder)
	if err := clean.Install(t.Context()); err != nil || cleanBuilder.builds != 0 {
		t.Fatalf("publication did not hydrate remote: %v", err)
	}
}

func TestNativeCacheErrorsNeverBuildOrChangeCurrent(t *testing.T) {
	for _, status := range []int{401, 403, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v2/" {
					w.WriteHeader(200)
					return
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			builder := &fixtureBuilder{}
			installer := fixtureInstaller(t, artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache", Publish: true}, builder)
			if err := os.Symlink("previous", filepath.Join(installer.Root, "current")); err != nil {
				t.Fatal(err)
			}
			if err := installer.Install(t.Context()); err == nil || builder.builds != 0 {
				t.Fatalf("remote failure compiled: %v", err)
			}
			current, err := os.Readlink(filepath.Join(installer.Root, "current"))
			if err != nil || current != "previous" {
				t.Fatal("failed restore changed current")
			}
		})
	}
}

func TestNativeCacheVerificationFailureDoesNotBuildOrActivate(t *testing.T) {
	server := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	defer server.Close()
	config := artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache", Publish: true}
	bad := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bad, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "bin", "qemu"), []byte("wrong runtime"), 0755); err != nil {
		t.Fatal(err)
	}
	client := artifactbundle.Client{Config: config}
	if err := client.Push(t.Context(), "native-qemu", strings.Repeat("a", 64), bad); err != nil {
		t.Fatal(err)
	}
	builder := &fixtureBuilder{}
	installer := fixtureInstaller(t, config, builder)
	if err := installer.Install(t.Context()); err == nil || builder.builds != 0 {
		t.Fatalf("invalid restored runtime accepted: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(installer.Root, "current")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid restored runtime activated")
	}
}

func TestNativeCacheKeyFailureAndInvalidKeysStopBeforeBuild(t *testing.T) {
	for _, key := range []string{"failure", "../escape"} {
		t.Run(key, func(t *testing.T) {
			builder := &fixtureBuilder{}
			installer := fixtureInstaller(t, artifactcache.Config{Repository: "registry.example/cache"}, builder)
			installer.inputKey = func(context.Context, string) (string, error) {
				if key == "failure" {
					return "", errors.New("dependency probe unavailable")
				}
				return key, nil
			}
			if err := installer.Install(t.Context()); err == nil || builder.builds != 0 {
				t.Fatalf("invalid cache key accepted: %v", err)
			}
		})
	}
}

func TestNativeInputDigestInvalidatesPrefixRecipeDependenciesAndFlags(t *testing.T) {
	base, err := inputDigest("/opt/qemu", "recipe", []byte("os"), []byte("gcc=1"), map[string]string{"CC": "gcc"})
	if err != nil {
		t.Fatal(err)
	}
	variants := []struct{ root, recipe, release, packages, cc string }{
		{"/other/qemu", "recipe", "os", "gcc=1", "gcc"},
		{"/opt/qemu", "new-recipe", "os", "gcc=1", "gcc"},
		{"/opt/qemu", "recipe", "new-os", "gcc=1", "gcc"},
		{"/opt/qemu", "recipe", "os", "gcc=2", "gcc"},
		{"/opt/qemu", "recipe", "os", "gcc=1", "clang"},
	}
	for _, v := range variants {
		got, err := inputDigest(v.root, v.recipe, []byte(v.release), []byte(v.packages), map[string]string{"CC": v.cc})
		if err != nil || got == base {
			t.Fatalf("cache identity reused for %+v: %v", v, err)
		}
	}
}
