// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico_lab provides dry-run-aware NICo lab operations that execute on
// an SSH-reachable Linux host while DANTE itself remains on the operator host.
package nico_lab

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/chartcache"
	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/management"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"gopkg.in/yaml.v3"
)

type Client struct {
	clusterEnvironment string
	sshClient          dante_ssh.Client
	local              bool
}

// ensureBuildToolsScript installs the NICo build host tools DANTE knows how
// to provision when they are missing. It only covers the toolchain actually
// required by checkout-nico-source/build-nico-images: apt packages for
// git/make/docker, and upstream install scripts for helm/helmfile, since none
// of those ship a recent enough version (or any version) in every base image
// DANTE targets. docker buildx ships as a separate CLI plugin, not a binary
// `command -v` can see, so it is reconciled unconditionally whenever docker
// is present rather than being added to the command list.
const ensureBuildToolsScript = `for candidate_command in %s; do
  command -v "${candidate_command}" >/dev/null 2>&1 && continue
  case "${candidate_command}" in
    git|make|skopeo|python3)
      sudo apt-get update -qq
      sudo apt-get install -y -qq "${candidate_command}"
      ;;
    docker)
      sudo apt-get update -qq
      sudo apt-get install -y -qq docker.io
      sudo systemctl enable --now docker
      sudo usermod -aG docker "$(id -un)"
      ;;
    helm)
      curl -fsSL https://raw.githubusercontent.com/helm/helm/main/scripts/get-helm-3 | sudo bash
      ;;
    helmfile)
      helmfile_arch="$(uname -m)"
      case "${helmfile_arch}" in aarch64) helmfile_arch=arm64 ;; x86_64) helmfile_arch=amd64 ;; esac
      helmfile_version="$(curl -fsSL https://api.github.com/repos/helmfile/helmfile/releases/latest | grep -m1 '"tag_name"' | sed -E 's/.*"v([^"]+)".*/\1/')"
      curl -fsSL -o /tmp/helmfile.tar.gz "https://github.com/helmfile/helmfile/releases/download/v${helmfile_version}/helmfile_${helmfile_version}_linux_${helmfile_arch}.tar.gz"
      sudo tar -xzf /tmp/helmfile.tar.gz -C /usr/local/bin helmfile
      rm -f /tmp/helmfile.tar.gz
      ;;
  esac
done
if command -v docker >/dev/null 2>&1 && ! docker buildx version >/dev/null 2>&1; then
  mkdir -p "${HOME}/.docker/cli-plugins"
  buildx_arch="$(uname -m)"
  case "${buildx_arch}" in aarch64) buildx_arch=arm64 ;; x86_64) buildx_arch=amd64 ;; esac
  buildx_version="$(curl -fsSL https://api.github.com/repos/docker/buildx/releases/latest | grep -m1 '"tag_name"' | sed -E 's/.*"v([^"]+)".*/\1/')"
  curl -fsSL -o "${HOME}/.docker/cli-plugins/docker-buildx" "https://github.com/docker/buildx/releases/download/v${buildx_version}/buildx-v${buildx_version}.linux-${buildx_arch}"
  chmod +x "${HOME}/.docker/cli-plugins/docker-buildx"
fi
`

const reconcileBuildxBuilderScript = buildhost.ReconcileBuilder
const configureBuildkitDNSScript = buildhost.ConfigureDNS
const validateBuildkitDNSScript = buildhost.ValidateDNS

func buildxBuilderSetupScript(reuse bool) string { return buildhost.BuilderSetup(reuse) }

const registryHTTPProbeFunction = `probe_registry_url() {
  registry_url="$1"
  shift
  http_status=
  curl_status=0
  http_status="$(curl --noproxy '*' --silent --show-error --output /dev/null --write-out '%{http_code}' "$@" "${registry_url}")" || curl_status=$?
  if [ "${curl_status}" -ne 0 ]; then
    printf 'NICo registry request failed: url=%s http_status=%s curl_exit=%s\n' \
      "${registry_url}" "${http_status:-unknown}" "${curl_status}" >&2
    return "${curl_status}"
  fi
  case "${http_status}" in
    2??) ;;
    *)
      printf 'NICo registry request failed: url=%s http_status=%s curl_exit=0\n' \
        "${registry_url}" "${http_status:-unknown}" >&2
      return 22
      ;;
  esac
}`

const enableMicrok8sMultusScript = `community_repos="$(sudo_cmd microk8s addons repo list)"
if ! printf '%s\n' "${community_repos}" | awk 'NR > 1 && $1 == "community" { found=1 } END { exit !found }'; then
  sudo_cmd microk8s enable community
fi
sudo_cmd microk8s enable multus
sudo_cmd microk8s kubectl rollout status daemonset/kube-multus-ds -n kube-system --timeout="${wait_timeout_seconds}s"
sudo_cmd timeout --foreground "${wait_timeout_seconds}s" sh -c '
  until [ -s /var/snap/microk8s/current/args/cni-network/00-multus.conf ]; do
    sleep 1
  done
'
printf 'DANTE_NICO_MULTUS_STATUS=Ready\n'`

// raiseCalicoIPAMBlockLimitScript lifts Calico's per-node IPAM block limit on
// the default IPPool. A single-node NICo lab schedules many namespaces
// (DPF, Kamaji, MetalLB, Argo CD, Postgres, external-secrets, ...) on that
// one node, and Calico's default per-node block limit is sized for
// multi-node clusters; on one node it is reached quickly and every
// subsequent pod sandbox fails with "cannot allocate new block due to per
// host block limit" until pods across the whole cluster are stuck pending
// forever. The IPAMConfig CRD may not exist on non-Calico CNIs, so this is
// best-effort and does not fail the stage.
const raiseCalicoIPAMBlockLimitScript = `if sudo_cmd microk8s kubectl get ipamconfigs.crd.projectcalico.org default >/dev/null 2>&1; then
  sudo_cmd microk8s kubectl patch ipamconfigs.crd.projectcalico.org default --type=merge -p '{"spec":{"maxBlocksPerHost":1000}}' >/dev/null
fi`

// loosenCalicoNodeProbesScript raises the calico-node DaemonSet's liveness
// and readiness probe failure thresholds. calico-node's default liveness
// window (6 failures x 10s = 60s) assumes felix finishes reconciling
// workload endpoints well within that window; a single-node NICo lab
// schedules dozens of namespaces (DPF, Kamaji, MetalLB, Argo CD, Postgres,
// external-secrets, NICo itself, ...) on that one node, and felix can take
// longer than 60s to reconcile all of their endpoints, especially right
// after a burst of pod creation. When that happens kubelet kills calico-node
// mid-reconciliation, which then cascades into the exact pod-networking
// failures the IPAM block-limit fix above addresses, so this must run
// alongside it, not instead of it. Best-effort: does not fail the stage if
// the calico-node DaemonSet is absent (non-Calico CNI).
const loosenCalicoNodeProbesScript = `if sudo_cmd microk8s kubectl get daemonset calico-node -n kube-system >/dev/null 2>&1; then
  sudo_cmd microk8s kubectl patch daemonset calico-node -n kube-system --type=json -p '[
    {"op":"replace","path":"/spec/template/spec/containers/0/livenessProbe/failureThreshold","value":30},
    {"op":"replace","path":"/spec/template/spec/containers/0/readinessProbe/failureThreshold","value":15}
  ]' >/dev/null
fi`

// NewClient creates a NICo lab client bound to an existing SSH connection. A
// nil client is valid only in dry-run mode, where the SSH package records the
// remote execution intent without opening a session.
func NewClient(clients ...dante_ssh.Client) Client {
	var client dante_ssh.Client
	if len(clients) > 0 {
		client = clients[0]
	}
	return Client{sshClient: client}
}

// WithKubeconfig selects the managed API tools for operations executed on the SSH host.
func (c Client) WithKubeconfig(path string) Client {
	c.clusterEnvironment = management.Environment(path)
	return c
}

// NewLocalClient executes the same build-only operations on the current Linux builder.
func NewLocalClient() Client { return Client{local: true} }

func (c Client) run(script string) (string, error) {
	if c.local {
		return runLocalScript(script, nil, true)
	}
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return "", err
	}
	output, err := dante_ssh.RunScriptStreaming(c.sshClient, remoteShellPrefix()+c.clusterEnvironment+script)
	return string(output), err
}

func (c Client) runWithEnv(script string, env map[string]string) (string, error) {
	if c.local {
		return runLocalScript(script, env, true)
	}
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return "", err
	}
	output, err := dante_ssh.RunScriptStreamingWithEnv(c.sshClient, remoteShellPrefix()+c.clusterEnvironment+script, env)
	return string(output), err
}

func (c Client) runCapture(script string) (string, error) {
	if c.local {
		return runLocalScript(script, nil, false)
	}
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return "", err
	}
	output, err := dante_ssh.RunScriptCaptureWithEnv(c.sshClient, remoteShellPrefix()+c.clusterEnvironment+script, nil)
	return string(output), err
}

var validateSourceCheckoutScript = strings.NewReplacer(
	"# DANTE_NATIVE_BUILD_OUTPUT_VALIDATION", buildhost.FilterNativeBuildOutputs,
	"# DANTE_BUILD_OUTPUT_VALIDATION", sourceBuildOutputValidationScript(),
).Replace(sourceCheckoutGuardTemplate)

const sourceCheckoutGuardTemplate = `if ! "${created}"; then
  checkout_status="$(git -C "${source_path}" status --porcelain)"
  # Native DPF builds use separate output directories, which older NICo
  # revisions do not ignore. Allow only its untracked directory entry; tracked
  # edits, a file/symlink at that path, and unrelated untracked files still fail.
  # DANTE_NATIVE_BUILD_OUTPUT_VALIDATION
  # prepare-nico-lab-config clones submodules into its own detached worktree,
  # but git's submodule bookkeeping is shared across worktrees of the same
  # repository, which can leave an empty, unpopulated submodule directory
  # stub behind in this checkout too. Allow only those exact untracked
  # directory entries; tracked edits or populated content there still fail.
  checkout_status="$(printf '%s\n' "${checkout_status}" | sed -E '\#^\?\? (helm-prereqs/(doca-platform|nv-rms)|pxe/(ipxe/upstream|mkosi))/$#d')"
  # DANTE_BUILD_OUTPUT_VALIDATION
  if [ -n "${checkout_status}" ]; then
    echo "NICo source checkout has uncommitted changes: ${source_path}" >&2
    exit 1
  fi
fi`

