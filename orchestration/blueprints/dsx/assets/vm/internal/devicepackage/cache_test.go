// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package devicepackage

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/nvidia/dante/src/vm/internal/artifactcache"
	"github.com/nvidia/dante/src/vm/internal/clients/deviceregistry"
	"github.com/nvidia/dante/src/vm/internal/deviceartifact"
	"github.com/nvidia/dante/src/vm/internal/deviceartifact/devicetest"
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
	"github.com/nvidia/dante/src/vm/internal/state"
)

type cacheRegistry struct {
	Registry
	items         map[string]deviceartifact.Bundle
	pullErr       error
	pulls, pushes int
	conflict      func(name.Reference, deviceartifact.Bundle) deviceartifact.Bundle
}

func (r *cacheRegistry) Pull(_ context.Context, ref name.Reference, _ deviceartifact.Platform) (deviceartifact.Bundle, error) {
	r.pulls++
	if r.pullErr != nil {
		return deviceartifact.Bundle{}, r.pullErr
	}
	if b, ok := r.items[ref.Name()]; ok {
		return b, nil
	}
	return deviceartifact.Bundle{}, &diagnostic.Error{Code: diagnostic.CodeNotFound, Summary: "missing fixture"}
}

func (r *cacheRegistry) Push(_ context.Context, ref name.Reference, bundles []deviceartifact.Bundle, replace bool) (string, error) {
	r.pushes++
	if replace {
		return "", errors.New("cache attempted mutable publication")
	}
	if r.conflict != nil {
		r.items[ref.Name()] = r.conflict(ref, bundles[0])
		return "", &diagnostic.Error{Code: diagnostic.CodeConflict, Summary: "concurrent publication"}
	}
	if existing, ok := r.items[ref.Name()]; ok && existing.Digest != bundles[0].Digest {
		return "", &diagnostic.Error{Code: diagnostic.CodeConflict, Summary: "immutable cache tag"}
	}
	r.items[ref.Name()] = bundles[0]
	return bundles[0].Digest, nil
}

func cacheService(t *testing.T, r Registry, c *devicetest.Compiler) *Service {
	t.Helper()
	store, err := state.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	platform := HostPlatform()
	platform.OS = "linux"
	return &Service{Store: store, Platform: platform, Compiler: c, Registry: r, Cache: artifactcache.Config{Repository: "registry.example/cache", Publish: true}}
}

