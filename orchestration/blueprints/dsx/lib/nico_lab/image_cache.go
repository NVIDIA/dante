// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dpf"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

// ImageSpec retains the shared inventory type for existing callers.
type ImageSpec = cachetypes.ImageSpec

// imageRepositoryName preserves the image name from the source recipe rather
// than using the cache's task-specific lookup key as a repository name.
func imageRepositoryName(name string) string {
	switch name {
	case "nico-pxe-builder":
		return "carbide-pxe-builder"
	case "nico-dpf-arm64-builder", "nico-bfb-arm64-builder":
		return "build-artifacts-container-cross-aarch64"
	case "nico-bfb-builder":
		return "bfb-builder"
	case "nico-dpf-build-artifacts":
		return "build-artifacts"
	default:
		return name
	}
}

// RequiredImages enumerates the runtime containers produced by BuildImages.
func RequiredImages(req BuildImagesRequest) []string {
	images := []string{"nico", "nico-rest-api", "nico-rest-workflow", "nico-rest-site-manager", "nico-rest-site-agent", "nico-rest-db", "nico-rest-cert-manager", "nico-flow", "nico-psm", "nico-nsm", "nico-mcp"}
	if req.Target == "images-all" {
		images = append(images, "machine-validation", "boot-artifacts-x86_64")
		if !req.DPFEnabled {
			images = append(images, "boot-artifacts-aarch64")
		}
	}
	if req.Target == "images-arm64" {
		images = append(images, "machine-validation")
		if !req.DPFEnabled {
			images = append(images, "boot-artifacts-aarch64")
		}
	}
	if req.DPFEnabled {
		images = append(images, dpfServiceImages...)
	}
	return images
}

// ImageInventory also includes the DPF binary artifact used to restore the Scout
// executable required by modeled hardware when every service image is cached.
func ImageInventory(req BuildImagesRequest) ([]ImageSpec, error) {
	if err := validateBFBKernelVersion(req); err != nil {
		return nil, err
	}
	architecture := req.Architecture
	if architecture == "" {
		architecture = runtime.GOARCH
	}
	if req.Target == "images-arm64" {
		architecture = "arm64"
	}
	names := RequiredImages(req)
	if req.Target == "images-all" {
		names = append(names, "nico-pxe-builder", "machine-validation-runner")
		if !req.DPFEnabled {
			names = append(names, "nico-bfb-builder", "nico-bfb-arm64-builder")
		}
	}
	if req.DPFEnabled {
		if !req.SinglePlatform || architecture == "arm64" {
			names = append(names, "nico-dpf-build-artifacts")
		}
		names = append(names, "nico-dpf-arm64-builder")
	}
	var out []ImageSpec
	for _, name := range names {
		key := name
		platform := ""
		for _, service := range dpfServiceImages {
			if name == service {
				key = "nico-dpf-" + name
				platform = "linux/arm64"
			}
		}
		if name == "nico-dpf-build-artifacts" || req.Target == "images-arm64" {
			platform = "linux/arm64"
		}
		if name == "machine-validation-runner" {
			platform = "linux/amd64"
		}
		if name == "nico-pxe-builder" || name == "nico-dpf-arm64-builder" || name == "nico-bfb-builder" || name == "nico-bfb-arm64-builder" {
			platform = "linux/" + architecture
		}
		if req.SinglePlatform && name != "nico-dpf-build-artifacts" {
			platform = "linux/" + architecture
		}
		spec := ImageSpec{Key: key, Name: name, Path: imageRepositoryName(name), Tag: req.Tag, Platform: platform}
		if name == "boot-artifacts-aarch64" && req.BFBKernelVersion != "" {
			if spec.Tag == "" {
				spec.Tag = "0.0.1"
			}
			spec.Tag += "-kernel-" + req.BFBKernelVersion
			spec.LocalTag = req.Tag
		}
		if req.ImageRegistry.Enabled() {
			ref, err := req.ImageRegistry.Resolve(key, spec.Path, spec.Tag)
			if err != nil {
				return nil, err
			}
			if isAdaptedDPFService(name) || (req.SinglePlatform && architecture == "amd64" && isDPFService(name)) {
				recipe := dpfServicesDockerfile
				if req.SinglePlatform && architecture == "amd64" {
					recipe = dpf.NativeServicesRecipe()
				}
				identity, err := dpfServiceIdentity(req, name, platform, recipe)
				if err != nil {
					return nil, err
				}
				separator := strings.LastIndex(ref, ":")
				baseTag := ref[separator+1:]
				if len(baseTag) > 52 {
					baseTag = baseTag[:52]
				}
				spec.Tag = baseTag + "-dpf-" + identity
				spec.LocalTag = req.Tag
				ref = ref[:separator+1] + spec.Tag
			}
			spec.Reference = ref
		}
		out = append(out, spec)
	}
	for _, spec := range baseImageInventory(req) {
		if req.ImageRegistry.Enabled() {
			ref, err := resolveBaseImageReference(req, spec)
			if err != nil {
				return nil, err
			}
			spec.Reference = ref
		}
		out = append(out, spec)
	}
	return out, nil
}

