// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDeploymentStackUsesPreparedPackages(t *testing.T) {
	command := exec.Command("python3", "dpf_test_assets/deployment_stack_test.py", "assets/adapter/deployment_stack.py")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("deployment stack tests: %v\n%s", err, output)
	}
}

func TestPreflightPreservesInstalledRuntime(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for preflight tests")
	}
	command := exec.Command("python3", "dpf_test_assets/preflight_test.py", "assets/adapter/preflight.sh")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("preflight tests: %v\n%s", err, output)
	}
}

func TestHostAdapterAgainstSnapshot(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for adapter tests")
	}
	payload, digest, err := DPFArchive()
	if err != nil {
		t.Fatal(err)
	}
	again, otherDigest, err := DPFArchive()
	if err != nil {
		t.Fatal(err)
	}
	if digest != otherDigest || !bytes.Equal(payload, again) {
		t.Fatal("runtime archive is not deterministic")
	}
	snapshot := filepath.Join(t.TempDir(), "snapshot")
	compressed, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer compressed.Close()
	archive := tar.NewReader(compressed)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(snapshot, header.Name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, content, os.FileMode(header.Mode)); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("python3", "dpf_test_assets/adapter_test.py", snapshot, "../../../tasks/deploy_nico/stages", "../../../tasks/destroy_nico/stages")
	helper, err := os.ReadFile("dpf_test_assets/export_device_sdk.go.txt")
	if err != nil {
		t.Fatal(err)
	}
	sdkRoot := t.TempDir()
	helperPath := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(helperPath, helper, 0644); err != nil {
		t.Fatal(err)
	}
	export := exec.Command("go", "run", helperPath, sdkRoot)
	export.Dir = vmReleaseSource(t)
	export.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=go1.26.10")
	if output, err := export.CombinedOutput(); err != nil {
		t.Fatalf("export released device SDK: %v\n%s", err, output)
	}
	command.Env = append(export.Env, "PYTHONDONTWRITEBYTECODE=1", "DANTE_TEST_DEVICE_SDK="+sdkRoot)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("adapter tests: %v\n%s", err, output)
	}
}
