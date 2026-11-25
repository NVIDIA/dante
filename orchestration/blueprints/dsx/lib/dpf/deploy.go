// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dpf/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"golang.org/x/mod/semver"
)

func deployScript(conf types.DeployConfig) (string, types.DeployResult, error) {
	result := types.DeployResult{}
	if !path.IsAbs(conf.KubeconfigPath) {
		return "", result, fmt.Errorf("deploy-dpf requires an absolute kubeconfig_path")
	}
	if conf.KubectlPath == "" || conf.TimeoutSeconds <= 0 {
		return "", result, fmt.Errorf("deploy-dpf requires kubectl_path and positive timeout_seconds")
	}
	namePattern := regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	seen := map[string]bool{}
	operator := false
	var preflight, install strings.Builder
	fmt.Fprintf(&preflight, "test -r %s\ncommand -v helm >/dev/null\ncommand -v %s >/dev/null\n", shellQuote(conf.KubeconfigPath), shellQuote(conf.KubectlPath))
	for index, release := range conf.Releases {
		if !namePattern.MatchString(release.Name) || !namePattern.MatchString(release.Namespace) || len(release.Name) > 53 || len(release.Namespace) > 63 {
			return "", result, fmt.Errorf("deploy-dpf release name and namespace must be valid Kubernetes names")
		}
		key := release.Namespace + "/" + release.Name
		if seen[key] {
			return "", result, fmt.Errorf("duplicate deploy-dpf release %s", key)
		}
		seen[key] = true
		if release.Name == "dpf-operator" {
			operator = true
		}
		if !regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:[-+].*)?$`).MatchString(release.Version) || !semver.IsValid("v"+strings.TrimPrefix(release.Version, "v")) {
			return "", result, fmt.Errorf("deploy-dpf release %s requires a pinned SemVer version", key)
		}
		local := path.IsAbs(release.Chart) && strings.HasSuffix(release.Chart, ".tgz")
		ref, parseErr := url.Parse(release.Chart)
		published := parseErr == nil && ref.Host != "" && ref.User == nil && ref.Fragment == "" &&
			(ref.Scheme == "oci" || (ref.Scheme == "https" && strings.HasSuffix(ref.Path, ".tgz")))
		if !local && (!published || strings.ContainsAny(release.Chart, " \t\r\n")) {
			return "", result, fmt.Errorf("deploy-dpf release %s requires a published OCI chart, HTTPS tgz URL, or absolute tgz path", key)
		}
		var values string
		for _, file := range release.ValuesFiles {
			if !path.IsAbs(file) {
				return "", result, fmt.Errorf("deploy-dpf values files must be absolute paths")
			}
			fmt.Fprintf(&preflight, "test -r %s\n", shellQuote(file))
			values += " --values " + shellQuote(file)
		}
		dir := fmt.Sprintf(`"$dpf_work/%d"`, index)
		fmt.Fprintf(&preflight, "mkdir -p %s\n", dir)
		if local {
			fmt.Fprintf(&preflight, "cp -- %s %s/chart.tgz\n", shellQuote(release.Chart), dir)
		} else {
			fmt.Fprintf(&preflight, "helm pull %s --version %s --destination %s\n", shellQuote(release.Chart), shellQuote(release.Version), dir)
		}
		chart := dir + "/*.tgz"
		// Fetch and validate every chart before the first cluster mutation. Helm
		// receives packaged charts, so dependency build/update is never reachable.
		fmt.Fprintf(&preflight, "test \"$(helm show chart %s | sed -n 's/^version: *//p' | tr -d '\"\\047')\" = %s\n", chart, shellQuote(release.Version))
		fmt.Fprintf(&preflight, "helm template %s %s --namespace %s%s >/dev/null\n", shellQuote(release.Name), chart, shellQuote(release.Namespace), values)
		fmt.Fprintf(&install, "helm upgrade --install %s %s --namespace %s --create-namespace%s --wait --wait-for-jobs --timeout %ds\n", shellQuote(release.Name), chart, shellQuote(release.Namespace), values, conf.TimeoutSeconds)
		result.Releases = append(result.Releases, key)
	}
	if !operator {
		return "", result, fmt.Errorf("deploy-dpf releases must include dpf-operator")
	}
	for _, credential := range conf.ServiceCredentials {
		if !namePattern.MatchString(credential.Name) || !namePattern.MatchString(credential.Namespace) || !regexp.MustCompile(`^[A-Za-z0-9._-]+$`).MatchString(credential.Key) || len(credential.Name) > 253 || len(credential.Namespace) > 63 || len(credential.Key) > 253 {
			return "", result, fmt.Errorf("deploy-dpf service credential requires valid secret name, namespace, and data key")
		}
		fmt.Fprintln(&preflight, "command -v python3 >/dev/null")
		fmt.Fprintf(&install, `credential_name=%s
credential_namespace=%s
credential_key=%s
existing=$(%s get secret "$credential_name" -n "$credential_namespace" --ignore-not-found -o name)
if [[ -z $existing ]]; then
  (umask 077; python3 -c 'import secrets; print(secrets.token_hex(32), end="")' >"$dpf_work/credential")
  %s create secret generic "$credential_name" -n "$credential_namespace" --from-file="$credential_key=$dpf_work/credential"
  rm -f "$dpf_work/credential"
else
  %s get secret "$credential_name" -n "$credential_namespace" -o json |
    python3 -c 'import json,sys; value=json.load(sys.stdin).get("data",{}).get(sys.argv[1]); sys.exit(0 if value else "existing DPF service credential is missing its data key")' "$credential_key"
fi
%s label secret "$credential_name" -n "$credential_namespace" dpu.nvidia.com/image-pull-secret= --overwrite
`, shellQuote(credential.Name), shellQuote(credential.Namespace), shellQuote(credential.Key), shellQuote(conf.KubectlPath), shellQuote(conf.KubectlPath), shellQuote(conf.KubectlPath), shellQuote(conf.KubectlPath))
	}
	for _, file := range conf.Manifests {
		if !path.IsAbs(file) {
			return "", result, fmt.Errorf("deploy-dpf manifests must be absolute paths")
		}
		fmt.Fprintf(&preflight, "test -r %s\n", shellQuote(file))
		fmt.Fprintf(&install, "%s apply --server-side -f %s\n", shellQuote(conf.KubectlPath), shellQuote(file))
	}
	result.Manifests = append([]string(nil), conf.Manifests...)
	return "set -euo pipefail\nexport PATH=\"${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}\"\nexport KUBECONFIG=" + shellQuote(conf.KubeconfigPath) + "\ndpf_work=$(mktemp -d)\ntrap 'rm -rf -- \"$dpf_work\"' EXIT\n" + preflight.String() + install.String(), result, nil
}

// Deploy consumes prepared artifacts only. Simulation adaptations are owned by
// deploy-nico-vms and must not be applied by this client.
func (c Client) Deploy(conf types.DeployConfig) (types.DeployResult, error) {
	script, result, err := deployScript(conf)
	if err != nil {
		return result, err
	}
	if err := c.run(script, conf.ChartRegistry); err != nil {
		return result, fmt.Errorf("deploy DPF: %w", err)
	}
	result.Complete = danteexec.DefaultExecMode != "dry-run"
	return result, nil
}
