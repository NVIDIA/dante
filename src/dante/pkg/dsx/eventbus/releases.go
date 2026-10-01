// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"fmt"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// release describes one Helm release this package can install, matching
// one row of helmfile.yaml's milestone-one releases. chartRef is whatever
// `helm upgrade --install <name> <chartRef>` accepts directly -- an OCI
// reference, a `repo/chart` reference, or (for the local event-bus-resources
// fork) a path this package writes out itself before installing.
type release struct {
	name        string
	namespace   string
	chartRef    string
	version     string
	values      []string // layered in order, later files override earlier ones
	localChart  bool     // true for event-bus-resources-{csc,dh}: chartRef is a path this package must materialize first
	valuesFiles []string
}

// DeployReleases installs or upgrades the six Helm releases milestone one
// needs, in the dependency order helmfile.yaml declares via `needs:`
// (envoy-gateway and vault-secrets-operator have no dependencies and can
// install in either order; event-bus-resources-{csc,dh} need
// vault-secrets-operator; nats-event-bus-csc needs event-bus-resources-csc;
// nats-event-bus-dh needs event-bus-resources-dh AND nats-event-bus-csc,
// since DH's leafnode remote points at CSC's already-provisioned Gateway).
// Requires BootstrapVault (PKI and Kubernetes authentication), SeedNGCCreds
// (dsx-ngc repo), and ApplyJetstreamCRDs (nack CRDs) to have already run.
// After installing vault-secrets-operator, establishes its CRDs and reconciles
// VaultAuth and TLS certificates before the dependent resources and NATS pods.
// Idempotent -- each release is installed via `helm upgrade --install`.
func DeployReleases(client nico.Client, overrides ...map[string]nico_types.HelmReleaseOverride) error {
	releases := []release{
		{
			name: "envoy-gateway", namespace: "gateway-system",
			chartRef: "oci://docker.io/envoyproxy/gateway-helm", version: "1.8.0",
			values: []string{envoyGatewayValues},
		},
		{
			name: "vault-secrets-operator", namespace: "vault-secrets-operator-system",
			chartRef: "hashicorp/vault-secrets-operator", version: "0.10.0",
			values: []string{vaultSecretsOperatorValues},
		},
		{
			name: "event-bus-resources-csc", namespace: "event-bus-csc",
			chartRef: eventBusResourcesChartRemoteDir, localChart: true,
			values: []string{eventBusResourcesChartValuesYAML, eventBusResourcesCSCValues},
		},
		{
			name: "event-bus-resources-dh", namespace: "event-bus-dh",
			chartRef: eventBusResourcesChartRemoteDir, localChart: true,
			values: []string{eventBusResourcesChartValuesYAML, eventBusResourcesDHValues},
		},
		{
			name: "nats-event-bus-csc", namespace: "event-bus-csc",
			chartRef: "dsx-ngc/nats-event-bus", version: NatsEventBusChartVersion,
			values: []string{upstreamEventBusValues, upstreamEventBusValuesCSC, natsEventBusCSCValues},
		},
		{
			name: "nats-event-bus-dh", namespace: "event-bus-dh",
			chartRef: "dsx-ngc/nats-event-bus", version: NatsEventBusChartVersion,
			values: []string{upstreamEventBusValues, natsEventBusDHValues},
		},
	}

	needsEmbeddedChart := false
	for i := range releases {
		if len(overrides) > 0 {
			selection := overrides[0][releases[i].name]
			releases[i].chartRef, releases[i].version = selection.Resolve(releases[i].chartRef, releases[i].version)
			releases[i].valuesFiles = selection.ValuesFiles
		}
		if releases[i].localChart && releases[i].chartRef == eventBusResourcesChartRemoteDir {
			needsEmbeddedChart = true
		}
	}
	if needsEmbeddedChart {
		if err := client.RunScript(writeEventBusResourcesChartScript, eventBusResourcesChartEnvironment()); err != nil {
			return fmt.Errorf("prepare event-bus-resources chart on remote host: %w", err)
		}
	}

	for _, r := range releases {
		if err := deployRelease(client, r); err != nil {
			return fmt.Errorf("deploy Helm release %s: %w", r.name, err)
		}
		if r.name == "envoy-gateway" {
			if err := client.RunScript(applyGatewayClassScript, nil); err != nil {
				return fmt.Errorf("apply eg GatewayClass: %w", err)
			}
		}
		if r.name == "vault-secrets-operator" {
			if err := client.RunScript(waitVaultSecretsCRDsScript, nil); err != nil {
				return fmt.Errorf("wait for Vault Secrets Operator CRDs: %w", err)
			}
			if err := ApplyCertResources(client); err != nil {
				return fmt.Errorf("prepare event-bus VaultAuth and certificates: %w", err)
			}
		}
	}
	return nil
}

