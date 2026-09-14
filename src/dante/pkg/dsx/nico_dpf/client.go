// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico_dpf adapts the modeled-DPU reference to an existing MicroK8s host.
package nico_dpf

import (
	"encoding/json"
	"fmt"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"golang.org/x/mod/semver"
	"net/netip"
	"path"
	"regexp"
	"strings"
)

type Client struct{ ssh dante_ssh.Client }

func NewClient(client dante_ssh.Client) Client { return Client{ssh: client} }

type PrepareRequest struct {
	WorkingDirectory      string `json:"working_directory"`
	SourcePath            string `json:"source_path"`
	KubeconfigPath        string `json:"kubeconfig_path"`
	KubectlPath           string `json:"kubectl_path"`
	Registry              string `json:"registry"`
	ImageTag              string `json:"image_tag"`
	ChartVersion          string `json:"chart_version"`
	ScoutBinaryPath       string `json:"scout_binary_path"`
	HostPXEArtifactImage  string `json:"host_pxe_artifact_image"`
	PXEArtifactBaseImage  string `json:"pxe_artifact_base_image"`
	CNIArtifactsDirectory string `json:"cni_artifacts_directory"`
	PodCIDR               string `json:"pod_cidr"`
}

type Result struct {
	WorkingDirectory string
	AssetDirectory   string
	AssetSHA256      string
	StackPath        string
	PXEArtifactImage string
	DPUInterface     string
	DPUClusterVIP    string
}

var registryPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)+$`)
var imageTag = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$`)

func validatePath(name, value string) error {
	if !path.IsAbs(value) || path.Clean(value) != value || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%s must be a clean absolute remote path", name)
	}
	return nil
}

func validateWorkingDirectory(value string) error {
	if err := validatePath("working_directory", value); err != nil {
		return err
	}
	if len(strings.Split(strings.TrimPrefix(value, "/"), "/")) < 3 {
		return fmt.Errorf("working_directory is too broad for DPF lifecycle ownership")
	}
	for _, prefix := range []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/proc", "/run", "/sbin", "/sys", "/usr"} {
		if value == prefix || strings.HasPrefix(value, prefix+"/") {
			return fmt.Errorf("working_directory is under a protected system path")
		}
	}
	return nil
}

