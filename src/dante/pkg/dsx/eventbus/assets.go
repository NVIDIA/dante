// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import _ "embed"

// Raw manifest content embedded directly into the dante binary, mirroring
// how dante embeds pkg/dsx/nico_vm/assets -- no separate sync step onto the
// target host is required, and no live checkout of dante-nico-ll needs to
// exist there either.

//go:embed assets/manifests/namespaces.yaml
var namespacesManifest string

//go:embed assets/manifests/issuer-csc.yaml
var issuerCSCManifest string

//go:embed assets/manifests/issuer-dh.yaml
var issuerDHManifest string

//go:embed assets/manifests/certificates-csc.yaml
var certificatesCSCManifest string

//go:embed assets/manifests/certificates-dh.yaml
var certificatesDHManifest string

//go:embed assets/manifests/vault-auth.yaml
var vaultAuthManifest string

//go:embed assets/values/envoy-gateway.yaml
var envoyGatewayValues string

//go:embed assets/values/vault-secrets-operator.yaml
var vaultSecretsOperatorValues string

//go:embed assets/values/event-bus-resources-csc.yaml
var eventBusResourcesCSCValues string

//go:embed assets/values/event-bus-resources-dh.yaml
var eventBusResourcesDHValues string

//go:embed assets/values/upstream-event-bus-values.yaml
var upstreamEventBusValues string

//go:embed assets/values/upstream-event-bus-values-csc.yaml
var upstreamEventBusValuesCSC string

//go:embed assets/values/nats-event-bus-csc.yaml
var natsEventBusCSCValues string

//go:embed assets/values/nats-event-bus-dh.yaml
var natsEventBusDHValues string

// The event-bus-resources chart -- a local fork of dsx-sbom's chart of the
// same name, embedded wholesale since it isn't published to any Helm repo.
// DeployReleases writes these out to a temp directory on the target host
// before installing.

//go:embed assets/chart/Chart.yaml
var eventBusResourcesChartYAML string

//go:embed assets/chart/values.yaml
var eventBusResourcesChartValuesYAML string

//go:embed assets/chart/templates/envoyproxy.yaml
var eventBusResourcesTemplateEnvoyproxy string

//go:embed assets/chart/templates/gateway.yaml
var eventBusResourcesTemplateGateway string

//go:embed assets/chart/templates/issuer-service-account-token-job.yaml
var eventBusResourcesTemplateIssuerJob string

//go:embed assets/chart/templates/security-policy.yaml
var eventBusResourcesTemplateSecurityPolicy string

//go:embed assets/chart/templates/traffic-policy.yaml
var eventBusResourcesTemplateTrafficPolicy string

//go:embed assets/chart/templates/vault.yaml
var eventBusResourcesTemplateVault string

// PristineChartFiles returns the embedded event-bus-resources chart before any
// deployment-specific values or credentials are applied. Each call owns its bytes.
func PristineChartFiles() map[string][]byte {
	return map[string][]byte{
		"Chart.yaml":                []byte(eventBusResourcesChartYAML),
		"values.yaml":               []byte(eventBusResourcesChartValuesYAML),
		"templates/envoyproxy.yaml": []byte(eventBusResourcesTemplateEnvoyproxy),
		"templates/gateway.yaml":    []byte(eventBusResourcesTemplateGateway),
		"templates/issuer-service-account-token-job.yaml": []byte(eventBusResourcesTemplateIssuerJob),
		"templates/security-policy.yaml":                  []byte(eventBusResourcesTemplateSecurityPolicy),
		"templates/traffic-policy.yaml":                   []byte(eventBusResourcesTemplateTrafficPolicy),
		"templates/vault.yaml":                            []byte(eventBusResourcesTemplateVault),
	}
}
