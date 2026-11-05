// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
)

func TestArchiveIsDeterministicAndComplete(t *testing.T) {
	first, firstSum, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	second, secondSum, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	if firstSum != secondSum || !bytes.Equal(first, second) {
		t.Fatalf("archive is not deterministic: %s != %s", firstSum, secondSum)
	}
	files := archiveFiles(t, first)
	modes := map[string]int64{}
	for name, file := range files {
		modes[name] = file.mode
	}
	for _, name := range []string{"dsx-site.sh", "catalog.sh", "validate-host.sh", "host-container/Containerfile",
		"host-container/host-container.sh", "site/build-vm-source.sh", "site/stack-arm64.yaml",
		"site/stage-dpu-shim.sh", "dante/nico-local/run.sh", "dante/nico-local/bmc/run-bmc.sh",
		"dante/nico-dpf/base/build/install-mlx5-driver.sh", "dante/nico-dpf/dpu/install-kubernetes.sh",
		"site/dpu-bmc-proxy/go.mod", "site/dpu-bmc-proxy/main.go", "dante/nico-dpf/base/shims/nvue/nvue.go.txt"} {
		if _, ok := modes[name]; !ok {
			t.Errorf("archive lacks %s", name)
		}
	}
	for name, want := range map[string]int64{"dsx-site.sh": 0o755, "site/rack-sim/publish-rack.py": 0o755,
		"host-container/Containerfile": 0o644, "site/stack-arm64.yaml": 0o644, "site/ubuntu-outer.packages.license": 0o644} {
		if modes[name] != want {
			t.Errorf("%s mode = %o, want %o", name, modes[name], want)
		}
	}
	for name := range files {
		if strings.HasPrefix(name, "site/") && strings.HasSuffix(name, ".txt") && strings.Contains(name, ".go") {
			t.Errorf("archive keeps the stored name of a dsx-site Go source: %s", name)
		}
		if strings.HasSuffix(name, ".tar.gz") {
			t.Errorf("archive embeds an opaque tarball: %s", name)
		}
		if strings.HasPrefix(name, "dante/nico-dpf/") && !strings.HasPrefix(name, "dante/nico-dpf/base/") &&
			!strings.HasPrefix(name, "dante/nico-dpf/dpu/") {
			t.Errorf("archive carries nico_dpf input outside base and dpu: %s", name)
		}
	}
}

type archiveFile struct {
	mode    int64
	content []byte
}

func archiveFiles(t *testing.T, archive []byte) map[string]archiveFile {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]archiveFile{}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		files[header.Name] = archiveFile{mode: header.Mode, content: content}
	}
	return files
}

func TestArchiveStagesDANTEPrebuiltDPUShim(t *testing.T) {
	tools := t.TempDir()
	for name, content := range map[string]string{
		"linux-arm64/nico-hardware-shim":     "\x7fELF shim",
		"linux-arm64/nico-flint":             "\x7fELF flint",
		"systemd/nico-hardware-shim.service": "[Unit]\n",
	} {
		file := filepath.Join(tools, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DANTE_NICO_VM_TOOLS_DIR", tools)
	archive, _, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	files := archiveFiles(t, archive)
	for name, mode := range map[string]int64{"dante/dpu-shim/nico-hardware-shim": 0o755, "dante/dpu-shim/nico-flint": 0o755,
		"dante/dpu-shim/nico-hardware-shim.service": 0o644} {
		if file, ok := files[name]; !ok || file.mode != mode {
			t.Errorf("archive entry %s = %+v, want mode %o", name, file, mode)
		}
	}
	t.Setenv("DANTE_NICO_VM_TOOLS_DIR", t.TempDir())
	archive, _, err = Archive()
	if err != nil {
		t.Fatal(err)
	}
	for name := range archiveFiles(t, archive) {
		if strings.HasPrefix(name, "dante/dpu-shim/") {
			t.Errorf("archive has %s without the prebuilt shim", name)
		}
	}
}

func TestArchiveEmbedsNoCertificate(t *testing.T) {
	archive, _, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	for name, file := range archiveFiles(t, archive) {
		if strings.Contains(string(file.content), "BEGIN "+"CERTIFICATE") {
			t.Errorf("%s embeds a certificate", name)
		}
	}
}

// Every dsx-site asset carries the SPDX header in its own comment syntax, or a .license sidecar when its format has no
// comments (JSON, patches, package lists).
func TestAssetsCarryLicenses(t *testing.T) {
	err := fs.WalkDir(assets, "assets", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || strings.HasSuffix(name, ".license") {
			return walkErr
		}
		content, err := assets.ReadFile(name)
		if err != nil {
			return err
		}
		if strings.Contains(string(content), "SPDX-License-Identifier: Apache-2.0") {
			return nil
		}
		sidecar, err := assets.ReadFile(name + ".license")
		if err != nil || !strings.Contains(string(sidecar), "SPDX-License-Identifier: Apache-2.0") {
			t.Errorf("%s has no SPDX header and no .license sidecar", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestArchiveScriptsParse(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	archive, _, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	for name, file := range archiveFiles(t, archive) {
		if !strings.HasSuffix(name, ".sh") {
			continue
		}
		command := exec.Command(bash, "-n")
		command.Stdin = bytes.NewReader(file.content)
		if output, err := command.CombinedOutput(); err != nil {
			t.Errorf("%s does not parse: %v\n%s", name, err, output)
		}
	}
}

func TestEnvForcesContainerHostKind(t *testing.T) {
	enabled := true
	site := types.Site{WorkDir: "/var/lib/dsx-site", HostKind: "host"}
	site.HostContainer.Enabled = &enabled
	env := NewClient(nil, site).env("abc")
	if env["DSX_SITE_HOST_KIND"] != "container" {
		t.Fatalf("DSX_SITE_HOST_KIND = %q, want container", env["DSX_SITE_HOST_KIND"])
	}
	if env["DSX_SITE_ASSETS_DIR"] != "/var/lib/dsx-site/assets/abc" || env["DSX_SITE_INPUTS_DIR"] != "/var/lib/dsx-site/inputs" {
		t.Fatalf("unexpected directories: %q %q", env["DSX_SITE_ASSETS_DIR"], env["DSX_SITE_INPUTS_DIR"])
	}
}

// The host container's base image is pinned by digest, and the Containerfile and host-container.sh fall back to the
// same reference as the task default.
func TestHostContainerBaseImageIsPinned(t *testing.T) {
	var site types.Site
	if err := defaults.Set(&site); err != nil {
		t.Fatal(err)
	}
	base := site.HostContainer.BaseImage
	if !regexp.MustCompile(`^docker\.io/library/ubuntu:22\.04@sha256:[0-9a-f]{64}$`).MatchString(base) {
		t.Fatalf("base_image default %q is not an Ubuntu 22.04 digest", base)
	}
	for name, want := range map[string]string{"assets/host-container/Containerfile": "ARG BASE_IMAGE=" + base + "\n",
		"assets/host-container/host-container.sh": "DSX_SITE_HOST_CONTAINER_BASE_IMAGE:-" + base + "}"} {
		content, err := assets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), want) {
			t.Errorf("%s lacks %q", name, want)
		}
	}
}
