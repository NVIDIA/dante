// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package rms_deploy installs a pinned RMS release on a remote MicroK8s host.
package rms_deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

var (
	kubernetesName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	gitRevision    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]*$`)
	commitSHA      = regexp.MustCompile(`^[0-9a-f]{40}$`)
	imageDigest    = regexp.MustCompile(`^localhost:32000/rms@sha256:[0-9a-f]{64}$`)
)

// Request identifies the remote source, image, and Kubernetes deployment.
type Request struct {
	Repository     string
	Revision       string
	SourcePath     string
	Namespace      string
	DeploymentName string
}

// Result records the immutable inputs and deployed image.
type Result struct {
	Executed       bool   `yaml:"executed" json:"executed"`
	Repository     string `yaml:"repository" json:"repository"`
	Revision       string `yaml:"revision" json:"revision"`
	SourcePath     string `yaml:"source_path" json:"source_path"`
	Image          string `yaml:"image" json:"image"`
	Namespace      string `yaml:"namespace" json:"namespace"`
	DeploymentName string `yaml:"deployment_name" json:"deployment_name"`
}

// DestroyRequest identifies the RMS resources installed by Deploy.
type DestroyRequest struct {
	Namespace      string
	DeploymentName string
}

// DestroyResult records RMS resource cleanup.
type DestroyResult struct {
	Executed       bool   `yaml:"executed" json:"executed"`
	Destroyed      bool   `yaml:"destroyed" json:"destroyed"`
	Namespace      string `yaml:"namespace" json:"namespace"`
	DeploymentName string `yaml:"deployment_name" json:"deployment_name"`
}

type remote interface {
	Run(script string, env map[string]string) ([]byte, error)
	Input(command string, payload []byte) ([]byte, error)
}

type sshRemote struct{ client dante_ssh.Client }

func (r sshRemote) Run(script string, env map[string]string) ([]byte, error) {
	return dante_ssh.RunScriptStreamingWithEnv(r.client, script, env)
}

func (r sshRemote) Input(command string, payload []byte) ([]byte, error) {
	return dante_ssh.RunCommandStreamingInput(r.client, command, payload)
}

// Client executes the remote RMS deployment lifecycle.
type Client struct{ remote remote }

// NewClient binds the deployment client to the task's SSH connection.
func NewClient(sshClient dante_ssh.Client) Client {
	return Client{remote: sshRemote{client: sshClient}}
}

// Deploy clones a clean release, builds and publishes its image, and installs it.
func (c Client) Deploy(ctx context.Context, req Request) (Result, error) {
	result := Result{
		Repository: req.Repository, Revision: req.Revision, SourcePath: req.SourcePath,
		Namespace: req.Namespace, DeploymentName: req.DeploymentName,
	}
	if err := validate(req); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	env := map[string]string{
		"RMS_REPOSITORY": req.Repository,
		"RMS_REVISION":   req.Revision,
		"RMS_SOURCE":     req.SourcePath,
	}
	output, err := c.remote.Run(checkoutScript, env)
	if err != nil {
		return result, fmt.Errorf("checkout RMS source: %w", err)
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return result, nil
	}
	result.Revision = marker(output, "DANTE_RMS_REVISION")
	if !commitSHA.MatchString(result.Revision) {
		return result, fmt.Errorf("RMS checkout did not report a commit SHA")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	output, err = c.remote.Run(buildScript, map[string]string{
		"RMS_SOURCE": req.SourcePath,
		"RMS_SHA":    result.Revision,
		"RMS_REF":    req.Revision,
	})
	if err != nil {
		return result, fmt.Errorf("build and publish RMS image: %w", err)
	}
	result.Image = marker(output, "DANTE_RMS_IMAGE")
	if !imageDigest.MatchString(result.Image) {
		return result, fmt.Errorf("RMS build did not report a registry image digest")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	manifest, err := deploymentManifest(req, result.Image)
	if err != nil {
		return result, err
	}
	if _, err := c.remote.Input("microk8s kubectl apply -f -", manifest); err != nil {
		return result, fmt.Errorf("apply RMS Kubernetes resources: %w", err)
	}
	if _, err := c.remote.Run(rolloutScript, map[string]string{
		"RMS_NAMESPACE":  req.Namespace,
		"RMS_DEPLOYMENT": req.DeploymentName,
	}); err != nil {
		return result, fmt.Errorf("wait for RMS rollout: %w", err)
	}
	result.Executed = true
	return result, nil
}

// Destroy removes the named RMS Deployment, Service, and ConfigMap.
func (c Client) Destroy(ctx context.Context, req DestroyRequest) (DestroyResult, error) {
	result := DestroyResult{Namespace: req.Namespace, DeploymentName: req.DeploymentName}
	if err := validateResourceNames(req.Namespace, req.DeploymentName); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		err := dante_exec.RecordActionEvent("destroy RMS MicroK8s deployment", map[string]interface{}{
			"namespace": req.Namespace, "deployment_name": req.DeploymentName,
		})
		return result, err
	}
	_, err := c.remote.Run(destroyScript, map[string]string{
		"RMS_NAMESPACE": req.Namespace, "RMS_DEPLOYMENT": req.DeploymentName,
	})
	result.Executed = true
	result.Destroyed = err == nil
	if err != nil {
		return result, fmt.Errorf("destroy RMS Kubernetes resources: %w", err)
	}
	return result, nil
}

func validate(req Request) error {
	if strings.TrimSpace(req.Repository) == "" || strings.HasPrefix(req.Repository, "-") {
		return fmt.Errorf("RMS repository is required")
	}
	if !gitRevision.MatchString(req.Revision) || strings.Contains(req.Revision, "..") {
		return fmt.Errorf("RMS revision must be a commit, branch, or tag without shell metacharacters")
	}
	if !path.IsAbs(req.SourcePath) || path.Clean(req.SourcePath) != req.SourcePath || req.SourcePath == "/" {
		return fmt.Errorf("RMS source_path must be a clean absolute directory path")
	}
	return validateResourceNames(req.Namespace, req.DeploymentName)
}

func validateResourceNames(namespace, deploymentName string) error {
	if !kubernetesName.MatchString(namespace) || len(namespace) > 63 {
		return fmt.Errorf("RMS namespace must be a Kubernetes DNS label")
	}
	if !kubernetesName.MatchString(deploymentName) || len(deploymentName) > 63 {
		return fmt.Errorf("RMS deployment_name must be a Kubernetes DNS label")
	}
	return nil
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
for command in git docker curl microk8s; do
  command -v "$command" >/dev/null || { echo "missing $command" >&2; exit 1; }
done
microk8s status --wait-ready >/dev/null
microk8s kubectl wait node --all --for=condition=Ready --timeout=120s
if [ ! -e "$RMS_SOURCE" ]; then
  mkdir -p "$(dirname "$RMS_SOURCE")"
  timeout 10m git clone "$RMS_REPOSITORY" "$RMS_SOURCE"
fi
[ -d "$RMS_SOURCE/.git" ] || { echo "RMS source path is not a Git checkout" >&2; exit 1; }
[ "$(git -C "$RMS_SOURCE" remote get-url origin)" = "$RMS_REPOSITORY" ] || {
  echo "RMS source origin does not match configured repository" >&2; exit 1;
}
[ -z "$(git -C "$RMS_SOURCE" status --porcelain --untracked-files=all)" ] || {
  echo "RMS source checkout has local modifications" >&2; exit 1;
}
timeout 10m git -C "$RMS_SOURCE" fetch origin "$RMS_REVISION"
git -C "$RMS_SOURCE" checkout --detach FETCH_HEAD
[ -z "$(git -C "$RMS_SOURCE" status --porcelain --untracked-files=all)" ] || {
  echo "RMS source checkout is not clean after checkout" >&2; exit 1;
}
[ -f "$RMS_SOURCE/Dockerfile" ] || { echo "RMS checkout has no Dockerfile" >&2; exit 1; }
printf 'DANTE_RMS_REVISION=%s\n' "$(git -C "$RMS_SOURCE" rev-parse HEAD)"
`

