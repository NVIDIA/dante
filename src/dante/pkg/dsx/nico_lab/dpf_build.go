// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	"golang.org/x/mod/semver"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
)

//go:embed assets/dpf/services.Dockerfile
var dpfServicesDockerfile string

var dpfFlintSource = nico_vm.DPFFlintSource()

//go:embed assets/dpf/configure-agent-chart.py
var dpfAgentChartAdapter string

//go:embed assets/dpf/buildx-retry.sh
var dpfBuildxRetryScript string

var dpfServiceImages = []string{"forge-dpu-agent", "forge-dhcp-server", "carbide-fmds", "otelcol-contrib", "transceiver-exporter"}
var dpfServiceCharts = []string{"nico-dpu-agent", "nico-dhcp-server", "nico-fmds", "nico-otelcol"}

func normalizeDPFBuild(req *BuildImagesRequest) error {
	if !req.DPFEnabled {
		return nil
	}
	if req.DPFChartVersion == "" {
		req.DPFChartVersion = "0.1.0"
	}
	if req.DPFBuildVersion == "" {
		req.DPFBuildVersion = "v0.0.0-dante"
	}
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:[-+].*)?$`).MatchString(req.DPFChartVersion) || !semver.IsValid("v"+req.DPFChartVersion) {
		return fmt.Errorf("dpf.chart_version must be a complete SemVer version without a v prefix")
	}
	if !semver.IsValid(req.DPFBuildVersion) {
		return fmt.Errorf("dpf.build_version must be a SemVer version with a v prefix")
	}
	return nil
}

func renderDPFBuildPreflight() string {
	var script strings.Builder
	script.WriteString("command -v helm >/dev/null || { echo 'DPF image builds require Helm with OCI support' >&2; exit 1; }\ncommand -v strings >/dev/null || { echo 'DPF version checks require binutils strings' >&2; exit 1; }\ncommand -v python3 >/dev/null || { echo 'DPF chart preparation requires Python 3' >&2; exit 1; }\n")
	for _, file := range []string{
		"Cargo.lock", "dev/docker/Dockerfile.build-artifacts-container-cross-aarch64",
		"bluefield/containers/carbide-fmds/Dockerfile",
		"bluefield/containers/otelcol-contrib/Dockerfile", "bluefield/containers/transceiver-exporter/Dockerfile",
	} {
		fmt.Fprintf(&script, "[ -f \"${root}/%s\" ] || { echo %s >&2; exit 1; }\n", file, shellQuote("DPF build input missing: "+file))
	}
	for _, chart := range dpfServiceCharts {
		fmt.Fprintf(&script, "helm show chart \"${root}/bluefield/charts/%s\" | grep -Eq %s || { echo %s >&2; exit 1; }\n",
			chart, shellQuote("^name: *"+chart+" *$"), shellQuote("DPF chart missing or has unexpected name: "+chart))
	}
	return script.String()
}

// renderDPFBuildCommands builds and publishes ARM64 NICo service images and charts.
// It runs within the normal client's timeout and dry-run execution boundary.
func renderDPFBuildCommands(req BuildImagesRequest, architecture string) string {
	var script strings.Builder
	script.WriteString(dpfBuildxRetryScript)
	fmt.Fprintf(&script, `
dpf_work="$(mktemp -d)"
cleanup_dpf_build() {
  rm -rf -- "${dpf_work}"
  rm -f -- "${builder_config}" "${preflight_log}"
}
trap cleanup_dpf_build EXIT
dpf_cross_image=%s
dpf_buildx_build "${dpf_cross_image}" --builder "${builder_name}" --platform %s --load \
  --file "${root}/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64" \
  --tag "${dpf_cross_image}" "${root}/dev/docker"
mkdir -p "${root}/target/dante-dpf/cargo"
mkdir -p "${root}/target-arm64-local"
docker run --rm --user "$(id -u):$(id -g)" --volume "${root}:/carbide" --workdir /carbide \
  --env CARGO_HOME=/carbide/target/dante-dpf/cargo \
  --env CARGO_TARGET_DIR=/carbide/target-arm64-local \
  --env %s "${dpf_cross_image}" \
  cargo build --locked --release --target=aarch64-unknown-linux-gnu \
    --bin carbide-fmds --bin forge-dpu-agent --bin forge-dhcp-server --bin forge-scout
docker run --rm --user "$(id -u):$(id -g)" --volume "${root}:/carbide" \
  "${dpf_cross_image}" aarch64-linux-gnu-strip \
    /carbide/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dpu-agent \
    /carbide/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dhcp-server \
    /carbide/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout \
    /carbide/target-arm64-local/aarch64-unknown-linux-gnu/release/carbide-fmds
