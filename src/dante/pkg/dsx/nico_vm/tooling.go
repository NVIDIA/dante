// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"runtime"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

const defaultBundledToolDirectory = "/dante/src/nico-vm-tools"

type bundledTool struct {
	sourcePath  string
	archivePath string
	mode        int64
}

func bundledToolDirectory() string {
	if directory := strings.TrimSpace(os.Getenv("DANTE_NICO_VM_TOOLS_DIR")); directory != "" {
		return path.Clean(directory)
	}
	return defaultBundledToolDirectory
}

// BundledDPUShimFiles returns the controller paths of DANTE's prebuilt linux-arm64 DPU shim, keyed by file name:
// nico-hardware-shim, nico-flint and the nico-hardware-shim.service unit. The DANTE image builds them from
// src/devtech-dpu-shim; DANTE_NICO_VM_TOOLS_DIR overrides the directory.
func BundledDPUShimFiles() map[string]string {
	directory := bundledToolDirectory()
	return map[string]string{
		"nico-hardware-shim":         path.Join(directory, "linux-arm64", "nico-hardware-shim"),
		"nico-flint":                 path.Join(directory, "linux-arm64", "nico-flint"),
		"nico-hardware-shim.service": path.Join(directory, "systemd", "nico-hardware-shim.service"),
	}
}

func bundledVMBinaryPathForArchitecture(architecture string) string {
	return path.Join(bundledToolDirectory(), "linux-"+architecture, "vm")
}

func normalizeLinuxArchitecture(machine string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(machine)) {
	case "x86_64", "amd64":
		return "amd64", nil
	case "aarch64", "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("NICo VM hosting requires Linux amd64 or arm64, got architecture %q", machine)
	}
}

func (c Client) bundledVMBinaryPathForTarget() (string, error) {
	architecture, err := c.targetArchitecture()
	if err != nil {
		return "", err
	}
	return bundledVMBinaryPathForArchitecture(architecture), nil
}

func (c Client) targetArchitecture() (string, error) {
	machine := runtime.GOARCH
	if dante_exec.DefaultExecMode != "dry-run" {
		output, err := c.run(`[ "$(uname -s)" = Linux ] || { echo "NICo VM hosting requires Linux" >&2; exit 1; }
printf 'DANTE_NICO_VM_HOST_ARCH=%s\n' "$(uname -m)"
`)
		if err != nil {
			return "", fmt.Errorf("detect NICo VM host architecture: %w", err)
		}
		machine = markerValue(output, "DANTE_NICO_VM_HOST_ARCH")
	}
	architecture, err := normalizeLinuxArchitecture(machine)
	if err != nil {
		return "", err
	}
	return architecture, nil
}

func bundledDPUSimulationTools() []bundledTool {
	directory := bundledToolDirectory()
	return []bundledTool{
		{sourcePath: path.Join(directory, "linux-amd64", "vm-bmc-virsh"), archivePath: "linux-amd64/vm-bmc-virsh", mode: 0o755},
		{sourcePath: path.Join(directory, "linux-arm64", "nico-hardware-shim"), archivePath: "linux-arm64/nico-hardware-shim", mode: 0o755},
		{sourcePath: path.Join(directory, "linux-arm64", "nico-flint"), archivePath: "linux-arm64/nico-flint", mode: 0o755},
		{sourcePath: path.Join(directory, "systemd", "nico-hardware-shim.service"), archivePath: "systemd/nico-hardware-shim.service", mode: 0o644},
	}
}

func bundledDPUSimulationArchive() ([]byte, string, error) {
	var archive bytes.Buffer
	gzipWriter := gzip.NewWriter(&archive)
	tarWriter := tar.NewWriter(gzipWriter)
	for _, tool := range bundledDPUSimulationTools() {
		content, err := os.ReadFile(tool.sourcePath)
		if err != nil {
			_ = tarWriter.Close()
			_ = gzipWriter.Close()
			return nil, "", fmt.Errorf("read bundled NICo VM tool %s: %w", tool.sourcePath, err)
		}
		info, err := os.Stat(tool.sourcePath)
		if err != nil {
			_ = tarWriter.Close()
			_ = gzipWriter.Close()
			return nil, "", fmt.Errorf("inspect bundled NICo VM tool %s: %w", tool.sourcePath, err)
		}
		if !info.Mode().IsRegular() {
			_ = tarWriter.Close()
			_ = gzipWriter.Close()
			return nil, "", fmt.Errorf("bundled NICo VM tool is not a regular file: %s", tool.sourcePath)
		}
		header := &tar.Header{
			Name: tool.archivePath, Mode: tool.mode, Size: int64(len(content)), Typeflag: tar.TypeReg,
			ModTime: time.Unix(0, 0), AccessTime: time.Unix(0, 0), ChangeTime: time.Unix(0, 0),
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			_ = tarWriter.Close()
			_ = gzipWriter.Close()
			return nil, "", fmt.Errorf("archive bundled NICo VM tool %s: %w", tool.sourcePath, err)
		}
		if _, err := tarWriter.Write(content); err != nil {
			_ = tarWriter.Close()
			_ = gzipWriter.Close()
			return nil, "", fmt.Errorf("write bundled NICo VM tool %s: %w", tool.sourcePath, err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		_ = gzipWriter.Close()
		return nil, "", err
	}
	if err := gzipWriter.Close(); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(archive.Bytes())
	return archive.Bytes(), hex.EncodeToString(sum[:]), nil
}

func (c Client) stageDPUSimulationTools(workingDirectory string) (string, string, error) {
	archive := []byte("DANTE dry-run NICo VM tools")
	sum := sha256.Sum256(archive)
	digest := hex.EncodeToString(sum[:])
	if dante_exec.DefaultExecMode != "dry-run" {
		var err error
		archive, digest, err = bundledDPUSimulationArchive()
		if err != nil {
			return "", "", err
		}
	}
	target := path.Join(workingDirectory, "tools", digest)
	inputScript := fmt.Sprintf(`set -euo pipefail
target=%s
if [ -f "${target}/.complete" ]; then
  cat >/dev/null
  exit 0
fi
temporary="${target}.tmp.$$"
trap 'rm -rf -- "${temporary}"' EXIT
install -d -m 0755 "$(dirname "${target}")"
rm -rf -- "${temporary}"
install -d -m 0755 "${temporary}"
tar -xzf - -C "${temporary}"
touch "${temporary}/.complete"
rm -rf -- "${target}"
mv "${temporary}" "${target}"
`, shellQuote(target))
	command := "bash -c " + shellQuote(inputScript)
	if _, err := dante_ssh.RunCommandStreamingInput(c.sshClient, command, archive); err != nil {
		return "", "", fmt.Errorf("stage bundled NICo DPU simulation tools: %w", err)
	}
	return target, digest, nil
}
