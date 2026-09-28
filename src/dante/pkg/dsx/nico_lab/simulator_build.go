// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_lab

import (
	"fmt"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"path"
	"regexp"
	"strings"
)

type SimulatorBuildRequest struct {
	BuildFleetNetwork                                                                                               bool
	SourceRoot, StratumRepository, StratumRevision, RMSRepository, RMSRevision, Registry, BazelPath, BazelCachePath string
	StratumPatchPath, StratumPatchSHA256                                                                            string
	Jobs, TimeoutSeconds                                                                                            int
}
type SimulatorBuildResult struct {
	NetworkImage       string `yaml:"network_image"`
	StratumPatchSHA256 string `yaml:"stratum_patch_sha256,omitempty"`
	Planned            bool   `yaml:"planned"`
	StratumRevision    string `yaml:"stratum_revision"`
	RMSRevision        string `yaml:"rms_revision"`
	StratumImage       string `yaml:"stratum_image"`
	RMSImage           string `yaml:"rms_image"`
}

// BuildSimulatorImages uses clean pinned checkouts and upstream build targets.
// Credentials are supplied by the build host's normal Git/registry configuration.
func (c Client) BuildSimulatorImages(r SimulatorBuildRequest) (SimulatorBuildResult, error) {
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(r.StratumRevision) || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(r.RMSRevision) {
		return SimulatorBuildResult{}, fmt.Errorf("simulator builds require full 40-character source commit IDs")
	}
	if r.SourceRoot == "" || r.StratumRepository == "" || r.RMSRepository == "" || r.Registry == "" || r.BazelPath == "" || r.Jobs < 1 || r.Jobs > 64 || r.TimeoutSeconds < 1 || r.TimeoutSeconds > 14400 {
		return SimulatorBuildResult{}, fmt.Errorf("simulator build requires explicit repositories, source root, registry, Bazel executable, 1 to 64 jobs and a bounded timeout")
	}
	if strings.ContainsAny(r.Registry, " \t\r\n'\"$;") || strings.Contains(r.Registry, "://") {
		return SimulatorBuildResult{}, fmt.Errorf("registry must be a Docker repository prefix")
	}
	if (r.StratumPatchPath == "") != (r.StratumPatchSHA256 == "") || (r.StratumPatchSHA256 != "" && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(r.StratumPatchSHA256)) {
		return SimulatorBuildResult{}, fmt.Errorf("the Stratum patch requires both a build-host path and its full SHA256")
	}
	for _, source := range []SourceCheckoutRequest{{Repository: r.StratumRepository, Revision: r.StratumRevision, SourcePath: path.Join(r.SourceRoot, "stratum"), Update: true}, {Repository: r.RMSRepository, Revision: r.RMSRevision, SourcePath: path.Join(r.SourceRoot, "nv-rms"), Update: true}} {
		if _, err := c.CheckoutSource(source); err != nil {
			return SimulatorBuildResult{}, err
		}
	}
	result := SimulatorBuildResult{Planned: danteexec.DefaultExecMode == "dry-run", StratumRevision: r.StratumRevision, RMSRevision: r.RMSRevision, StratumImage: strings.TrimRight(r.Registry, "/") + "/stratumsim:" + r.StratumRevision[:12], RMSImage: strings.TrimRight(r.Registry, "/") + "/rms:" + r.RMSRevision[:12]}
	if r.BuildFleetNetwork {
		result.NetworkImage = strings.TrimRight(r.Registry, "/") + "/nico-fleet-network:py312-v1"
	}
	patchScript := ""
	if r.StratumPatchPath != "" {
		result.StratumPatchSHA256 = r.StratumPatchSHA256
		result.StratumImage += "-patch" + r.StratumPatchSHA256[:12]
		patchScript = fmt.Sprintf(`
patch_file=%s
[ "$(sha256sum "${patch_file}" | awk '{print $1}')" = %s ] || { echo 'Stratum patch SHA256 mismatch' >&2; exit 1; }
git apply --check "${patch_file}"
git apply "${patch_file}"
trap 'cd "${root}/stratum"; git apply -R "${patch_file}"' EXIT
`, shellQuote(r.StratumPatchPath), shellQuote(r.StratumPatchSHA256))
	}
	if r.BazelCachePath == "" {
		r.BazelCachePath = path.Join(r.SourceRoot, ".dante-simulator-build/bazel-cache")
	}
	script := fmt.Sprintf(`
root=%s
bazel=%s
bazel_cache=%s
command -v docker >/dev/null
command -v mold >/dev/null
[ "$(uname -s)" = Linux ] || { echo 'Linux build host required' >&2; exit 1; }
case "$(uname -m)" in aarch64) architecture=arm64 ;; x86_64) architecture=amd64 ;; *) echo 'unsupported native build architecture' >&2; exit 1;; esac
build_dir="${root}/.dante-simulator-build"
mkdir -p "${build_dir}"
cd "${root}/stratum"
%s
[ "$("${bazel}" --version | awk '{print $2}')" = "$(cat .bazelversion)" ] || { echo 'Bazel version must match the source .bazelversion' >&2; exit 1; }
timeout -k 30 %d "${bazel}" --output_user_root="${bazel_cache}" build --config=release --jobs=%d "//bazel/images:stratumsim_image_oci_tarball_linux_${architecture}"
docker load -i "bazel-bin/bazel/images/stratumsim_image_load_linux_${architecture}/tarball.tar"
# A successful link/package does not prove the native executable can start.
timeout -k 5 30 docker run --rm --pull never --network none --entrypoint /stratumsim "stratumsim-${architecture}:latest" --version
docker tag "stratumsim-${architecture}:latest" %s
docker push %s
cd "${root}/nv-rms"
# Build-only generated overlay: keep the pinned source checkout pristine.
awk '/AS builder/ { print; print "ENV CARGO_HTTP_MULTIPLEXING=false CARGO_BUILD_JOBS=%d"; next } {print}' Dockerfile >"${build_dir}/RMS.Dockerfile"
timeout -k 30 %d docker build --network=host --target release -f "${build_dir}/RMS.Dockerfile" --build-arg VERGEN_GIT_SHA=%s --build-arg VERGEN_GIT_DESCRIBE=%s -t %s .
docker push %s
`, shellQuote(r.SourceRoot), shellQuote(r.BazelPath), shellQuote(r.BazelCachePath), patchScript, r.TimeoutSeconds, r.Jobs, shellQuote(result.StratumImage), shellQuote(result.StratumImage), r.Jobs, r.TimeoutSeconds, shellQuote(r.RMSRevision), shellQuote(r.RMSRevision[:12]), shellQuote(result.RMSImage), shellQuote(result.RMSImage))
	if r.BuildFleetNetwork {
		script += fmt.Sprintf(`
cat >"${build_dir}/FleetNetwork.Dockerfile" <<'DANTE_FACTORY_NETWORK_DOCKERFILE'
FROM python:3.12-slim
RUN apt-get update && apt-get install -y --no-install-recommends iproute2 && rm -rf /var/lib/apt/lists/*
DANTE_FACTORY_NETWORK_DOCKERFILE
timeout -k 30 %d docker build -t %s - <"${build_dir}/FleetNetwork.Dockerfile"
timeout -k 5 30 docker run --rm --pull never --network none --entrypoint sh %s -ec 'command -v ip; python3 -c "import asyncio, socket"'
docker push %s
`, r.TimeoutSeconds, shellQuote(result.NetworkImage), shellQuote(result.NetworkImage), shellQuote(result.NetworkImage))
	}
	if _, err := c.run(script); err != nil {
		return result, fmt.Errorf("build simulator images: %w", err)
	}
	return result, nil
}