func (c Client) CheckoutSource(req SourceCheckoutRequest) (SourceCheckoutResult, error) {
	repository := strings.TrimSpace(req.Repository)
	revision := strings.TrimSpace(req.Revision)
	sourcePath := cleanRemotePath(req.SourcePath)
	if repository == "" || revision == "" || sourcePath == "" {
		return SourceCheckoutResult{}, fmt.Errorf("NICo repository, revision, and source path are required")
	}
	update := shellBool(req.Update)
	submodules := shellBool(req.IncludeSubmodules)
	script := fmt.Sprintf(`
repository=%s
revision=%s
source_path=%s
created=false
if [ ! -d "${source_path}/.git" ]; then
  mkdir -p "$(dirname "${source_path}")"
  git clone --no-checkout "${repository}" "${source_path}"
  created=true
fi
actual_origin="$(git -C "${source_path}" config --get remote.origin.url)"
normalize_repository() { printf '%%s' "$1" | sed 's/\.git$//'; }
if [ "$(normalize_repository "${actual_origin}")" != "$(normalize_repository "${repository}")" ]; then
  echo "NICo source origin ${actual_origin} does not match configured repository ${repository}" >&2
  exit 1
fi
# Older DANTE image builds wrote this generated BuildKit configuration into the
# checkout. Remove only that DANTE-owned legacy artifact before enforcing the
# clean-checkout invariant.
rm -f "${source_path}/.dante-buildkitd.toml"
%s
if %s; then
  git -C "${source_path}" fetch origin "${revision}"
  checkout_revision=FETCH_HEAD
else
  git -C "${source_path}" rev-parse --verify "${revision}^{commit}" >/dev/null
  checkout_revision="${revision}"
fi
git -C "${source_path}" checkout --detach "${checkout_revision}"
if %s; then
  git -C "${source_path}" submodule update --init --recursive
fi
printf 'DANTE_NICO_REVISION=%%s\n' "$(git -C "${source_path}" rev-parse HEAD)"
`, shellQuote(repository), shellQuote(revision), shellQuote(sourcePath), validateSourceCheckoutScript, update, submodules)
	output, err := c.run(script)
	if err != nil {
		return SourceCheckoutResult{}, fmt.Errorf("checkout NICo source on remote host: %w", err)
	}
	resolvedRevision := revision
	if value := markerValue(output, "DANTE_NICO_REVISION"); value != "" {
		resolvedRevision = value
	}
	return SourceCheckoutResult{Repository: repository, Revision: resolvedRevision, SourcePath: sourcePath}, nil
}

func (c Client) ValidateBuildHost(req BuildHostRequest) (BuildHostResult, error) {
	root := cleanRemotePath(req.SourcePath)
	if root == "" {
		return BuildHostResult{}, fmt.Errorf("NICo source path is required")
	}
	requiredCommands := make([]string, 0, len(req.Commands))
	for _, command := range req.Commands {
		command = strings.TrimSpace(command)
		if command == "" || strings.ContainsAny(command, "/ \t\r\n") {
			return BuildHostResult{}, fmt.Errorf("invalid required NICo build command %q", command)
		}
		requiredCommands = append(requiredCommands, command)
	}
	var commandChecks strings.Builder
	for _, command := range requiredCommands {
		fmt.Fprintf(&commandChecks, "command -v %s >/dev/null || { echo %s >&2; exit 1; }\n",
			shellQuote(command), shellQuote("required NICo build command is unavailable: "+command))
	}
	installBlock := ""
	if req.InstallMissing {
		installBlock = fmt.Sprintf(ensureBuildToolsScript, strings.Join(requiredCommands, " "))
	}
	script := fmt.Sprintf(`
root=%s
os_name="$(uname -s | tr '[:upper:]' '[:lower:]')"
architecture="$(uname -m)"
case "${architecture}" in
  aarch64) architecture=arm64 ;;
  x86_64) architecture=amd64 ;;
esac
if %s && [ "${os_name}" != linux ]; then
  echo "NICo build host must run Linux; found ${os_name}" >&2
  exit 1
fi
for required in Makefile helm/Chart.yaml helm-prereqs/setup.sh; do
  [ -e "${root}/${required}" ] || { echo "NICo checkout is missing ${required} under ${root}" >&2; exit 1; }
done
%s
%s
free_disk_gb="$(df -Pk "${root}" | awk 'NR==2 {print int($4/1024/1024)}')"
if [ "${free_disk_gb}" -lt %d ]; then
  echo "NICo build host has ${free_disk_gb} GB free; at least %d GB is required" >&2
  exit 1
fi
printf 'DANTE_NICO_OS=%%s\n' "${os_name}"
printf 'DANTE_NICO_ARCH=%%s\n' "${architecture}"
printf 'DANTE_NICO_FREE_DISK_GB=%%s\n' "${free_disk_gb}"
`, shellQuote(root), shellBool(req.RequireLinux), installBlock, commandChecks.String(), req.MinimumDiskGB, req.MinimumDiskGB)
	output, err := c.run(script)
	result := BuildHostResult{
		OperatingSystem: markerValue(output, "DANTE_NICO_OS"),
		Architecture:    markerValue(output, "DANTE_NICO_ARCH"),
		Commands:        requiredCommands,
	}
	if value := markerValue(output, "DANTE_NICO_FREE_DISK_GB"); value != "" {
		result.FreeDiskGB, _ = strconv.ParseUint(value, 10, 64)
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.OperatingSystem = "linux"
		result.Architecture = "remote"
	}
	if err != nil {
		return result, fmt.Errorf("validate remote NICo build host: %w", err)
	}
	return result, nil
}

func (c Client) DeployRegistry(req RegistryRequest) (RegistryResult, error) {
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Address) == "" || req.Port <= 0 {
		return RegistryResult{}, fmt.Errorf("registry name, advertised address, and positive port are required")
	}
	image := req.Image
	if image == "" {
		image = "registry:2"
	}
	volume := req.DataVolume
	if volume == "" {
		volume = "nico-registry-data"
	}
	script := fmt.Sprintf(`
name=%s
created=false
if docker container inspect "${name}" >/dev/null 2>&1; then
  docker start "${name}" >/dev/null
else
  docker run -d --name "${name}" --restart unless-stopped -p %d:5000 -v %s:/var/lib/registry %s
  created=true
fi
printf 'DANTE_NICO_REGISTRY_CREATED=%%s\n' "${created}"
`, shellQuote(req.Name), req.Port, shellQuote(volume), shellQuote(image))
	output, err := c.run(script)
	if err != nil {
		return RegistryResult{}, fmt.Errorf("deploy NICo registry on remote host: %w", err)
	}
	return RegistryResult{
		Name: req.Name, Endpoint: net.JoinHostPort(req.Address, strconv.Itoa(req.Port)),
		Created: markerValue(output, "DANTE_NICO_REGISTRY_CREATED") == "true" || dante_exec.DefaultExecMode == "dry-run",
	}, nil
}

func (c Client) ValidateRegistry(req RegistryValidationRequest) (RegistryValidationResult, error) {
	if strings.TrimSpace(req.Endpoint) == "" {
		return RegistryValidationResult{}, fmt.Errorf("registry endpoint is required")
	}
	scheme := req.Scheme
	if scheme == "" {
		scheme = "https"
	}
	if scheme != "https" && scheme != "http" {
		return RegistryValidationResult{}, fmt.Errorf("registry scheme must be https or http")
	}
	if len(req.Images) > 0 && strings.TrimSpace(req.Tag) == "" {
		return RegistryValidationResult{}, fmt.Errorf("registry image validation requires a tag")
	}
	base := scheme + "://" + strings.TrimSuffix(req.Endpoint, "/")
	checks := renderRegistryValidationScript(base, req.Images, req.Tag)
	if _, err := c.run(checks); err != nil {
		return RegistryValidationResult{Endpoint: base}, fmt.Errorf("validate NICo registry from remote host: %w", err)
	}
	verified := make([]string, 0, len(req.Images))
	for _, image := range req.Images {
		verified = append(verified, strings.Trim(image, "/")+":"+req.Tag)
	}
	return RegistryValidationResult{Endpoint: base, Reachable: true, VerifiedImages: verified}, nil
}

func renderRegistryValidationScript(base string, images []string, tag string) string {
	checks := strings.Builder{}
	checks.WriteString(registryHTTPProbeFunction)
	checks.WriteString("\n")
	fmt.Fprintf(&checks, "probe_registry_url %s\n", shellQuote(base+"/v2/"))
	for _, image := range images {
		image = strings.Trim(image, "/")
		url := fmt.Sprintf("%s/v2/%s/manifests/%s", base, image, tag)
		fmt.Fprintf(&checks, "probe_registry_url %s -H %s\n", shellQuote(url),
			shellQuote("Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json"))
	}
	return checks.String()
}

