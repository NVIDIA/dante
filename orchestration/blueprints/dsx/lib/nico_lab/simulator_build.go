// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_lab

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	simruntime "github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"path"
	"regexp"
	"strings"
)

type SimulatorBuildRequest struct {
	ImageRegistry                                                                                                   cachetypes.Config
	SkipStratum, BuildFleetNetwork                                                                                  bool
	SourceRoot, StratumRepository, StratumRevision, RMSRepository, RMSRevision, Registry, BazelPath, BazelCachePath string
	StratumPatchPath, StratumPatchSHA256                                                                            string
	GitConfigPath, BuilderName, WorkDirectory                                                                       string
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
	if (!r.SkipStratum && !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(r.StratumRevision)) || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(r.RMSRevision) {
		return SimulatorBuildResult{}, fmt.Errorf("simulator builds require full 40-character source commit IDs")
	}
	if r.SourceRoot == "" || (!r.SkipStratum && r.StratumRepository == "") || r.RMSRepository == "" || r.Registry == "" || (!r.SkipStratum && r.BazelPath == "") || r.Jobs < 1 || r.Jobs > 64 || r.TimeoutSeconds < 1 || r.TimeoutSeconds > 14400 {
		return SimulatorBuildResult{}, fmt.Errorf("simulator build requires explicit repositories, source root, registry, Bazel executable, 1 to 64 jobs and a bounded timeout")
	}
	if strings.ContainsAny(r.Registry, " \t\r\n'\"$;") || strings.Contains(r.Registry, "://") {
		return SimulatorBuildResult{}, fmt.Errorf("registry must be a Docker repository prefix")
	}
	if (r.StratumPatchPath == "") != (r.StratumPatchSHA256 == "") || (r.StratumPatchSHA256 != "" && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(r.StratumPatchSHA256)) {
		return SimulatorBuildResult{}, fmt.Errorf("the Stratum patch requires both a build-host path and its full SHA256")
	}
	if err := c.authenticateImageRegistry(r.ImageRegistry); err != nil {
		return SimulatorBuildResult{}, err
	}
	architecture, err := c.detectRemoteImageArchitecture()
	if err != nil {
		return SimulatorBuildResult{}, err
	}
	result := SimulatorBuildResult{Planned: danteexec.DefaultExecMode == "dry-run", RMSRevision: r.RMSRevision, RMSImage: strings.TrimRight(r.Registry, "/") + "/rms-api:" + r.RMSRevision[:12]}
	if !r.SkipStratum {
		result.StratumRevision = r.StratumRevision
		result.StratumImage = strings.TrimRight(r.Registry, "/") + "/stratumsim-" + architecture + ":" + r.StratumRevision[:12]
	}
	if r.BuildFleetNetwork {
		result.NetworkImage = strings.TrimRight(r.Registry, "/") + "/nico-fleet-network:py312-v1"
	}
	patchScript := ""
	if r.SkipStratum && r.StratumPatchPath != "" {
		return result, fmt.Errorf("cannot patch an omitted Stratum build")
	}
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
	buildStratum, buildRMS, buildNetwork := !r.SkipStratum, true, r.BuildFleetNetwork
	if r.ImageRegistry.Enabled() {
		for _, image := range []struct {
			key, destination string
			build            *bool
		}{
			{"stratumsim", result.StratumImage, &buildStratum}, {"rms", result.RMSImage, &buildRMS}, {"nico-fleet-network", result.NetworkImage, &buildNetwork},
		} {
			if image.destination == "" {
				continue
			}
			tag := image.destination[strings.LastIndex(image.destination, ":")+1:]
			ref, err := r.ImageRegistry.Resolve(image.key, simulatorImagePath(image.destination), tag)
			if err != nil {
				return result, err
			}
			hit, err := c.pullCachedImage(ref, image.destination, "linux/"+architecture)
			if err != nil {
				return result, err
			}
			*image.build = !hit
		}
	}
	for index, source := range []SourceCheckoutRequest{{Repository: r.StratumRepository, Revision: r.StratumRevision, SourcePath: path.Join(r.SourceRoot, "stratum"), Update: true}, {Repository: r.RMSRepository, Revision: r.RMSRevision, SourcePath: path.Join(r.SourceRoot, "nv-rms"), Update: true}} {
		if (index == 0 && !buildStratum) || (index == 1 && !buildRMS) {
			continue
		}
		if _, err := c.CheckoutSource(source); err != nil {
			return result, err
		}
	}
	if !buildStratum && !buildRMS && !buildNetwork {
		return result, nil
	}
	if r.WorkDirectory == "" {
		r.WorkDirectory = path.Join(r.SourceRoot, ".dante-simulator-build")
	}
	if r.BazelCachePath == "" {
		r.BazelCachePath = path.Join(r.WorkDirectory, "bazel-cache")
	}
	buildEnvironment := map[string]string{}
	bazelRepositoryEnvironment := ""
	if r.GitConfigPath != "" {
		buildEnvironment["GIT_CONFIG_GLOBAL"] = r.GitConfigPath
		bazelRepositoryEnvironment = "--repo_env=" + shellQuote("GIT_CONFIG_GLOBAL="+r.GitConfigPath)
	}
	dockerBuild := "docker build"
	if r.BuilderName != "" {
		dockerBuild = "docker buildx build --builder " + shellQuote(r.BuilderName) + " --load"
	}
	script := fmt.Sprintf(`
root=%s
bazel=%s
bazel_cache=%s
command -v docker >/dev/null
[ "$(uname -s)" = Linux ] || { echo 'Linux build host required' >&2; exit 1; }
case "$(uname -m)" in aarch64) architecture=arm64 ;; x86_64) architecture=amd64 ;; *) echo 'unsupported native build architecture' >&2; exit 1;; esac
build_dir=%s
mkdir -p "${build_dir}"
if %s; then
command -v mold >/dev/null
cd "${root}/stratum"
%s
[ "$("${bazel}" --version | awk '{print $2}')" = "$(cat .bazelversion)" ] || { echo 'Bazel version must match the source .bazelversion' >&2; exit 1; }
%s
dante_bazel_with_public_registry_auth timeout -k 30 %d "${bazel}" --output_user_root="${bazel_cache}" build --config=release --jobs=%d %s "//bazel/images:${simulator_product}_image_oci_tarball_linux_${architecture}"
docker load -i "bazel-bin/bazel/images/${simulator_product}_image_load_linux_${architecture}/tarball.tar"
# A successful link/package does not prove the native executable can start.
timeout -k 5 30 docker run --rm --pull never --network none --entrypoint "/${simulator_product}" "${simulator_product}-${architecture}:latest" --version
docker tag "${simulator_product}-${architecture}:latest" %s
docker push %s
%s
fi
if %s; then
cd "${root}/nv-rms"
# Build-only generated overlay: keep the pinned source checkout pristine.
awk '/AS builder/ { print; print "ENV CARGO_HTTP_MULTIPLEXING=false CARGO_BUILD_JOBS=%d"; next } {print}' Dockerfile >"${build_dir}/RMS.Dockerfile"
timeout -k 30 %d %s --network=host --target release -f "${build_dir}/RMS.Dockerfile" --build-arg VERGEN_GIT_SHA=%s --build-arg VERGEN_GIT_DESCRIBE=%s -t %s .
docker push %s
%s
fi
`, shellQuote(r.SourceRoot), shellQuote(r.BazelPath), shellQuote(r.BazelCachePath), shellQuote(r.WorkDirectory), shellBool(buildStratum), patchScript, simruntime.BuildSelectionShell, r.TimeoutSeconds, r.Jobs, bazelRepositoryEnvironment, shellQuote(result.StratumImage), shellQuote(result.StratumImage), simulatorPublish(r, "stratumsim", result.StratumImage), shellBool(buildRMS), r.Jobs, r.TimeoutSeconds, dockerBuild, shellQuote(r.RMSRevision), shellQuote(r.RMSRevision[:12]), shellQuote(result.RMSImage), shellQuote(result.RMSImage), simulatorPublish(r, "rms", result.RMSImage))
	if buildNetwork {
		script += fmt.Sprintf(`
cat >"${build_dir}/FleetNetwork.Dockerfile" <<'DANTE_FACTORY_NETWORK_DOCKERFILE'
FROM python:3.12-slim
RUN apt-get update && apt-get install -y --no-install-recommends iproute2 && rm -rf /var/lib/apt/lists/*
DANTE_FACTORY_NETWORK_DOCKERFILE
timeout -k 30 %d %s -t %s - <"${build_dir}/FleetNetwork.Dockerfile"
timeout -k 5 30 docker run --rm --pull never --network none --entrypoint sh %s -ec 'command -v ip; python3 -c "import asyncio, socket"'
docker push %s
`, r.TimeoutSeconds, dockerBuild, shellQuote(result.NetworkImage), shellQuote(result.NetworkImage), shellQuote(result.NetworkImage))
		script += simulatorPublish(r, "nico-fleet-network", result.NetworkImage)
	}
	script = imagecache.ShellHelpers() + imagecache.BazelPublicRegistryShellHelper() + "\n" + script
	if _, err := c.runWithEnv(script, buildEnvironment); err != nil {
		return result, fmt.Errorf("build simulator images: %w", err)
	}
	return result, nil
}

