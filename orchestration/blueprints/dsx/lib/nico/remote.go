// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management"
	"path"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"gopkg.in/yaml.v3"
)

func (c Client) remoteScript(script string, env map[string]string) (string, error) {
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return "", err
	}
	var (
		output []byte
		err    error
	)
	script, env, err = c.wrapChartScript(script, env)
	if err != nil {
		return "", err
	}
	script = "set -euo pipefail\nexport PATH=\"${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}\"\n" + management.Environment(c.kubeconfigPath) + script
	if len(env) > 0 {
		output, err = dante_ssh.RunScriptStreamingWithEnv(c.sshClient, script, env)
	} else {
		output, err = dante_ssh.RunScriptStreaming(c.sshClient, script)
	}
	return string(output), err
}

// remoteScriptCapture executes a control-plane helper without streaming its
// output into the active task report. Endpoint-forward supervisors use this
// for their long-lived wait/restart commands so an expected SSH shutdown does
// not add false warnings or error reasons to an otherwise successful task.
func (c Client) remoteScriptCapture(script string, env map[string]string) (string, error) {
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return "", err
	}
	var wrapErr error
	script, env, wrapErr = c.wrapChartScript(script, env)
	if wrapErr != nil {
		return "", wrapErr
	}
	script = "set -euo pipefail\nexport PATH=\"${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}\"\n" + management.Environment(c.kubeconfigPath) + script
	output, err := dante_ssh.RunScriptCaptureWithEnv(c.sshClient, script, env)
	return string(output), err
}

func (c Client) withRemoteKubeconfig(script string) string {
	if strings.TrimSpace(c.kubeconfigPath) == "" {
		return script
	}
	return "export KUBECONFIG=" + shellQuote(c.kubeconfigPath) + "\n" + script
}

func (c Client) configureRemote(req ConfigureRequest) (ConfigureResult, error) {
	root := path.Clean(strings.TrimSpace(req.SourcePath))
	if root == "." || root == "" {
		return ConfigureResult{}, fmt.Errorf("NICo source path is required")
	}
	configDir := strings.TrimSpace(req.ConfigDirectory)
	if configDir == "" {
		configDir = path.Join(root, "helm-prereqs", "values")
	} else if !path.IsAbs(configDir) {
		configDir = path.Join(root, configDir)
	}
	// Resolve the explicit Flow layout on the remote filesystem, as the local client does.
	flowValues := strings.TrimSpace(req.FlowValuesPath)
	if flowValues == "" {
		flowValues = path.Join(FlowChartPath, "values.yaml")
	}
	if !path.IsAbs(flowValues) {
		flowValues = path.Join(root, flowValues)
	}
	result := ConfigureResult{
		SourcePath: root,
		Paths: ConfigPaths{
			Prerequisites: path.Join(path.Dir(configDir), "values.yaml"),
			Core:          path.Join(configDir, "nico-core.yaml"),
			REST:          path.Join(configDir, "nico-rest.yaml"),
			Flow:          flowValues,
			SiteAgent:     path.Join(configDir, "nico-site-agent.yaml"),
			MetalLB:       path.Join(configDir, "metallb-config.yaml"),
		},
	}
	if strings.TrimSpace(req.FlowValuesPath) == "" {
		// NICo moved the Flow chart from helm/charts/nico-flow to helm/nico-flow.
		// Use the current location, or the earlier one for an older checkout.
		legacyFlow := path.Join(root, LegacyFlowChartPath, "values.yaml")
		probe := fmt.Sprintf("if [ ! -f %s ] && [ -f %s ]; then echo DANTE_NICO_FLOW_LAYOUT=legacy; fi\n",
			shellQuote(result.Paths.Flow), shellQuote(legacyFlow))
		if output, err := c.remoteScriptCapture(probe, nil); err != nil {
			return ConfigureResult{}, fmt.Errorf("locate NICo Flow chart in remote checkout: %w", err)
		} else if strings.Contains(output, "DANTE_NICO_FLOW_LAYOUT=legacy") {
			result.Paths.Flow = legacyFlow
		}
	}

	required := []string{path.Join(root, "helm", "Chart.yaml")}
	if req.RequireAll {
		required = append(required, result.Paths.Prerequisites, result.Paths.Core, result.Paths.REST, result.Paths.Flow, result.Paths.SiteAgent, result.Paths.MetalLB)
	}
	var checks strings.Builder
	fmt.Fprintf(&checks, "[ -d %s ] || { echo %s >&2; exit 1; }\n", shellQuote(root), shellQuote("NICo source path is not a directory: "+root))
	for _, file := range required {
		fmt.Fprintf(&checks, "[ -f %s ] || { echo %s >&2; exit 1; }\n", shellQuote(file), shellQuote("NICo configuration file not found: "+file))
	}
	if _, err := c.remoteScript(checks.String(), nil); err != nil {
		return ConfigureResult{}, fmt.Errorf("configure NICo from remote checkout: %w", err)
	}
	return result, nil
}

