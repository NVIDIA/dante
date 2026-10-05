// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package artifactbundle

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/nvidia/dante/src/vm/internal/artifactcache"
	"runtime"
)

func TestRegistryRoundTripAndImmutableTag(t *testing.T) {
	server := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	defer server.Close()
	client := Client{Config: artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache", Publish: true}}
	ctx := context.Background()
	key := strings.Repeat("a", 64)
	source := t.TempDir()
	file := filepath.Join(source, "helper")
	if err := os.WriteFile(file, []byte("binary"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("helper", filepath.Join(source, "alias")); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "restored")
	if hit, err := client.Restore(ctx, "helpers", key, destination); err != nil || hit {
		t.Fatalf("miss = %v, %v", hit, err)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("miss created output: %v", err)
	}
	if err := client.Push(ctx, "helpers", key, source); err != nil {
		t.Fatal(err)
	}
	if err := client.Push(ctx, "helpers", key, source); err != nil {
		t.Fatalf("identical push: %v", err)
	}
	if hit, err := client.Restore(ctx, "helpers", key, destination); err != nil || !hit {
		t.Fatalf("hit = %v, %v", hit, err)
	}
	data, err := os.ReadFile(filepath.Join(destination, "alias"))
	if err != nil || string(data) != "binary" {
		t.Fatalf("restored bytes %q %v", data, err)
	}
	info, err := os.Stat(filepath.Join(destination, "helper"))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("mode %v %v", info, err)
	}
	if err := os.WriteFile(file, []byte("different binary"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := client.Push(ctx, "helpers", key, source); err == nil {
		t.Fatal("changed content replaced immutable tag")
	}
	if hit, err := client.Restore(ctx, "helpers", key, destination); err == nil || hit {
		t.Fatal("nonempty output was replaced")
	}
}

func TestRegistryErrorsAreNotCacheMisses(t *testing.T) {
	for _, status := range []int{401, 403, 429, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v2/" {
					w.WriteHeader(200)
					return
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			client := Client{Config: artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache"}}
			if hit, err := client.Restore(context.Background(), "helpers", strings.Repeat("a", 64), filepath.Join(t.TempDir(), "out")); err == nil || hit {
				t.Fatalf("status %d treated as miss: %v %v", status, hit, err)
			}
		})
	}
}

func TestRestoreExistingEmptyDirectory(t *testing.T) {
	server := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	defer server.Close()
	client := Client{Config: artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache", Publish: true}}
	key := strings.Repeat("a", 64)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "tool"), []byte("verified tool"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := client.Push(t.Context(), "helpers", key, source); err != nil {
		t.Fatal(err)
	}
	// helper-cache.sh uses mktemp -d for the restore destination.
	destination := t.TempDir()
	if hit, err := client.Restore(t.Context(), "helpers", key, destination); err != nil || !hit {
		t.Fatalf("restore into existing empty directory = %v, %v", hit, err)
	}
	data, err := os.ReadFile(filepath.Join(destination, "tool"))
	if err != nil || string(data) != "verified tool" {
		t.Fatalf("restored content = %q, %v", data, err)
	}
	info, err := os.Stat(destination)
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("restored root mode = %v, %v", info, err)
	}
	for _, kind := range []string{"nonempty", "symlink", "file"} {
		t.Run(kind, func(t *testing.T) {
			destination := filepath.Join(t.TempDir(), "destination")
			var preserved string
			switch kind {
			case "nonempty":
				if err := os.Mkdir(destination, 0700); err != nil {
					t.Fatal(err)
				}
				preserved = filepath.Join(destination, "existing")
			case "symlink":
				target := t.TempDir()
				if err := os.Symlink(target, destination); err != nil {
					t.Fatal(err)
				}
				preserved = filepath.Join(target, "existing")
			case "file":
				preserved = destination
			}
			if err := os.WriteFile(preserved, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(destination)
			if err != nil {
				t.Fatal(err)
			}
			if hit, err := client.Restore(t.Context(), "helpers", key, destination); err == nil || hit {
				t.Fatalf("unsafe destination accepted: %v, %v", hit, err)
			}
			after, err := os.Lstat(destination)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("failed restore replaced destination: %v", err)
			}
			data, err := os.ReadFile(preserved)
			if err != nil || string(data) != "keep" {
				t.Fatalf("failed restore changed destination content: %q, %v", data, err)
			}
		})
	}
}

func TestRestoreMissAndErrorPreserveEmptyDirectory(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v2/" {
					w.WriteHeader(http.StatusOK)
					return
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			client := Client{Config: artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache"}}
			destination := t.TempDir()
			before, err := os.Stat(destination)
			if err != nil {
				t.Fatal(err)
			}
			hit, err := client.Restore(t.Context(), "helpers", strings.Repeat("a", 64), destination)
			if hit || (status == http.StatusNotFound) != (err == nil) {
				t.Fatalf("restore status %d = %v, %v", status, hit, err)
			}
			after, err := os.Stat(destination)
			if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
				t.Fatalf("miss/error changed destination: %v", err)
			}
			entries, err := os.ReadDir(destination)
			if err != nil || len(entries) != 0 {
				t.Fatalf("miss/error populated destination: %v, %v", entries, err)
			}
		})
	}
}

