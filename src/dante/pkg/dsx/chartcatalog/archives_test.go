// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcatalog

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
)

func TestPackagedDependencyClosureIncludesDirectoriesArchivesAndAliases(t *testing.T) {
	dir := t.TempDir()
	leaf := fixtureArchive(t, dir, "leaf", "0.3.0", "leaf: true")
	leafBytes, err := os.ReadFile(leaf)
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(dir, "parent.tgz")
	files := map[string][]byte{
		"parent/Chart.yaml":                                []byte("apiVersion: v2\nname: parent\nversion: 1.0.0\ndependencies:\n- name: child\n  alias: alias\n  version: 0.0\n- name: leaf\n  version: 0.3.0\n"),
		"parent/charts/alias/Chart.yaml":                   []byte("apiVersion: v2\nname: child\nversion: 0.0.5\ndependencies:\n- name: grandchild\n  version: 2.0.0\n"),
		"parent/charts/alias/charts/grandchild/Chart.yaml": []byte("apiVersion: v2\nname: grandchild\nversion: 2.0.0\n"),
		"parent/charts/leaf-0.3.0.tgz":                     leafBytes,
	}
	if err := packFiles(files, parent); err != nil {
		t.Fatal(err)
	}
	var found []string
	err = visitPackagedCharts(context.Background(), parent, filepath.Join(dir, "closure"), fixtureMetadata, func(_ string, meta chartcache.Chart, _ bool) error {
		found = append(found, meta.Name+":"+meta.Version)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(found)
	want := []string{"child:0.0.5", "grandchild:2.0.0", "leaf:0.3.0", "parent:1.0.0"}
	if !reflect.DeepEqual(found, want) {
		t.Fatalf("got %v want %v", found, want)
	}
}

func TestMissingOptionalDependencyIsNotSilentlyExcluded(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "parent.tgz")
	if err := packFiles(map[string][]byte{"parent/Chart.yaml": []byte("apiVersion: v2\nname: parent\nversion: 1.0.0\ndependencies:\n- name: optional\n  version: 1.0.0\n  condition: optional.enabled\n")}, filename); err != nil {
		t.Fatal(err)
	}
	err := visitPackagedCharts(context.Background(), filename, filepath.Join(dir, "deps"), fixtureMetadata, func(string, chartcache.Chart, bool) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "optional") {
		t.Fatalf("got %v", err)
	}
}

func TestArchiveRejectsTraversalAndLinks(t *testing.T) {
	for _, test := range []struct {
		name string
		kind byte
	}{{"../outside", tar.TypeReg}, {"/absolute", tar.TypeReg}, {"chart/link", tar.TypeSymlink}} {
		t.Run(test.name, func(t *testing.T) {
			var buffer bytes.Buffer
			gz := gzip.NewWriter(&buffer)
			tw := tar.NewWriter(gz)
			if err := tw.WriteHeader(&tar.Header{Name: test.name, Typeflag: test.kind, Mode: 0600}); err != nil {
				t.Fatal(err)
			}
			_ = tw.Close()
			_ = gz.Close()
			if _, err := archiveFiles(buffer.Bytes()); err == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
}

func TestArchiveAllowsOnlyByteIdenticalDuplicateFiles(t *testing.T) {
	for _, second := range []string{"same", "different"} {
		t.Run(second, func(t *testing.T) {
			var buffer bytes.Buffer
			gz := gzip.NewWriter(&buffer)
			tw := tar.NewWriter(gz)
			for _, content := range []string{"same", second} {
				if err := tw.WriteHeader(&tar.Header{Name: "chart/values.yaml", Typeflag: tar.TypeReg, Mode: 0644, Size: int64(len(content))}); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write([]byte(content)); err != nil {
					t.Fatal(err)
				}
			}
			_ = tw.Close()
			_ = gz.Close()
			files, err := archiveFiles(buffer.Bytes())
			if second == "same" {
				if err != nil || len(files) != 1 || string(files["chart/values.yaml"]) != "same" {
					t.Fatalf("identical duplicate rejected: %v", err)
				}
			} else if err == nil {
				t.Fatal("conflicting duplicate accepted")
			}
		})
	}
}

func TestGitArchiveGlobalMetadataDoesNotBecomeAFile(t *testing.T) {
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "pax_global_header", Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": "source-commit"}}); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "helm/Chart.yaml", Typeflag: tar.TypeReg, Mode: 0644, Size: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("name")); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	files, err := archiveFiles(buffer.Bytes())
	if err != nil || len(files) != 1 || string(files["helm/Chart.yaml"]) != "name" {
		t.Fatalf("invalid Git archive interpretation: %v %v", files, err)
	}
}