func (c Client) BuildImages(req BuildImagesRequest) (BuildImagesResult, error) {
	if err := validateBFBKernelVersion(req); err != nil {
		return BuildImagesResult{}, err
	}
	if err := normalizeDPFBuild(&req); err != nil {
		return BuildImagesResult{}, err
	}
	if req.Target != "images" && req.Target != "images-all" && req.Target != "images-arm64" {
		return BuildImagesResult{}, fmt.Errorf("NICo build target must be images, images-all, or images-arm64")
	}
	root := cleanRemotePath(req.SourcePath)
	if root == "" {
		return BuildImagesResult{}, fmt.Errorf("NICo source path is required")
	}
	registry := strings.TrimSuffix(strings.TrimSpace(req.Registry), "/")
	tag := strings.TrimSpace(req.Tag)
	if registry == "" || tag == "" {
		return BuildImagesResult{}, fmt.Errorf("NICo registry and immutable image tag are required")
	}
	if strings.Contains(registry, "://") {
		return BuildImagesResult{}, fmt.Errorf("NICo registry namespace must not include a URL scheme")
	}
	if strings.ContainsAny(tag, "/ \t\r\n") {
		return BuildImagesResult{}, fmt.Errorf("NICo image tag must contain no whitespace or slashes")
	}
	builderName := strings.TrimSpace(req.BuilderName)
	if builderName == "" || strings.ContainsAny(builderName, " \t\r\n/") {
		return BuildImagesResult{}, fmt.Errorf("NICo builder name must be a non-empty Docker builder name without whitespace or slashes")
	}
	req.Registry = registry
	req.Tag = tag
	req.BuilderName = builderName
	registryEndpoint := strings.Split(registry, "/")[0]
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 8 * 60 * 60
	}
	architecture, err := c.detectRemoteImageArchitecture()
	if err != nil {
		return BuildImagesResult{}, err
	}
	architecture, err = buildImagesArchitecture(req.Target, architecture)
	if err != nil {
		return BuildImagesResult{}, err
	}
	makeArgs := buildImagesMakeArgs(req, architecture)
	req.Architecture = architecture
	script := renderBuildImagesScript(req, root, builderName, registryEndpoint, timeout, architecture, makeArgs)
	script, err = renderCachedBuild(req, architecture, script)
	if err != nil {
		return BuildImagesResult{}, err
	}
	if err := c.authenticateImageRegistry(req.ImageRegistry); err != nil {
		return BuildImagesResult{}, err
	}
	script, chartEnv, err := chartcache.WrapScript(script, req.ChartRegistry)
	if err != nil {
		return BuildImagesResult{}, err
	}
	if _, err := c.runWithEnv(script, chartEnv); err != nil {
		return BuildImagesResult{}, fmt.Errorf("build and publish NICo images on remote host: %w", err)
	}
	images := RequiredImages(req)
	var charts []string
	if req.DPFEnabled {
		for _, chart := range dpfServiceCharts {
			charts = append(charts, "oci://"+registry+"/"+chart+":"+strings.ReplaceAll(req.DPFChartVersion, "+", "_"))
		}
	}
	return BuildImagesResult{
		SourcePath: root, Registry: registry, Tag: tag, Target: req.Target,
		Architecture: architecture, Images: images,
		DPFEnabled: req.DPFEnabled, DPFCharts: charts,
	}, nil
}

func renderBuildImagesScript(req BuildImagesRequest, root, builderName, registryEndpoint string, timeout int, architecture string, makeArgs []string) string {
	buildCommands := renderBuildImagesCommands(req, root, builderName, registryEndpoint, architecture, makeArgs)
	if req.ReuseRetainedImages && !req.DPFEnabled && req.Target == "images" && !req.ImageRegistry.Enabled() && req.Tag == req.SourceRevision && fullCommitTag.MatchString(req.Tag) {
		buildCommands = retainedNativeImageProbe(req) + buildCommands
	}
	return fmt.Sprintf("timeout %ds bash -c %s\n", timeout, shellQuote(buildCommands))
}

func renderBuildImagesCommands(req BuildImagesRequest, root, builderName, registryEndpoint, architecture string, makeArgs []string) string {
	dpfPreflight, dpfBuild := "", ""
	if req.DPFEnabled {
		dpfPreflight = renderDPFBuildPreflight()
		dpfBuild = renderDPFBuildCommands(req, architecture)
	}
	architecturePreflight := renderPXEBuildPreflight(req)
	if req.Target == "images-arm64" {
		architecturePreflight = `for selector in NICO_ARCHES DPU_ARCHES; do
  grep -Eq "^${selector}[[:space:]]*\\?=" "${root}/Makefile" || {
    echo "images-arm64 requires an infra-controller revision supporting ${selector}; update the source revision" >&2
    exit 1
  }
done
grep -Eq '^images-machine-validation-arm[[:space:]]*:' "${root}/Makefile" || {
  echo 'images-arm64 requires upstream Makefile target images-machine-validation-arm; use target images for native DPF service builds' >&2
  exit 1
}
`
		if !req.DPFEnabled {
			architecturePreflight += `grep -Eq '^images-bfb-arm[[:space:]]*:' "${root}/Makefile" || {
  echo 'images-arm64 requires upstream Makefile target images-bfb-arm' >&2
  exit 1
}
`
		}
	}
	sourceBuild := "set -euo pipefail\nmake " + shellJoin(makeArgs) + "\n" + renderNativeValidationRunner(req, architecture) + "\n" + dpfBuild
	return fmt.Sprintf(`set -euo pipefail
root=%s
builder_name=%s
registry_endpoint=%s
builder_config="$(mktemp)"
preflight_log="$(mktemp)"
trap 'rm -f "${builder_config}" "${preflight_log}"' EXIT
[ -f "${root}/Makefile" ] || { echo "NICo Makefile not found under ${root}" >&2; exit 1; }
command -v python3 >/dev/null || { echo 'NICo source builds require Python 3 for isolated registry authentication' >&2; exit 1; }
%s
%s
if %s; then
  printf '[registry."%%s"]\n  http = true\n  insecure = true\n' "${registry_endpoint}" >"${builder_config}"
fi
%s
%s
%s
export BUILDX_BUILDER="${builder_name}"
cd "${root}"
%s
%s
export root builder_name builder_config preflight_log
dante_nico_with_public_nvcr_auth "${registry_endpoint}" bash -c %s
`, shellQuote(root), shellQuote(builderName), shellQuote(registryEndpoint), dpfPreflight, architecturePreflight,
		shellBool(req.RegistryInsecure), configureBuildkitDNSScript, buildxBuilderSetupScript(req.ReuseBuilder),
		validateBuildkitDNSScript, renderBaseImageCacheCommands(req)+renderPXEBuildCommands(req, architecture)+renderBFBBuildCommands(req, architecture), publicNVCRBuildAuth, shellQuote(sourceBuild))
}

func buildImagesArchitecture(target, detected string) (string, error) {
	if target == "images-arm64" {
		if detected != "arm64" && detected != "remote" {
			return "", fmt.Errorf("images-arm64 requires an aarch64 build host; detected %s", detected)
		}
		return "arm64", nil
	}
	return detected, nil
}

func buildImagesMakeArgs(req BuildImagesRequest, architecture string) []string {
	if req.SinglePlatform && req.Target == "images-all" {
		args := []string{"images", "images-machine-validation", "images-boot-artifacts"}
		if !req.DPFEnabled {
			args = append(args, "images-bfb")
		}
		args = append(args, "IMAGE_REGISTRY="+strings.TrimSuffix(req.Registry, "/"), "IMAGE_TAG="+req.Tag,
			"IMAGE_ARCHES="+architecture, "NICO_ARCHES="+architecture, "BOOT_ARTIFACTS_ARCHES="+architecture, "DPU_ARCHES="+architecture)
		if architecture == "arm64" {
			// The AMD64 prerequisite runner supplies the x86 validation archive.
			args = append(args, "require-nico-amd64=")
		}
		return args
	}
	if req.Target == "images-arm64" {
		args := []string{"images", "images-machine-validation-arm"}
		if !req.DPFEnabled {
			args = append(args, "images-bfb-arm")
		}
		return append(args,
			"IMAGE_REGISTRY="+strings.TrimSuffix(req.Registry, "/"), "IMAGE_TAG="+req.Tag,
			"IMAGE_ARCHES=arm64", "NICO_ARCHES=arm64", "DPU_ARCHES=arm64",
		)
	}
	if req.Target == "images-all" && req.DPFEnabled {
		// The modeled DPF firmware is built by prepare-nico-dpf. Only x86
		// host PXE artifacts are inherited from the upstream hardware build.
		return []string{"images", "images-machine-validation", "images-boot-artifacts",
			"IMAGE_REGISTRY=" + strings.TrimSuffix(req.Registry, "/"), "IMAGE_TAG=" + req.Tag}
	}
	makeArgs := []string{
		req.Target,
		"IMAGE_REGISTRY=" + strings.TrimSuffix(req.Registry, "/"),
		"IMAGE_TAG=" + req.Tag,
	}
	if req.Target == "images" {
		// Support infra-controller revisions from before and after its image
		// architecture selector was split into per-image-group variables.
		makeArgs = append(makeArgs,
			"IMAGE_ARCHES="+architecture,
			"NICO_ARCHES="+architecture,
		)
	}
	return makeArgs
}

// The x86 machine-validation payload is saved by Make before this standalone
// runtime is replaced with the native ARM variant for publication.
func renderNativeValidationRunner(req BuildImagesRequest, architecture string) string {
	if !req.SinglePlatform || req.Target != "images-all" || architecture != "arm64" {
		return ""
	}
	return shellJoin([]string{"docker", "buildx", "build", "--platform", "linux/arm64", "--load", "--build-arg", "CONTAINER_RUNTIME_X86_64=" + req.Registry + "/nico-runtime-container:" + req.Tag + "-arm64", "--tag", "machine-validation-runner:" + req.Tag, "--file", "dev/docker/Dockerfile.machine-validation-runner", "."}) + "\n"
}

func (c Client) detectRemoteImageArchitecture() (string, error) {
	output, err := c.runCapture("uname -m\n")
	if err != nil {
		return "", fmt.Errorf("detect remote NICo image architecture: %w", err)
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return "remote", nil
	}
	architecture, err := normalizeImageArchitecture(output)
	if err != nil {
		return "", fmt.Errorf("detect remote NICo image architecture: %w", err)
	}
	return architecture, nil
}

func normalizeImageArchitecture(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case "x86_64", "amd64":
		return "amd64", nil
	case "aarch64", "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("unsupported remote architecture %q; expected x86_64 or aarch64", strings.TrimSpace(value))
	}
}

