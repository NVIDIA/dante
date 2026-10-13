// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"encoding/json"
	"fmt"
	networktypes "github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer/types"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// release describes one Helm release this package can install. Mirrors
// pkg/dsx/eventbus's release struct/deployRelease -- duplicated rather
// than shared because it's a small, self-contained ~60-line pattern and
// the two packages have no other reason to depend on each other.
// DefaultChartRef and DefaultVersion pin the LaunchLayer distribution every
// release here installs. Both the CSC "csc" release and the DH "inventory"
// release (plain and with the VMaaS services) come from the same chart at
// the same version; a lab changes the version in one place with
// global.defaults.launch_layer_version (inherited by deploy-launch-layer-csc,
// deploy-launch-layer-dh and enable-vmaas-dh-services), or per task with
// chart.version / chart.ref.
const (
	DefaultChartRef = "dsx-ngc-ll/mono-launch-layer"
	DefaultVersion  = "v1.1.0-rc.11"
)

// ChartSelection combines a task's launch_layer_version setting with its
// explicit chart override: an explicit chart.ref or chart.version wins,
// otherwise launch_layer_version selects the version of the default chart.
func ChartSelection(launchLayerVersion string, override nico_types.HelmReleaseOverride) nico_types.HelmReleaseOverride {
	if override.Ref == "" && override.Version == "" && strings.TrimSpace(launchLayerVersion) != "" {
		override.Version = strings.TrimSpace(launchLayerVersion)
	}
	return override
}

// ResolveChart reports the chart reference and version a selection deploys.
func ResolveChart(override nico_types.HelmReleaseOverride) (string, string) {
	return override.Resolve(DefaultChartRef, DefaultVersion)
}

type release struct {
	name            string
	namespace       string
	chartRef        string
	version         string
	values          []string
	override        nico_types.HelmReleaseOverride
	routePullSecret string
	routeImage      string
}

// DeployCNPGOperator installs the shared CloudNativePG operator
// (values/cnpg-operator.yaml), a prerequisite for the shared Postgres
// cluster shardAllocation and the CSC-tier services
// need. Ported from dsx-exchange's helmfile.yaml cnpg-operator release.
// Idempotent -- `helm upgrade --install`.
func DeployCNPGOperator(client nico.Client, valuesFiles ...string) error {
	if err := validateCNPGValuesFiles(valuesFiles); err != nil {
		return err
	}
	return deployRelease(client, release{
		name: "cnpg-operator", namespace: "cnpg-system",
		chartRef: "cnpg/cloudnative-pg", version: "0.27.1",
		values: []string{cnpgOperatorValues}, override: nico_types.HelmReleaseOverride{ValuesFiles: valuesFiles},
	})
}

// DeployCNPGSharedCluster installs the shared 1-instance CloudNativePG
// Postgres cluster (values/cnpg-shared-cluster.yaml) backing
// ll_shard_allocation (DH tier) and the six CSC-tier service databases.
// Requires DeployCNPGOperator to have already run. Idempotent.
func DeployCNPGSharedCluster(client nico.Client, valuesFiles ...string) error {
	if err := validateCNPGValuesFiles(valuesFiles); err != nil {
		return err
	}
	return deployRelease(client, release{
		name: "cnpg-shared-cluster", namespace: "cnpg-shared",
		chartRef: "cnpg/cluster", version: "0.8.1",
		values: []string{cnpgSharedClusterValues}, override: nico_types.HelmReleaseOverride{ValuesFiles: valuesFiles},
	})
}