func simulatorPublish(req SimulatorBuildRequest, key, local string) string {
	if local == "" || !req.ImageRegistry.Enabled() {
		return ""
	}
	tag := local[strings.LastIndex(local, ":")+1:]
	ref, _ := req.ImageRegistry.Resolve(key, simulatorImagePath(local), tag) // Validated before any build.
	return fmt.Sprintf("dante_publish_cached_image %s %s\n", shellQuote(local), shellQuote(ref))
}

func simulatorImagePath(local string) string {
	return local[strings.LastIndex(local, "/")+1 : strings.LastIndex(local, ":")]
}

func (c Client) pullCachedImage(ref, local, platform string) (bool, error) {
	script := imagecache.ShellHelpers() + fmt.Sprintf(`
if dante_pull_cached_image %s %s %s; then
 docker push %s
 echo DANTE_IMAGE_CACHED=1
else
 cache_status=$?
 [ "${cache_status}" -eq 3 ] || exit "${cache_status}"
 echo DANTE_IMAGE_CACHED=0
fi
`, shellQuote(ref), shellQuote(platform), shellQuote(local), shellQuote(local))
	output, err := c.runCapture(script)
	if err != nil {
		return false, fmt.Errorf("check published image %s: %w", ref, err)
	}
	return strings.Contains(output, "DANTE_IMAGE_CACHED=1"), nil
}