func (c Client) ConfigureRegistryTrust(req RegistryTrustRequest) (RegistryTrustResult, error) {
	if strings.TrimSpace(req.Endpoint) == "" || strings.Contains(req.Endpoint, "://") {
		return RegistryTrustResult{}, fmt.Errorf("registry endpoint must be host:port without a URL scheme")
	}
	target := req.TargetPath
	if target == "" {
		target = "/etc/rancher/k3s/registries.yaml"
	}
	content := renderRegistryConfig(req)
	installPrefix := ""
	restartPrefix := ""
	if req.UseSudo {
		installPrefix = "sudo "
		restartPrefix = "sudo "
	}
	script := fmt.Sprintf(`
target=%s
temporary="$(mktemp)"
trap 'rm -f "${temporary}"' EXIT
printf '%%s' "${DANTE_NICO_REGISTRY_CONFIG}" >"${temporary}"
%smkdir -p "$(dirname "${target}")"
%sinstall -m 0600 "${temporary}" "${target}"
`, shellQuote(target), installPrefix, installPrefix)
	if req.RestartK3s {
		script += restartPrefix + "systemctl restart k3s\n"
	}
	if _, err := c.runWithEnv(script, map[string]string{"DANTE_NICO_REGISTRY_CONFIG": content}); err != nil {
		return RegistryTrustResult{}, fmt.Errorf("configure remote K3s registry trust: %w", err)
	}
	return RegistryTrustResult{Endpoint: req.Endpoint, TargetPath: target, Restarted: req.RestartK3s}, nil
}

func renderRegistryConfig(req RegistryTrustRequest) string {
	scheme := "https"
	if req.Insecure {
		scheme = "http"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "mirrors:\n  %q:\n    endpoint:\n      - %q\n", req.Endpoint, scheme+"://"+req.Endpoint)
	if req.CAFile != "" {
		fmt.Fprintf(&b, "configs:\n  %q:\n    tls:\n      ca_file: %q\n", req.Endpoint, req.CAFile)
	}
	return b.String()
}

func (c Client) DeployK3s(req K3sRequest) (K3sResult, error) {
	if req.Role != "server" && req.Role != "agent" {
		return K3sResult{}, fmt.Errorf("K3s role must be server or agent")
	}
	if req.Role == "agent" && (req.ServerURL == "" || req.TokenFile == "") {
		return K3sResult{}, fmt.Errorf("K3s agent requires server_url and token_file")
	}
	execParts := []string{req.Role}
	if req.NodeIP != "" {
		execParts = append(execParts, "--node-ip", req.NodeIP)
	}
	if req.Role == "agent" {
		execParts = append(execParts, "--server", req.ServerURL, "--token-file", req.TokenFile)
	}
	for _, component := range req.Disable {
		execParts = append(execParts, "--disable", component)
	}
	sudo := ""
	if req.UseSudo {
		sudo = "sudo -E "
	}
	var installer string
	if req.InstallScriptPath != "" {
		installer = shellQuote(req.InstallScriptPath)
	} else {
		url := req.InstallScriptURL
		if url == "" {
			url = "https://get.k3s.io"
		}
		installer = `"${installer_path}"`
	}
	script := ""
	if req.InstallScriptPath == "" {
		script += fmt.Sprintf("installer_path=\"$(mktemp)\"\ntrap 'rm -f \"${installer_path}\"' EXIT\ncurl --fail --location --silent --show-error %s --output \"${installer_path}\"\nchmod 0700 \"${installer_path}\"\n", shellQuote(req.InstallScriptURLOrDefault()))
	}
	script += fmt.Sprintf("export INSTALL_K3S_EXEC=%s\n", shellQuote(strings.Join(execParts, " ")))
	if req.Version != "" {
		script += fmt.Sprintf("export INSTALL_K3S_VERSION=%s\n", shellQuote(req.Version))
	}
	script += sudo + "sh " + installer + "\n"
	result := K3sResult{Role: req.Role, ServerURL: req.ServerURL}
	if req.Role == "server" {
		result.TokenFile = "/var/lib/rancher/k3s/server/token"
		result.KubeconfigPath = "/etc/rancher/k3s/k3s.yaml"
		if req.KubeconfigOutput != "" {
			prefix := ""
			if req.UseSudo {
				prefix = "sudo "
			}
			script += fmt.Sprintf("%smkdir -p %s\n%sinstall -m 0600 %s %s\n",
				prefix, shellQuote(path.Dir(req.KubeconfigOutput)), prefix,
				shellQuote(result.KubeconfigPath), shellQuote(req.KubeconfigOutput))
			result.KubeconfigPath = req.KubeconfigOutput
		}
	}
	if _, err := c.run(script); err != nil {
		return K3sResult{}, fmt.Errorf("install K3s %s on remote host: %w", req.Role, err)
	}
	return result, nil
}

func (req K3sRequest) InstallScriptURLOrDefault() string {
	if req.InstallScriptURL != "" {
		return req.InstallScriptURL
	}
	return "https://get.k3s.io"
}

