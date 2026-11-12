// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path"
	"runtime"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

const DefaultBMCSourceRepository = "https://github.com/dsx-ai-factory/infra-controller.git"
const DefaultBMCSourceRevision = "25655bd505236315190b5019dae3f826048e2042"

func bmcSourceCacheConfig(config cachetypes.Config, repository, revision string) (cachetypes.Config, error) {
	if !config.Enabled() || config.Tag != "" || config.Images["nico-vm-bmc-mock"].Tag != "" {
		return config, nil
	}
	if repository == "" {
		repository = DefaultBMCSourceRepository
	}
	if revision == "" {
		revision = DefaultBMCSourceRevision
	}
	digest, err := BMCBuildInputDigest(repository, revision)
	if err != nil {
		return config, err
	}
	shortRevision := revision
	if len(shortRevision) > 12 {
		shortRevision = shortRevision[:12]
	}
	return config.WithDefaults(cachetypes.Config{Images: map[string]cachetypes.Reference{
		"nico-vm-bmc-mock": {Tag: shortRevision + "-inputs" + digest},
	}}), nil
}

// BuildSupportImagesRequest builds container dependencies without starting VMs.
// PXE outputs require a previously generated DPU disk and a boot artifact base.
type BuildSupportImagesRequest struct {
	SinglePlatform       bool
	Architecture         string
	WorkingDirectory     string
	InfraControllerPath  string
	BMCSourcePath        string
	BMCSourceRepository  string
	BMCSourceRevision    string
	Registry             string
	Tag                  string
	HardwareShimBinary   string
	PXEArtifactBaseImage string
	DPUImagePath         string
	IncludePXE           bool
	ImageRegistry        cachetypes.Config
}

// SupportImageInventory includes source dependencies and exported ARM64 binaries.
func SupportImageInventory(req BuildSupportImagesRequest) ([]cachetypes.ImageSpec, error) {
	return supportImageInventory(req, false)
}

func supportImageRepositoryName(key string) string {
	switch key {
	case "nico-vm-arm64-builder":
		return "build-artifacts-container-cross-aarch64"
	case "nico-vm-arm64-binaries":
		return "arm64-binaries"
	case "nico-vm-hbn-shim":
		return "doca_hbn"
	case "nico-vm-router", "nico-vm-socks", "nico-vm-pxe-builder", "nico-vm-pxe-artifacts":
		return strings.Replace(key, "nico-vm-", "nico-local-", 1)
	default:
		return strings.TrimPrefix(key, "nico-vm-")
	}
}

func supportImageInventory(req BuildSupportImagesRequest, resolveGeneratedBase bool) ([]cachetypes.ImageSpec, error) {
	var err error
	req.ImageRegistry, err = bmcSourceCacheConfig(req.ImageRegistry, req.BMCSourceRepository, req.BMCSourceRevision)
	if err != nil {
		return nil, err
	}
	names := []string{"nico-vm-arm64-builder", "nico-vm-arm64-binaries", "nico-vm-bmc-mock", "nico-vm-forge-dpu-agent", "nico-vm-forge-dhcp-server", "nico-vm-otelcol-contrib", "nico-vm-hbn-shim", "nico-vm-router", "nico-vm-socks", "nico-vm-pxe-builder"}
	if req.IncludePXE {
		names = append(names, "nico-vm-pxe-artifacts")
	}
	architecture := req.Architecture
	if architecture == "" {
		architecture = runtime.GOARCH
	}
	var out []cachetypes.ImageSpec
	tag := req.Tag
	if tag == "" {
		tag = "0.0.1"
	}
	for _, key := range names {
		if req.SinglePlatform && architecture != "arm64" && key == "nico-vm-arm64-binaries" {
			continue
		}
		platform := "linux/arm64"
		if key == "nico-vm-bmc-mock" {
			platform = "linux/amd64"
		}
		if key == "nico-vm-arm64-builder" || strings.HasPrefix(key, "nico-vm-pxe-") {
			platform = ""
			if req.Architecture != "" {
				platform = "linux/" + req.Architecture
			}
		}
		if req.SinglePlatform && key != "nico-vm-arm64-binaries" {
			platform = "linux/" + architecture
		}
		spec := cachetypes.ImageSpec{Key: key, Name: key, Path: supportImageRepositoryName(key), Tag: tag, Platform: platform}
		if key == "nico-vm-pxe-builder" {
			architecture := strings.TrimPrefix(req.Architecture, "linux/")
			if architecture == "" {
				architecture = runtime.GOARCH
			}
			// Preserve the source recipe's architecture-specific Debian tag;
			// DPF uses the same image name with an Ubuntu recipe and tag.
			spec.Tag = "nico-local-" + architecture + "-trixie-v1"
		}
		if key == "nico-vm-bmc-mock" && req.Tag == "" {
			spec.Tag = DefaultBMCSourceRevision[:12]
		}
		if req.ImageRegistry.Enabled() {
			ref, err := req.ImageRegistry.Resolve(key, spec.Path, spec.Tag)
			if err != nil {
				return nil, err
			}
			spec.Reference = ref
		}
		if key == "nico-vm-pxe-artifacts" {
			spec.InputDerived = true
			if !resolveGeneratedBase {
				spec.Reference = ""
			}
		}
		out = append(out, spec)
	}
	return out, nil
}