func (c Client) deployChartRemote(req ChartRequest) (PhaseResult, error) {
	chartPath := path.Clean(strings.TrimSpace(req.ChartPath))
	if chartPath == "." || chartPath == "" {
		return PhaseResult{}, fmt.Errorf("NICo chart path is required")
	}
	timeout := req.TimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	args := []string{"upgrade", "--install", req.Name, chartPath, "--namespace", req.Namespace, "--create-namespace"}
	if req.Version != "" {
		args = append(args, "--version", req.Version)
	}
	defaultValuesYAML := ""
	if len(req.DefaultValues) > 0 {
		raw, err := yaml.Marshal(expandDottedValues(req.DefaultValues))
		if err != nil {
			return PhaseResult{}, fmt.Errorf("encode NICo default Helm values: %w", err)
		}
		defaultValuesYAML = string(raw)
	}
	valuesYAML := ""
	if len(req.Values) > 0 {
		raw, err := yaml.Marshal(expandDottedValues(req.Values))
		if err != nil {
			return PhaseResult{}, fmt.Errorf("encode NICo Helm values: %w", err)
		}
		valuesYAML = string(raw)
	}
	args = append(args, helmValuesFileArguments(defaultValuesYAML != "", req.ValuesPath, valuesYAML != "")...)
	if req.Wait {
		args = append(args, "--wait")
	}
	if req.WaitJobs {
		args = append(args, "--wait-for-jobs")
	}
	args = append(args, "--timeout", strconv.Itoa(timeout)+"s")
	var script strings.Builder
	fmt.Fprintf(&script, "[ -f %s ] || { echo %s >&2; exit 1; }\n", shellQuote(path.Join(chartPath, "Chart.yaml")), shellQuote("NICo chart does not contain Chart.yaml: "+chartPath))
	if req.ValuesPath != "" {
		fmt.Fprintf(&script, "[ -f %s ] || { echo %s >&2; exit 1; }\n", shellQuote(req.ValuesPath), shellQuote("NICo values file not found: "+req.ValuesPath))
	}
	for _, namespace := range req.RequiredNamespaces {
		namespace = strings.TrimSpace(namespace)
		if namespace == "" {
			continue
		}
		fmt.Fprintf(&script, "kubectl create namespace %s --dry-run=client -o yaml | kubectl apply -f -\n", shellQuote(namespace))
		fmt.Fprintf(&script, "kubectl label namespace %s %s --overwrite\n",
			shellQuote(namespace), shellQuote("app.kubernetes.io/managed-by=Helm"))
		fmt.Fprintf(&script, "kubectl annotate namespace %s %s %s --overwrite\n",
			shellQuote(namespace),
			shellQuote("meta.helm.sh/release-name="+req.Name),
			shellQuote("meta.helm.sh/release-namespace="+req.Namespace))
	}
	fmt.Fprintf(&script, `release_status="$(
	helm status %s --namespace %s --output json 2>/dev/null |
		python3 -c 'import json, sys; print(json.load(sys.stdin).get("info", {}).get("status", ""))' 2>/dev/null ||
		true
)"
case "${release_status}" in
pending-install|pending-upgrade|pending-rollback)
	echo %s
	helm uninstall %s --namespace %s --wait --timeout %s
	;;
esac
`,
		shellQuote(req.Name),
		shellQuote(req.Namespace),
		shellQuote("Removing interrupted Helm release "+req.Name),
		shellQuote(req.Name),
		shellQuote(req.Namespace),
		shellQuote(strconv.Itoa(timeout)+"s"),
	)
	env := map[string]string{}
	if defaultValuesYAML != "" {
		script.WriteString("dante_default_values_file=\"$(mktemp)\"\n")
		env["DANTE_NICO_DEFAULT_HELM_VALUES"] = defaultValuesYAML
	}
	if valuesYAML != "" {
		script.WriteString("dante_values_file=\"$(mktemp)\"\n")
		env["DANTE_NICO_HELM_VALUES"] = valuesYAML
	}
	if defaultValuesYAML != "" || valuesYAML != "" {
		script.WriteString("trap 'rm -f \"${dante_default_values_file:-}\" \"${dante_values_file:-}\"' EXIT\n")
	}
	if defaultValuesYAML != "" {
		script.WriteString("printf '%s' \"${DANTE_NICO_DEFAULT_HELM_VALUES}\" >\"${dante_default_values_file}\"\n")
	}
	if valuesYAML != "" {
		script.WriteString("printf '%s' \"${DANTE_NICO_HELM_VALUES}\" >\"${dante_values_file}\"\n")
	}
	helmArgs := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == `"${dante_default_values_file}"` || arg == `"${dante_values_file}"` {
			helmArgs = append(helmArgs, arg)
		} else {
			helmArgs = append(helmArgs, shellQuote(arg))
		}
	}
	script.WriteString("helm " + strings.Join(helmArgs, " ") + "\n")
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script.String()), env); err != nil {
		return PhaseResult{}, fmt.Errorf("deploy NICo Helm chart on remote host: %w", err)
	}
	return PhaseResult{
		Phase: req.Name, Release: req.Name, Namespace: req.Namespace,
		ChartPath: chartPath, ValuesPath: req.ValuesPath, Managed: true,
	}, nil
}