// DeployMicrok8s installs or reuses one host-level MicroK8s cluster for NICo.
// The client owns all direct snap, MicroK8s, containerd, kubectl, and Helm use
// so task code remains backend-independent and dry-run behavior stays uniform.
func (c Client) DeployMicrok8s(req Microk8sRequest) (Microk8sResult, error) {
	channel := strings.TrimSpace(req.Channel)
	if channel == "" {
		channel = "1.32/stable"
	}
	timeout := req.WaitTimeoutSeconds
	if timeout <= 0 {
		timeout = 600
	}
	proxyMode := strings.TrimSpace(req.ProxyMode)
	switch proxyMode {
	case "", "iptables", "nftables", "ipvs":
	default:
		return Microk8sResult{}, fmt.Errorf("unsupported kube-proxy mode %q", proxyMode)
	}
	kubeconfigPath := strings.TrimSpace(req.KubeconfigPath)
	if kubeconfigPath == "" {
		kubeconfigPath = "~/.kube/config"
	}

	if req.ManagementNode != nil {
		kubeconfigPath = "/root/.kube/config"
	}
	var registryTrustScript strings.Builder
	for _, registry := range req.InsecureRegistries {
		registry = strings.TrimSpace(registry)
		if registry == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(registry); err != nil {
			return Microk8sResult{}, fmt.Errorf("invalid MicroK8s insecure registry %q: %w", registry, err)
		}
		if registryTrustScript.Len() == 0 {
			registryTrustScript.WriteString(registryHTTPProbeFunction)
			registryTrustScript.WriteString("\n")
		}
		hostsConfig := fmt.Sprintf(`server = "http://%s"

# Managed by DANTE for the NICo MicroK8s cluster.
[host."http://%s"]
  capabilities = ["pull", "resolve", "push"]
`, registry, registry)
		encodedConfig := base64.StdEncoding.EncodeToString([]byte(hostsConfig))
		fmt.Fprintf(&registryTrustScript, `
registry=%s
registry_config=%s
probe_registry_url "http://${registry}/v2/"
registry_directory="/var/snap/microk8s/current/args/certs.d/${registry}"
registry_config_file="$(mktemp)"
echo "${registry_config}" | base64 -d >"${registry_config_file}"
if ! sudo_cmd test -f "${registry_directory}/hosts.toml" \
  || ! sudo_cmd cmp -s "${registry_config_file}" "${registry_directory}/hosts.toml"; then
  sudo_cmd mkdir -p "${registry_directory}"
  sudo_cmd install -m 0644 "${registry_config_file}" "${registry_directory}/hosts.toml"
  microk8s_restart_required=true
fi
rm -f "${registry_config_file}"
`, shellQuote(registry), shellQuote(encodedConfig))
	}

	bridgeNetfilterScript := ""
	if req.BridgeNetfilter {
		bridgeNetfilterScript = `
sudo_cmd modprobe br_netfilter
sysctl_config="$(mktemp)"
cat >"${sysctl_config}" <<'EOF'
# Managed by DANTE for the NICo MicroK8s cluster.
net.bridge.bridge-nf-call-iptables = 1
net.bridge.bridge-nf-call-ip6tables = 1
net.ipv4.ip_forward = 1
EOF
if ! sudo_cmd test -f /etc/sysctl.d/99-dante-nico-microk8s.conf \
  || ! sudo_cmd cmp -s "${sysctl_config}" /etc/sysctl.d/99-dante-nico-microk8s.conf; then
  sudo_cmd install -m 0644 "${sysctl_config}" /etc/sysctl.d/99-dante-nico-microk8s.conf
fi
rm -f "${sysctl_config}"
sudo_cmd sysctl -p /etc/sysctl.d/99-dante-nico-microk8s.conf >/dev/null
`
	}

	proxyModeScript := ""
	if proxyMode != "" {
		proxyModeScript = fmt.Sprintf(`
proxy_mode=%s
proxy_args=/var/snap/microk8s/current/args/kube-proxy
if sudo_cmd grep -q '^--proxy-mode=' "${proxy_args}"; then
  current_proxy_mode="$(sudo_cmd sed -n 's/^--proxy-mode=//p' "${proxy_args}" | tail -1)"
  if [ "${current_proxy_mode}" != "${proxy_mode}" ]; then
    sudo_cmd sed -i -E "s/^--proxy-mode=.*/--proxy-mode=${proxy_mode}/" "${proxy_args}"
    microk8s_restart_required=true
  fi
else
  sudo_cmd sh -c 'printf "%%s\n" "$1" >>"$2"' sh "--proxy-mode=${proxy_mode}" "${proxy_args}"
  microk8s_restart_required=true
fi
`, shellQuote(proxyMode))
	}

	addons := []string{"helm3"}
	if req.EnableDNS {
		addons = append(addons, "dns")
	}
	if req.EnableHostpath {
		addons = append(addons, "hostpath-storage")
	}

	ipamBlockLimitScript := ""
	if req.RaiseIPAMBlockLimit {
		ipamBlockLimitScript = raiseCalicoIPAMBlockLimitScript + "\n" + loosenCalicoNodeProbesScript
	}

	script := fmt.Sprintf(`
channel=%s
kubeconfig_path=%s
wait_timeout_seconds=%d
sudo_cmd() {
  if [ "$(id -u)" = 0 ]; then
    "$@" </dev/null
  elif [ -n "${DANTE_NICO_SUDO_PASSWORD:-}" ]; then
    printf '%%s\n' "${DANTE_NICO_SUDO_PASSWORD}" | sudo -S -p '' "$@"
  else
    # This script reaches bash on stdin, so a child inheriting stdin would
    # consume the unparsed remainder. The password branch already pipes stdin.
    sudo -n "$@" </dev/null
  fi
}
case "${kubeconfig_path}" in
  "~/"*) kubeconfig_path="${HOME}/${kubeconfig_path#~/}" ;;
esac
if ! command -v snap >/dev/null; then
  echo "required NICo command is unavailable: snap" >&2
  exit 1
fi
if ! snap list microk8s >/dev/null 2>&1; then
  %s || { echo "MicroK8s is absent and install_if_missing is false" >&2; exit 1; }
  sudo_cmd snap install microk8s --classic --channel="${channel}"
fi
command -v microk8s >/dev/null || { echo "required NICo command is unavailable: microk8s" >&2; exit 1; }
sudo_cmd snap start microk8s
sudo_cmd timeout --foreground %ds microk8s status --wait-ready
if %s; then
  sudo_cmd snap stop microk8s
  sudo_cmd snap start microk8s
  sudo_cmd timeout --foreground %ds microk8s status --wait-ready
fi
%s
microk8s_restart_required=false
%s
%s
if "${microk8s_restart_required}"; then
  sudo_cmd snap stop microk8s
  sudo_cmd snap start microk8s
  sudo_cmd timeout --foreground %ds microk8s status --wait-ready
fi
for addon in %s; do
  sudo_cmd microk8s enable "${addon}"
done
%s
%s
if %s; then
  # DPF controllers select the standard control-plane role. MicroK8s uses
  # its own label, including on the single node of a fresh workshop cluster.
  sudo_cmd microk8s kubectl label nodes -l 'node.kubernetes.io/microk8s-controlplane,!node-role.kubernetes.io/control-plane' node-role.kubernetes.io/control-plane=
  sudo_cmd microk8s kubectl taint nodes --all node-role.kubernetes.io/control-plane- >/dev/null 2>&1 || true
  sudo_cmd microk8s kubectl taint nodes --all node-role.kubernetes.io/master- >/dev/null 2>&1 || true
fi
if %s; then
  sudo_cmd microk8s kubectl rollout status deployment/coredns -n kube-system --timeout=%ds
fi
sudo_cmd usermod -a -G microk8s "${USER}"
mkdir -p "$(dirname "${kubeconfig_path}")" "${HOME}/.local/bin"
umask 077
sudo_cmd microk8s config >"${kubeconfig_path}"
cat >"${HOME}/.local/bin/kubectl" <<'EOF'
#!/usr/bin/env bash
exec /snap/bin/microk8s kubectl "$@"
EOF
cat >"${HOME}/.local/bin/helm" <<'EOF'
#!/usr/bin/env bash
exec /snap/bin/microk8s helm3 "$@"
EOF
chmod 0755 "${HOME}/.local/bin/kubectl" "${HOME}/.local/bin/helm"
sudo_cmd timeout --foreground %ds microk8s kubectl wait --for=condition=Ready nodes --all --timeout=%ds
sudo_cmd microk8s kubectl cluster-info
printf 'DANTE_NICO_MICROK8S_STATUS=Running\n'
printf 'DANTE_NICO_MICROK8S_CHANNEL=%%s\n' "${channel}"
printf 'DANTE_NICO_KUBECONFIG=%%s\n' "${kubeconfig_path}"
`, shellQuote(channel), shellQuote(kubeconfigPath), timeout, shellBool(req.InstallIfMissing),
		timeout, shellBool(req.RestartExisting), timeout, bridgeNetfilterScript,
		registryTrustScript.String(), proxyModeScript, timeout, shellJoin(addons), configureMicrok8sCalicoScript(timeout)+enableMicrok8sMultusScript,
		ipamBlockLimitScript,
		shellBool(req.EnsureSchedulable), shellBool(req.EnableDNS), timeout,
		timeout, timeout)

	if req.ManagementNode != nil {
		// br_netfilter was loaded and checked on Spark by the management client.
		script = strings.Replace(script, "sudo_cmd modprobe br_netfilter", "test -d /sys/module/br_netfilter", 1)
		var err error
		script, err = management.NodeScript(*req.ManagementNode, remoteShellPrefix()+script)
		if err != nil {
			return Microk8sResult{}, err
		}
	}
	output, err := c.runWithEnv(script, map[string]string{"DANTE_NICO_SUDO_PASSWORD": req.SudoPassword})
	result := Microk8sResult{
		Channel:                   markerValue(output, "DANTE_NICO_MICROK8S_CHANNEL"),
		ContainerRuntime:          "containerd",
		KubeconfigPath:            markerValue(output, "DANTE_NICO_KUBECONFIG"),
		Status:                    markerValue(output, "DANTE_NICO_MICROK8S_STATUS"),
		CalicoAutodetectionMethod: markerValue(output, "DANTE_NICO_CALICO_AUTODETECTION"),
		CalicoNodeIP:              markerValue(output, "DANTE_NICO_CALICO_NODE_IP"),
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Channel = channel
		result.KubeconfigPath = kubeconfigPath
		result.Status = "dry-run"
		result.CalicoAutodetectionMethod = "kubernetes-internal-ip"
	}
	if err != nil {
		return result, fmt.Errorf("install or reuse MicroK8s on remote NICo host: %w", err)
	}
	return result, nil
}

// ExportMicrok8sKubeconfig captures the remote administrator kubeconfig
// without streaming credential-bearing output and atomically stores it on the
// DANTE operator host with owner-only permissions.
func (c Client) ExportMicrok8sKubeconfig(req KubeconfigExportRequest) (KubeconfigExportResult, error) {
	outputPath := strings.TrimSpace(req.OutputPath)
	if outputPath == "" {
		return KubeconfigExportResult{}, fmt.Errorf("local NICo kubeconfig output path is required")
	}
	result := KubeconfigExportResult{OutputPath: outputPath}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.CurrentContext = "microk8s"
		result.Server = "https://127.0.0.1:16443"
		if _, err := dante_ssh.RunScriptCaptureWithEnv(nil, "sudo microk8s config\n", map[string]string{
			"DANTE_NICO_SUDO_PASSWORD": req.SudoPassword,
		}); err != nil {
			return result, err
		}
		return result, nil
	}
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return result, err
	}
	script := `
sudo_cmd() {
  if [ -n "${DANTE_NICO_SUDO_PASSWORD:-}" ]; then
    printf '%s\n' "${DANTE_NICO_SUDO_PASSWORD}" | sudo -S -p '' "$@"
  else
    # This script reaches bash on stdin, so a child inheriting stdin would
    # consume the unparsed remainder. The password branch already pipes stdin.
    sudo -n "$@" </dev/null
  fi
}
command -v microk8s >/dev/null || { echo "required NICo command is unavailable: microk8s" >&2; exit 1; }
sudo_cmd microk8s status --wait-ready >/dev/null
sudo_cmd microk8s config
`
	if req.ManagedPath != "" {
		script = "exec cat -- " + shellQuote(req.ManagedPath)
	}
	content, err := dante_ssh.RunScriptCaptureWithEnv(c.sshClient, remoteShellPrefix()+script, map[string]string{
		"DANTE_NICO_SUDO_PASSWORD": req.SudoPassword,
	})
	if err != nil {
		return result, fmt.Errorf("capture remote NICo MicroK8s kubeconfig: %w", err)
	}
	result.CurrentContext, result.Server, err = kubeconfigMetadata(content)
	if err != nil {
		return result, err
	}
	if err := writePrivateFile(outputPath, content); err != nil {
		return result, fmt.Errorf("write local NICo kubeconfig: %w", err)
	}
	return result, nil
}

func kubeconfigMetadata(content []byte) (string, string, error) {
	var document struct {
		CurrentContext string `yaml:"current-context"`
		Clusters       []struct {
			Cluster struct {
				Server string `yaml:"server"`
			} `yaml:"cluster"`
		} `yaml:"clusters"`
	}
	if err := yaml.Unmarshal(content, &document); err != nil {
		return "", "", fmt.Errorf("decode remote NICo kubeconfig: %w", err)
	}
	contextName := strings.TrimSpace(document.CurrentContext)
	if contextName == "" {
		return "", "", fmt.Errorf("remote NICo kubeconfig has no current context")
	}
	if len(document.Clusters) == 0 {
		return "", "", fmt.Errorf("remote NICo kubeconfig has no cluster")
	}
	server := strings.TrimSpace(document.Clusters[0].Cluster.Server)
	if server == "" {
		return "", "", fmt.Errorf("remote NICo kubeconfig has no Kubernetes API server")
	}
	return contextName, server, nil
}

func writePrivateFile(filename string, content []byte) error {
	directory := filepath.Dir(filename)
	if err := os.MkdirAll(directory, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, "."+filepath.Base(filename)+".tmp-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, filename); err != nil {
		return err
	}
	return os.Chmod(filename, 0600)
}

func (c Client) ValidateAPI(req APIRequest) (APIResult, error) {
	result := APIResult{URL: req.URL}
	if strings.TrimSpace(req.URL) == "" {
		return result, fmt.Errorf("NICo API URL is required")
	}
	if req.ExpectedStatus == 0 {
		req.ExpectedStatus = 200
	}
	timeout := req.TimeoutSeconds
	if timeout <= 0 {
		timeout = 15
	}
	insecure := ""
	if req.InsecureSkipVerify {
		insecure = "--insecure"
	}
	script := fmt.Sprintf(`
started="$(date +%%s%%3N)"
status="$(curl --silent --show-error --output /dev/null --write-out '%%{http_code}' %s --max-time %d %s)"
duration_ms="$(( $(date +%%s%%3N) - started ))"
printf 'DANTE_NICO_STATUS=%%s\n' "${status}"
printf 'DANTE_NICO_DURATION_MS=%%s\n' "${duration_ms}"
[ "${status}" -eq %d ]
`, insecure, timeout, shellQuote(req.URL), req.ExpectedStatus)
	output, err := c.run(script)
	if dante_exec.DefaultExecMode == "dry-run" {
		result.StatusCode = req.ExpectedStatus
		return result, err
	}
	result.StatusCode, _ = strconv.Atoi(markerValue(output, "DANTE_NICO_STATUS"))
	result.DurationMS, _ = strconv.ParseInt(markerValue(output, "DANTE_NICO_DURATION_MS"), 10, 64)
	if err != nil {
		return result, fmt.Errorf("validate NICo API from remote host: %w", err)
	}
	return result, nil
}

