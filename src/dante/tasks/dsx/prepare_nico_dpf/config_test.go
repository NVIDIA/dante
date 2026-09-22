// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	"strings"
	"testing"
)

func validRequest() prepareConfig {
	return prepareConfig{WorkingDirectory: "/home/test/nico/vm", SourcePath: "/home/test/infra-controller", KubeconfigPath: "/home/test/.kube/config", Registry: "192.0.2.1:5000/nico", ImageTag: "test", ChartVersion: "0.1.0"}
}

func TestPrepareRejectsInvalidInputs(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*prepareConfig)
		want   string
	}{
		{"relative MFT ARM64", func(r *prepareConfig) { r.MFTARM64PackagePath = "relative.deb" }, "absolute"},
		{"relative MFT host", func(r *prepareConfig) { r.MFTHostPackagePath = "relative.deb" }, "absolute"},
		{"relative", func(r *prepareConfig) { r.WorkingDirectory = "relative" }, "absolute"},
		{"broad", func(r *prepareConfig) { r.WorkingDirectory = "/home/test" }, "too broad"},
		{"system", func(r *prepareConfig) { r.WorkingDirectory = "/etc/dante/vm" }, "protected"},
		{"registry", func(r *prepareConfig) { r.Registry = "https://host/nico" }, "registry/repository"},
		{"version", func(r *prepareConfig) { r.ChartVersion = "0.1" }, "SemVer"},
		{"source", func(r *prepareConfig) { r.SourcePath = "" }, "source_path"},
		{"overlap", func(r *prepareConfig) { r.PodCIDR = "192.168.0.0/16" }, "overlaps"},
		{"canonical", func(r *prepareConfig) { r.PodCIDR = "10.1.2.0/16" }, "canonical"},
		{"ipv6", func(r *prepareConfig) { r.PodCIDR = "::/64" }, "IPv4"},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := validRequest()
			test.change(&req)
			_, err := normalizePrepareConfig(req)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %s", err, test.want)
			}
		})
	}
}

func TestPrepareConfigDefaultsAndPXERepository(t *testing.T) {
	for _, base := range []string{"", "192.0.2.1:5000/custom/pxe:base", "192.0.2.1:5000/custom/pxe@sha256:" + strings.Repeat("a", 64)} {
		req := validRequest()
		req.PXEArtifactBaseImage = base
		result, err := normalizePrepareConfig(req)
		if err != nil {
			t.Fatal(err)
		}
		expected := "192.0.2.1:5000/custom/pxe:test-dpf-pxe"
		if base == "" {
			expected = "192.0.2.1:5000/nico/nico:test-dpf-pxe"
		}
		if got := pxeArtifactReference(result.PXEArtifactBaseImage, result.ImageTag); got != expected {
			t.Fatalf("PXE artifact repository changed: %s, want %s", got, expected)
		}
		if result.KubectlPath != "/snap/microk8s/current/kubectl" || result.PodCIDR != "10.1.0.0/16" || result.ScoutBinaryPath != req.SourcePath+"/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout" || result.HostPXEArtifactImage != req.Registry+"/boot-artifacts-x86_64:"+req.ImageTag {
			t.Fatalf("preparation defaults changed: %+v", result)
		}
	}
}