func helmValuesFileArguments(hasDefaults bool, valuesPath string, hasInlineValues bool) []string {
	args := []string{}
	if hasDefaults {
		args = append(args, "--values", `"${dante_default_values_file}"`)
	}
	if valuesPath != "" {
		args = append(args, "--values", valuesPath)
	}
	if hasInlineValues {
		args = append(args, "--values", `"${dante_values_file}"`)
	}
	return args
}

func (c Client) validateRemote(req ValidationRequest) (ValidationResult, error) {
	var script strings.Builder
	script.WriteString(`
snapshot_namespace() {
	namespace="$1"
	kubectl get pods -n "${namespace}" --no-headers 2>/dev/null |
		awk '
			$3!="Completed" && $3!="Succeeded" {
				count++
				restarts += $4
				if ($3=="Running" && $2 ~ /^[0-9]+\/[0-9]+$/) {
					split($2,a,"/")
					if (a[1]==a[2]) ready++
				}
			}
			END {printf "%d,%d,%d", count+0, ready+0, restarts+0}
		'
}

snapshot_resource() {
	kind="$1"
	namespace="$2"
	name="$3"
	require_endpoints="$4"
	resource="$(kubectl get "${kind}" "${name}" -n "${namespace}" -o json 2>/dev/null)" || {
		printf '0,0,0,not found'
		return
	}
	case "${kind,,}" in
		deployment|statefulset)
			desired="$(printf '%s' "${resource}" | jq -r '.spec.replicas // 0')"
			ready="$(printf '%s' "${resource}" | jq -r '.status.readyReplicas // 0')"
			generation="$(printf '%s' "${resource}" | jq -r '.metadata.generation // 0')"
			observed="$(printf '%s' "${resource}" | jq -r '.status.observedGeneration // 0')"
			passed=0
			[ "${desired}" -gt 0 ] && [ "${ready}" -ge "${desired}" ] && [ "${observed}" -ge "${generation}" ] && passed=1
			printf '%s,%s,%s,ready replicas %s/%s; observed generation %s/%s' "${desired}" "${ready}" "${passed}" "${ready}" "${desired}" "${observed}" "${generation}"
			;;
		daemonset)
			desired="$(printf '%s' "${resource}" | jq -r '.status.desiredNumberScheduled // 0')"
			ready="$(printf '%s' "${resource}" | jq -r '.status.numberReady // 0')"
			updated="$(printf '%s' "${resource}" | jq -r '.status.updatedNumberScheduled // 0')"
			generation="$(printf '%s' "${resource}" | jq -r '.metadata.generation // 0')"
			observed="$(printf '%s' "${resource}" | jq -r '.status.observedGeneration // 0')"
			passed=0
			[ "${desired}" -gt 0 ] && [ "${ready}" -ge "${desired}" ] && [ "${updated}" -ge "${desired}" ] && [ "${observed}" -ge "${generation}" ] && passed=1
			printf '%s,%s,%s,ready pods %s/%s; updated %s/%s; observed generation %s/%s' "${desired}" "${ready}" "${passed}" "${ready}" "${desired}" "${updated}" "${desired}" "${observed}" "${generation}"
			;;
		service)
			if [ "${require_endpoints}" != true ]; then
				printf '1,1,1,Service exists; endpoints not required'
				return
			fi
			ready="$(kubectl get endpointslices.discovery.k8s.io -n "${namespace}" -l "kubernetes.io/service-name=${name}" -o json 2>/dev/null | jq '[.items[].endpoints[]? | select(.conditions.ready != false)] | length' 2>/dev/null || printf '0')"
			if [ "${ready:-0}" -eq 0 ]; then
				ready="$(kubectl get endpoints "${name}" -n "${namespace}" -o json 2>/dev/null | jq '[.subsets[]?.addresses[]?] | length' 2>/dev/null || printf '0')"
			fi
			passed=0
			[ "${ready:-0}" -gt 0 ] && passed=1
			printf '1,%s,%s,ready endpoints %s' "${ready:-0}" "${passed}" "${ready:-0}"
			;;
		*)
			printf '0,0,0,unsupported resource kind'
			;;
	esac
}
`)
	for index, check := range req.Namespaces {
		fmt.Fprintf(&script, `
DANTE_NICO_FIRST_%d="$(snapshot_namespace %s)"
`, index, shellQuote(check.Name))
	}
	fmt.Fprintf(&script, `
if [ %d -gt 0 ]; then
	sleep %d
fi
`, req.StabilitySeconds, req.StabilitySeconds)
	for index, check := range req.Namespaces {
		fmt.Fprintf(&script, `
first_snapshot="${DANTE_NICO_FIRST_%d}"
second_snapshot="$(snapshot_namespace %s)"
stable=0
if [ "${first_snapshot}" = "${second_snapshot}" ]; then
	stable=1
fi
printf 'DANTE_NICO_NAMESPACE_%d=%%s,%%s\n' "${second_snapshot}" "${stable}"
`, index, shellQuote(check.Name), index)
	}
	for index, check := range req.Resources {
		fmt.Fprintf(&script, `
printf 'DANTE_NICO_RESOURCE_%d=%%s\n' "$(snapshot_resource %s %s %s %s)"
`, index, shellQuote(check.Kind), shellQuote(check.Namespace), shellQuote(check.Name), shellQuote(strconv.FormatBool(check.RequireEndpoints)))
	}
	output, err := c.remoteScript(c.withRemoteKubeconfig(script.String()), nil)
	if err != nil {
		return ValidationResult{}, fmt.Errorf("validate NICo readiness on remote host: %w", err)
	}
	return validationResultFromRemoteOutput(req, output, dante_exec.DefaultExecMode == "dry-run"), nil
}

