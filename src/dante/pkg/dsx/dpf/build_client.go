// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	"github.com/nvidia/dante/src/dante/pkg/dsx/dpf/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func sourceCheckoutValidation(revision string) string {
	return fmt.Sprintf(`[ "$(git -C "$root" rev-parse HEAD)" = %s ] || { echo 'DPF source revision mismatch' >&2; exit 1; }
source_path="$root"
checkout_status="$(git -C "$source_path" status --porcelain --untracked-files=normal)"
%s
[ -z "$checkout_status" ] || { echo 'DPF build requires a clean source checkout' >&2; exit 1; }
`, shellQuote(revision), buildhost.FilterNativeBuildOutputs)
}

func buildScript(conf types.BuildConfig) (string, types.BuildResult, error) {
	result := types.BuildResult{}
	if !path.IsAbs(conf.SourcePath) || path.Clean(conf.SourcePath) == "/" {
		return "", result, fmt.Errorf("build-dpf requires an absolute source_path")
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(conf.SourceRevision) {
		return "", result, fmt.Errorf("build-dpf requires a full lowercase source_revision")
	}
	if conf.Registry == "" || strings.Contains(conf.Registry, "://") || strings.ContainsAny(conf.Registry, " \t\r\n") {
		return "", result, fmt.Errorf("build-dpf requires a registry namespace without a URL scheme or whitespace")
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`).MatchString(conf.Tag) {
		return "", result, fmt.Errorf("build-dpf requires a valid image tag")
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`).MatchString(conf.BuilderName) || conf.BuilderName == "default" {
		return "", result, fmt.Errorf("build-dpf requires a dedicated builder_name")
	}
	if conf.TimeoutSeconds <= 0 {
		return "", result, fmt.Errorf("build-dpf timeout_seconds must be positive")
	}
	req := BuildRequest{SourcePath: conf.SourcePath, SourceRevision: conf.SourceRevision, Registry: strings.TrimSuffix(conf.Registry, "/"), Tag: conf.Tag, BuilderName: conf.BuilderName, RegistryInsecure: conf.RegistryInsecure != nil && *conf.RegistryInsecure, DPFChartVersion: conf.ChartVersion, DPFBuildVersion: conf.BuildVersion, ChartRegistry: conf.ChartRegistry}
	if err := NormalizeBuild(&req); err != nil {
		return "", result, err
	}
	endpoint := strings.Split(req.Registry, "/")[0]
	insecure := ""
	if req.RegistryInsecure {
		insecure = `printf '[registry."%s"]\n  http = true\n  insecure = true\n' "${registry_endpoint}" >"${builder_config}"`
	}
	// Only the source checkout is examined here. There is no NICo task, cluster,
	// VM state, modeled DPU OS, or parent result dependency.
	script := fmt.Sprintf(`set -euo pipefail
export PATH="${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}"
root=%s
builder_name=%s
registry_endpoint=%s
%s
%s
architecture=$(uname -m)
case "$architecture" in aarch64|arm64) architecture=arm64 ;; x86_64|amd64) architecture=amd64 ;; *) echo 'unsupported DPF build host architecture' >&2; exit 1 ;; esac
builder_config=$(mktemp)
preflight_log=$(mktemp)
trap 'rm -f -- "$builder_config" "$preflight_log"' EXIT
%s
%s
%s
%s
cd "$root"
export root builder_name builder_config preflight_log
%s
`, shellQuote(req.SourcePath), shellQuote(req.BuilderName), shellQuote(endpoint), sourceCheckoutValidation(req.SourceRevision), BuildPreflight(), insecure, buildhost.ConfigureDNS, buildhost.BuilderSetup(conf.ReuseBuilder != nil && *conf.ReuseBuilder), buildhost.ValidateDNS, buildhost.PublicNVCRAuth)
	// The compiler container is native to the builder; service outputs are ARM64.
	for _, arch := range []string{"arm64", "amd64"} {
		commands := "set -euo pipefail\n" + BuildCommands(req, arch)
		script += fmt.Sprintf("if [ \"$architecture\" = %s ]; then\n dante_nico_with_public_nvcr_auth %s bash -c %s\nfi\n", shellQuote(arch), shellQuote(endpoint), shellQuote(commands))
	}
	for _, name := range ServiceImages {
		result.Images = append(result.Images, req.Registry+"/"+name+":"+req.Tag)
	}
	for _, name := range ServiceCharts {
		result.Charts = append(result.Charts, "oci://"+req.Registry+"/"+name+":"+strings.ReplaceAll(req.DPFChartVersion, "+", "_"))
	}
	result.SourceRevision = req.SourceRevision
	result.ScoutBinaryPath = path.Join(req.SourcePath, "target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout")
	return fmt.Sprintf("timeout %ds bash -c %s\n", conf.TimeoutSeconds, shellQuote(script)), result, nil
}

// Build publishes only DPF service containers and charts. It never deploys workloads.
func (c Client) Build(conf types.BuildConfig) (types.BuildResult, error) {
	script, result, err := buildScript(conf)
	if err != nil {
		return result, err
	}
	if err := c.run(script, conf.ChartRegistry); err != nil {
		return result, fmt.Errorf("build DPF artifacts: %w", err)
	}
	result.Complete = danteexec.DefaultExecMode != "dry-run"
	return result, nil
}
