// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcache

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
)

func TestUpstreamForbiddenIsTypedAndDistinctFromCacheMiss(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil || exec.Command(python, "-c", "import yaml").Run() != nil {
		t.Skip("Python 3 and PyYAML are required for chart integration tests")
	}
	root := t.TempDir()
	// No Helm subprocess is required for an HTTP source, but the wrapper resolves
	// its executable before dispatching. Keep the fixture independent of Helm.
	if err := os.WriteFile(filepath.Join(root, "helm"), []byte("#!/bin/sh\nexit 91\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer server.Close()
	_, err = Fetch(context.Background(), types.Config{}, server.URL+"#sample", "1.0.0", root)
	var upstream *UpstreamHTTPError
	if !errors.As(err, &upstream) || upstream.StatusCode != http.StatusForbidden || upstream.Host != "127.0.0.1" {
		t.Fatalf("expected typed upstream refusal, got %v", err)
	}
}

func TestWrapperPreservesCallerPermissionsAndProtectsCredentials(t *testing.T) {
	directory := t.TempDir()
	script, _, err := wrapScript("printf '%s' \"$DANTE_CHART_WORK\" > work-path\nprintf payload > caller-output\nmkdir caller-directory\ncp -p \"$DANTE_CHART_HELPER\" helper-copy\n", types.Config{}, true)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command("bash", "-c", "umask 022\nhelm() { :; };\n"+script)
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("chart wrapper: %v\n%s", err, output)
	}
	for name, permissions := range map[string]os.FileMode{"caller-output": 0644, "caller-directory": 0755, "helper-copy": 0600} {
		info, err := os.Stat(filepath.Join(directory, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != permissions {
			t.Errorf("%s permissions = %o, want %o", name, info.Mode().Perm(), permissions)
		}
	}
	work, err := os.ReadFile(filepath.Join(directory, "work-path"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(string(work)); !os.IsNotExist(err) {
		t.Fatalf("temporary chart helper directory was not removed: %v", err)
	}
}