func (c Client) ValidateHardware(checks []HardwareCheck) ([]HardwareCheckResult, error) {
	results := make([]HardwareCheckResult, 0, len(checks))
	for index, check := range checks {
		if strings.TrimSpace(check.Name) == "" || strings.TrimSpace(check.Address) == "" {
			return results, fmt.Errorf("hardware checks require a name and TCP address")
		}
		host, portValue, err := net.SplitHostPort(check.Address)
		if err != nil {
			return results, fmt.Errorf("hardware check %s has invalid TCP address %q: %w", check.Name, check.Address, err)
		}
		timeout := check.Timeout
		if timeout <= 0 {
			timeout = 5
		}
		script := fmt.Sprintf(`
started="$(date +%%s%%3N)"
timeout %ds bash -c 'exec 3<>/dev/tcp/$1/$2' _ %s %s
duration_ms="$(( $(date +%%s%%3N) - started ))"
printf 'DANTE_NICO_HARDWARE_%d_DURATION_MS=%%s\n' "${duration_ms}"
`, timeout, shellQuote(host), shellQuote(portValue), index)
		output, runErr := c.run(script)
		result := HardwareCheckResult{Name: check.Name, Address: check.Address, Reachable: runErr == nil}
		result.DurationMS, _ = strconv.ParseInt(markerValue(output, fmt.Sprintf("DANTE_NICO_HARDWARE_%d_DURATION_MS", index)), 10, 64)
		if dante_exec.DefaultExecMode == "dry-run" {
			result.Reachable = true
		}
		results = append(results, result)
		if runErr != nil {
			return results, fmt.Errorf("%s hardware endpoint %s is unreachable from remote host: %w", check.Name, check.Address, runErr)
		}
	}
	return results, nil
}

func (c Client) Destroy(req DestroyRequest) (DestroyResult, error) {
	if !req.Confirm {
		return DestroyResult{}, fmt.Errorf("destroy-nico.destroy-nico-lab requires confirm: true")
	}
	source := cleanRemotePath(req.SourcePath)
	labSource := cleanRemotePath(req.LabSourcePath)
	if req.RemoveSource {
		if err := validateRemovalPath(source, "source_path"); err != nil {
			return DestroyResult{}, err
		}
	}
	if labSource != "" {
		if err := validateRemovalPath(labSource, "lab_source_path"); err != nil {
			return DestroyResult{}, err
		}
	}
	imagePrefix := strings.TrimSpace(req.ImageRepositoryPrefix)
	if req.RemoveImages && (imagePrefix == "" || strings.ContainsAny(imagePrefix, " \t\r\n*?[]")) {
		return DestroyResult{}, fmt.Errorf("remove_images requires an exact image_repository_prefix without whitespace or glob characters")
	}
	cacheFilter := strings.TrimSpace(req.BuildCacheFilter)
	cacheBuilder := strings.TrimSpace(req.BuildCacheBuilder)
	if req.RemoveBuildCache && cacheBuilder == "" && cacheFilter == "" {
		return DestroyResult{}, fmt.Errorf("remove_build_cache requires build_cache_builder or build_cache_filter")
	}
	if cacheBuilder != "" && strings.ContainsAny(cacheBuilder, " \t\r\n/") {
		return DestroyResult{}, fmt.Errorf("build_cache_builder must be a Docker builder name without whitespace or slashes")
	}
	result := DestroyResult{}
	deploymentSource := labSource
	if deploymentSource == "" {
		deploymentSource = source
	}
	var script strings.Builder
	if req.UseSudo {
		script.WriteString(`
sudo_cmd() {
  if [ -n "${DANTE_NICO_SUDO_PASSWORD:-}" ]; then
    printf '%s\n' "${DANTE_NICO_SUDO_PASSWORD}" | sudo -S -p '' "$@"
  else
    # This script reaches bash on stdin, so a child inheriting stdin would
    # consume the unparsed remainder. The password branch already pipes stdin.
    sudo -n "$@" </dev/null
  fi
}
`)
	}
	if req.CleanNICo && deploymentSource != "" {
		cleanScript := path.Join(cleanRemotePath(deploymentSource), "helm-prereqs", "clean.sh")
		fmt.Fprintf(&script, "if [ -f %s ]; then (cd %s && bash %s); fi\n",
			shellQuote(cleanScript), shellQuote(path.Dir(cleanScript)), shellQuote(cleanScript))
		result.CleanedNICo = true
	}
	sudo := ""
	if req.UseSudo {
		sudo = "sudo "
	}
	if req.UninstallK3s {
		uninstall := "/usr/local/bin/k3s-uninstall.sh"
		if req.K3sRole == "agent" {
			uninstall = "/usr/local/bin/k3s-agent-uninstall.sh"
		}
		fmt.Fprintf(&script, "%s%s\n", sudo, shellQuote(uninstall))
		result.UninstalledK3s = true
	}
	if req.RemoveRegistry {
		fmt.Fprintf(&script, "docker rm -f %s\n", shellQuote(req.RegistryName))
		result.RemovedRegistry = true
	}
	if labSource != "" {
		if req.UseSudo {
			fmt.Fprintf(&script, `
if [ -e %s ]; then
  sudo_cmd chown -R -- "$(id -u):$(id -g)" %s
fi
`, shellQuote(labSource), shellQuote(labSource))
		}
		fmt.Fprintf(&script, `
if [ -e %s ]; then
  if [ -d %s/.git ] && git -C %s worktree list --porcelain | grep -Fqx %s; then
    git -C %s worktree remove --force %s
  else
    rm -rf -- %s
  fi
fi
`, shellQuote(labSource), shellQuote(source), shellQuote(source),
			shellQuote("worktree "+labSource), shellQuote(source), shellQuote(labSource), shellQuote(labSource))
		result.RemovedLabSource = true
	}
	if req.RemoveImages {
		fmt.Fprintf(&script, `
removed_images=0
while IFS= read -r image_reference; do
  [ -n "${image_reference}" ] || continue
  if docker image rm --force "${image_reference}"; then
    removed_images=$((removed_images + 1))
  fi
done < <(docker image ls --format '{{.Repository}}:{{.Tag}}' | awk -v prefix=%s '$0 !~ /:<none>$/ && ($0 == prefix || index($0, prefix "/") == 1)')
printf 'DANTE_NICO_IMAGES_REMOVED=%%s\n' "${removed_images}"
`, shellQuote(imagePrefix))
	}
	if req.RemoveBuildCache {
		if cacheBuilder != "" {
			// Buildx uses buildx_buildkit_<builder><node-index> for docker-container
			// driver nodes. Remove those exact, builder-scoped containers even when
			// an interrupted build left no usable Buildx metadata behind.
			fmt.Fprintf(&script, `
builder=%s
node=%s
# Generated builders have one docker-container node. Interrupted removal may
# have already erased Buildx metadata while leaving its state volume on disk.
docker info >/dev/null
if docker buildx inspect "$builder" >/dev/null 2>&1; then
  docker buildx rm --force "$builder"
fi
containers="$(docker container ls --all --format '{{.Names}}')"
if grep -Fxq "$node" <<<"$containers"; then
  docker container rm --force "$node"
fi
volumes="$(docker volume ls --format '{{.Name}}')"
if grep -Fxq "${node}_state" <<<"$volumes"; then
  docker volume rm "${node}_state"
fi
cross_images="$(docker image ls --format '{{.Repository}}:{{.Tag}}' "$builder-dpf-cross")"
while IFS= read -r ref; do
  [ -z "$ref" ] || docker image rm "$ref"
done <<<"$cross_images"
`, shellQuote(cacheBuilder), shellQuote("buildx_buildkit_"+cacheBuilder+"0"))
		}
		if cacheFilter != "" {
			fmt.Fprintf(&script, `
cache_ids="$(docker buildx du --verbose --filter %s 2>/dev/null | awk '/^ID:/ {print $2}' || true)"
while IFS= read -r cache_id; do
  [ -n "${cache_id}" ] || continue
  docker builder prune --all --force --filter "id=${cache_id}" || true
done <<<"${cache_ids}"
printf 'DANTE_NICO_BUILD_CACHE_PRUNED=true\n'
`, shellQuote(cacheFilter))
		} else {
			script.WriteString("printf 'DANTE_NICO_BUILD_CACHE_PRUNED=true\\n'\n")
		}
	}
	if req.RemoveSource {
		removeCommand := "rm -rf --"
		if req.UseSudo {
			removeCommand = "sudo_cmd rm -rf --"
		}
		fmt.Fprintf(&script, `
if [ -e %s ]; then
  %s %s
fi
rmdir -- %s 2>/dev/null || true
`, shellQuote(source), removeCommand, shellQuote(source), shellQuote(path.Dir(source)))
		result.RemovedSource = true
	}
	output, err := c.runWithEnv(script.String(), map[string]string{"DANTE_NICO_SUDO_PASSWORD": req.SudoPassword})
	if err != nil {
		return DestroyResult{}, fmt.Errorf("destroy NICo lab on remote host: %w", err)
	}
	result.RemovedImages, _ = strconv.Atoi(markerValue(output, "DANTE_NICO_IMAGES_REMOVED"))
	result.PrunedBuildCache = markerValue(output, "DANTE_NICO_BUILD_CACHE_PRUNED") == "true"
	if dante_exec.DefaultExecMode == "dry-run" {
		result.RemovedLabSource = labSource != ""
		result.RemovedSource = req.RemoveSource
		if req.RemoveImages {
			result.RemovedImages = 1
		}
		result.PrunedBuildCache = req.RemoveBuildCache
	}
	return result, nil
}