func TestBuildCachePublishesLocalHitAndReusesOnCleanHost(t *testing.T) {
	r := &cacheRegistry{items: map[string]deviceartifact.Bundle{}}
	c := devicetest.NewCompiler()
	s := cacheService(t, r, c)
	s.Cache = artifactcache.Config{}
	source := devicetest.Module(t)
	// Staging normalizes unreadable-for-writing source permissions. These
	// must not cause the next request to miss its previous builds.json entry.
	if err := os.Chmod(filepath.Join(source, "go.mod"), 0400); err != nil {
		t.Fatal(err)
	}
	first, err := s.Build(t.Context(), BuildRequest{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	s.Cache = artifactcache.Config{Repository: "registry.example/cache", Publish: true}
	second, err := s.Build(t.Context(), BuildRequest{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	if c.Builds != 1 || r.pushes != 1 || first.Digest != second.Digest {
		t.Fatalf("local reuse: builds=%d pushes=%d", c.Builds, r.pushes)
	}
	cleanCompiler := devicetest.NewCompiler()
	clean := cacheService(t, r, cleanCompiler)
	third, err := clean.Build(t.Context(), BuildRequest{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	if cleanCompiler.Builds != 0 || third.Digest != first.Digest {
		t.Fatal("clean host recompiled a remote hit")
	}
	index, err := os.ReadFile(filepath.Join(clean.root(), buildsFile))
	if err != nil {
		t.Fatal(err)
	}
	var builds map[string]string
	if err := json.Unmarshal(index, &builds); err != nil {
		t.Fatal(err)
	}
	if builds[first.Metadata.BuildInputHash] != first.Digest {
		t.Fatal("pull did not populate builds.json")
	}
	clean.Cache.Publish = false
	r.pullErr = errors.New("offline after hydration")
	if _, err := clean.Build(t.Context(), BuildRequest{Source: source}); err != nil {
		t.Fatal(err)
	}
}

func TestBuildCacheRejectsRemoteFailuresAndUntrustedMetadata(t *testing.T) {
	for _, code := range []diagnostic.Code{diagnostic.CodePermission, diagnostic.CodeUnavailable, diagnostic.CodeCorrupt, diagnostic.CodeInvalidInput} {
		t.Run(string(code), func(t *testing.T) {
			r := &cacheRegistry{pullErr: &diagnostic.Error{Code: code, Summary: "remote failure"}}
			c := devicetest.NewCompiler()
			s := cacheService(t, r, c)
			if _, err := s.Build(t.Context(), BuildRequest{Source: devicetest.Module(t)}); !diagnostic.IsCode(err, code) || c.Builds != 0 {
				t.Fatalf("failure fell through: %v, builds=%d", err, c.Builds)
			}
		})
	}
	for _, kind := range []string{"hash", "platform", "abi", "corrupt", "missing-hash"} {
		t.Run(kind, func(t *testing.T) {
			r := &cacheRegistry{items: map[string]deviceartifact.Bundle{}}
			source := devicetest.Module(t)
			_, err := cacheService(t, r, devicetest.NewCompiler()).Build(t.Context(), BuildRequest{Source: source})
			if err != nil {
				t.Fatal(err)
			}
			for key, b := range r.items {
				switch kind {
				case "hash":
					b.Metadata.BuildInputHash = deviceartifact.Digest([]byte("wrong"))
				case "missing-hash":
					b.Metadata.BuildInputHash = ""
				case "platform":
					arch := "arm64"
					if runtime.GOARCH == "arm64" {
						arch = "amd64"
					}
					other, e := devicetest.Bundle(arch)
					if e != nil {
						t.Fatal(e)
					}
					other.Metadata.BuildInputHash = b.Metadata.BuildInputHash
					b = other
				case "abi":
					b.Config = []byte("invalid")
					r.items[key] = b
					continue
				case "corrupt":
					b.Library[0] ^= 1
					r.items[key] = b
					continue
				}
				b, err = deviceregistry.Encode(b)
				if err != nil {
					t.Fatal(err)
				}
				r.items[key] = b
			}
			c := devicetest.NewCompiler()
			if _, err := cacheService(t, r, c).Build(t.Context(), BuildRequest{Source: source}); err == nil || c.Builds != 0 {
				t.Fatalf("accepted %s package or compiled: %v", kind, err)
			}
		})
	}
}

func TestBuildCacheInvalidatesSourceVersionToolchainAndSDK(t *testing.T) {
	r := &cacheRegistry{items: map[string]deviceartifact.Bundle{}}
	c := devicetest.NewCompiler()
	s := cacheService(t, r, c)
	source := devicetest.Module(t)
	request := BuildRequest{Source: source}
	previous, err := s.Build(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(){
		func() {
			if err := os.WriteFile(filepath.Join(source, "input.go"), []byte("// changed source\n"), 0600); err != nil {
				t.Fatal(err)
			}
		},
		func() { request.Version = "1.2.3" },
		func() { c.Revision++ },
	} {
		change()
		next, err := s.Build(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		if previous.Metadata.BuildInputHash == next.Metadata.BuildInputHash {
			t.Fatal("changed inputs reused key")
		}
		previous = next
	}
	one, err := s.inputHash(t.Context(), source, source, "1.2.3", deviceartifact.Digest([]byte("sdk1")))
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.inputHash(t.Context(), source, source, "1.2.3", deviceartifact.Digest([]byte("sdk2")))
	if err != nil {
		t.Fatal(err)
	}
	if one == two || c.Builds != 4 {
		t.Fatalf("invalidation failed: %d builds", c.Builds)
	}
}

func TestBuildCacheAcceptsConcurrentImmutableWinner(t *testing.T) {
	r := &cacheRegistry{items: map[string]deviceartifact.Bundle{}}
	r.conflict = func(_ name.Reference, b deviceartifact.Bundle) deviceartifact.Bundle { return b }
	c := devicetest.NewCompiler()
	s := cacheService(t, r, c)
	if _, err := s.Build(t.Context(), BuildRequest{Source: devicetest.Module(t)}); err != nil {
		t.Fatal(err)
	}
	if r.pushes != 1 || c.Builds != 1 {
		t.Fatal("concurrent publication was not reused")
	}
}

func TestBuildCacheWithOCIRegistryAndDeniedAccess(t *testing.T) {
	server := httptest.NewServer(registry.New())
	defer server.Close()
	c := devicetest.NewCompiler()
	first := cacheService(t, deviceregistry.Client{}, c)
	first.Cache.Repository = strings.TrimPrefix(server.URL, "http://") + "/cache"
	source := devicetest.Module(t)
	built, err := first.Build(t.Context(), BuildRequest{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	secondCompiler := devicetest.NewCompiler()
	second := cacheService(t, deviceregistry.Client{}, secondCompiler)
	second.Cache = first.Cache
	pulled, err := second.Build(t.Context(), BuildRequest{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	if built.Digest != pulled.Digest || secondCompiler.Builds != 0 {
		t.Fatal("real registry hit recompiled")
	}
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer denied.Close()
	thirdCompiler := devicetest.NewCompiler()
	third := cacheService(t, deviceregistry.Client{}, thirdCompiler)
	third.Cache.Repository = strings.TrimPrefix(denied.URL, "http://") + "/cache"
	if _, err := third.Build(t.Context(), BuildRequest{Source: source}); !diagnostic.IsCode(err, diagnostic.CodePermission) || thirdCompiler.Builds != 0 {
		t.Fatalf("access denial fell through: %v", err)
	}
}

func TestBuildIndexesTheStagedSourceAndRejectsLocalCorruption(t *testing.T) {
	r := &cacheRegistry{items: map[string]deviceartifact.Bundle{}}
	c := devicetest.NewCompiler()
	s := cacheService(t, r, c)
	s.Cache = artifactcache.Config{}
	source := devicetest.Module(t)
	c.DuringBuild = func() {
		if err := os.WriteFile(filepath.Join(source, "changed.go"), []byte("// new source\n"), 0600); err != nil {
			t.Error(err)
		}
	}
	first, err := s.Build(t.Context(), BuildRequest{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	c.DuringBuild = nil
	second, err := s.Build(t.Context(), BuildRequest{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	if c.Builds != 2 || first.Metadata.BuildInputHash == second.Metadata.BuildInputHash {
		t.Fatal("source change during build poisoned the build index")
	}
	if err := os.WriteFile(second.LibraryPath, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Build(t.Context(), BuildRequest{Source: source}); err == nil || c.Builds != 2 || r.pulls != 0 {
		t.Fatal("corrupt local hit silently fell through")
	}
}

func TestBuildInputMetadataRemainsOptionalButValidated(t *testing.T) {
	b, err := devicetest.Bundle(runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Metadata.Validate(); err != nil {
		t.Fatal("legacy package rejected", err)
	}
	b.Metadata.BuildInputHash = "sha256:invalid"
	if err := b.Metadata.Validate(); err == nil {
		t.Fatal("malformed build input digest accepted")
	}
}

func TestBuildCacheMissingReferencedBlobIsNotAMiss(t *testing.T) {
	for _, missing := range []string{"config", "layer"} {
		t.Run(missing, func(t *testing.T) {
			var blocked atomic.Value
			blocked.Store("")
			backing := registry.New()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if digest := blocked.Load().(string); digest != "" && r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/blobs/"+digest) {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				backing.ServeHTTP(w, r)
			}))
			defer server.Close()
			source := devicetest.Module(t)
			first := cacheService(t, deviceregistry.Client{}, devicetest.NewCompiler())
			first.Cache.Repository = strings.TrimPrefix(server.URL, "http://") + "/cache"
			entry, err := first.Build(t.Context(), BuildRequest{Source: source})
			if err != nil {
				t.Fatal(err)
			}
			b, err := first.load(entry.Digest)
			if err != nil {
				t.Fatal(err)
			}
			var manifest v1.Manifest
			if err := json.Unmarshal(b.Manifest, &manifest); err != nil {
				t.Fatal(err)
			}
			digest := manifest.Config.Digest.String()
			if missing == "layer" {
				digest = manifest.Layers[0].Digest.String()
			}
			blocked.Store(digest)
			compiler := devicetest.NewCompiler()
			second := cacheService(t, deviceregistry.Client{}, compiler)
			second.Cache = first.Cache
			if _, err := second.Build(t.Context(), BuildRequest{Source: source}); !diagnostic.IsCode(err, diagnostic.CodeCorrupt) || compiler.Builds != 0 {
				t.Fatalf("missing referenced %s caused rebuild: %v, builds=%d", missing, err, compiler.Builds)
			}
		})
	}
}