func resolveBaseImageReference(req BuildImagesRequest, spec ImageSpec) (string, error) {
	config := req.ImageRegistry
	if config.Tag != "" {
		// Architecture is part of the upstream tag, not its repository name.
		// Keep common tag overrides from collapsing two distinct base images.
		config.Tag += "-" + strings.TrimPrefix(spec.Platform, "linux/")
	}
	return config.Resolve(spec.Key, spec.Path, spec.Tag)
}

func baseImageInventory(req BuildImagesRequest) []ImageSpec {
	architecture := req.Architecture
	if architecture == "" {
		architecture = runtime.GOARCH
	}
	if req.Target == "images-arm64" {
		architecture = "arm64"
	}
	arches := []string{architecture}
	if req.Target == "images-all" && !req.SinglePlatform {
		arches = []string{"amd64", "arm64"}
	}
	var out []ImageSpec
	for _, arch := range arches {
		for _, name := range []string{"nico-buildcontainer", "nico-runtime-container"} {
			key := name + "-" + arch
			out = append(out, ImageSpec{Key: key, Name: name, Path: name, Tag: req.Tag + "-" + arch, LocalTag: req.Tag + "-" + arch, Platform: "linux/" + arch})
		}
	}
	return out
}

func localImageReference(req BuildImagesRequest, spec ImageSpec) string {
	tag := req.Tag
	if spec.LocalTag != "" {
		tag = spec.LocalTag
	}
	return req.Registry + "/" + spec.Name + ":" + tag
}

func requiredImagePlatforms(req BuildImagesRequest, spec ImageSpec) []string {
	if spec.Platform != "" {
		return []string{spec.Platform}
	}
	if req.Target == "images-all" {
		return []string{"linux/amd64", "linux/arm64"}
	}
	return []string{"linux/" + req.Architecture}
}

var fullCommitTag = regexp.MustCompile(`^[0-9a-f]{40}$`)

