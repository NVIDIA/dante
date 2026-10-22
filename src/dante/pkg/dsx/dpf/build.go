// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	"golang.org/x/mod/semver"
)

//go:embed assets/services.Dockerfile
var ServicesDockerfile string

//go:embed assets/configure-agent-chart.py
var AgentChartAdapter string

//go:embed assets/buildx-retry.sh
var BuildxRetryScript string

var ServiceImages = []string{"forge-dpu-agent", "forge-dhcp-server", "carbide-fmds", "otelcol-contrib", "transceiver-exporter"}
var ServiceCharts = []string{"nico-dpu-agent", "nico-dhcp-server", "nico-fmds", "nico-otelcol"}

func NormalizeBuild(req *BuildRequest) error {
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

func BuildPreflight() string {
	var script strings.Builder
	script.WriteString("command -v helm >/dev/null || { echo 'DPF image builds require Helm with OCI support' >&2; exit 1; }\ncommand -v strings >/dev/null || { echo 'DPF version checks require binutils strings' >&2; exit 1; }\ncommand -v python3 >/dev/null || { echo 'DPF chart preparation requires Python 3' >&2; exit 1; }\n")
	for _, file := range []string{
		"Cargo.lock", "dev/docker/Dockerfile.build-artifacts-container-cross-aarch64",
		"bluefield/containers/carbide-fmds/Dockerfile",
		"bluefield/containers/otelcol-contrib/Dockerfile", "bluefield/containers/transceiver-exporter/Dockerfile",
	} {
		fmt.Fprintf(&script, "[ -f \"${root}/%s\" ] || { echo %s >&2; exit 1; }\n", file, shellQuote("DPF build input missing: "+file))
	}
	for _, chart := range ServiceCharts {
		fmt.Fprintf(&script, "helm show chart \"${root}/bluefield/charts/%s\" | grep -Eq %s || { echo %s >&2; exit 1; }\n",
			chart, shellQuote("^name: *"+chart+" *$"), shellQuote("DPF chart missing or has unexpected name: "+chart))
	}
	return script.String()
}

// BuildCommands builds service images for RuntimeArchitecture (ARM64 by default).
// It runs within the normal client's timeout and dry-run execution boundary.
func BuildCommands(req BuildRequest, architecture string) string {
	runtimeArch := req.RuntimeArchitecture
	if runtimeArch == "" {
		runtimeArch = "arm64"
	}
	if runtimeArch != "arm64" && runtimeArch != "amd64" {
		return "echo 'unsupported DPF runtime architecture' >&2\nexit 1\n"
	}
	target, targetDir, strip, libraries := "aarch64-unknown-linux-gnu", "target-arm64-local", "aarch64-linux-gnu-strip", "aarch64-linux-gnu"
	compilerRecipe := "${root}/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64"
	compilerSetup, compilerEnv := "", ""
	binaries := "--bin carbide-fmds --bin forge-dpu-agent --bin forge-dhcp-server --bin forge-scout"
	stripped := "forge-dpu-agent forge-dhcp-server forge-scout carbide-fmds"
	checked := "carbide-fmds forge-dpu-agent forge-scout"
	servicesRecipe := ServicesDockerfile
	if runtimeArch == "amd64" {
		target, targetDir, strip, libraries = "x86_64-unknown-linux-gnu", "target-amd64-local", "strip", "x86_64-linux-gnu"
		compilerRecipe = "${dpf_work}/compiler.Dockerfile"
		compilerSetup = "cp \"${root}/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64\" \"${dpf_work}/compiler.Dockerfile\"\ncat >>\"${dpf_work}/compiler.Dockerfile\" <<'DANTE_NATIVE_COMPILER'\n" + NativeCompilerOverlay + "\nDANTE_NATIVE_COMPILER\n"
		compilerEnv = "  --env PKG_CONFIG_PATH=/usr/lib/x86_64-linux-gnu/pkgconfig --env PKG_CONFIG_SYSROOT_DIR=/ \\\n"
		binaries = "--bin carbide-fmds --bin forge-dpu-agent --bin forge-dhcp-server"
		stripped, checked = "forge-dpu-agent forge-dhcp-server carbide-fmds", "carbide-fmds forge-dpu-agent"
		servicesRecipe = NativeServicesDockerfile()
	}
	var script strings.Builder
	script.WriteString(BuildxRetryScript)
	fmt.Fprintf(&script, `
dpf_work="$(mktemp -d)"
cleanup_dpf_build() {
  rm -rf -- "${dpf_work}"
  rm -f -- "${builder_config}" "${preflight_log}"
}
trap cleanup_dpf_build EXIT
%sdpf_cross_image=%s
dpf_buildx_build "${dpf_cross_image}" --builder "${builder_name}" --platform %s --load \
  --file "%s" --tag "${dpf_cross_image}" "${root}/dev/docker"
mkdir -p "${root}/target/dante-dpf/cargo" "${root}/%s"
dpf_cargo_mounts=()
if [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ]; then
  case "${DANTE_CARGO_CACHE_ROOT}" in
    /*) ;;
    *) echo 'DANTE_CARGO_CACHE_ROOT must be an absolute host path' >&2; exit 1 ;;
  esac
  command -v flock >/dev/null || { echo 'shared Cargo caches require flock' >&2; exit 1; }
  mkdir -p "${DANTE_CARGO_CACHE_ROOT}/registry" "${DANTE_CARGO_CACHE_ROOT}/git" \
    "${root}/target/dante-dpf/cargo/registry" "${root}/target/dante-dpf/cargo/git"
  # Cargo homes have separate lock files; serialize their shared dependencies.
  # Targets and credentials remain in their existing checkout-local locations.
  exec 9>"${DANTE_CARGO_CACHE_ROOT}/.runtime.lock"
  flock 9
  dpf_cargo_mounts=(--volume "${DANTE_CARGO_CACHE_ROOT}/registry:/carbide/target/dante-dpf/cargo/registry"
    --volume "${DANTE_CARGO_CACHE_ROOT}/git:/carbide/target/dante-dpf/cargo/git")
fi
docker run --rm --user "$(id -u):$(id -g)" --volume "${root}:/carbide" --workdir /carbide \
  "${dpf_cargo_mounts[@]}" \
  --env CARGO_HOME=/carbide/target/dante-dpf/cargo \
  --env CARGO_TARGET_DIR=/carbide/%s \
%s  --env %s "${dpf_cross_image}" \
  cargo build --locked --release --target=%s %s
dpf_release="${root}/%s/%s/release"
for binary in %s; do
  docker run --rm --user "$(id -u):$(id -g)" --volume "${root}:/carbide" \
    "${dpf_cross_image}" %s "/carbide/%s/%s/release/${binary}"
done
for binary in %s; do
  # Consume all strings output so pipefail cannot mistake grep's early exit for a build failure.
  if ! strings "${dpf_release}/${binary}" | grep -F %s >/dev/null; then
    echo "${binary} did not embed the required DPF build version" >&2
    exit 1
  fi
done
mkdir -p "${dpf_work}/%s/%s/release" "${dpf_work}/cross-libs"
for binary in forge-dpu-agent forge-dhcp-server; do
  install -m 0755 "${dpf_release}/${binary}" "${dpf_work}/%s/%s/release/${binary}"
done
mkdir -p "${dpf_work}/fmds/target/%s/release"
install -m 0755 "${dpf_release}/carbide-fmds" "${dpf_work}/fmds/target/%s/release/carbide-fmds"
# Keep the lock through stripping/copying: VM support can reuse these targets.
if [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ]; then flock -u 9; exec 9>&-; fi
docker run --rm --user "$(id -u):$(id -g)" --volume "${dpf_work}/cross-libs:/dpf-libs" \
  "${dpf_cross_image}" sh -ec 'cp -L /lib/%s/libudev.so.1 /lib/%s/libudev.so.1.7.5 /dpf-libs/'
printf '%%s' %s | base64 -d >"${dpf_work}/Dockerfile"
`, compilerSetup, shellQuote(req.BuilderName+"-dpf-cross:"+req.Tag), shellQuote("linux/"+architecture), compilerRecipe,
		targetDir, targetDir, compilerEnv, shellQuote("VERSION="+req.DPFBuildVersion), target, binaries,
		targetDir, target, stripped, strip, targetDir, target, checked, shellQuote(req.DPFBuildVersion),
		targetDir, target, targetDir, target, target, target, libraries, libraries, shellQuote(base64.StdEncoding.EncodeToString([]byte(servicesRecipe))))
	recipeRoot := "${root}/bluefield/containers"
	if runtimeArch == "amd64" {
		fmt.Fprintf(&script, "printf '%%s' %s | base64 -d >\"${dpf_work}/native-recipes.py\"\npython3 \"${dpf_work}/native-recipes.py\" \"${root}\" \"${dpf_work}/containers\"\n", shellQuote(base64.StdEncoding.EncodeToString([]byte(NativeRecipeAdapter))))
		recipeRoot = "${dpf_work}/containers"
	}
	for index, target := range []string{"dpu-agent", "dhcp-server"} {
		image := shellQuote(req.Registry + "/" + ServiceImages[index] + ":" + req.Tag)
		fmt.Fprintf(&script, "dpf_buildx_build %s --builder \"${builder_name}\" --platform %s --push --target %s --tag %s \"${dpf_work}\"\n",
			image, shellQuote("linux/"+runtimeArch), shellQuote(target), image)
	}
	fmdsImage := shellQuote(req.Registry + "/carbide-fmds:" + req.Tag)
	fmt.Fprintf(&script, "dpf_buildx_build %s --builder \"${builder_name}\" --platform %s --push --file \"%s/carbide-fmds/Dockerfile\" --tag %s \"${dpf_work}/fmds\"\n", fmdsImage, shellQuote("linux/"+runtimeArch), recipeRoot, fmdsImage)
	for _, image := range ServiceImages[3:] {
		tag := shellQuote(req.Registry + "/" + image + ":" + req.Tag)
		fmt.Fprintf(&script, "dpf_buildx_build %s --builder \"${builder_name}\" --platform %s --push --file \"%s/%s/Dockerfile\" --tag %s \"${root}\"\n",
			tag, shellQuote("linux/"+runtimeArch), recipeRoot, image, tag)
	}
	script.WriteString(ChartCommands(req))
	return script.String()
}

func ChartCommands(req BuildRequest) string {
	var script strings.Builder
	script.WriteString("mkdir -p \"${dpf_work}/charts/source\"\ncp -a \"${root}/bluefield/charts/.\" \"${dpf_work}/charts/source/\"\n")
	if req.ChartRegistry.IsEnabled() {
		// Work on the pristine temporary copy before applying the fixed adapter.
		script.WriteString("(cd \"${dpf_work}/charts/source\"; " + chartcache.HydrationCommand(".") + ")\n")
	}
	fmt.Fprintf(&script, "printf '%%s' %s | base64 -d >\"${dpf_work}/configure-agent-chart.py\"\npython3 \"${dpf_work}/configure-agent-chart.py\" \"${dpf_work}/charts/source/nico-dpu-agent\"\n", shellQuote(base64.StdEncoding.EncodeToString([]byte(AgentChartAdapter))))
	for _, chart := range ServiceCharts {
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
