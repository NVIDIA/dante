// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_dpf

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func validRequest() PrepareRequest {
	return PrepareRequest{WorkingDirectory: "/home/test/nico/vm", SourcePath: "/home/test/infra-controller", KubeconfigPath: "/home/test/.kube/config", Registry: "192.0.2.1:5000/nico", ImageTag: "test", ChartVersion: "0.1.0"}
}

func TestClientDryRun(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	client := NewClient(nil)
	result, err := client.Prepare(validRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result.DPUInterface != "nico-vm-oob" || result.DPUClusterVIP != "192.168.50.232" || len(result.AssetSHA256) != 64 || !strings.HasSuffix(result.StackPath, "/examples/nico-local-dpf/vm.yaml") {
		t.Fatalf("unexpected preparation result: %#v", result)
	}
	if result.PXEArtifactImage != "192.0.2.1:5000/nico/nico:test-dpf-pxe" {
		t.Fatalf("PXE artifact must share its base repository: %s", result.PXEArtifactImage)
	}
	for _, base := range []string{"192.0.2.1:5000/custom/pxe:base", "192.0.2.1:5000/custom/pxe@sha256:" + strings.Repeat("a", 64)} {
		req := validRequest()
		req.PXEArtifactBaseImage = base
		result, err := client.Prepare(req)
		if err != nil || result.PXEArtifactImage != "192.0.2.1:5000/custom/pxe:test-dpf-pxe" {
			t.Fatalf("custom base repository was not retained: result=%#v err=%v", result, err)
		}
	}
	for _, phase := range []string{"deploy", "provision", "verify", "destroy"} {
		if err := client.Phase(result.WorkingDirectory, phase); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPrepareRejectsInvalidInputsBeforeConnecting(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*PrepareRequest)
		want   string
	}{
		{"relative", func(r *PrepareRequest) { r.WorkingDirectory = "relative" }, "absolute"},
		{"broad", func(r *PrepareRequest) { r.WorkingDirectory = "/home/test" }, "too broad"},
		{"system", func(r *PrepareRequest) { r.WorkingDirectory = "/etc/dante/vm" }, "protected"},
		{"registry", func(r *PrepareRequest) { r.Registry = "https://host/nico" }, "registry/repository"},
		{"version", func(r *PrepareRequest) { r.ChartVersion = "0.1" }, "SemVer"},
		{"source", func(r *PrepareRequest) { r.SourcePath = "" }, "source_path"},
		{"overlap", func(r *PrepareRequest) { r.PodCIDR = "192.168.0.0/16" }, "overlaps"},
		{"canonical", func(r *PrepareRequest) { r.PodCIDR = "10.1.2.0/16" }, "canonical"},
		{"ipv6", func(r *PrepareRequest) { r.PodCIDR = "::/64" }, "IPv4"},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := validRequest()
			test.change(&req)
			_, err := NewClient(nil).Prepare(req)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %s", err, test.want)
			}
		})
	}
	if err := NewClient(nil).Phase(validRequest().WorkingDirectory, "unknown"); err == nil {
		t.Fatal("unknown phase accepted")
	}
}

func TestHostAdapterAgainstSnapshot(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for adapter tests")
	}
	payload, digest, err := runtimeArchive()
	if err != nil {
		t.Fatal(err)
	}
	again, otherDigest, err := runtimeArchive()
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
	command := exec.Command("python3", "test_assets/adapter_test.py", snapshot)
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("adapter tests: %v\n%s", err, output)
	}
}