// This prefix runs inside the build timeout. Only a complete native inventory
// exits early. A confirmed miss falls through to the existing grouped build.
func retainedNativeImageProbe(req BuildImagesRequest) string {
	var refs []string
	for _, name := range RequiredImages(req) {
		refs = append(refs, req.Registry+"/"+name+":"+req.Tag)
	}
	for _, base := range baseImageInventory(req) {
		refs = append(refs, localImageReference(req, base))
	}
	return fmt.Sprintf(`set -euo pipefail
expected_arch=%s
complete=true
probe_error=$(mktemp)
trap 'rm -f -- "$probe_error"' EXIT
for ref in %s; do
  if observed=$(skopeo --command-timeout=30s inspect --retry-times 2 --tls-verify=%t --no-tags --override-os linux --override-arch "$expected_arch" --format '{{.Os}}/{{.Architecture}} {{.Digest}}' "docker://$ref" 2>"$probe_error"); then
    if [[ ! "$observed" =~ ^([a-z0-9_]+/[a-z0-9_]+)[[:space:]]sha256:[0-9a-f]{64}$ ]]; then
      printf 'Invalid registry inspection result for %%s: %%s\n' "$ref" "$observed" >&2
      exit 1
    fi
    if [[ "${BASH_REMATCH[1]}" == "linux/$expected_arch" ]]; then
      continue
    fi
  else
    diagnostic=$(cat "$probe_error")
    case "$diagnostic" in
      *": manifest unknown"*|*": name unknown"*|*"no image found in image index for architecture"*|*"no image found in manifest list for architecture"*) ;;
      *) printf 'Cannot inspect retained NICo image %%s: %%s\n' "$ref" "$diagnostic" >&2; exit 1 ;;
    esac
  fi
  printf 'Building NICo images: %%s is unavailable for linux/%%s.\n' "$ref" "$expected_arch"
  complete=false
  break
done
if "$complete"; then
  echo 'Reusing verified native NICo images in the deployment registry'
  exit 0
fi
rm -f -- "$probe_error"
trap - EXIT
`, shellQuote(req.Architecture), shellJoin(refs), !req.RegistryInsecure)
}

