// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

const (
	// JumpServerImage, JumpServerKubectlMinor and JumpServerK9sVersion pin
	// the jump server the way dsx-sbom's bootstrap chart does (ubuntu:24.04,
	// kubectl from pkgs.k8s.io, k9s release deb); the kubectl minor tracks
	// the tenant's Kubernetes version within skew.
	JumpServerImage        = "ubuntu:24.04"
	JumpServerKubectlMinor = "v1.36"
	JumpServerK9sVersion   = "v0.50.16"
)

// JumpServerRequest controls DeployJumpServer.
type JumpServerRequest struct {
	Image          string
	PullSecretName string
	// TenantNamespace holds the TenantControlPlane and its kubeconfig
	// Secret. Default dsx-ll-tenant-0.
	TenantNamespace string
	// TenantName is the TenantControlPlane name (Secret
	// <name>-admin-kubeconfig). Default tenant.
	TenantName string
	// TimeoutSeconds bounds the wait for the pod to become Ready (it installs
	// kubectl and k9s at start). Default 600.
	TimeoutSeconds int
}

// DeployJumpServer applies the tenant jump server Deployment (dsx-sbom
// bootstrap chart deployment-jump-server.yaml) into the tenant namespace
// and waits for it to be Ready. It mounts the Kamaji admin kubeconfig's
// admin.svc entry, so from the pod `kubectl` and `k9s` address the tenant
// control plane through its in-cluster Service. Idempotent.
func DeployJumpServer(client nico.Client, req JumpServerRequest) error {
	if strings.TrimSpace(req.TenantNamespace) == "" {
		req.TenantNamespace = DefaultTenantNamespace
	}
	if strings.TrimSpace(req.TenantName) == "" {
		req.TenantName = DefaultTenantName
	}
	if req.TimeoutSeconds <= 0 {
		req.TimeoutSeconds = 600
	}
	manifest, err := jumpServerManifest(req)
	if err != nil {
		return fmt.Errorf("vmaas.DeployJumpServer: %w", err)
	}
	if err := client.RunScript(jumpServerScript, map[string]string{
		"DANTE_TENANT_NAMESPACE": req.TenantNamespace,
		"DANTE_JUMP_MANIFEST":    manifest,
		"DANTE_TIMEOUT_SECONDS":  fmt.Sprint(req.TimeoutSeconds),
		"DANTE_JUMP_PULL_SECRET": req.PullSecretName,
	}); err != nil {
		return fmt.Errorf("vmaas.DeployJumpServer: %w", err)
	}
	return nil
}

func jumpServerManifest(req JumpServerRequest) (string, error) {
	manifest, err := render(jumpServerTemplate, map[string]string{
		"DANTE_TENANT_NAMESPACE":         req.TenantNamespace,
		"DANTE_TENANT_KUBECONFIG_SECRET": KubeconfigSecretName(req.TenantName),
		"DANTE_JUMP_SERVER_IMAGE":        JumpServerImage,
		"DANTE_KUBECTL_MINOR":            JumpServerKubectlMinor,
		"DANTE_K9S_VERSION":              JumpServerK9sVersion,
	})

	if err != nil {
		return "", err
	}
	if req.Image == "" {
		req.Image = JumpServerImage
	}
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/@:+-]*$`).MatchString(req.Image) {
		return "", fmt.Errorf("invalid jump server image reference")
	}
	if req.PullSecretName != "" && !validKubernetesName(req.PullSecretName) {
		return "", fmt.Errorf("invalid jump server image pull Secret name")
	}
	if req.Image == JumpServerImage && req.PullSecretName == "" {
		return manifest, nil
	}
	return transformManifest(manifest, func(doc *yaml.Node) error {
		pod := mappingPath(doc, "spec", "template", "spec")
		containers := mappingPath(pod, "containers")
		if containers.Kind != yaml.SequenceNode || len(containers.Content) != 1 {
			return fmt.Errorf("unexpected jump server container template")
		}
		setString(containers.Content[0], req.Image, "image")
		if req.PullSecretName != "" {
			setPullSecret(pod, req.PullSecretName)
		}
		return nil
	})
}

const jumpServerScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
ns="${DANTE_TENANT_NAMESPACE}"
if [ -n "${DANTE_JUMP_PULL_SECRET}" ]; then
 microk8s kubectl -n "$ns" get secret "$DANTE_JUMP_PULL_SECRET" >/dev/null
fi
printf '%s' "${DANTE_JUMP_MANIFEST}" | microk8s kubectl apply -f -
if ! microk8s kubectl -n "$ns" rollout status deployment/tenant-jump-server --timeout="${DANTE_TIMEOUT_SECONDS}s"; then
  echo "POSTCONDITION FAILED: tenant-jump-server not Ready in $ns" >&2
  microk8s kubectl -n "$ns" describe deployment tenant-jump-server | tail -20 >&2
  microk8s kubectl -n "$ns" logs deployment/tenant-jump-server --tail=30 >&2 || true
  exit 1
fi
echo "jump server ready: microk8s kubectl -n $ns exec -it deploy/tenant-jump-server -- bash   (kubectl / k9s inside talk to the tenant)"
`