func TestUnpackRejectsUnsafeEntries(t *testing.T) {
	for _, header := range []*tar.Header{
		{Name: "../escape", Typeflag: tar.TypeReg},
		{Name: "/escape", Typeflag: tar.TypeReg},
		{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "../../escape"},
		{Name: "link", Typeflag: tar.TypeLink, Linkname: "target"},
		{Name: "pipe", Typeflag: tar.TypeFifo},
	} {
		t.Run(header.Name+string(header.Typeflag), func(t *testing.T) {
			var buf bytes.Buffer
			w := tar.NewWriter(&buf)
			if err := w.WriteHeader(header); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if err := unpack(context.Background(), &buf, t.TempDir()); err == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
}

func TestBundlePreservesModesAndDeterministicArchive(t *testing.T) {
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "sub"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "sub", "tool"), []byte("test"), 0710); err != nil {
		t.Fatal(err)
	}
	var original bytes.Buffer
	if err := pack(t.Context(), source, &original); err != nil {
		t.Fatal(err)
	}
	destination := t.TempDir()
	if err := unpack(t.Context(), bytes.NewReader(original.Bytes()), destination); err != nil {
		t.Fatal(err)
	}
	var restored bytes.Buffer
	if err := pack(t.Context(), destination, &restored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original.Bytes(), restored.Bytes()) {
		t.Fatal("restored modes or metadata changed archive identity")
	}
}

func TestArchiveLimitsAndDuplicates(t *testing.T) {
	var target bytes.Buffer
	bounded := boundedWriter{writer: &target, remaining: 3}
	if _, err := bounded.Write([]byte("four")); err == nil || target.Len() != 0 {
		t.Fatal("writer exceeded its archive limit")
	}
	for _, headers := range [][]*tar.Header{
		{{Name: "huge", Typeflag: tar.TypeReg, Size: maxArchive + 1}},
		{{Name: "same", Typeflag: tar.TypeReg}, {Name: "same", Typeflag: tar.TypeReg}},
	} {
		var archive bytes.Buffer
		w := tar.NewWriter(&archive)
		for _, header := range headers {
			if err := w.WriteHeader(header); err != nil {
				t.Fatal(err)
			}
		}
		// The oversize fixture intentionally ends after its header, before any allocation.
		if err := unpack(t.Context(), &archive, t.TempDir()); err == nil {
			t.Fatal("oversize or duplicate archive accepted")
		}
	}
}

type modifiedImage struct {
	v1.Image
	manifest, config []byte
}

func (i modifiedImage) RawManifest() ([]byte, error) {
	if i.manifest != nil {
		return i.manifest, nil
	}
	return i.Image.RawManifest()
}
func (i modifiedImage) Digest() (v1.Hash, error) {
	raw, err := i.RawManifest()
	if err != nil {
		return v1.Hash{}, err
	}
	sum := sha256.Sum256(raw)
	return v1.NewHash(fmt.Sprintf("sha256:%x", sum))
}
func (i modifiedImage) RawConfigFile() ([]byte, error) {
	if i.config != nil {
		return i.config, nil
	}
	return i.Image.RawConfigFile()
}

func TestValidateRejectsInconsistentConfigAndLayerIdentity(t *testing.T) {
	var archive bytes.Buffer
	if err := pack(t.Context(), t.TempDir(), &archive); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "bundle.tar")
	if err := os.WriteFile(file, archive.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	layer, err := tarball.LayerFromFile(file, tarball.WithMediaType(types.OCILayer))
	if err != nil {
		t.Fatal(err)
	}
	img, err := mutate.AppendLayers(empty.Image, layer)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	archiveHash := sha256.Sum256(archive.Bytes())
	cfg := &v1.ConfigFile{OS: runtime.GOOS, Architecture: runtime.GOARCH, Config: v1.Config{Labels: map[string]string{"io.vm.artifact.schema": schema, "io.vm.artifact.kind": "tools", "io.vm.artifact.inputs": key, "io.vm.archive.sha256": fmt.Sprintf("%x", archiveHash)}}}
	diffID, err := layer.DiffID()
	if err != nil {
		t.Fatal(err)
	}
	cfg.RootFS = v1.RootFS{Type: "layers", DiffIDs: []v1.Hash{diffID}}
	img, err = mutate.ConfigFile(img, cfg)
	if err != nil {
		t.Fatal(err)
	}
	img = mutate.MediaType(mutate.ConfigMediaType(img, types.OCIConfigJSON), types.OCIManifestSchema1)
	if _, err := validate(img, "tools", key); err != nil {
		t.Fatal(err)
	}
	raw, err := img.RawManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*v1.Manifest){
		func(m *v1.Manifest) { m.SchemaVersion = 1 },
		func(m *v1.Manifest) { m.Config.Size++ },
		func(m *v1.Manifest) { m.Config.URLs = []string{"https://registry.invalid/private"} },
		func(m *v1.Manifest) { m.Layers[0].URLs = []string{"https://registry.invalid/private"} },
	} {
		var manifest v1.Manifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			t.Fatal(err)
		}
		change(&manifest)
		modified, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := validate(modifiedImage{Image: img, manifest: modified}, "tools", key); err == nil {
			t.Fatal("invalid manifest accepted")
		}
	}
	config, err := img.ConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	config.Config.Labels["io.vm.archive.sha256"] = strings.Repeat("b", 64)
	changed, err := mutate.ConfigFile(img, config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validate(changed, "tools", key); err == nil {
		t.Fatal("archive label inconsistent with layer diffID accepted")
	}
	if _, err := validate(modifiedImage{Image: img, config: []byte("{}")}, "tools", key); err == nil {
		t.Fatal("mismatching config payload accepted")
	}
}

func TestExistingManifestWithMissingContentIsNotReusable(t *testing.T) {
	var missing atomic.Bool
	backing := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if missing.Load() && r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/blobs/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		backing.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := Client{Config: artifactcache.Config{Repository: strings.TrimPrefix(server.URL, "http://") + "/cache", Publish: true}}
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "tool"), []byte("tool"), 0755); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	if err := client.Push(t.Context(), "tools", key, source); err != nil {
		t.Fatal(err)
	}
	missing.Store(true)
	if err := client.Push(t.Context(), "tools", key, source); err == nil {
		t.Fatal("incomplete existing manifest reused on publication")
	}
	destination := filepath.Join(t.TempDir(), "output")
	if hit, err := client.Restore(t.Context(), "tools", key, destination); err == nil || hit {
		t.Fatal("incomplete existing manifest treated as a miss or successful restore")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatal("failed restore created destination")
	}
}