// renderCachedBuild preserves cached selections even when an upstream Make
// target groups several outputs. Only missing registry references are published.
func renderCachedBuild(req BuildImagesRequest, architecture, build string) (string, error) {
	if !req.ImageRegistry.Enabled() {
		return build, nil
	}
	req.Architecture = architecture
	inventory, err := ImageInventory(req)
	if err != nil {
		return "", err
	}
	var s strings.Builder
	s.WriteString("set -euo pipefail\n")
	if req.DPFEnabled {
		revision, err := dpfServiceRevision(req)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&s, "[ \"$(git -C %s rev-parse HEAD)\" = %s ] || { echo 'NICo checkout does not match the DPF service source identity' >&2; exit 1; }\n", shellQuote(cleanRemotePath(req.SourcePath)), shellQuote(revision))
		fmt.Fprintf(&s, "(\nsource_path=%s\ncreated=false\n%s\n)\n", shellQuote(cleanRemotePath(req.SourcePath)), validateSourceCheckoutScript)
	}
	s.WriteString(imagecache.ShellHelpers())
	s.WriteString(renderRegistryCopyHelpers(req.RegistryInsecure))
	s.WriteString("\ndante_nico_missing=''\ndante_nico_cached=''\n")
	artifactReference := ""
	if req.DPFEnabled {
		s.WriteString("dante_nico_artifact_cached=false\n")
	}
	for index, spec := range inventory {
		fmt.Fprintf(&s, "if dante_registry_image_exists %s; then\n", shellQuote(spec.Reference))
		for _, platform := range requiredImagePlatforms(req, spec) {
			fmt.Fprintf(&s, "  dante_nico_require_platform %s %s || exit 1\n", shellQuote(spec.Reference), shellQuote(platform))
		}
		if spec.Key == "nico-dpf-build-artifacts" {
			artifactReference = spec.Reference
			s.WriteString("  dante_nico_artifact_cached=true\n")
		}
		fmt.Fprintf(&s, "  dante_nico_cached+=\"%d \"\nelse\n  cache_status=$?\n  [ \"${cache_status}\" -eq 3 ] || exit \"${cache_status}\"\n  dante_nico_missing+=\"%d \"\nfi\n", index, index)
	}
	s.WriteString("if [ -n \"${dante_nico_missing}\" ]; then\n")
	s.WriteString(build)
	if req.Target == "images-all" {
		local := req.Registry + "/machine-validation-runner:" + req.Tag
		fmt.Fprintf(&s, "docker tag %s %s\n", shellQuote("machine-validation-runner:"+req.Tag), shellQuote(local))
		s.WriteString(renderStagingImagePush(req, local))
	}
	if req.DPFEnabled {
		s.WriteString(renderDPFBinaryArtifact(req))
	}
	// The grouped build may replace an image in the local registry. Reinstate
	// cached images before consumers see the build result.
	s.WriteString("\nfi\nfor cache_index in ${dante_nico_cached}; do\ncase \"${cache_index}\" in\n")
	for index, spec := range inventory {
		local := localImageReference(req, spec)
		fmt.Fprintf(&s, "%d) dante_nico_copy_from_cache %s %s ;;\n", index, shellQuote(spec.Reference), shellQuote(local))
	}
	s.WriteString("esac\ndone\nfor cache_index in ${dante_nico_missing}; do\ncase \"${cache_index}\" in\n")
	for index, spec := range inventory {
		local := localImageReference(req, spec)
		fmt.Fprintf(&s, "%d) dante_nico_publish_cache %s %s ;;\n", index, shellQuote(local), shellQuote(spec.Reference))
	}
	s.WriteString("esac\ndone\n")
	if req.DPFEnabled && artifactReference != "" {
		local := req.Registry + "/nico-dpf-build-artifacts:" + req.Tag
		// Skopeo already mirrored the artifact for registry consumers. Extraction
		// must not make Docker pull that potentially HTTP-only staging endpoint.
		// A grouped source build can also replace the local tag of a cache hit,
		// so retain the original selected cache image when restoring binaries.
		fmt.Fprintf(&s, `(
dante_artifact_container=''
trap 'if [ -n "${dante_artifact_container}" ]; then docker rm -f "${dante_artifact_container}" >/dev/null 2>&1 || true; fi' EXIT
if [ "${dante_nico_artifact_cached}" = true ]; then
  dante_artifact_image=%s
  dante_pull_cached_image "${dante_artifact_image}" linux/arm64
else
  dante_artifact_image=%s
  dante_detect_platform_inspect
  if [ "${_dante_platform_inspect_supported}" = true ]; then
    dante_artifact_platform=$(docker image inspect --platform linux/arm64 --format '{{.Os}}/{{.Architecture}}' "${dante_artifact_image}")
  else
    dante_artifact_platform=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${dante_artifact_image}")
  fi
  if [ "${dante_artifact_platform}" != linux/arm64 ]; then
    printf 'Built DPF artifact has platform %%s; required linux/arm64\n' "${dante_artifact_platform}" >&2
    exit 1
  fi
fi
dante_artifact_container=$(docker create --pull=never --platform linux/arm64 "${dante_artifact_image}" /bin/true)
mkdir -p %s
docker cp "${dante_artifact_container}:/release/." %s
docker rm "${dante_artifact_container}" >/dev/null
dante_artifact_container=''
)
`, shellQuote(artifactReference), shellQuote(local), shellQuote(req.SourcePath+"/target-arm64-local/aarch64-unknown-linux-gnu/release"), shellQuote(req.SourcePath+"/target-arm64-local/aarch64-unknown-linux-gnu/release"))
	}
	if req.DPFEnabled {
		fmt.Fprintf(&s, "if [ -z \"${dante_nico_missing}\" ]; then\nroot=%s\ndpf_work=$(mktemp -d)\ntrap 'rm -rf -- \"${dpf_work}\"' EXIT\n%s\nfi\n", shellQuote(req.SourcePath), renderDPFChartCommands(req))
	}
	return s.String(), nil
}

