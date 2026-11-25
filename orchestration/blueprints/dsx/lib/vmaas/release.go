// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	valuetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
	"path"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// release describes one Helm release this package installs. Same small
// self-contained pattern as pkg/dsx/launchlayer and pkg/dsx/eventbus.
type release struct {
	// prepareChartScript runs against the same staged chart used for installation.
	prepareChartScript string
	valuesFiles        []string
	// finalValues enforces the temporary first-install FRR CRD bootstrap guard.
	finalValues []string
	name        string
	namespace   string
	chartRef    string
	version     string
	values      []string
	// chartValuesFiles are values files shipped inside the chart itself
	// (e.g. ovn-kubernetes' values-vmaas-no-dpu-ovn-ic.yaml and
	// values-images.yaml). The chart is pulled and untarred first and these
	// are passed with -f before the inline values, which is how dsx-sbom's
	// ArgoCD Applications reference them (helm.valueFiles).
	chartValuesFiles []string
	// tenant, when true, installs into the tenant cluster through the
	// kubeconfig ensureTenantKubeconfig wrote at tenantKubeconfigPath
	// instead of the host MicroK8s cluster.
	tenant bool
	// repo, when set, is `helm repo add`ed (idempotently) before the pull/
	// install so charts outside the NGC vmaas-dev repo (longhorn,
	// gpu-operator) resolve on a fresh admin host.
	repo helmRepo
	// noWait skips --wait. Tenant-side releases are installed before the
	// first worker exists, so nothing can become Ready yet; they are checked
	// by validate-vmaas-tenant once the worker joined.
	noWait bool
}

// helmRepo names a chart repository to register before installing.
type helmRepo struct {
	name string
	url  string
}

// tenantKubeconfigPath is where the tenant admin kubeconfig is extracted on
// the admin host (relative to $HOME). Mode 0600; the same host already holds
// the MicroK8s admin credentials.
const tenantKubeconfigPath = ".dante/vmaas/tenant-admin.conf"

// tenantKubeconfigExpr is the shell expression for that path.
const tenantKubeconfigExpr = `"${HOME}/` + tenantKubeconfigPath + `"`

// kubectlFallback defines kubectl as `microk8s kubectl` on hosts without a
// standalone kubectl binary (a fresh station has only the snap; a
// developer box may have ~/.local/bin/kubectl). Both accept --kubeconfig.
const kubectlFallback = `command -v kubectl >/dev/null 2>&1 || kubectl() { microk8s kubectl "$@"; }` + "\n"

// deployRelease runs one idempotent `helm upgrade --install`, clearing an
// interrupted (pending-*) release first and dumping failed pod logs on
// error, mirroring launchlayer.deployRelease.
func deployRelease(client nico.Client, r release) error {
	if err := validateValuesFiles(r.valuesFiles); err != nil {
		return err
	}
	script, env := releaseScript(r)
	return client.RunScript(script, env)
}