func validateRemovalPath(value, name string) error {
	if value == "" || value == "/" || value == "." {
		return fmt.Errorf("%s must identify a non-root absolute path", name)
	}
	if !path.IsAbs(value) || len(strings.Split(strings.Trim(value, "/"), "/")) < 3 {
		return fmt.Errorf("%s must identify a deeply nested absolute path", name)
	}
	return nil
}

// DestroyMicrok8s resets the Dante-owned NICo cluster. Snap removal is
// separately guarded because it removes the host-level MicroK8s installation.
func (c Client) DestroyMicrok8s(req DestroyMicrok8sRequest) (DestroyMicrok8sResult, error) {
	result := DestroyMicrok8sResult{}
	if !req.Confirm {
		return result, fmt.Errorf("destroy-nico.destroy-nico-microk8s requires confirm: true")
	}
	script := fmt.Sprintf(`
sudo_cmd() {
  if [ -n "${DANTE_NICO_SUDO_PASSWORD:-}" ]; then
    printf '%%s\n' "${DANTE_NICO_SUDO_PASSWORD}" | sudo -S -p '' "$@"
  else
    # This script reaches bash on stdin, so a child inheriting stdin would
    # consume the unparsed remainder. The password branch already pipes stdin.
    sudo -n "$@" </dev/null
  fi
}
reset=%s
remove_snap=%s
microk8s_reset=false
microk8s_snap_removed=false
if snap list microk8s >/dev/null 2>&1; then
  if "${reset}"; then
    sudo_cmd microk8s status --wait-ready >/dev/null 2>&1 || sudo_cmd snap start microk8s
    sudo_cmd microk8s reset --destroy-storage
    microk8s_reset=true
  fi
  if "${remove_snap}"; then
    sudo_cmd snap remove microk8s --purge
    microk8s_snap_removed=true
  fi
fi
if "${remove_snap}"; then
  rm -f "${HOME}/.local/bin/kubectl" "${HOME}/.local/bin/helm"
  rm -f "${HOME}/.kube/config"
  sudo_cmd rm -f /etc/sysctl.d/99-dante-nico-microk8s.conf
fi
printf 'DANTE_NICO_MICROK8S_RESET=%%s\n' "${microk8s_reset}"
printf 'DANTE_NICO_MICROK8S_SNAP_REMOVED=%%s\n' "${microk8s_snap_removed}"
`, shellBool(req.Reset), shellBool(req.RemoveSnap))
	output, err := c.runWithEnv(script, map[string]string{"DANTE_NICO_SUDO_PASSWORD": req.SudoPassword})
	if err != nil {
		return result, fmt.Errorf("reset MicroK8s on remote NICo host: %w", err)
	}
	result.Reset = markerValue(output, "DANTE_NICO_MICROK8S_RESET") == "true"
	result.SnapRemoved = markerValue(output, "DANTE_NICO_MICROK8S_SNAP_REMOVED") == "true"
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Reset = req.Reset
		result.SnapRemoved = req.RemoveSnap
	}
	return result, nil
}

// DestroyRegistry removes the explicitly named local registry container and,
// when requested, its explicitly named persistent data volume.
func (c Client) DestroyRegistry(req DestroyRegistryRequest) (DestroyRegistryResult, error) {
	result := DestroyRegistryResult{
		Name:       strings.TrimSpace(req.Name),
		DataVolume: strings.TrimSpace(req.DataVolume),
	}
	if !req.Confirm {
		return result, fmt.Errorf("destroy-nico.destroy-nico-registry requires confirm: true")
	}
	if result.Name == "" {
		return result, fmt.Errorf("destroy-nico.destroy-nico-registry requires a registry name")
	}
	if req.RemoveDataVolume && result.DataVolume == "" {
		return result, fmt.Errorf("destroy-nico.destroy-nico-registry requires data_volume when remove_data_volume is true")
	}
	volumeScript := ""
	if req.RemoveDataVolume {
		volumeScript = fmt.Sprintf(`
if docker volume inspect %s >/dev/null 2>&1; then
  docker volume rm %s
  printf 'DANTE_NICO_REGISTRY_VOLUME_REMOVED=true\n'
else
  printf 'DANTE_NICO_REGISTRY_VOLUME_REMOVED=false\n'
fi
`, shellQuote(result.DataVolume), shellQuote(result.DataVolume))
	}
	script := fmt.Sprintf(`
if docker container inspect %s >/dev/null 2>&1; then
  docker container rm --force %s
  printf 'DANTE_NICO_REGISTRY_REMOVED=true\n'
else
  printf 'DANTE_NICO_REGISTRY_REMOVED=false\n'
fi
%s
`, shellQuote(result.Name), shellQuote(result.Name), volumeScript)
	output, err := c.run(script)
	if err != nil {
		return result, fmt.Errorf("remove NICo registry %s on remote host: %w", result.Name, err)
	}
	result.Removed = markerValue(output, "DANTE_NICO_REGISTRY_REMOVED") == "true"
	result.DataVolumeRemoved = markerValue(output, "DANTE_NICO_REGISTRY_VOLUME_REMOVED") == "true"
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Removed = true
		result.DataVolumeRemoved = req.RemoveDataVolume
	}
	return result, nil
}

// CaptureSystemSnapshot returns a bounded set of host and runtime facts for a
// NICo report. It is read-only and remains useful after the lifecycle cleanup
// has removed the Kubernetes profile and registry.
func (c Client) CaptureSystemSnapshot(req SystemSnapshotRequest) (SystemSnapshotResult, error) {
	registry := strings.TrimSpace(req.RegistryName)
	if registry == "" {
		registry = "nico-registry"
	}
	script := fmt.Sprintf(`
registry=%s
printf 'DANTE_NICO_SNAPSHOT_HOSTNAME=%%s\n' "$(hostname)"
printf 'DANTE_NICO_SNAPSHOT_OS=%%s\n' "$(uname -s)"
printf 'DANTE_NICO_SNAPSHOT_ARCH=%%s\n' "$(uname -m)"
printf 'DANTE_NICO_SNAPSHOT_KERNEL=%%s\n' "$(uname -r)"
printf 'DANTE_NICO_SNAPSHOT_CPUS=%%s\n' "$(getconf _NPROCESSORS_ONLN)"
printf 'DANTE_NICO_SNAPSHOT_MEMORY_TOTAL=%%s\n' "$(awk '/^MemTotal:/ {print $2 * 1024}' /proc/meminfo | cut -d. -f1)"
printf 'DANTE_NICO_SNAPSHOT_MEMORY_AVAILABLE=%%s\n' "$(awk '/^MemAvailable:/ {print $2 * 1024}' /proc/meminfo | cut -d. -f1)"
printf 'DANTE_NICO_SNAPSHOT_DISK_FREE=%%s\n' "$(df -Pk "${HOME}" | awk 'NR==2 {print $4 * 1024}' | cut -d. -f1)"
printf 'DANTE_NICO_SNAPSHOT_DOCKER=%%s\n' "$(docker version --format '{{.Server.Version}}' 2>/dev/null || true)"
if [ -n "${DSX_MANAGEMENT_BIN:-}" ] && [ -x "${DSX_MANAGEMENT_BIN}/microk8s" ]; then
  printf 'DANTE_NICO_SNAPSHOT_CLUSTER_RUNTIME=MicroK8s\n'
  printf 'DANTE_NICO_SNAPSHOT_CLUSTER_STATUS=%%s\n' "$(timeout 30 microk8s status 2>/dev/null | head -1 || true)"
elif [ -z "${DSX_MANAGEMENT_BIN:-}" ] && snap list microk8s >/dev/null 2>&1; then
  printf 'DANTE_NICO_SNAPSHOT_CLUSTER_RUNTIME=MicroK8s\n'
  cluster_status="$(sudo microk8s status --wait-ready 2>/dev/null | head -1 || true)"
  if [ -z "${cluster_status}" ]; then
    if kubectl cluster-info >/dev/null 2>&1; then
      cluster_status="microk8s is running"
    else
      cluster_status="unavailable"
    fi
  fi
  printf 'DANTE_NICO_SNAPSHOT_CLUSTER_STATUS=%%s\n' "${cluster_status}"
else
  printf 'DANTE_NICO_SNAPSHOT_CLUSTER_RUNTIME=MicroK8s\n'
  printf 'DANTE_NICO_SNAPSHOT_CLUSTER_STATUS=absent\n'
fi
if docker container inspect "${registry}" >/dev/null 2>&1; then
  printf 'DANTE_NICO_SNAPSHOT_REGISTRY=true\n'
else
  printf 'DANTE_NICO_SNAPSHOT_REGISTRY=false\n'
fi
if kubectl cluster-info >/dev/null 2>&1; then
  printf 'DANTE_NICO_SNAPSHOT_KUBERNETES=true\n'
else
  printf 'DANTE_NICO_SNAPSHOT_KUBERNETES=false\n'
fi
`, shellQuote(registry))
	output, err := c.run(script)
	result := SystemSnapshotResult{
		Hostname:            markerValue(output, "DANTE_NICO_SNAPSHOT_HOSTNAME"),
		OperatingSystem:     markerValue(output, "DANTE_NICO_SNAPSHOT_OS"),
		Architecture:        markerValue(output, "DANTE_NICO_SNAPSHOT_ARCH"),
		Kernel:              markerValue(output, "DANTE_NICO_SNAPSHOT_KERNEL"),
		DockerVersion:       markerValue(output, "DANTE_NICO_SNAPSHOT_DOCKER"),
		ClusterRuntime:      markerValue(output, "DANTE_NICO_SNAPSHOT_CLUSTER_RUNTIME"),
		ClusterStatus:       markerValue(output, "DANTE_NICO_SNAPSHOT_CLUSTER_STATUS"),
		RegistryName:        registry,
		RegistryPresent:     markerValue(output, "DANTE_NICO_SNAPSHOT_REGISTRY") == "true",
		KubernetesReachable: markerValue(output, "DANTE_NICO_SNAPSHOT_KUBERNETES") == "true",
	}
	result.CPUCount, _ = strconv.Atoi(markerValue(output, "DANTE_NICO_SNAPSHOT_CPUS"))
	result.MemoryTotalBytes, _ = strconv.ParseUint(markerValue(output, "DANTE_NICO_SNAPSHOT_MEMORY_TOTAL"), 10, 64)
	result.MemoryAvailableBytes, _ = strconv.ParseUint(markerValue(output, "DANTE_NICO_SNAPSHOT_MEMORY_AVAILABLE"), 10, 64)
	result.DiskFreeBytes, _ = strconv.ParseUint(markerValue(output, "DANTE_NICO_SNAPSHOT_DISK_FREE"), 10, 64)
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Hostname = "remote-nico-host"
		result.OperatingSystem = "Linux"
		result.Architecture = "arm64"
		result.ClusterRuntime = "MicroK8s"
		result.ClusterStatus = "dry-run"
	}
	if err != nil {
		return result, fmt.Errorf("capture remote NICo system snapshot: %w", err)
	}
	return result, nil
}