// DeployLaunchLayerDH installs/upgrades the DH-tier "inventory" Helm
// release with the full, final layered values stack in one shot (rather
// than replaying dsx-exchange's original incremental step-by-step
// history, which this port has no reason to repeat): inventory,
// baremetal-instance-controller, shard-allocation, compute-provisioning,
// vpc-shard, all layered onto launch-layer-disable-all as the base
// (shard-allocation-pool is retired from v1.1.0-rc.8: shard-allocation
// places from live inventory and Kubernetes state and owns the database
// migrations). Release name is deliberately kept
// as "inventory" even though it now covers five services -- renaming would
// change app.kubernetes.io/instance, which feeds each Deployment's
// immutable spec.selector, and break on the next apply. Requires
// DeployCNPGSharedCluster and the vault-secrets-operator release (already
// deployed by the event-bus port) to have already run. Idempotent.
// Retries on failure -- confirmed live: the pre-upgrade migrate-database
// hook Job can transiently fail Postgres auth right after
// ApplyCNPGResources/ApplyCSCResources forces a CNPG reconcile (observed:
// one attempt failed, an immediate retry moments later against the exact
// same, already-reverified-correct password succeeded cleanly), even
// though the password itself is correct by the time this runs. Safe to
// retry because deployRelease now clears any leftover hook Jobs first.
func DeployLaunchLayerDH(client nico.Client, site NICoSite, overrides ...nico_types.HelmReleaseOverride) error {
	return deployLaunchLayerDH(client, networktypes.TenantNetwork{}, site, nil, overrides...)
}

// DeployLaunchLayerDHWithVMaaSServices is DeployLaunchLayerDH with
// values/vmaas-services.yaml layered on top: virtual-instance-controller,
// vm-image-controller, vm-images and sg-shard enabled. Kept separate
// because vm-image-controller exits at startup when the tenant cluster
// has no kubevirt.io/v1 API ("no matches for kubevirt.io/v1", seen live),
// so these services can only be enabled after the tenant virtualization
// stack is installed, which itself needs the instance types the plain
// DeployLaunchLayerDH provides. Requires bootstrap-event-bus-vault to have
// bound the four service accounts to the Vault Agent role.
func DeployLaunchLayerDHWithVMaaSServices(client nico.Client, site NICoSite, overrides ...nico_types.HelmReleaseOverride) error {
	return deployLaunchLayerDH(client, networktypes.TenantNetwork{}, site, []string{vmaasServicesValues}, overrides...)
}

func deployLaunchLayerDH(client nico.Client, network networktypes.TenantNetwork, site NICoSite, extraValues []string, overrides ...nico_types.HelmReleaseOverride) error {
	var selection nico_types.HelmReleaseOverride
	if len(overrides) > 0 {
		selection = overrides[0]
	}
	var err error
	selection, network, err = prepareTenantNetwork(client, selection, network)
	if err != nil {
		return err
	}
	// The DH values name the NICo organization, site, inventory node type and
	// site fabric prefix through __NICO_*__ placeholders; fill them from the
	// task configuration or, when unset, from the live NICo deployment.
	site, err = resolveNICoSite(client, site)
	if err != nil {
		return err
	}
	if network.SitePrefix != "" && network.SitePrefix != site.SitePrefix {
		log.Notice("deploy-launch-layer-dh: tenant_network.site_prefix differs from the NICo site fabric prefix vpc-shard allocates from", "tenant_network", network.SitePrefix, "nico_site_prefix", site.SitePrefix)
	}
	values := []string{
		launchLayerDisableAllValues,
		inventoryValues,
		baremetalInstanceControllerValues,
		shardAllocationValues,
		computeProvisioningValues,
		vpcShardValues,
	}
	values = withNICoSite(append(values, extraValues...), site)
	// The plain DH deploy must never switch the VMaaS services off again on a
	// site where enable-vmaas-dh-services turned them on: the release is one
	// Helm release, so a re-deploy without values/vmaas-services.yaml would
	// remove virtual-instance-controller, vm-images, vm-image-controller and
	// sg-shard until that task ran again.
	if !containsValues(values, vmaasServicesValues) {
		enabled, err := vmaasServicesEnabledOnRelease(client, "inventory", "launchlayer-dh")
		if err != nil {
			return err
		}
		if enabled {
			log.Notice("deploy-launch-layer-dh: the live inventory release has the VMaaS services enabled; keeping values/vmaas-services.yaml layered in")
			values = append(values, withNICoSite([]string{vmaasServicesValues}, site)...)
		}
	}
	routePullSecret := ""
	if network.Provider == "modeled-dpf" {
		routePullSecret = network.RoutePullSecretName
	}
	if err := deployReleaseWithRetry(client, release{
		name: "inventory", namespace: "launchlayer-dh",
		chartRef: DefaultChartRef, version: DefaultVersion,
		override:        selection,
		routePullSecret: routePullSecret,
		routeImage:      network.RouteImage,
		values:          values,
	}, 3, ApplyCNPGResources); err != nil {
		return err
	}
	// The controller's Multus attachment (baremetal-instance-controller.yaml)
	// is useless until the lab router advertises it and PXE can route back
	// to tenants -- wire that up as part of the same deploy.
	if network.Provider == "modeled-dpf" {
		return runDPFTenantNetwork(client, network, "verify")
	}
	return ConfigureNICoLocalTenantNetwork(client)
}