func validationResultFromRemoteOutput(req ValidationRequest, output string, dryRun bool) ValidationResult {
	result := ValidationResult{
		Passed: true, Namespaces: make([]NamespaceResult, 0, len(req.Namespaces)),
		Resources: make([]ResourceResult, 0, len(req.Resources)),
	}
	for index, check := range req.Namespaces {
		podCount, readyCount := 0, 0
		value := remoteMarker(output, fmt.Sprintf("DANTE_NICO_NAMESPACE_%d", index))
		stable := false
		if parts := strings.Split(value, ","); len(parts) == 4 {
			podCount, _ = strconv.Atoi(parts[0])
			readyCount, _ = strconv.Atoi(parts[1])
			stable = parts[3] == "1"
		}
		if dryRun {
			podCount, readyCount = 1, 1
			stable = true
		}
		passed := (podCount > 0 && podCount == readyCount && stable) || !check.Required
		message := fmt.Sprintf("%d/%d pod(s) running and ready; stable=%t", readyCount, podCount, stable)
		result.Namespaces = append(result.Namespaces, NamespaceResult{
			Name: check.Name, PodCount: podCount, ReadyPodCount: readyCount,
			Passed: passed, Message: message,
		})
		if !passed {
			result.Passed = false
		}
	}
	for index, check := range req.Resources {
		desired, ready := 0, 0
		passed := false
		message := "validation output was unavailable"
		value := remoteMarker(output, fmt.Sprintf("DANTE_NICO_RESOURCE_%d", index))
		if parts := strings.SplitN(value, ",", 4); len(parts) == 4 {
			desired, _ = strconv.Atoi(parts[0])
			ready, _ = strconv.Atoi(parts[1])
			passed = parts[2] == "1"
			message = parts[3]
		}
		if dryRun {
			desired, ready, passed, message = 1, 1, true, "dry-run resource readiness"
		}
		passed = passed || !check.Required
		result.Resources = append(result.Resources, ResourceResult{
			Component: check.Component, Kind: check.Kind, Namespace: check.Namespace, Name: check.Name,
			Desired: desired, Ready: ready, Passed: passed, Message: message,
		})
		if !passed {
			result.Passed = false
		}
	}
	return result
}

