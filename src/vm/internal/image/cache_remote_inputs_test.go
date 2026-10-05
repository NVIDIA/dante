// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package image

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/domain"
)

func TestRemoteChecksumChangeInvalidatesImageCache(t *testing.T) {
	var checksum atomic.Value
	checksum.Store(strings.Repeat("a", 64) + "  ubuntu.img\n")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("public checksum request included credentials")
		}
		fmt.Fprint(w, checksum.Load().(string))
	}))
	defer server.Close()
	directory := cacheRecipe(t)
	registry := &cacheRegistry{}
	build := func(key string) *cacheBuilder {
		service, builder, request := newCacheBuild(t, directory, key, registry, true)
		service.cacheHTTPClient = server.Client()
		builder.recipe.CacheRemoteInputs = []string{"file:" + server.URL + "/SHA256SUMS"}
		if _, err := service.Build(context.Background(), request); err != nil {
			t.Fatal(err)
		}
		return builder
	}
	if build("first-key").calls != 1 || build("other-key").calls != 0 {
		t.Fatal("unchanged checksum manifest did not reuse the remote image")
	}
	checksum.Store(strings.Repeat("b", 64) + "  ubuntu.img\n")
	if build("third-key").calls != 1 {
		t.Fatal("changed upstream checksum reused a stale image")
	}
	if len(registry.keys) != 3 || registry.keys[0] != registry.keys[1] || registry.keys[1] == registry.keys[2] {
		t.Fatal("cache keys do not track checksum manifest content")
	}
}

func TestRemoteChecksumFailureNeverBuildsOrLooksUpCache(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				fmt.Fprint(w, "test-sensitive-response")
			}))
			defer server.Close()
			registry := &cacheRegistry{}
			service, builder, request := newCacheBuild(t, cacheRecipe(t), "key", registry, true)
			service.cacheHTTPClient = server.Client()
			builder.recipe.CacheRemoteInputs = []string{server.URL + "/SHA256SUMS"}
			_, err := service.Build(context.Background(), request)
			if err == nil || strings.Contains(err.Error(), "test-sensitive") {
				t.Fatal("checksum failure must stop without response contents")
			}
			if builder.calls != 0 || registry.restores != 0 || registry.publications != 0 {
				t.Fatal("checksum failure was treated as a build cache miss")
			}
		})
	}
}

func TestChangingRemoteChecksumDuringBuildPreventsPublication(t *testing.T) {
	var checksum atomic.Value
	checksum.Store(strings.Repeat("a", 64) + "  ubuntu.img\n")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, checksum.Load().(string))
	}))
	defer server.Close()
	registry := &cacheRegistry{}
	service, builder, request := newCacheBuild(t, cacheRecipe(t), "key", registry, true)
	service.cacheHTTPClient = server.Client()
	builder.recipe.CacheRemoteInputs = []string{server.URL + "/SHA256SUMS"}
	builder.duringBuild = func() { checksum.Store(strings.Repeat("b", 64) + "  ubuntu.img\n") }
	if _, err := service.Build(context.Background(), request); err == nil || !strings.Contains(err.Error(), "inputs changed") {
		t.Fatalf("expected input change error, got %v", err)
	}
	if builder.calls != 1 || service.Store.(*cacheStore).publications != 0 || registry.publications != 0 {
		t.Fatal("image built across an upstream checksum change was published")
	}
}

func TestRemoteChecksumBoundsAndCancellation(t *testing.T) {
	for _, size := range []int{0, maxRemoteCacheInputBytes + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, strings.Repeat("a", size))
			}))
			defer server.Close()
			service := ImageService{cacheHTTPClient: server.Client()}
			if _, err := service.fetchRemoteCacheInput(context.Background(), server.URL); err == nil {
				t.Fatal("accepted an empty or oversized checksum manifest")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (ImageService{}).fetchRemoteCacheInput(ctx, "https://example.test/SHA256SUMS"); !errors.Is(err, context.Canceled) {
		t.Fatalf("checksum request ignored cancellation: %v", err)
	}
}

func TestRemoteChecksumRejectsCredentialsAndInsecureURLs(t *testing.T) {
	service := ImageService{}
	for _, input := range []string{"http://example.test/SHA256SUMS", "https://user:test-sensitive@example.test/SHA256SUMS", "https://example.test/SHA256SUMS?token=test-sensitive", "https://example.test/SHA256SUMS#fragment", "none", "sha256:bad"} {
		_, err := service.calculateBuildInputs(context.Background(), cacheRecipe(t), nil, domain.ImageRecipe{CacheRemoteInputs: []string{input}}, nil)
		if err == nil || strings.Contains(err.Error(), "test-sensitive") {
			t.Fatal("unsafe checksum input was accepted or included in error")
		}
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.test/SHA256SUMS", http.StatusFound)
	}))
	defer server.Close()
	service.cacheHTTPClient = server.Client()
	if _, err := service.fetchRemoteCacheInput(context.Background(), server.URL); err == nil {
		t.Fatal("accepted an insecure checksum redirect")
	}
}

func TestLocalAndFixedChecksumInputs(t *testing.T) {
	root := t.TempDir()
	checksum := filepath.Join(root, "SHA256SUMS")
	if err := os.WriteFile(checksum, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	directory := cacheRecipe(t)
	service := ImageService{}
	recipe := domain.ImageRecipe{CacheRemoteInputs: []string{"file:" + checksum, "sha256:" + strings.Repeat("a", 64)}}
	first, err := service.calculateBuildInputs(context.Background(), directory, nil, recipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(checksum, []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := service.calculateBuildInputs(context.Background(), directory, nil, recipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Hash == second.Hash {
		t.Fatal("changed local checksum manifest did not invalidate the key")
	}
	if err := os.Remove(checksum); err != nil {
		t.Fatal(err)
	}
	if _, err := service.calculateBuildInputs(context.Background(), directory, nil, recipe, nil); err == nil {
		t.Fatal("missing local checksum manifest was accepted")
	}
}