// DeployLaunchLayerCSC installs/upgrades the CSC-tier "csc" Helm release:
// settings, tenant-mgmt, vpc, sg, compute-api, events, events-monitor, layered
// onto launch-layer-disable-all + csc-global (its own global.* block --
// this is a SEPARATE release from "inventory" and does not inherit
// inventory.yaml's global: block). Requires DeployCNPGSharedCluster and
// the vault-secrets-operator release to have already run. Idempotent.
//
// settings.bootstrapJob is post-install-only (a real chart limitation): if
// this release is ever re-run against an already-installed release with
// bootstrap toggled on afterward, the Job will NOT re-fire -- fall back to
// `helm template ... | kubectl apply -f -` by hand in that case.
// Retries on failure -- see DeployLaunchLayerDH's doc comment for why.
// keycloakSecretsDir and ngcLaunchlayerAPIKey are threaded through to each
// ApplyCSCResources preflight retry -- see that function's doc comment.
func DeployLaunchLayerCSC(client nico.Client, keycloakSecretsDir, ngcLaunchlayerAPIKey string, overrides ...nico_types.HelmReleaseOverride) error {
	var selection nico_types.HelmReleaseOverride
	if len(overrides) > 0 {
		selection = overrides[0]
	}
	return deployReleaseWithRetry(client, release{
		name: "csc", namespace: "launchlayer-csc",
		chartRef: DefaultChartRef, version: DefaultVersion,
		override: selection,
		values: []string{
			launchLayerDisableAllValues,
			cscGlobalValues,
			settingsValues,
			tenantMgmtValues,
			vpcValues,
			sgValues,
			computeAPIValues,
			eventsValues,
			eventsMonitorValues,
		},
	}, 3, func(c nico.Client) error { return ApplyCSCResources(c, keycloakSecretsDir, ngcLaunchlayerAPIKey) })
}

// deployReleaseWithRetry retries deployRelease on failure -- see
// DeployLaunchLayerDH's doc comment. Safe because deployRelease's own
// pending-release and hook-Job cleanup make each attempt start clean.
//
// Runs preflight immediately before every attempt (including the first),
// not just once up front. Found live: CNPG can re-apply a STALE, cached
// managed-role password on its own periodic reconcile loop well after
// ApplyCNPGResources/ApplyCSCResources already force-reconciled and
// verified a real psql connection -- a pre-upgrade migrate-database hook
// Job kept failing Postgres auth minutes later even though a fresh,
// independent psql check against the exact same secret content (including
// one using native Kubernetes secretKeyRef injection, ruling out any
// shell/encoding difference) succeeded immediately before and after.
// Re-running the reconcile+verify step right before each Helm attempt
// closes that window instead of trusting a check that may already be
// stale by the time Helm's hook actually runs.
func deployReleaseWithRetry(client nico.Client, r release, attempts int, preflight func(nico.Client) error) error {
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			time.Sleep(10 * time.Second)
		}
		if preflight != nil {
			if lastErr = preflight(client); lastErr != nil {
				continue
			}
		}
		if lastErr = deployRelease(client, r); lastErr == nil {
			return nil
		}
	}
	return fmt.Errorf("deploy Helm release %s after %d attempts: %w", r.name, attempts, lastErr)
}