func (c Client) deployRESTRemote(req RESTRequest) (PhaseResult, error) {
	chartPath := path.Clean(strings.TrimSpace(req.ChartPath))
	if chartPath == "." || chartPath == "" {
		return PhaseResult{}, fmt.Errorf("NICo REST chart path is required")
	}
	timeout := req.TimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	defaultRaw, err := yaml.Marshal(expandDottedValues(req.DefaultValues))
	if err != nil {
		return PhaseResult{}, fmt.Errorf("encode NICo REST default values: %w", err)
	}
	values := expandDottedValues(req.Values)
	setNestedValue(values, "nico-rest-workflow.secrets.dbCreds", "db-creds")
	setNestedValue(values, "nico-rest-workflow.config.db.name", "nico_rest")
	setNestedValue(values, "nico-rest-workflow.config.db.user", "nico-rest.nico")
	forceRESTServiceDNS(values)
	raw, err := yaml.Marshal(values)
	if err != nil {
		return PhaseResult{}, fmt.Errorf("encode NICo REST values: %w", err)
	}
	valuesArg := ""
	if strings.TrimSpace(req.ValuesPath) != "" {
		valuesArg = "--values " + shellQuote(req.ValuesPath)
	}
	waitArgs := ""
	if req.Wait {
		waitArgs += " --wait"
	}
	if req.WaitJobs {
		waitArgs += " --wait-for-jobs"
	}
	script := fmt.Sprintf(`
[ -f %s ] || { echo %s >&2; exit 1; }
base_values="$(mktemp)"
default_values="$(mktemp)"
secret_values="$(mktemp)"
trap 'rm -f "${base_values}" "${default_values}" "${secret_values}"' EXIT
printf '%%s' "${DANTE_NICO_REST_VALUES}" >"${base_values}"
printf '%%s' "${DANTE_NICO_DEFAULT_HELM_VALUES}" >"${default_values}"
export DANTE_NICO_DB_USERNAME="$(kubectl get secret nico-rest-pg-creds -n nico-rest -o jsonpath='{.data.username}' | base64 -d)"
export DANTE_NICO_DB_PASSWORD="$(kubectl get secret nico-rest-pg-creds -n nico-rest -o jsonpath='{.data.password}' | base64 -d)"
python3 - "${secret_values}" <<'PY'
import json
import os
import sys
with open(sys.argv[1], "w") as stream:
    json.dump({
        "nico-rest-common": {
            "secrets": {
                "dbCreds": {
                    "username": os.environ["DANTE_NICO_DB_USERNAME"],
                    "password": os.environ["DANTE_NICO_DB_PASSWORD"],
                }
            }
        }
    }, stream)
PY
helm upgrade --install %s %s --namespace %s --create-namespace --values "${default_values}" %s --values "${base_values}" --values "${secret_values}" --timeout %ds%s
`, shellQuote(path.Join(chartPath, "Chart.yaml")), shellQuote("NICo REST chart does not contain Chart.yaml: "+chartPath),
		shellQuote(req.Name), shellQuote(chartPath), shellQuote(req.Namespace), valuesArg, timeout, waitArgs)
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), map[string]string{
		"DANTE_NICO_DEFAULT_HELM_VALUES": string(defaultRaw),
		"DANTE_NICO_REST_VALUES":         string(raw),
	}); err != nil {
		return PhaseResult{}, fmt.Errorf("deploy NICo REST chart on remote host: %w", err)
	}
	return PhaseResult{
		Phase: req.Name, Release: req.Name, Namespace: req.Namespace,
		ChartPath: chartPath, ValuesPath: req.ValuesPath, Managed: true,
	}, nil
}

func expandDottedValues(values map[string]any) map[string]any {
	result := map[string]any{}
	// Expand dotted keys first, then merge already-nested values over them.
	// Component-specific defaults use nested maps, while task configuration
	// commonly uses dotted keys. Merging avoids dropping dotted siblings such
	// as envConfig.CLUSTER_ID when a DNS override adds envConfig.DB_ADDR.
	for key, value := range values {
		if !strings.Contains(key, ".") {
			continue
		}
		setNestedValue(result, key, value)
	}
	for key, value := range values {
		if strings.Contains(key, ".") {
			continue
		}
		mergeNestedValues(result, map[string]any{key: value})
	}
	return result
}

func remoteMarker(output, key string) string {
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

func shellJoin(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, shellQuote(value))
	}
	return strings.Join(quoted, " ")
}