dpf_release="${root}/target-arm64-local/aarch64-unknown-linux-gnu/release"
for binary in carbide-fmds forge-dpu-agent forge-scout; do
  # Consume all strings output so pipefail cannot mistake grep's early exit for a build failure.
  if ! strings "${dpf_release}/${binary}" | grep -F %s >/dev/null; then
    echo "${binary} did not embed the required DPF build version" >&2
    exit 1
  fi
done
mkdir -p "${dpf_work}/target-arm64-local/aarch64-unknown-linux-gnu/release" "${dpf_work}/cross-libs"
for binary in forge-dpu-agent forge-dhcp-server; do
  install -m 0755 "${dpf_release}/${binary}" "${dpf_work}/target-arm64-local/aarch64-unknown-linux-gnu/release/${binary}"
done
mkdir -p "${dpf_work}/fmds/target/aarch64-unknown-linux-gnu/release"
install -m 0755 "${dpf_release}/carbide-fmds" "${dpf_work}/fmds/target/aarch64-unknown-linux-gnu/release/carbide-fmds"
docker run --rm --user "$(id -u):$(id -g)" --volume "${dpf_work}/cross-libs:/dpf-libs" \
  "${dpf_cross_image}" sh -ec 'cp -L /lib/aarch64-linux-gnu/libudev.so.1 /lib/aarch64-linux-gnu/libudev.so.1.7.5 /dpf-libs/'
printf '%%s' %s | base64 -d >"${dpf_work}/Dockerfile"
printf '%%s' %s | base64 -d >"${dpf_work}/flint.go"
`, shellQuote(req.BuilderName+"-dpf-cross:"+req.Tag), shellQuote("linux/"+architecture),
		shellQuote("VERSION="+req.DPFBuildVersion), shellQuote(req.DPFBuildVersion), shellQuote(base64.StdEncoding.EncodeToString([]byte(dpfServicesDockerfile))),
		shellQuote(base64.StdEncoding.EncodeToString([]byte(dpfFlintSource))))
	for index, target := range []string{"dpu-agent", "dhcp-server"} {
		image := shellQuote(req.Registry + "/" + dpfServiceImages[index] + ":" + req.Tag)
		fmt.Fprintf(&script, "dpf_buildx_build %s --builder \"${builder_name}\" --platform linux/arm64 --push --target %s --tag %s \"${dpf_work}\"\n",
			image, shellQuote(target), image)
	}
	fmdsImage := shellQuote(req.Registry + "/carbide-fmds:" + req.Tag)
	fmt.Fprintf(&script, "dpf_buildx_build %s --builder \"${builder_name}\" --platform linux/arm64 --push --file \"${root}/bluefield/containers/carbide-fmds/Dockerfile\" --tag %s \"${dpf_work}/fmds\"\n", fmdsImage, fmdsImage)
	for _, image := range dpfServiceImages[3:] {
		tag := shellQuote(req.Registry + "/" + image + ":" + req.Tag)
		fmt.Fprintf(&script, "dpf_buildx_build %s --builder \"${builder_name}\" --platform linux/arm64 --push --file %s --tag %s \"${root}\"\n",
			tag, shellQuote("bluefield/containers/"+image+"/Dockerfile"), tag)
	}
	script.WriteString(renderDPFChartCommands(req))
	return script.String()
}

func renderDPFChartCommands(req BuildImagesRequest) string {
	var script strings.Builder
	script.WriteString("mkdir -p \"${dpf_work}/charts/source\"\ncp -a \"${root}/bluefield/charts/.\" \"${dpf_work}/charts/source/\"\n")
	if req.ChartRegistry.IsEnabled() {
		// Work on the pristine temporary copy before applying the fixed adapter.
		script.WriteString("(cd \"${dpf_work}/charts/source\"; " + chartcache.HydrationCommand(".") + ")\n")
	}
	fmt.Fprintf(&script, "printf '%%s' %s | base64 -d >\"${dpf_work}/configure-agent-chart.py\"\npython3 \"${dpf_work}/configure-agent-chart.py\" \"${dpf_work}/charts/source/nico-dpu-agent\"\n", shellQuote(base64.StdEncoding.EncodeToString([]byte(dpfAgentChartAdapter))))
	for _, chart := range dpfServiceCharts {
		fmt.Fprintf(&script, "helm package \"${dpf_work}/charts/source/%s\" --destination \"${dpf_work}\" --version %s --app-version %s\n",
			chart, shellQuote(req.DPFChartVersion), shellQuote(req.Tag))
		transport := ""
		if req.RegistryInsecure {
			transport = " --plain-http"
		}
		fmt.Fprintf(&script, "helm push%s \"${dpf_work}/%s-%s.tgz\" %s\n", transport, chart, req.DPFChartVersion, shellQuote("oci://"+req.Registry))
	}
	return script.String()
}