func renderDPFBinaryArtifact(req BuildImagesRequest) string {
	compiler := req.Registry + "/nico-dpf-arm64-builder:" + req.Tag
	if req.SinglePlatform && req.Architecture == "amd64" {
		return fmt.Sprintf("docker tag %s %s\n%s", shellQuote(req.BuilderName+"-dpf-cross:"+req.Tag), shellQuote(compiler), renderStagingImagePush(req, compiler))
	}
	artifact := req.Registry + "/nico-dpf-build-artifacts:" + req.Tag
	return fmt.Sprintf(`
docker tag %s %s
%s(
dante_artifact_dir=$(mktemp -d)
trap 'rm -rf -- "${dante_artifact_dir}"' EXIT
for binary in forge-scout forge-dpu-agent forge-dhcp-server carbide-fmds; do
 install -m 0755 %s/"${binary}" "${dante_artifact_dir}/${binary}"
done
printf 'FROM scratch\nCOPY . /release/\n' | docker build --platform linux/arm64 --tag %s --file - "${dante_artifact_dir}"
%s)
`, shellQuote(req.BuilderName+"-dpf-cross:"+req.Tag), shellQuote(compiler), renderStagingImagePush(req, compiler), shellQuote(req.SourcePath+"/target-arm64-local/aarch64-unknown-linux-gnu/release"), shellQuote(artifact), renderStagingImagePush(req, artifact))
}

// Only the explicitly configured staging namespace uses anonymous HTTP.
// Secure registries and images outside that namespace keep Docker's normal
// authentication and TLS behavior, including cache references on NVCR.
func renderStagingImagePush(req BuildImagesRequest, image string) string {
	registry := strings.TrimSuffix(req.Registry, "/")
	if req.RegistryInsecure && registry != "" && strings.HasPrefix(image, registry+"/") {
		return "skopeo copy --dest-no-creds --dest-tls-verify=false " + shellQuote("docker-daemon:"+image) + " " + shellQuote("docker://"+image) + "\n"
	}
	return "docker push " + shellQuote(image) + "\n"
}

func renderRegistryCopyHelpers(insecure bool) string {
	sourceTLS, destTLS := "", ""
	if insecure {
		sourceTLS = " --src-tls-verify=false"
		destTLS = " --dest-tls-verify=false"
	}
	return fmt.Sprintf(`
command -v skopeo >/dev/null || { echo 'NICo image cache requires skopeo to preserve every image platform' >&2; exit 1; }
dante_nico_require_platform() {
 local image="$1" expected="$2" actual
 actual=$(skopeo inspect --authfile "${DOCKER_CONFIG:-$HOME/.docker}/config.json" \
   --override-os "${expected%%/*}" --override-arch "${expected#*/}" \
   --format '{{.Os}}/{{.Architecture}}' "docker://$image") || return 1
 if [ "$actual" != "$expected" ]; then
   printf 'Cached image %%s has platform %%s; expected %%s. Select a separate repository or per-image path for this architecture.\n' "$image" "$actual" "$expected" >&2
   return 1
 fi
}
dante_nico_copy_from_cache() {
 skopeo copy --all --authfile "${DOCKER_CONFIG:-$HOME/.docker}/config.json"%s "docker://$1" "docker://$2"
}
dante_nico_publish_cache() {
 local status
 if dante_registry_image_exists "$2"; then
   return 0
 else
   status=$?
   [ "$status" -eq 3 ] || return "$status"
 fi
 skopeo copy --all --authfile "${DOCKER_CONFIG:-$HOME/.docker}/config.json"%s "docker://$1" "docker://$2"
}
`, destTLS, sourceTLS)
}

func isAdaptedDPFService(name string) bool { return dpf.IsAdaptedService(name) }
func dpfServiceRevision(req BuildImagesRequest) (string, error) {
	return dpf.ServiceRevision(dpfBuildRequest(req))
}
func dpfServiceIdentity(req BuildImagesRequest, name, platform, dockerfile string) (string, error) {
	return dpf.ServiceIdentity(dpfBuildRequest(req), name, platform, dockerfile)
}

func isDPFService(name string) bool {
	for _, service := range dpfServiceImages {
		if name == service {
			return true
		}
	}
	return false
}
