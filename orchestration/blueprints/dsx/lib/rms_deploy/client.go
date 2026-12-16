// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package rms_deploy builds pinned RMS images and manages a dedicated RMS Helm release.
package rms_deploy

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/management"
	"path"
	"regexp"
	"strings"
	"time"

	charttypes "github.com/nvidia/dante/src/dante/pkg/chartcache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	rms_types "github.com/nvidia/dante/src/dante/pkg/dsx/rms_deploy/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

const DefaultRepository = "https://github.com/dsx-ai-factory/nv-rms.git"

var (
	gitRevision = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]*$`)
	commitSHA   = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Request selects either a source build or a published image for the same Helm lifecycle.
type Request struct {
	ChartRegistry                                     charttypes.Config
	ImageRegistry                                     cachetypes.Config
	Repository, Revision, SourcePath                  string
	ChartPath, ValuesPath, ImageRepository, ImageTag  string
	Namespace, Release, DatabaseMode, ImagePullSecret string
	// Values are delivered to Helm over stdin and never copied into public results.
	Values             map[string]any
	SwitchMTLS         bool
	Insecure           bool
	WaitTimeoutSeconds int
}

type Result = rms_types.Result

type DestroyRequest struct {
	Namespace, Release, NICoNamespace     string
	ClientsDetached, SkipIfMicroK8sAbsent bool
	WaitTimeoutSeconds                    int
}

type DestroyResult = rms_types.DestroyResult

type remote interface {
	Run(ctx context.Context, script string, env map[string]string) ([]byte, error)
}

type sshRemote struct {
	client dante_ssh.Client
	config string
}

func (r sshRemote) Run(ctx context.Context, script string, env map[string]string) ([]byte, error) {
	return dante_ssh.RunSupervisedScriptStreamingWithEnv(ctx, r.client, management.Environment(r.config)+script, env)
}

// Client shares one Helm installation path between source builds and prebuilt images.
type Client struct {
	Kube   Kubernetes
	DryRun bool
	remote remote
}

// NewClient uses the workflow's remote kubeconfig when supplied. Otherwise it
// preserves the standalone MicroK8s workflow using its bundled cluster tools.
func NewClient(sshClient dante_ssh.Client, kubeconfig ...string) Client {
	dryRun := dante_exec.DefaultExecMode == "dry-run"
	remote := sshRemote{client: sshClient}
	cluster := kube.NewMicroK8sRemote(sshClient, dryRun)
	if len(kubeconfig) > 0 && kubeconfig[0] != "" {
		remote.config = kubeconfig[0]
		cluster = kube.NewRemote(sshClient, kubeconfig[0], dryRun)
	}
	return Client{remote: remote, Kube: cluster, DryRun: dryRun}
}

// APIURL is the in-cluster API address exposed by the authoritative RMS chart.
func APIURL(namespace string, insecure bool) string {
	scheme := "https"
	if insecure {
		scheme = "http"
	}
	return scheme + "://rms-api-server." + namespace + ".svc.cluster.local:8801"
}

// ValidateRequest validates the complete deployment plan without checking out
// source, building images, connecting to SSH, or mutating a cluster.
func ValidateRequest(req Request) error {
	_, _, err := prepareRequest(req)
	return err
}

func prepareRequest(req Request) (Request, bool, error) {
	if err := req.ChartRegistry.Validate(); err != nil {
		return req, false, err
	}
	if req.ChartPath != "" {
		req.ChartRegistry = req.ChartRegistry.WithoutReferences(req.ChartPath)
	}
	source := req.ImageRepository == "" && req.ImageTag == ""
	if source {
		if req.Repository == "" {
			req.Repository = DefaultRepository
		}
		if strings.TrimSpace(req.Repository) == "" || strings.HasPrefix(req.Repository, "-") || strings.ContainsAny(req.Repository, "\x00\r\n") {
			return req, source, fmt.Errorf("RMS repository is required")
		}
		if !gitRevision.MatchString(req.Revision) || strings.Contains(req.Revision, "..") {
			return req, source, fmt.Errorf("RMS revision must be a commit, branch, or tag without shell metacharacters")
		}
		if !path.IsAbs(req.SourcePath) || path.Clean(req.SourcePath) != req.SourcePath || req.SourcePath == "/" || strings.ContainsAny(req.SourcePath, "\x00\r\n") {
			return req, source, fmt.Errorf("RMS source_path must be a clean absolute directory path")
		}
		if req.ChartPath == "" {
			req.ChartPath = path.Join(req.SourcePath, "helm")
		}
		// Validate Helm options before any source work. The real image is resolved
		// from Docker's pushed registry digest immediately before installation.
		req.ImageRepository, req.ImageTag = "localhost:32000/rms-api", "source-build"
	} else if req.SourcePath != "" || req.Revision != "" {
		return req, source, fmt.Errorf("configure either RMS source_path/revision or image_repository/image_tag, not both")
	}
	normalized, err := normalizeDeploy(req)
	if source {
		normalized.ImageRepository, normalized.ImageTag = "", ""
	} else {
		normalized.Repository = ""
	}
	return normalized, source, err
}

// Deploy builds from clean source when requested, then installs the authoritative Helm chart.
func (c Client) Deploy(ctx context.Context, req Request) (Result, error) {
	req, source, err := prepareRequest(req)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	c.DryRun = c.DryRun || dante_exec.DefaultExecMode == "dry-run"
	result := Result{Repository: req.Repository, Revision: req.Revision, SourcePath: req.SourcePath,
		ChartPath: req.ChartPath, Namespace: req.Namespace, Release: req.Release,
		Endpoint: APIURL(req.Namespace, req.Insecure), DatabaseMode: req.DatabaseMode, Validation: "pending"}
	if !source {
		result.Image = req.ImageRepository + ":" + req.ImageTag
	}
	if c.DryRun {
		result.Validation = "dry-run"
		return result, dante_exec.RecordActionEvent("deploy RMS Helm release", result)
	}
	if c.Kube == nil {
		return result, fmt.Errorf("RMS Kubernetes client is required")
	}
	if source {
		cacheImage := ""
		if req.ImageRegistry.Enabled() {
			cacheImage, err = req.ImageRegistry.Resolve("rms", "rms-api", cacheRevisionTag(req.Revision))
			if err != nil {
				return result, err
			}
		}
		if c.remote == nil {
			return result, fmt.Errorf("RMS source build requires a remote client")
		}
		if cacheImage != "" {
			cached, found, err := c.deployCachedImage(ctx, req, cacheImage)
			if err != nil {
				return result, err
			}
			if found {
				return cached, nil
			}
		}
		checkoutCtx, cancelCheckout := context.WithTimeout(ctx, 35*time.Minute)
		output, err := c.remote.Run(checkoutCtx, checkoutScript, map[string]string{
			"RMS_REPOSITORY": req.Repository, "RMS_REVISION": req.Revision, "RMS_SOURCE": req.SourcePath, "RMS_CACHE_IMAGE": cacheImage,
		})
		cancelCheckout()
		if err != nil {
			return result, fmt.Errorf("checkout RMS source: %w", err)
		}
		result.Revision = marker(output, "DANTE_RMS_REVISION")
		if !commitSHA.MatchString(result.Revision) {
			return result, fmt.Errorf("RMS checkout did not report a commit SHA")
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if _, err := c.Kube.Helm(ctx, nil, "show", "chart", req.ChartPath); err != nil {
			return result, fmt.Errorf("inspect RMS Helm chart before image build (set chart_path when the selected revision has no helm directory): %w", err)
		}
		var cleanupChart func()
		req, cleanupChart, err = c.prepareDeploymentChart(ctx, req)
		if err != nil {
			return result, err
		}
		defer cleanupChart()
		buildCtx, cancelBuild := context.WithTimeout(ctx, 5*time.Hour)
		script := buildScript
		if cacheImage != "" {
			script = imagecache.ShellHelpers() + script
		}
		output, err = c.remote.Run(buildCtx, script, map[string]string{
			"RMS_SOURCE": req.SourcePath, "RMS_SHA": result.Revision, "RMS_REF": req.Revision, "RMS_CACHE_IMAGE": cacheImage,
		})
		cancelBuild()
		if err != nil {
			return result, fmt.Errorf("build and publish RMS image: %w", err)
		}
		digest := marker(output, "DANTE_RMS_IMAGE")
		selectedImage := cacheImage
		if selectedImage == "" {
			selectedImage = "localhost:32000/rms-api:" + result.Revision
		}
		req.ImageRepository, req.ImageTag, err = pinnedRegistryImage(selectedImage, digest)
		if err != nil {
			return result, fmt.Errorf("RMS build: %w", err)
		}
		result.Image = digest
	}
	deployed, err := c.deployHelm(ctx, req)
	deployed.Repository, deployed.Revision, deployed.SourcePath = result.Repository, result.Revision, result.SourcePath
	deployed.ChartPath = result.ChartPath
	if source {
		deployed.Image = result.Image
	}
	return deployed, err
}

// Destroy removes the owned Helm release without executing database deletion hooks.
func (c Client) Destroy(ctx context.Context, req DestroyRequest) (DestroyResult, error) {
	var err error
	req.Namespace, req.Release, req.WaitTimeoutSeconds, err = releaseDefaults(req.Namespace, req.Release, req.WaitTimeoutSeconds)
	if err != nil {
		return DestroyResult{}, err
	}
	if req.NICoNamespace == "" {
		req.NICoNamespace = "nico-system"
	}
	if !dnsName.MatchString(req.NICoNamespace) || len(req.NICoNamespace) > 63 {
		return DestroyResult{}, fmt.Errorf("invalid nico_namespace")
	}
	if err := ctx.Err(); err != nil {
		return DestroyResult{}, err
	}
	c.DryRun = c.DryRun || dante_exec.DefaultExecMode == "dry-run"
	if !c.DryRun && req.SkipIfMicroK8sAbsent {
		probe, ok := c.Kube.(interface {
			MicroK8sAbsent(context.Context) (bool, error)
		})
		if !ok {
			return DestroyResult{}, fmt.Errorf("MicroK8s absence probe requires a compatible Kubernetes client")
		}
		absent, err := probe.MicroK8sAbsent(ctx)
		if err != nil {
			return DestroyResult{}, err
		}
		if absent {
			return DestroyResult{Namespace: req.Namespace, Release: req.Release, DataRetained: true, SkipReason: "microk8s-absent"}, nil
		}
	}
	return c.destroyHelm(ctx, req)
}

func marker(output []byte, key string) string {
	prefix := key + "="
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

const checkoutScript = `set -euo pipefail
export GIT_TERMINAL_PROMPT=0
for command in git docker timeout; do
  command -v "$command" >/dev/null || { echo "missing $command" >&2; exit 1; }