func (c Client) Prepare(req PrepareRequest) (Result, error) {
	if err := validateWorkingDirectory(req.WorkingDirectory); err != nil {
		return Result{}, err
	}
	if req.KubectlPath == "" {
		req.KubectlPath = "/snap/microk8s/current/kubectl"
	}
	if req.PodCIDR == "" {
		req.PodCIDR = "10.1.0.0/16"
	}
	pods, err := netip.ParsePrefix(req.PodCIDR)
	if err != nil || !pods.Addr().Is4() || pods != pods.Masked() {
		return Result{}, fmt.Errorf("dpf.pod_cidr must be a canonical IPv4 CIDR")
	}
	for _, network := range []string{"192.168.49.0/24", "192.168.50.0/24", "10.120.0.0/24"} {
		if pods.Overlaps(netip.MustParsePrefix(network)) {
			return Result{}, fmt.Errorf("dpf.pod_cidr overlaps the modeled DPF network %s", network)
		}
	}
	for name, value := range map[string]string{"source_path": req.SourcePath, "kubeconfig_path": req.KubeconfigPath, "kubectl_path": req.KubectlPath} {
		if err := validatePath(name, value); err != nil {
			return Result{}, err
		}
	}
	for name, value := range map[string]string{"dpf.scout_binary_path": req.ScoutBinaryPath, "dpf.cni_artifacts_directory": req.CNIArtifactsDirectory} {
		if value != "" {
			if err := validatePath(name, value); err != nil {
				return Result{}, err
			}
		}
	}
	if !registryPath.MatchString(req.Registry) || !imageTag.MatchString(req.ImageTag) || req.ChartVersion == "" {
		return Result{}, fmt.Errorf("prepare-nico-dpf requires a registry/repository prefix, image tag (at most 100 characters), and DPF chart version; build DPF images first or configure these explicitly")
	}
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+`).MatchString(req.ChartVersion) || !semver.IsValid("v"+req.ChartVersion) {
		return Result{}, fmt.Errorf("dpf.chart_version must be complete SemVer without a v prefix")
	}
	if req.ScoutBinaryPath == "" {
		req.ScoutBinaryPath = path.Join(req.SourcePath, "target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout")
	}
	if req.PXEArtifactBaseImage == "" {
		req.PXEArtifactBaseImage = req.Registry + "/nico:" + req.ImageTag
	}
	if req.HostPXEArtifactImage == "" {
		req.HostPXEArtifactImage = req.Registry + "/boot-artifacts-x86_64:" + req.ImageTag
	}
	archive, digest, err := runtimeArchive()
	if err != nil {
		return Result{}, err
	}
	assets := path.Join(req.WorkingDirectory, "dpf/snapshots", digest)
	if err := c.stage(assets, archive); err != nil {
		return Result{}, err
	}
	config, err := json.Marshal(req)
	if err != nil {
		return Result{}, err
	}
	command := "bash " + quote(path.Join(assets, "dante/driver.sh")) + " prepare " + quote(req.WorkingDirectory) + " " + quote(assets)
	if _, err := dante_ssh.RunScriptStreamingWithEnv(c.ssh, "set -euo pipefail\n"+command, map[string]string{"DANTE_DPF_CONFIG": string(config), "GOFLAGS": "-buildvcs=false"}); err != nil {
		return Result{}, fmt.Errorf("prepare NICo DPF on existing MicroK8s: %w", err)
	}
	return Result{WorkingDirectory: req.WorkingDirectory, AssetDirectory: assets, AssetSHA256: digest,
		StackPath:        path.Join(req.WorkingDirectory, "dpf/runtime/source/examples/nico-local-dpf/vm.yaml"),
		PXEArtifactImage: pxeArtifactReference(req.PXEArtifactBaseImage, req.ImageTag), DPUInterface: "nico-vm-oob", DPUClusterVIP: "192.168.50.232"}, nil
}

func pxeArtifactReference(base, tag string) string {
	repository, _, _ := strings.Cut(base, "@")
	if colon := strings.LastIndex(repository, ":"); colon > strings.LastIndex(repository, "/") {
		repository = repository[:colon]
	}
	return repository + ":" + tag + "-dpf-pxe"
}

// Phase uses the prepared adapter for deployment and verification. Cleanup uses
// current code with the recorded ownership data so fixes can recover older runs.
// SSH's execution boundary records the same command without connecting in dry-run.
func (c Client) Phase(workingDirectory, phase string) error {
	if err := validateWorkingDirectory(workingDirectory); err != nil {
		return err
	}
	switch phase {
	case "deploy", "provision", "verify", "destroy":
	default:
		return fmt.Errorf("unsupported NICo DPF phase %q", phase)
	}
	if err := dante_ssh.RequireClient(c.ssh); err != nil {
		return err
	}
	driver := path.Join(workingDirectory, "dpf/runtime/source/dante/driver.sh")
	if phase == "destroy" {
		archive, digest, err := runtimeArchive()
		if err != nil {
			return fmt.Errorf("package NICo DPF cleanup: %w", err)
		}
		assets := path.Join(workingDirectory, "dpf/snapshots", digest)
		if err := c.stage(assets, archive); err != nil {
			return fmt.Errorf("stage NICo DPF cleanup: %w", err)
		}
		driver = path.Join(assets, "dante/driver.sh")
	}
	script := "set -euo pipefail\n" + "runtime=" + quote(path.Join(workingDirectory, "dpf/runtime")) + "\n" +
		"test -f \"$runtime/.dante-owned\" || { echo 'prepare-nico-dpf must complete before this phase' >&2; exit 1; }\n" +
		"exec bash " + quote(driver) + " " + quote(phase) + " " + quote(workingDirectory) + "\n"
	if _, err := dante_ssh.RunScriptStreaming(c.ssh, script); err != nil {
		return fmt.Errorf("NICo DPF %s: %w", phase, err)
	}
	return nil
}

func (c Client) stage(target string, archive []byte) error {
	if err := dante_ssh.RequireClient(c.ssh); err != nil {
		return err
	}
	script := `set -euo pipefail
target=` + quote(target) + `
if [ -f "$target/.complete" ]; then cat >/dev/null; exit 0; fi
temporary="$target.tmp.$$"
trap 'rm -rf -- "$temporary"' EXIT
install -d -m 0755 "$temporary"
tar -xzf - -C "$temporary"
touch "$temporary/.complete"
test ! -e "$target" || { echo 'incomplete DPF snapshot already exists' >&2; exit 1; }
mv "$temporary" "$target"
`
	_, err := dante_ssh.RunCommandStreamingInput(c.ssh, "bash -c "+quote(script), archive)
	return err
}

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