func renderImageCacheScript(config cachetypes.Config, tag string) (string, error) {
	return renderSupportImageCacheScript(BuildSupportImagesRequest{ImageRegistry: config, Tag: tag, IncludePXE: true})
}

func renderSupportImageCacheScript(req BuildSupportImagesRequest) (string, error) {
	config := req.ImageRegistry
	if !config.Enabled() {
		return "", nil
	}
	inventory, err := supportImageInventory(req, true)
	if err != nil {
		return "", err
	}
	var s strings.Builder
	s.WriteString(imagecache.ShellHelpers())
	s.WriteString("\ndante_vm_cache_reference() {\ncase \"$1\" in\n")
	for _, spec := range inventory {
		if spec.Key == "nico-vm-pxe-builder" {
			s.WriteString("nico-vm-pxe-builder) case \"$(uname -m)\" in\n")
			for _, arch := range []string{"arm64", "amd64"} {
				ref, err := config.Resolve(spec.Key, spec.Path, "nico-local-"+arch+"-trixie-v1")
				if err != nil {
					return "", err
				}
				pattern := "aarch64|arm64"
				if arch == "amd64" {
					pattern = "x86_64|amd64"
				}
				fmt.Fprintf(&s, "%s) printf '%%s\\n' %s ;;\n", pattern, shellQuote(ref))
			}
			s.WriteString("*) echo 'unsupported NICo VM PXE builder architecture' >&2; return 1 ;;\nesac ;;\n")
			continue
		}
		fmt.Fprintf(&s, "%s) printf '%%s\\n' %s ;;\n", shellQuote(spec.Key), shellQuote(spec.Reference))
	}
	s.WriteString("*) echo 'unrecognized NICo VM cache image' >&2; return 1 ;;\nesac\n}\ndante_vm_cache_platform() {\ncase \"$1\" in\n")
	for _, spec := range inventory {
		fmt.Fprintf(&s, "%s) printf '%%s\\n' %s ;;\n", shellQuote(spec.Key), shellQuote(spec.Platform))
	}
	s.WriteString(`*) echo 'unrecognized NICo VM cache image' >&2; return 1 ;;
esac
}
dante_vm_cache_pull() {
 local ref status
 ref=$(dante_vm_cache_reference "$1") || return 1
 if [ "$1" = nico-vm-pxe-artifacts ]; then ref="${ref}-inputs${DANTE_NICO_PXE_CACHE_SUFFIX:?PXE input digest required}"; fi
 if dante_pull_cached_image "$ref" "$2" "$3"; then
  if [ "${4:-false}" = true ]; then docker push "$3" || return 1; fi
  printf 'DANTE_NICO_VM_IMAGE=%s\n' "$ref"
  return 0
 else
  status=$?
  return "$status"
 fi
}
dante_vm_cache_publish() {
 local ref platform
 ref=$(dante_vm_cache_reference "$1") || return 1
 if [ "$1" = nico-vm-pxe-artifacts ]; then ref="${ref}-inputs${DANTE_NICO_PXE_CACHE_SUFFIX:?PXE input digest required}"; fi
 if [ "${3:-false}" = true ]; then
  platform=$(dante_vm_cache_platform "$1") || return 1
  if [ -n "$platform" ]; then
   docker pull --platform "$platform" "$2" || return 1
  else
   docker pull "$2" || return 1
  fi
 fi
 dante_publish_cached_image "$2" "$ref" || return 1
 printf 'DANTE_NICO_VM_IMAGE=%s\n' "$ref"
}
`)
	return s.String(), nil
}

