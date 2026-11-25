// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestOnboardingCLIDownloads(t *testing.T) {
	dir := t.TempDir()
	body := []byte("test CLI binary")
	if err := os.WriteFile(filepath.Join(dir, "nicocli-linux-arm64"), body, 0600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerOnboardingCLIDownloads(mux, tasks.VisualizerNICoUIConfig{Path: "/nico-ui/", CLIDownloadDirectory: dir})
	get := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(method, path, nil))
		return r
	}
	manifest := get("GET", "/nico-ui/cli/downloads")
	var rows []struct{ Platform, SHA256, URL string }
	if err := json.Unmarshal(manifest.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	if len(rows) != 1 || rows[0].Platform != "linux-arm64" || rows[0].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("incorrect manifest: %s", manifest.Body)
	}
	download := get("GET", rows[0].URL)
	if download.Code != 200 || download.Body.String() != string(body) {
		t.Fatalf("incorrect download: %d %s", download.Code, download.Body)
	}
	for _, test := range []struct {
		method, path string
		code         int
	}{{"POST", "/nico-ui/cli/downloads", 405}, {"POST", rows[0].URL, 405}, {"GET", "/nico-ui/cli/downloads/darwin-arm64", 404}, {"GET", "/nico-ui/cli/downloads/config.yaml", 404}} {
		if r := get(test.method, test.path); r.Code != test.code {
			t.Errorf("%s %s: %d", test.method, test.path, r.Code)
		}
	}
}