// releaseScript renders the shell for deployRelease and the env carrying
// the inline values files.
func releaseScript(r release) (string, map[string]string) {
	const timeoutSeconds = 600
	env := map[string]string{}
	var script strings.Builder
	script.WriteString(`export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"` + "\n")
	script.WriteString(kubectlFallback)
	kubectl := "microk8s kubectl"
	// The tenant is always addressed with an explicit --kubeconfig (helm and
	// kubectl): on a MicroK8s host `kubectl` is typically a wrapper for
	// `microk8s kubectl`, which ignores the KUBECONFIG variable and would act
	// on the host cluster instead (seen live).
	var kubeconfigArgs []string
	if r.tenant {
		script.WriteString("tenant_kubeconfig=" + tenantKubeconfigExpr + "\n")
		script.WriteString(`[ -s "$tenant_kubeconfig" ] || { echo "PRECONDITION FAILED: tenant kubeconfig $tenant_kubeconfig missing (install-vmaas-tenant-sdn extracts it)" >&2; exit 1; }` + "\n")
		kubectl = `kubectl --kubeconfig "$tenant_kubeconfig"`
		kubeconfigArgs = []string{"--kubeconfig", "${tenant_kubeconfig}"}
	}

	if r.repo.name != "" {
		fmt.Fprintf(&script, "helm repo add %s %s --force-update >/dev/null\nhelm repo update %s >/dev/null\n",
			shellQuote(r.repo.name), shellQuote(r.repo.url), shellQuote(r.repo.name))
	}
	chartRef := r.chartRef
	var valuesArgs []string
	if len(r.chartValuesFiles) > 0 || r.prepareChartScript != "" {
		chartName := path.Base(strings.TrimSuffix(r.chartRef, "/"))
		pullArgs := "helm pull " + shellQuote(r.chartRef)
		if r.version != "" {
			pullArgs += " --version " + shellQuote(r.version)
		}
		fmt.Fprintf(&script, "chart_dir=\"$(mktemp -d)\"\ntrap 'rm -rf \"$chart_dir\"' EXIT\n%s --untar --untardir \"$chart_dir\"\n", pullArgs)
		chartRef = "${chart_dir}/" + chartName
		for _, file := range r.chartValuesFiles {
			fmt.Fprintf(&script, "[ -f %s/%s ] || { echo \"PRECONDITION FAILED: chart %s %s ships no %s\" >&2; exit 1; }\n",
				chartRef, shellQuote(file), r.chartRef, r.version, file)
			valuesArgs = append(valuesArgs, "-f", chartRef+"/"+file)
		}
	}
	if r.prepareChartScript != "" {
		script.WriteString(r.prepareChartScript)
	}
	inlineIndex := 0
	appendInlineValues := func(values []string) {
		for _, content := range values {
			if strings.TrimSpace(content) == "" {
				continue
			}
			key := fmt.Sprintf("DANTE_VMAAS_VALUES_%s_%d", releaseEnvKey(r.name), inlineIndex)
			inlineIndex++
			env[key] = content
			file := fmt.Sprintf("${%s_file}", key)
			fmt.Fprintf(&script, "%s_file=\"$(mktemp)\"\n", key)
			fmt.Fprintf(&script, "printf '%%s' \"${%s}\" > %s\n", key, file)
			valuesArgs = append(valuesArgs, "-f", file)
		}
	}
	appendInlineValues(r.values)
	for _, file := range r.valuesFiles {
		fmt.Fprintf(&script, "[ -f %s ] && [ -r %s ] || { echo %s >&2; exit 1; }\n", shellQuote(file), shellQuote(file), shellQuote("VMaaS values file is missing or unreadable: "+file))
		valuesArgs = append(valuesArgs, "-f", file)
	}
	appendInlineValues(r.finalValues)

	helmKubeconfig := strings.Join(kubeconfigArgs, " ")
	fmt.Fprintf(&script, `release_status="$(
	helm %s status %s --namespace %s --output json 2>/dev/null |
		python3 -c 'import json, sys; print(json.load(sys.stdin).get("info", {}).get("status", ""))' 2>/dev/null ||
		true
)"
case "${release_status}" in
pending-install|pending-upgrade|pending-rollback)
	echo %s
	helm %s uninstall %s --namespace %s --wait --timeout %ds
	;;
esac
`,
		helmKubeconfig, shellQuote(r.name), shellQuote(r.namespace),
		shellQuote("Removing interrupted Helm release "+r.name),
		helmKubeconfig, shellQuote(r.name), shellQuote(r.namespace), timeoutSeconds,
	)

	helmArgs := append(append([]string{}, kubeconfigArgs...), "upgrade", "--install", r.name, chartRef, "--namespace", r.namespace, "--create-namespace")
	if r.version != "" && len(r.chartValuesFiles) == 0 && r.prepareChartScript == "" {
		helmArgs = append(helmArgs, "--version", r.version)
	}
	helmArgs = append(helmArgs, valuesArgs...)
	if !r.noWait {
		helmArgs = append(helmArgs, "--wait")
	}
	helmArgs = append(helmArgs, "--timeout", strconv.Itoa(timeoutSeconds)+"s")

	script.WriteString("HELM_STATUS=0\nhelm")
	for _, arg := range helmArgs {
		if strings.HasPrefix(arg, "${") {
			script.WriteString(" " + arg)
		} else {
			script.WriteString(" " + shellQuote(arg))
		}
	}
	script.WriteString(" || HELM_STATUS=$?\n")

	fmt.Fprintf(&script, `if [ "$HELM_STATUS" -ne 0 ]; then
  echo "-- diagnostics: non-running pods in namespace %s --" >&2
  for pod in $(%s -n %s get pods --no-headers 2>/dev/null | awk '$3 !~ /Running|Completed/ {print $1}'); do
    echo "---- $pod ----" >&2
    %s -n %s describe pod "$pod" 2>&1 | tail -20 >&2 || true
    %s -n %s logs "$pod" --all-containers --tail=50 >&2 2>&1 || true
  done
  exit "$HELM_STATUS"
fi
`, r.namespace, kubectl, r.namespace, kubectl, r.namespace, kubectl, r.namespace)

	return script.String(), env
}

func releaseEnvKey(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func validateValuesFiles(files []string) error {
	for _, file := range files {
		if !path.IsAbs(file) || path.Clean(file) != file || strings.ContainsAny(file, "\x00\r\n") {
			return fmt.Errorf("VMaaS values_files requires clean absolute paths on the target host: %q", file)
		}
	}
	return nil
}

func validateReleaseOverrides(overrides map[string]valuetypes.ReleaseValues, names ...string) error {
	allowed := make(map[string]bool, len(names))
	for _, name := range names {
		allowed[name] = true
	}
	for name, override := range overrides {
		if !allowed[name] {
			return fmt.Errorf("unknown VMaaS release override %q; expected one of %s", name, strings.Join(names, ", "))
		}
		if err := validateValuesFiles(override.ValuesFiles); err != nil {
			return fmt.Errorf("release %s: %w", name, err)
		}
	}
	return nil
}