func (c Client) stageImageCache(assets string, config cachetypes.Config, tag string) (string, error) {
	return c.stageSupportImageCache(assets, BuildSupportImagesRequest{ImageRegistry: config, Tag: tag, IncludePXE: true})
}

func (c Client) stageSupportImageCache(assets string, req BuildSupportImagesRequest) (string, error) {
	script, err := renderSupportImageCacheScript(req)
	if err != nil || script == "" {
		return "", err
	}
	sum := sha256.Sum256([]byte(script))
	target := path.Join(assets, fmt.Sprintf("image-cache-%x.sh", sum[:12]))
	_, err = c.run(fmt.Sprintf("printf '%%s' %s | base64 -d > %s\n", shellQuote(base64.StdEncoding.EncodeToString([]byte(script))), shellQuote(target)))
	return target, err
}

// BuildSupportImages stages the same scripts used by Deploy, but runs only their
// container build operations. It neither installs runtime services nor boots VMs.
func (c Client) BuildSupportImages(req BuildSupportImagesRequest) ([]string, error) {
	working, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return nil, err
	}
	if req.InfraControllerPath == "" || req.Registry == "" || req.HardwareShimBinary == "" {
		return nil, fmt.Errorf("VM support builds require infra_controller_path, registry and a hardware_shim_binary matching the service architecture")
	}
	if req.IncludePXE && (req.DPUImagePath == "" || req.PXEArtifactBaseImage == "") {
		return nil, fmt.Errorf("PXE container publication requires dpu_image_path (generated qcow2) and pxe_artifact_base_image")
	}
	if req.Tag == "" {
		req.Tag = "0.0.1"
	}
	if req.BMCSourceRevision == "" {
		req.BMCSourceRevision = DefaultBMCSourceRevision
	}
	req.ImageRegistry, err = bmcSourceCacheConfig(req.ImageRegistry, req.BMCSourceRepository, req.BMCSourceRevision)
	if err != nil {
		return nil, err
	}
	if err := c.authenticateImageRegistry(req.ImageRegistry); err != nil {
		return nil, err
	}
	assets, err := c.stageAssets(working)
	if err != nil {
		return nil, err
	}
	cacheScript, err := c.stageSupportImageCache(assets, req)
	if err != nil {
		return nil, err
	}
	env := map[string]string{
		"DANTE_NICO_IMAGE_CACHE_SCRIPT":       cacheScript,
		"NICO_VM_ASSET_SHA256":                path.Base(assets),
		"NICO_HARDWARE_SHIM_BINARY":           req.HardwareShimBinary,
		"NICO_LOCAL_REGISTRY":                 req.Registry,
		"NICO_LOCAL_BMC_TAG":                  req.Tag,
		"NICO_LOCAL_DPU_AGENT_BUILD_IMAGE":    req.Registry + "/forge-dpu-agent:" + req.Tag,
		"NICO_LOCAL_DHCP_SERVER_BUILD_IMAGE":  req.Registry + "/forge-dhcp-server:" + req.Tag,
		"NICO_LOCAL_ROUTER_BUILD_IMAGE":       req.Registry + "/nico-local-router:" + req.Tag,
		"NICO_LOCAL_SOCKS_BUILD_IMAGE":        req.Registry + "/nico-local-socks:" + req.Tag,
		"NICO_LOCAL_DPU_OS_PATH":              req.DPUImagePath,
		"NICO_LOCAL_PXE_ARTIFACT_BASE_IMAGE":  req.PXEArtifactBaseImage,
		"NICO_LOCAL_PXE_ARTIFACT_BUILD_IMAGE": req.Registry + "/nico-local-pxe-artifacts:" + req.Tag,
	}
	if req.SinglePlatform {
		architecture := req.Architecture
		if architecture == "" {
			architecture = runtime.GOARCH
		}
		if architecture != "arm64" && architecture != "amd64" {
			return nil, fmt.Errorf("unsupported VM support architecture %q", architecture)
		}
		env["NICO_SERVICE_ARCH"] = architecture
		env["NICO_BMC_PLATFORM"] = "linux/" + architecture
		env["NICO_SUPPORT_IMAGES_ONLY"] = "true"
	}
	for name, value := range supportBMCSourceEnv(req) {
		env[name] = value
	}
	example := path.Join(assets, "examples/nico-local")
	script := fmt.Sprintf("test -x %s\n", shellQuote(req.HardwareShimBinary))
	if req.IncludePXE {
		script += fmt.Sprintf("test -s %s\n", shellQuote(req.DPUImagePath))
	}
	script += shellQuote(path.Join(example, "build-bmc-mock.sh")) + "\n"
	for _, name := range []string{"build-arm64-nico.sh", "build-dpu-runtime.sh", "build-dpu-agent.sh", "build-dhcp-server.sh"} {
		script += fmt.Sprintf("%s %s\n", shellQuote(path.Join(example, name)), shellQuote(req.InfraControllerPath))
	}
	for _, name := range []string{"build-router.sh", "build-socks.sh", "build-pxe-builder.sh"} {
		script += shellQuote(path.Join(example, name)) + "\n"
	}
	if req.IncludePXE {
		script += shellQuote(path.Join(example, "build-pxe-artifacts.sh")) + " " + shellQuote(req.InfraControllerPath) + "\n"
	}
	output, err := c.runWithEnv(script, env)
	if err != nil {
		return nil, err
	}
	return supportImageReferences(req, output, danteexec.DefaultExecMode == "dry-run")
}