const buildScript = `set -euo pipefail
timeout 10m microk8s enable registry
for attempt in $(seq 1 60); do
  if curl --noproxy '*' -fsS http://localhost:32000/v2/ >/dev/null; then break; fi
  [ "$attempt" -lt 60 ] || { echo "MicroK8s registry did not become ready" >&2; exit 1; }
  sleep 2
done
image="localhost:32000/rms:$RMS_SHA"
timeout 4h docker build --target release --build-arg "VERGEN_GIT_SHA=$RMS_SHA" --build-arg "VERGEN_GIT_DESCRIBE=$RMS_REF" -t "$image" "$RMS_SOURCE"
timeout 20m docker push "$image"
digest="$(docker image inspect --format '{{index .RepoDigests 0}}' "$image")"
case "$digest" in localhost:32000/rms@sha256:*) ;; *) echo "unexpected RMS image digest: $digest" >&2; exit 1 ;; esac
printf 'DANTE_RMS_IMAGE=%s\n' "$digest"
`

const rolloutScript = `set -euo pipefail
microk8s kubectl -n "$RMS_NAMESPACE" rollout status "deployment/$RMS_DEPLOYMENT" --timeout=300s
microk8s kubectl -n "$RMS_NAMESPACE" get deployment "$RMS_DEPLOYMENT" -o wide
`

