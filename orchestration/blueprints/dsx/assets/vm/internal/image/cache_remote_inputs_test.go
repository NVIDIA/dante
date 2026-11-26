// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package image

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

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

func TestRemoteChecksumRetriesHTTPFailures(t *testing.T) {
	for _, status := range []int{408, 429, 500, 502, 503, 504, 401, 403, 404, 501} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(status)
				fmt.Fprint(w, "test-sensitive-response")
			}))
			defer server.Close()
			service := ImageService{cacheHTTPClient: server.Client()}
			_, err := service.fetchRemoteCacheInput(context.Background(), server.URL)
			want := int32(3)
			if status == 401 || status == 403 || status == 404 || status == 501 {
				want = 1
			}
			if calls.Load() != want || err == nil || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", status)) || strings.Contains(err.Error(), "test-sensitive") {
				t.Fatalf("calls=%d want=%d, error=%v", calls.Load(), want, err)
			}
		})
	}
}

func TestRemoteChecksumPostBuildRetry(t *testing.T) {
	for _, outcome := range []string{"unchanged", "changed", "unavailable"} {
		t.Run(outcome, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				call := calls.Add(1)
				if call == 2 || call == 3 || (call > 1 && outcome == "unavailable") {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				digest := strings.Repeat("a", 64)
				if call > 1 && outcome == "changed" {
					digest = strings.Repeat("b", 64)
				}
				fmt.Fprintf(w, "%s  ubuntu.img\n", digest)
			}))
			defer server.Close()
			registry := &cacheRegistry{}
			service, builder, request := newCacheBuild(t, cacheRecipe(t), "key", registry, true)
			service.cacheHTTPClient = server.Client()
			builder.recipe.CacheRemoteInputs = []string{server.URL + "/SHA256SUMS"}
			_, err := service.Build(context.Background(), request)
			if calls.Load() != 4 || builder.calls != 1 {
				t.Fatalf("fetches=%d builds=%d", calls.Load(), builder.calls)
			}
			if outcome == "unchanged" {
				if err != nil || registry.publications != 1 || service.Store.(*cacheStore).publications != 1 {
					t.Fatalf("recovered build not published: %v", err)
				}
			} else {
				if err == nil || registry.publications != 0 || service.Store.(*cacheStore).publications != 0 {
					t.Fatalf("invalid build published: %v", err)
				}
				if outcome == "changed" && !strings.Contains(err.Error(), "inputs changed") {
					t.Fatalf("expected changed inputs: %v", err)
				}
			}
		})
	}
}

type checksumTransport func(*http.Request) (*http.Response, error)

func (f checksumTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRemoteChecksumTransportRetriesPreserveCause(t *testing.T) {
	var calls int
	cause := &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
	service := ImageService{cacheHTTPClient: &http.Client{Transport: checksumTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, cause
	})}}
	_, err := service.fetchRemoteCacheInput(context.Background(), "https://example.test/SHA256SUMS")
	if calls != 3 || !errors.Is(err, syscall.ECONNRESET) || !strings.Contains(err.Error(), "connection reset") || !strings.Contains(err.Error(), "3 attempt(s)") {
		t.Fatalf("calls=%d error=%v", calls, err)
	}
}

func TestRemoteChecksumRetryCancellation(t *testing.T) {
	var calls atomic.Int32
	service := ImageService{cacheHTTPClient: &http.Client{Transport: checksumTransport(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, io.ErrUnexpectedEOF
	})}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := service.fetchRemoteCacheInput(ctx, "https://example.test/SHA256SUMS")
	if !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 1 {
		t.Fatalf("calls=%d error=%v", calls.Load(), err)
	}
}

func TestRemoteChecksumTruncatedBodyRetries(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", "1000")
		}
		fmt.Fprint(w, "manifest")
	}))
	defer server.Close()
	service := ImageService{cacheHTTPClient: server.Client()}
	body, err := service.fetchRemoteCacheInput(context.Background(), server.URL)
	if err != nil || string(body) != "manifest" || calls.Load() != 2 {
		t.Fatalf("calls=%d body=%q error=%v", calls.Load(), body, err)
	}
}

func TestRemoteChecksumUnsafeRedirectDoesNotLeakOrRetry(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "https://user:test-sensitive@example.test/SHA256SUMS?token=test-sensitive", http.StatusFound)
	}))
	defer server.Close()
	service := ImageService{cacheHTTPClient: server.Client()}
	_, err := service.fetchRemoteCacheInput(context.Background(), server.URL)
	if calls.Load() != 1 || err == nil || strings.Contains(err.Error(), "test-sensitive") {
		t.Fatalf("calls=%d error=%v", calls.Load(), err)
	}
}
