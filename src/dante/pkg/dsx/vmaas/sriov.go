// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// DefaultSRIOVDevicePluginImage matches the plugin pinned in the DPF reference chart.
const DefaultSRIOVDevicePluginImage = "ghcr.io/k8snetworkplumbingwg/sriov-network-device-plugin:v3.11.0@sha256:7c5901727d4500f103f038c178b41dc6450afa6f324306c1973495c9a7c4f5a5"

const DefaultSRIOVResourceConfig = `{"resourceList":[{"resourceName":"asap2_vf","resourcePrefix":"nvidia.com","deviceType":"netDevice","selectors":[{"vendors":["15b3"],"devices":["101e"],"drivers":["mlx5_core"],"isRdma":false,"needVhostNet":true}]}]}`

func sriovDevicePluginManifest(req TenantSDNRequest) (string, error) {
	config := strings.TrimSpace(req.SRIOVResourceConfig)
	if config == "" {
		config = DefaultSRIOVResourceConfig
	}
	var parsed struct {
		Resources []json.RawMessage `json:"resourceList"`
	}
	if err := json.Unmarshal([]byte(config), &parsed); err != nil {
		return "", fmt.Errorf("invalid SR-IOV resource configuration: %w", err)
	}
	if len(parsed.Resources) == 0 {
		return "", fmt.Errorf("SR-IOV resource configuration must contain a non-empty resourceList")
	}
	image := strings.TrimSpace(req.SRIOVDevicePluginImage)
	if image == "" {
		image = DefaultSRIOVDevicePluginImage
	}
	selector := req.SRIOVNodeSelector
	if len(selector) == 0 {
		selector = map[string]string{"kubernetes.io/os": "linux", "nodeType": "gpu"}
	}
	encodedSelector, err := json.Marshal(selector)
	if err != nil {
		return "", fmt.Errorf("encode SR-IOV node selector: %w", err)
	}
	encodedConfig, err := json.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("encode SR-IOV resource configuration: %w", err)
	}
	encodedImage, err := json.Marshal(image)
	if err != nil {
		return "", fmt.Errorf("encode SR-IOV image: %w", err)
	}
	return render(sriovDevicePluginTemplate, map[string]string{
		"DANTE_SRIOV_CONFIG":        string(encodedConfig),
		"DANTE_SRIOV_CONFIG_HASH":   fmt.Sprintf("%q", fmt.Sprintf("%x", sha256.Sum256([]byte(config)))),
		"DANTE_SRIOV_NODE_SELECTOR": string(encodedSelector),
		"DANTE_SRIOV_IMAGE":         string(encodedImage),
	})
}

// InstallTenantSRIOVDevicePlugin registers existing host VFs with tenant kubelets.
// Dry runs skip staging and use the client execution preview. It does not wait for
// workers: InstallTenantSDN also runs before the first worker joins.
func InstallTenantSRIOVDevicePlugin(client nico.Client, req TenantSDNRequest) error {
	manifest, err := sriovDevicePluginManifest(req)
	if err != nil {
		return err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return client.RunScript(installTenantSRIOVScript, nil)
	}
	if err := client.StageFile(tenantManifestDir+"/sriov-device-plugin.yaml", []byte(manifest)); err != nil {
		return fmt.Errorf("stage SR-IOV device plugin: %w", err)
	}
	return client.RunScript(installTenantSRIOVScript, nil)
}

const installTenantSRIOVScript = `
set -eu
` + kubectlFallback + `
tenant_kubeconfig=` + tenantKubeconfigExpr + `
kubectl --kubeconfig "$tenant_kubeconfig" apply -f "$HOME/.dante/vmaas/manifests/sriov-device-plugin.yaml"
`
