// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
)

func readChartArchive(t *testing.T, payload []byte) map[string][]byte {
	t.Helper()
	zip, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer zip.Close()
	archive := tar.NewReader(zip)
	files := map[string][]byte{}
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Typeflag != tar.TypeReg {
			t.Fatalf("unexpected archive entry: %s", header.Name)
		}
		data, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		files[header.Name] = data
	}
	return files
}

func TestPristineChartArchiveContainsOnlyOriginalChartInputs(t *testing.T) {
	payload, err := DPFPristineChartArchive()
	if err != nil {
		t.Fatal(err)
	}
	again, err := DPFPristineChartArchive()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(payload, again) {
		t.Fatal("chart archive is not deterministic")
	}
	reference, _, err := referenceArchive()
	if err != nil {
		t.Fatal(err)
	}
	expected := readChartArchive(t, reference)
	actual := readChartArchive(t, payload)
	count := 0
	for name, data := range actual {
		if !strings.HasPrefix(name, pristineChartRoots[0]+"/") && !strings.HasPrefix(name, pristineChartRoots[1]+"/") {
			t.Fatalf("non-chart input exported: %s", name)
		}
		if !bytes.Equal(data, expected[name]) {
			t.Fatalf("pristine chart input changed: %s", name)
		}
		if strings.HasSuffix(name, "/Chart.yaml") {
			count++
		}
	}
	if count != 4 {
		t.Fatalf("expected two top-level charts and two bundled subcharts, got %d", count)
	}
	for name := range expected {
		if strings.HasPrefix(name, pristineChartRoots[0]+"/") || strings.HasPrefix(name, pristineChartRoots[1]+"/") {
			if _, ok := actual[name]; !ok {
				t.Fatalf("chart input omitted: %s", name)
			}
		}
	}
}

func TestDPFChartHydrationFollowsSnapshotCopyBeforeBuild(t *testing.T) {
	original := "python3 \"$snapshot/dante/configure.py\" \"$runtime\" \"$snapshot\"\nbash \"$adapter/build.sh\"\n"
	config := charttypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "private-chart-key"}
	script, env, err := DPFPrepareChartCacheScript(original, "/work", config)
	if err != nil {
		t.Fatal(err)
	}
	copyAt := strings.LastIndex(script, "python3 \"$snapshot/dante/configure.py\"")
	buildAt := strings.LastIndex(script, "bash \"$adapter/build.sh\"")
	for _, root := range pristineChartRoots {
		command := chartcache.HydrationCommand("/work/dpf/runtime/source/" + root)
		at := strings.Index(script, command)
		if at <= copyAt || at >= buildAt {
			t.Fatalf("chart hydration is outside pristine-copy boundary for %s", root)
		}
	}
	if strings.Contains(script, config.NGCAPIKey) || len(env) == 0 {
		t.Fatal("credential must travel separately from script")
	}
	if _, _, err := DPFPrepareChartCacheScript("echo unexpected-layout", "/work", config); err == nil {
		t.Fatal("unknown adapter layout must fail closed")
	}
	disabled := false
	config.Enabled = &disabled
	same, env, err := DPFPrepareChartCacheScript(original, "/work", config)
	if err != nil || same != original || len(env) != 0 {
		t.Fatal("disabled chart cache changed original execution")
	}
}