done
if [ -z "${RMS_CACHE_IMAGE:-}" ]; then
  command -v curl >/dev/null
  command -v microk8s >/dev/null
  timeout --foreground --kill-after=15s 10m microk8s status --wait-ready >/dev/null
  timeout --foreground --kill-after=15s 150s microk8s kubectl wait node --all --for=condition=Ready --timeout=120s
fi
if [ ! -e "$RMS_SOURCE" ]; then
  mkdir -p "$(dirname "$RMS_SOURCE")"
  timeout --foreground --kill-after=15s 10m git clone "$RMS_REPOSITORY" "$RMS_SOURCE"
fi
[ -d "$RMS_SOURCE/.git" ] || { echo "RMS source path is not a Git checkout" >&2; exit 1; }
[ "$(git -C "$RMS_SOURCE" config --get remote.origin.url)" = "$RMS_REPOSITORY" ] || {
  echo "RMS source origin does not match configured repository" >&2; exit 1;
}
[ -z "$(git -C "$RMS_SOURCE" status --porcelain --untracked-files=all)" ] || {
  echo "RMS source checkout has local modifications" >&2; exit 1;
}
timeout --foreground --kill-after=15s 10m git -C "$RMS_SOURCE" fetch origin "$RMS_REVISION"
git -C "$RMS_SOURCE" checkout --detach FETCH_HEAD
[ -z "$(git -C "$RMS_SOURCE" status --porcelain --untracked-files=all)" ] || {
  echo "RMS source checkout is not clean after checkout" >&2; exit 1;
}
[ -f "$RMS_SOURCE/Dockerfile" ] || { echo "RMS checkout has no Dockerfile" >&2; exit 1; }
printf 'DANTE_RMS_REVISION=%s\n' "$(git -C "$RMS_SOURCE" rev-parse HEAD)"
`

const buildScript = `set -euo pipefail
if [ -n "${RMS_CACHE_IMAGE:-}" ]; then
  platform="$(docker version --format '{{.Server.Os}}/{{.Server.Arch}}')"
  if dante_pull_cached_image "$RMS_CACHE_IMAGE" "$platform"; then
    :
  else
    status=$?
    [ "$status" -eq 3 ] || exit "$status"
    image="dante-rms-build:$RMS_SHA"
    timeout --foreground --kill-after=15s 4h docker build --platform "$platform" --target release --build-arg "VERGEN_GIT_SHA=$RMS_SHA" --build-arg "VERGEN_GIT_DESCRIBE=$RMS_REF" -t "$image" "$RMS_SOURCE"
    dante_publish_cached_image "$image" "$RMS_CACHE_IMAGE"
    # Pull the published selection even if another builder won the race. Its
    # verified platform and registry digest, not the local build, are deployed.
    dante_pull_cached_image "$RMS_CACHE_IMAGE" "$platform"
  fi
  image="$RMS_CACHE_IMAGE"
else
  timeout --foreground --kill-after=15s 10m microk8s enable registry
  for attempt in $(seq 1 60); do
    if curl --connect-timeout 5 --max-time 10 --noproxy '*' -fsS http://localhost:32000/v2/ >/dev/null; then break; fi
    [ "$attempt" -lt 60 ] || { echo "MicroK8s registry did not become ready" >&2; exit 1; }
    sleep 2
  done
  image="localhost:32000/rms-api:$RMS_SHA"
  timeout --foreground --kill-after=15s 4h docker build --target release --build-arg "VERGEN_GIT_SHA=$RMS_SHA" --build-arg "VERGEN_GIT_DESCRIBE=$RMS_REF" -t "$image" "$RMS_SOURCE"
  timeout --foreground --kill-after=15s 20m docker push "$image"
fi
repository="${image%:*}"
digest="$(timeout --foreground --kill-after=15s 30s docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$image" | awk -v prefix="$repository@sha256:" 'index($0,prefix)==1 {print; exit}')"
printf 'DANTE_RMS_IMAGE=%s\n' "$digest"
`
