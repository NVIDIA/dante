// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

const managedImagePullSecret = "dante-dsx-registry"

func needsManagedImagePullSecret(image, apiKey string, existing []string) bool {
	host, _, qualified := strings.Cut(image, "/")
	return qualified && host == "nvcr.io" && strings.TrimSpace(apiKey) != "" && len(existing) == 0
}

// PrepareImagePullSecrets supplies a credential only for the selected NVCR
// image. Explicit secrets and other registries remain caller-managed.
func PrepareImagePullSecrets(client nico.Client, image, namespace, apiKey string, existing []string) ([]string, error) {
	if !needsManagedImagePullSecret(image, apiKey, existing) {
		return append([]string(nil), existing...), nil
	}
	if namespace == "" {
		namespace = defaultStratumSIMNamespace
	}
	if err := client.EnsureImagePullSecret(namespace, managedImagePullSecret, apiKey); err != nil {
		return nil, err
	}
	return []string{managedImagePullSecret}, nil
}

// PrepareImagePullSecrets retains the legacy simulator's strict namespace
// ownership gate before the credential helper can create any resources.
func (c Client) PrepareImagePullSecrets(image, namespace, apiKey string, existing []string) ([]string, error) {
	if !needsManagedImagePullSecret(image, apiKey, existing) {
		return append([]string(nil), existing...), nil
	}
	if namespace == "" {
		namespace = defaultStratumSIMNamespace
	}
	if !validKubernetesName(namespace) {
		return nil, fmt.Errorf("StratumSIM namespace must be a valid Kubernetes name")
	}
	if _, err := c.RemoteScript(c.WithRemoteKubeconfig(stratumSIMPrepareNamespaceScript(namespace)), nil); err != nil {
		return nil, fmt.Errorf("prepare StratumSIM namespace before registry credentials: %w", err)
	}
	return PrepareImagePullSecrets(c.Client, image, namespace, apiKey, existing)
}

const stratumSIMNamespaceOwnershipCheck = `if microk8s kubectl get namespace "${namespace}" >/dev/null 2>&1; then
  existing_owner="$(microk8s kubectl get namespace "${namespace}" -o jsonpath='{.metadata.labels.app\.kubernetes\.io/managed-by}' 2>/dev/null || true)"
  [ "${existing_owner}" = 'DANTE' ] || { echo "refusing to manage namespace ${namespace}: expected app.kubernetes.io/managed-by=DANTE, found '${existing_owner}'" >&2; exit 1; }
fi
`

func stratumSIMPrepareNamespaceScript(namespace string) string {
	manifest, _ := json.Marshal(map[string]any{
		"apiVersion": "v1", "kind": "Namespace",
		"metadata": map[string]any{"name": namespace, "labels": map[string]string{stratumSIMManagedByLabel: stratumSIMManagedByValue}},
	})
	return "namespace=" + nico.ShellQuote(namespace) + "\n" + stratumSIMNamespaceOwnershipCheck +
		"if ! microk8s kubectl get namespace \"${namespace}\" >/dev/null 2>&1; then\n" +
		"printf '%s' " + nico.ShellQuote(string(manifest)) + " | microk8s kubectl create -f -\nfi\n"
}

// Authenticated images are validated by Kubernetes pulling every container and
// the existing deployment rollout check; an anonymous HTTP probe cannot verify
// images that require the Pod's pull credentials.
func stratumSIMRegistryPreflight(req StratumSIMRequest) string {
	if len(req.ImagePullSecrets) != 0 {
		return ""
	}
	return `status="$(curl --silent --show-error --location --noproxy "${registry_host}" --output /dev/null --write-out '%{http_code}' --header 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' "${manifest_url}")"
[ "${status}" = 200 ] || { echo "StratumSIM registry manifest preflight failed: url=${manifest_url} http_status=${status}" >&2; exit 1; }
`
}