// Check the API definitions explicitly before applying VaultAuth and the
// event-bus chart's VaultStaticSecrets, including upgrades of existing releases.
const waitVaultSecretsCRDsScript = `
set -euo pipefail
microk8s kubectl wait --for=condition=Established \
  crd/vaultauths.secrets.hashicorp.com \
  crd/vaultstaticsecrets.secrets.hashicorp.com --timeout=120s
`

func eventBusResourcesChartEnvironment() map[string]string {
	return map[string]string{
		"DANTE_EVENT_BUS_CHART_YAML":                eventBusResourcesChartYAML,
		"DANTE_EVENT_BUS_CHART_VALUES_YAML":         eventBusResourcesChartValuesYAML,
		"DANTE_EVENT_BUS_CHART_TEMPLATE_ENVOYPROXY": eventBusResourcesTemplateEnvoyproxy,
		"DANTE_EVENT_BUS_CHART_TEMPLATE_GATEWAY":    eventBusResourcesTemplateGateway,
		"DANTE_EVENT_BUS_CHART_TEMPLATE_ISSUERJOB":  eventBusResourcesTemplateIssuerJob,
		"DANTE_EVENT_BUS_CHART_TEMPLATE_SECPOLICY":  eventBusResourcesTemplateSecurityPolicy,
		"DANTE_EVENT_BUS_CHART_TEMPLATE_TRAFPOLICY": eventBusResourcesTemplateTrafficPolicy,
		"DANTE_EVENT_BUS_CHART_TEMPLATE_VAULT":      eventBusResourcesTemplateVault,
	}
}

// applyGatewayClassScript creates the "eg" GatewayClass every Gateway
// resource this package's event-bus-resources chart creates references via
// className: eg (see assets/chart/templates/gateway.yaml). Neither the
// upstream envoy-gateway Helm chart nor anything else in this package ever
// created this -- found live when the Gateway resources sat at
// status.conditions[].reason=Pending ("Waiting for controller") forever,
// with lastTransitionTime stuck at the zero value, because no GatewayClass
// existed for the controller to match against at all. Idempotent -- kubectl
// apply is safe to re-run. Must run after envoy-gateway's own Helm release
// installs the gatewayclass-controller-name it references.
const applyGatewayClassScript = `
cat <<'EOF' | microk8s kubectl apply -f -
apiVersion: gateway.networking.k8s.io/v1
kind: GatewayClass
metadata:
  name: eg
spec:
  controllerName: gateway.envoyproxy.io/gatewayclass-controller
EOF
`

// eventBusResourcesChartRemoteDir is where DeployReleases materializes the
// embedded event-bus-resources chart on the target host before installing
// from it. Complete pristine contents also provide the same source identity as
// the published package, before the CSC and DH values are layered separately.
const eventBusResourcesChartRemoteDir = "/tmp/dante-event-bus-resources-chart"