// deployRelease runs one idempotent `helm upgrade --install`, replicating
// pkg/dsx/nico's deployChartRemote pending-release cleanup (same as
// pkg/dsx/eventbus.deployRelease) so a release interrupted mid-install
// doesn't wedge future runs.
func deployRelease(client nico.Client, r release) error {
	script, env := launchLayerReleaseScript(r)
	return client.RunScript(script, env)
}

func launchLayerReleaseScript(r release) (string, map[string]string) {
	const timeoutSeconds = 300
	r.chartRef, r.version = r.override.Resolve(r.chartRef, r.version)
	log.Notice("launch-layer release", "release", r.name, "namespace", r.namespace, "chart", r.chartRef, "version", r.version)
	env := map[string]string{}
	var script strings.Builder

	valuesArgs := make([]string, 0, len(r.values))
	for i, content := range r.values {
		if strings.TrimSpace(content) == "" {
			continue
		}
		key := fmt.Sprintf("DANTE_LAUNCH_LAYER_VALUES_%s_%d", releaseEnvKey(r.name), i)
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

	// This chart's hook Jobs (e.g. *-migrate-database) have no
	// helm.sh/hook-delete-policy annotation, so Helm's default behavior
	// leaves a FAILED hook Job's pod in place on the next upgrade instead
	// of deleting and recreating it -- confirmed live: a rerun of this
	// release kept reporting the exact same stale "password authentication
	// failed" from the earlier attempt's already-dead pod, because the Job
	// was never actually recreated with the now-current Secret content.
	// Explicitly clear any leftover Jobs first so each attempt starts from
	// a real, fresh pod. (Helm marks its hooks with the "helm.sh/hook"
	// ANNOTATION, not a label -- an earlier version of this cleanup used
	// "-l helm.sh/hook" as a label selector, which matches nothing and was
	// a silent no-op; delete everything in the namespace instead, since
	// every Job here is one of this release's own ephemeral hooks.)
	fmt.Fprintf(&script, "microk8s kubectl -n %s delete jobs --all --ignore-not-found >/dev/null 2>&1 || true\n",
		shellQuote(r.namespace))

	helmArgs := []string{"upgrade", "--install", r.name, r.chartRef, "--namespace", r.namespace, "--create-namespace"}
	if r.version != "" {
		helmArgs = append(helmArgs, "--version", r.version)
	}
	helmArgs = append(helmArgs, valuesArgs...)
	for _, file := range r.override.ValuesFiles {
		helmArgs = append(helmArgs, "-f", file)
	}
	helmArgs = append(helmArgs, "--wait", "--timeout", strconv.Itoa(timeoutSeconds)+"s")
	if r.routePullSecret != "" {
		// Rendered manifests already contain the selected chart's complete pull
		// secret list, including private VMaaS and caller values. Append only to
		// the actual route controller, without replacing Helm's arrays.
		env["DANTE_ROUTE_PULL_SECRET_RENDERER"] = dpfRoutePullSecretScript
		script.WriteString("umask 077\nDANTE_ROUTE_RENDER_DIR=$(mktemp -d)\ntrap 'rm -rf -- \"$DANTE_ROUTE_RENDER_DIR\"' EXIT\n")
		script.WriteString("printf '%s' \"$DANTE_ROUTE_PULL_SECRET_RENDERER\" > \"$DANTE_ROUTE_RENDER_DIR/render.py\"\n")
		script.WriteString("printf '%s\\n' '#!/bin/sh' 'exec python3 \"$(dirname \"$0\")/render.py\" \"$@\"' > \"$DANTE_ROUTE_RENDER_DIR/render\"\nchmod 700 \"$DANTE_ROUTE_RENDER_DIR/render\"\n")
		helmArgs = append(helmArgs, "--post-renderer", "${DANTE_ROUTE_RENDER_DIR}/render", "--post-renderer-args", r.routePullSecret, "--post-renderer-args", r.routeImage)
	}

	// "|| HELM_STATUS=$?": under this script's set -euo pipefail, a bare
	// failing helm command would kill the script immediately, before ever
	// reaching the diagnostics below -- the "|| assignment" form is a
	// tested command (part of an OR list) and is exempt from set -e.
	script.WriteString("HELM_STATUS=0\nhelm")
	for _, arg := range helmArgs {
		if strings.HasPrefix(arg, "${") {
			script.WriteString(" " + arg)
		} else {
			script.WriteString(" " + shellQuote(arg))
		}
	}
	script.WriteString(" || HELM_STATUS=$?\n")

	// On failure, dump logs from any failed pre-upgrade/pre-install hook
	// Job pods in this namespace before propagating the error -- a bare
	// "BackoffLimitExceeded" from helm gives no clue why the Job actually
	// failed (auth, migration SQL error, etc.), and this namespace's pods
	// get garbage-collected on the next retry.
	fmt.Fprintf(&script, `if [ "$HELM_STATUS" -ne 0 ]; then
  echo "-- diagnostics: failed/crashlooping pod logs in namespace %s --" >&2
  for pod in $(microk8s kubectl -n %s get pods --no-headers 2>/dev/null | awk '$3 !~ /Running|Completed/ {print $1}'); do
    echo "---- $pod env sourcing ----" >&2
    microk8s kubectl -n %s get pod "$pod" -o jsonpath='{range .spec.containers[*].envFrom[*].secretRef}{.name}{"\n"}{end}{range .spec.containers[*].env[*]}{.name}{"="}{.valueFrom.secretKeyRef.name}{"/"}{.valueFrom.secretKeyRef.key}{"\n"}{end}' >&2 2>&1 || true
    echo "---- $pod logs ----" >&2
    microk8s kubectl -n %s logs "$pod" --tail=50 >&2 2>&1 || true
  done
  exit "$HELM_STATUS"
fi
`, r.namespace, r.namespace, r.namespace, r.namespace)

	return script.String(), env
}

func releaseEnvKey(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// vmaasServiceComponents are the chart components values/vmaas-services.yaml
// enables; any of them enabled on the live release means the site runs the
// VMaaS stack.
var vmaasServiceComponents = []string{"virtualInstanceController", "vmImageController", "vmImages", "sgShard"}

// vmaasServicesEnabledOnRelease reports whether the live Helm release already
// has any VMaaS service component enabled. A missing release is "not enabled".
func vmaasServicesEnabledOnRelease(client nico.Client, release, namespace string) (bool, error) {
	output, err := client.RunScriptCapture(`
if helm status "${DANTE_RELEASE}" -n "${DANTE_NAMESPACE}" >/dev/null 2>&1; then
  helm get values "${DANTE_RELEASE}" -n "${DANTE_NAMESPACE}" -o json 2>/dev/null || echo '{}'
else
  echo '{}'
fi
`, map[string]string{"DANTE_RELEASE": release, "DANTE_NAMESPACE": namespace})
	if err != nil {
		return false, fmt.Errorf("launchlayer: read live %s/%s values: %w", namespace, release, err)
	}
	return vmaasServicesEnabledInValues(output), nil
}

// vmaasServicesEnabledInValues inspects a release's values JSON (the last
// JSON object in the output) for an enabled VMaaS component.
func vmaasServicesEnabledInValues(output string) bool {
	start := strings.Index(output, "{")
	end := strings.LastIndex(output, "}")
	if start < 0 || end <= start {
		return false
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(output[start:end+1]), &values); err != nil {
		return false
	}
	for _, component := range vmaasServiceComponents {
		section, ok := values[component].(map[string]any)
		if !ok {
			continue
		}
		if enabled, ok := section["enabled"].(bool); ok && enabled {
			return true
		}
	}
	return false
}

func containsValues(values []string, wanted string) bool {
	for _, v := range values {
		if v == wanted {
			return true
		}
	}
	return false
}

func validateCNPGValuesFiles(files []string) error {
	for _, file := range files {
		if !path.IsAbs(file) || path.Clean(file) != file || strings.ContainsAny(file, "\x00\r\n") {
			return fmt.Errorf("CNPG values_files requires clean absolute paths on the target host: %q", file)
		}
	}
	return nil
}