// CaptureSystemArtifacts collects best-effort host, Docker, GPU, network, and
// MicroK8s command output for a NICo report. Individual command failures are
// recorded in archive-warnings.txt and do not fail the collection.
func (c Client) CaptureSystemArtifacts() (SystemArtifactsResult, error) {
	output, err := c.runCapture(`
artifact_root="$(mktemp -d "${TMPDIR:-/tmp}/dante-nico-system.XXXXXX")"
trap 'rm -rf "$artifact_root"' EXIT
warnings="$artifact_root/archive-warnings.txt"
: >"$warnings"

warn() {
  printf '%s\n' "$1" >>"$warnings"
}

capture_cmd() {
  relative="$1"
  shift
  destination="$artifact_root/$relative"
  mkdir -p "$(dirname "$destination")"
  if ! "$@" >"$destination" 2>&1; then
    warn "failed to capture $relative"
  fi
}

docker_cmd() {
  if command -v docker >/dev/null 2>&1 && docker version >/dev/null 2>&1; then
    docker "$@"
  elif command -v sudo >/dev/null 2>&1 && sudo -n docker version >/dev/null 2>&1; then
    sudo -n docker "$@"
  else
    return 127
  fi
}

kubectl_cmd() {
  if [ -n "${DSX_MANAGEMENT_BIN:-}" ]; then "${DSX_MANAGEMENT_BIN}/kubectl" "$@"; return; fi
  if command -v microk8s >/dev/null 2>&1 && microk8s kubectl version --client >/dev/null 2>&1; then
    microk8s kubectl "$@"
  elif command -v sudo >/dev/null 2>&1 && sudo -n microk8s kubectl version --client >/dev/null 2>&1; then
    sudo -n microk8s kubectl "$@"
  elif command -v kubectl >/dev/null 2>&1; then
    kubectl "$@"
  else
    return 127
  fi
}

microk8s_cmd() {
  if [ -n "${DSX_MANAGEMENT_BIN:-}" ]; then "${DSX_MANAGEMENT_BIN}/microk8s" "$@"; return; fi
  if command -v microk8s >/dev/null 2>&1 && microk8s kubectl version --client >/dev/null 2>&1; then
    microk8s "$@"
  elif command -v sudo >/dev/null 2>&1 && sudo -n microk8s kubectl version --client >/dev/null 2>&1; then
    sudo -n microk8s "$@"
  else
    return 127
  fi
}

microk8s_version() {
  if [ -n "${DSX_MANAGEMENT_BIN:-}" ]; then microk8s_cmd version; return; fi
  if command -v snap >/dev/null 2>&1; then
    snap list microk8s
  else
    microk8s_cmd version
  fi
}

capture_docker_ps() {
  destination="$artifact_root/docker/docker-ps.json"
  lines="$artifact_root/docker/.docker-ps.jsonl"
  errors="$artifact_root/docker/.docker-ps.stderr"
  mkdir -p "$(dirname "$destination")"
  if docker_cmd ps -a --no-trunc --format '{{json .}}' >"$lines" 2>"$errors"; then
    awk 'BEGIN { print "[" } { if (NR > 1) printf ",\n"; printf "%s", $0 } END { print "\n]" }' "$lines" >"$destination"
  else
    printf '[]\n' >"$destination"
    warn "failed to capture docker/docker-ps.json"
  fi
  rm -f "$lines" "$errors"
}

capture_cmd environment/date.txt date -u '+%Y-%m-%dT%H:%M:%SZ'
capture_cmd environment/df.txt df -h
capture_cmd environment/free.txt free -h
capture_cmd environment/id.txt id
capture_cmd environment/lscpu.txt lscpu
capture_cmd environment/os-release cat /etc/os-release
capture_cmd environment/uname.txt uname -a

capture_cmd docker/docker-images.txt docker_cmd images --digests
capture_cmd docker/docker-info.txt docker_cmd info
capture_docker_ps
capture_cmd docker/docker-version.txt docker_cmd version
capture_cmd docker/docker-volumes.txt docker_cmd volume ls

capture_cmd gpu/nvidia-smi.txt nvidia-smi
capture_cmd gpu/nvidia-smi-query.csv nvidia-smi --query-gpu=name,driver_version,memory.total,memory.used,utilization.gpu,utilization.memory,power.draw,temperature.gpu --format=csv
capture_cmd network/ports.txt sh -c 'ss -lntup 2>/dev/null || netstat -lntup 2>/dev/null || true'

capture_cmd microk8s/status.txt microk8s_cmd status
capture_cmd microk8s/version.txt microk8s_version
capture_cmd microk8s/cluster-info.txt kubectl_cmd --request-timeout=20s cluster-info
capture_cmd microk8s/nodes.txt kubectl_cmd --request-timeout=20s get nodes -o wide
capture_cmd microk8s/namespaces.txt kubectl_cmd --request-timeout=20s get namespaces -o wide
capture_cmd microk8s/all-resources.txt kubectl_cmd --request-timeout=20s get all --all-namespaces -o wide
capture_cmd microk8s/pods.txt kubectl_cmd --request-timeout=20s get pods --all-namespaces -o wide
capture_cmd microk8s/deployments.txt kubectl_cmd --request-timeout=20s get deployments --all-namespaces -o wide
capture_cmd microk8s/replicasets.txt kubectl_cmd --request-timeout=20s get replicasets --all-namespaces -o wide
capture_cmd microk8s/statefulsets.txt kubectl_cmd --request-timeout=20s get statefulsets --all-namespaces -o wide
capture_cmd microk8s/daemonsets.txt kubectl_cmd --request-timeout=20s get daemonsets --all-namespaces -o wide
capture_cmd microk8s/services.txt kubectl_cmd --request-timeout=20s get services --all-namespaces -o wide
capture_cmd microk8s/ingresses.txt kubectl_cmd --request-timeout=20s get ingresses --all-namespaces -o wide
capture_cmd microk8s/jobs.txt kubectl_cmd --request-timeout=20s get jobs --all-namespaces -o wide
capture_cmd microk8s/cronjobs.txt kubectl_cmd --request-timeout=20s get cronjobs --all-namespaces -o wide
capture_cmd microk8s/persistent-volume-claims.txt kubectl_cmd --request-timeout=20s get persistentvolumeclaims --all-namespaces -o wide
capture_cmd microk8s/persistent-volumes.txt kubectl_cmd --request-timeout=20s get persistentvolumes -o wide
capture_cmd microk8s/storage-classes.txt kubectl_cmd --request-timeout=20s get storageclasses -o wide
capture_cmd microk8s/events.txt kubectl_cmd --request-timeout=20s get events --all-namespaces --sort-by=.metadata.creationTimestamp
capture_cmd microk8s/helm-releases.txt microk8s_cmd helm3 list --all-namespaces

find "$artifact_root" -type f -print | LC_ALL=C sort | while IFS= read -r artifact; do
  relative="${artifact#"$artifact_root/"}"
  encoded="$(base64 <"$artifact" | tr -d '\n')"
  printf 'DANTE_NICO_SYSTEM_ARTIFACT=%s:%s\n' "$relative" "$encoded"
done
`)
	if err != nil {
		return SystemArtifactsResult{}, fmt.Errorf("capture NICo system artifacts: %w", err)
	}
	files, err := parseSystemArtifacts(output)
	if err != nil {
		return SystemArtifactsResult{}, err
	}
	return SystemArtifactsResult{Files: files}, nil
}

func parseSystemArtifacts(output string) (map[string][]byte, error) {
	const prefix = "DANTE_NICO_SYSTEM_ARTIFACT="
	files := make(map[string][]byte)
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		name, encoded, ok := strings.Cut(strings.TrimPrefix(line, prefix), ":")
		if !ok || name == "" || path.IsAbs(name) || strings.Contains(name, "..") {
			return nil, fmt.Errorf("invalid NICo system artifact record")
		}
		content, decodeErr := base64.StdEncoding.DecodeString(encoded)
		if decodeErr != nil {
			return nil, fmt.Errorf("decode NICo system artifact %s: %w", name, decodeErr)
		}
		files[name] = content
	}
	return files, nil
}

func markerValue(output, key string) string {
	prefix := key + "="
	lines := strings.Split(output, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

func cleanRemotePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return path.Clean(value)
}

func shellBool(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func shellJoin(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, shellQuote(value))
	}
	return strings.Join(quoted, " ")
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func remoteShellPrefix() string {
	return "set -euo pipefail\nexport PATH=\"${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}\"\n"
}

func runLocalScript(script string, env map[string]string, stream bool) (string, error) {
	command := dante_exec.Command("bash", "-c", remoteShellPrefix()+script)
	if len(env) > 0 && dante_exec.DefaultExecMode != "dry-run" {
		command.Env = os.Environ()
		for key, value := range env {
			command.Env = append(command.Env, key+"="+value)
		}
	}
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if stream {
		combined := io.MultiWriter(&output, os.Stdout)
		command.Stdout = combined
		command.Stderr = combined
	}
	err := command.Run()
	return output.String(), err
}