// supportBMCSourceEnv selects the BMC source as Deploy does. The pinned BMC
// revision follows a newer upstream API than some production NICo pins, so the
// NICo checkout is never the BMC source: build-bmc-mock.sh fetches the
// configured repository and revision on a cache miss. An explicit BMC checkout
// goes in NICO_BMC_SOURCE_PATH, which also bypasses the published cache.
func supportBMCSourceEnv(req BuildSupportImagesRequest) map[string]string {
	env := map[string]string{
		"NICO_BMC_SOURCE_PATH":       req.BMCSourcePath,
		"NICO_BMC_SOURCE_REPOSITORY": "",
		"NICO_BMC_SOURCE_REVISION":   req.BMCSourceRevision,
	}
	if req.BMCSourcePath == "" {
		env["NICO_BMC_SOURCE_REPOSITORY"] = req.BMCSourceRepository
	}
	return env
}

func supportImageReferences(req BuildSupportImagesRequest, output string, dryRun bool) ([]string, error) {
	inventory, err := SupportImageInventory(req)
	if err != nil {
		return nil, err
	}
	var refs []string
	published := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		if ref, ok := strings.CutPrefix(line, "DANTE_NICO_VM_IMAGE="); ok && !published[ref] {
			refs = append(refs, ref)
			published[ref] = true
		}
	}
	if req.ImageRegistry.Enabled() && !dryRun {
		for _, spec := range inventory {
			expected := spec.Reference
			if spec.InputDerived {
				base, resolveErr := req.ImageRegistry.Resolve(spec.Key, spec.Path, spec.Tag)
				if resolveErr != nil {
					return nil, resolveErr
				}
				found := false
				for ref := range published {
					if strings.HasPrefix(ref, base+"-inputs") {
						found = true
						break
					}
				}
				if !found {
					return refs, fmt.Errorf("VM support build did not publish generated image %s", spec.Key)
				}
			} else if !published[expected] {
				return refs, fmt.Errorf("VM support build did not publish %s", expected)
			}
		}
		return refs, nil
	}
	for _, spec := range inventory {
		if spec.Reference != "" {
			refs = append(refs, spec.Reference)
		}
	}
	return refs, nil
}

// NewLocalClient runs build-only container operations directly on the builder.
func NewLocalClient() Client { return Client{local: true} }

func localScript(script string, env map[string]string) (string, error) {
	command := danteexec.Command("bash", "-c", remoteShellPrefix()+script)
	if len(env) > 0 && danteexec.DefaultExecMode != "dry-run" {
		command.Env = os.Environ()
		for key, value := range env {
			command.Env = append(command.Env, key+"="+value)
		}
	}
	var output bytes.Buffer
	combined := io.MultiWriter(&output, os.Stdout)
	command.Stdout = combined
	command.Stderr = combined
	err := command.Run()
	return output.String(), err
}
