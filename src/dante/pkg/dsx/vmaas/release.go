// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// release describes one Helm release this package installs. Same small
// self-contained pattern as pkg/dsx/launchlayer and pkg/dsx/eventbus.
type release struct {
	name      string
	namespace string
	chartRef  string
	version   string
	values    []string
	// kubeconfig, when set, is a path on the target host; the release is
	// then installed into that (tenant) cluster instead of the host
	// cluster. Empty means the host MicroK8s cluster.
	kubeconfig string
}

// deployRelease runs one idempotent `helm upgrade --install`, clearing an
// interrupted (pending-*) release first and dumping failed pod logs on
// error, mirroring launchlayer.deployRelease.
func deployRelease(client nico.Client, r release) error {
	const timeoutSeconds = 600
	env := map[string]string{}
	var script strings.Builder
	script.WriteString(`export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"` + "\n")
	kubectl := "microk8s kubectl"
	if r.kubeconfig != "" {
		fmt.Fprintf(&script, "export KUBECONFIG=%s\n", shellQuote(r.kubeconfig))
		kubectl = "kubectl"
	}

	valuesArgs := make([]string, 0, len(r.values))
	for i, content := range r.values {
		if strings.TrimSpace(content) == "" {
			continue
		}
		key := fmt.Sprintf("DANTE_VMAAS_VALUES_%s_%d", releaseEnvKey(r.name), i)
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
	helmArgs = append(helmArgs, "--wait", "--timeout", strconv.Itoa(timeoutSeconds)+"s")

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

	return client.RunScript(script.String(), env)
}

func releaseEnvKey(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