var writeEventBusResourcesChartScript = `
set -euo pipefail
mkdir -p ` + eventBusResourcesChartRemoteDir + `/templates
printf '%s' "${DANTE_EVENT_BUS_CHART_YAML}" > ` + eventBusResourcesChartRemoteDir + `/Chart.yaml
printf '%s' "${DANTE_EVENT_BUS_CHART_VALUES_YAML}" > ` + eventBusResourcesChartRemoteDir + `/values.yaml
printf '%s' "${DANTE_EVENT_BUS_CHART_TEMPLATE_ENVOYPROXY}" > ` + eventBusResourcesChartRemoteDir + `/templates/envoyproxy.yaml
printf '%s' "${DANTE_EVENT_BUS_CHART_TEMPLATE_GATEWAY}" > ` + eventBusResourcesChartRemoteDir + `/templates/gateway.yaml
printf '%s' "${DANTE_EVENT_BUS_CHART_TEMPLATE_ISSUERJOB}" > ` + eventBusResourcesChartRemoteDir + `/templates/issuer-service-account-token-job.yaml
printf '%s' "${DANTE_EVENT_BUS_CHART_TEMPLATE_SECPOLICY}" > ` + eventBusResourcesChartRemoteDir + `/templates/security-policy.yaml
printf '%s' "${DANTE_EVENT_BUS_CHART_TEMPLATE_TRAFPOLICY}" > ` + eventBusResourcesChartRemoteDir + `/templates/traffic-policy.yaml
printf '%s' "${DANTE_EVENT_BUS_CHART_TEMPLATE_VAULT}" > ` + eventBusResourcesChartRemoteDir + `/templates/vault.yaml
if [ -n "${DANTE_CHART_HELPER:-}" ]; then
` + chartcache.HydrationCommand(eventBusResourcesChartRemoteDir) + `fi
`

// deployRelease runs one idempotent `helm upgrade --install`, replicating
// pkg/dsx/nico's deployChartRemote pending-release cleanup so a release
// interrupted mid-install doesn't wedge future runs. Kept separate from
// nico.Client.DeployChart because that method assumes ChartPath is always a
// local directory (it hard-checks for a Chart.yaml at that path), which
// doesn't hold for OCI/repo-referenced charts like envoy-gateway,
// vault-secrets-operator, and nats-event-bus.
func deployRelease(client nico.Client, r release) error {
	const timeoutSeconds = 300
	env := map[string]string{}
	var script strings.Builder

	valuesArgs := make([]string, 0, len(r.values))
	for i, content := range r.values {
		if strings.TrimSpace(content) == "" {
			continue
		}
		key := fmt.Sprintf("DANTE_EVENT_BUS_VALUES_%s_%d", releaseEnvKey(r.name), i)
		env[key] = content
		file := fmt.Sprintf("${%s_file}", key)
		fmt.Fprintf(&script, "%s_file=\"$(mktemp)\"\n", key)
		fmt.Fprintf(&script, "printf '%%s' \"${%s}\" > %s\n", key, file)
		valuesArgs = append(valuesArgs, "-f", file)
	}

	fmt.Fprintf(&script, `release_status="$(
	helm status %s --namespace %s --output json 2>/dev/null |
		python3 -c 'import json, sys; print(json.load(sys.stdin).get("info", {}).get("status", ""))' 2>/dev/null ||
		true
)"
case "${release_status}" in
pending-install|pending-upgrade|pending-rollback)
	echo %s
	helm uninstall %s --namespace %s --wait --timeout %ds
	;;
esac
`,
		shellQuote(r.name), shellQuote(r.namespace),
		shellQuote("Removing interrupted Helm release "+r.name),
		shellQuote(r.name), shellQuote(r.namespace), timeoutSeconds,
	)

	helmArgs := []string{"upgrade", "--install", r.name, r.chartRef, "--namespace", r.namespace, "--create-namespace"}
	if r.version != "" {
		helmArgs = append(helmArgs, "--version", r.version)
	}
	helmArgs = append(helmArgs, valuesArgs...)
	for _, file := range r.valuesFiles {
		helmArgs = append(helmArgs, "-f", file)
	}
	helmArgs = append(helmArgs, "--wait", "--timeout", strconv.Itoa(timeoutSeconds)+"s")

	script.WriteString("helm")
	for _, arg := range helmArgs {
		if strings.HasPrefix(arg, "${") {
			script.WriteString(" " + arg)
		} else {
			script.WriteString(" " + shellQuote(arg))
		}
	}
	script.WriteString("\n")

	return client.RunScript(script.String(), env)
}

func releaseEnvKey(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