const destroyScript = `set -euo pipefail
if microk8s kubectl get namespace "$RMS_NAMESPACE" >/dev/null 2>&1; then
  microk8s kubectl -n "$RMS_NAMESPACE" delete deployment "$RMS_DEPLOYMENT" --ignore-not-found --wait=true
  microk8s kubectl -n "$RMS_NAMESPACE" delete service "$RMS_DEPLOYMENT" --ignore-not-found
  microk8s kubectl -n "$RMS_NAMESPACE" delete configmap "$RMS_DEPLOYMENT" --ignore-not-found
fi
`

func deploymentManifest(req Request, image string) ([]byte, error) {
	labels := map[string]string{"app.kubernetes.io/name": req.DeploymentName, "app.kubernetes.io/managed-by": "dante"}
	config := "port = 8801\n\n[tls]\ninsecure = true\n\n[switches]\ninsecure_switch = true\n\n[workflows]\nfirmware_dir = \"/var/lib/rack-management/firmware\"\n"
	resources := map[string]any{
		"apiVersion": "v1", "kind": "List",
		"items": []any{
			map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": req.Namespace}},
			map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": req.DeploymentName, "namespace": req.Namespace}, "data": map[string]string{"config.toml": config}},
			map[string]any{
				"apiVersion": "apps/v1", "kind": "Deployment",
				"metadata": map[string]any{"name": req.DeploymentName, "namespace": req.Namespace},
				"spec": map[string]any{
					"replicas": 1, "strategy": map[string]any{"type": "Recreate"},
					"selector": map[string]any{"matchLabels": labels},
					"template": map[string]any{
						"metadata": map[string]any{"labels": labels},
						"spec": map[string]any{
							"hostNetwork": true, "dnsPolicy": "ClusterFirstWithHostNet",
							"containers": []any{map[string]any{
								"name": "rms", "image": image, "imagePullPolicy": "Always",
								"args":           []string{"--config", "/etc/rms/config.toml"},
								"env":            []any{map[string]any{"name": "RMS_ALLOW_INSECURE", "value": "1"}},
								"ports":          []any{map[string]any{"name": "grpc", "containerPort": 8801, "protocol": "TCP"}},
								"readinessProbe": map[string]any{"tcpSocket": map[string]any{"port": 8801}, "periodSeconds": 5},
								"volumeMounts": []any{
									map[string]any{"name": "config", "mountPath": "/etc/rms", "readOnly": true},
									map[string]any{"name": "firmware", "mountPath": "/var/lib/rack-management/firmware"},
								},
							}},
							"volumes": []any{
								map[string]any{"name": "config", "configMap": map[string]any{"name": req.DeploymentName}},
								map[string]any{"name": "firmware", "emptyDir": map[string]any{}},
							},
						},
					},
				},
			},
			map[string]any{
				"apiVersion": "v1", "kind": "Service", "metadata": map[string]any{"name": req.DeploymentName, "namespace": req.Namespace},
				"spec": map[string]any{"selector": labels, "ports": []any{map[string]any{"name": "grpc", "port": 8801, "targetPort": 8801}}},
			},
		},
	}
	return json.Marshal(resources)
}
