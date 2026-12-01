// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var (
	dpfRegistryPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)
	dpfImageTag     = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

func validateDPFServices(req LabConfigRequest) error {
	if !req.DPFEnabled {
		return nil
	}
	fields := []string{req.DPFServiceRegistry, req.DPFHelmRepository, req.DPFImageTag, req.DPFChartVersion}
	count := 0
	for _, field := range fields {
		if field != "" {
			count++
		}
	}
	if count != 0 && count != len(fields) {
		return fmt.Errorf("DPF service registry, image tag, Helm repository and chart version must be configured together")
	}
	if count != 0 {
		if !strings.HasPrefix(req.DPFHelmRepository, "oci://") {
			return fmt.Errorf("dpf.helm_repository must be an OCI repository")
		}
		if strings.ContainsAny(req.DPFServiceRegistry+req.DPFImageTag+req.DPFHelmRepository, "\r\n\t ") {
			return fmt.Errorf("DPF artifact references must not contain whitespace")
		}
		if !dpfRegistryPath.MatchString(strings.TrimRight(req.DPFServiceRegistry, "/")) ||
			!dpfRegistryPath.MatchString(strings.TrimRight(strings.TrimPrefix(req.DPFHelmRepository, "oci://"), "/")) {
			return fmt.Errorf("DPF registries must use a hostname with optional port and repository path")
		}
		if !dpfImageTag.MatchString(req.DPFImageTag) {
			return fmt.Errorf("dpf.image_tag must be a valid container image tag")
		}
		if err := normalizeDPFBuild(&BuildImagesRequest{DPFEnabled: true, DPFChartVersion: req.DPFChartVersion}); err != nil {
			return err
		}
	}
	if req.DPFBFBURL != "" {
		location, err := url.Parse(req.DPFBFBURL)
		if err != nil || location.Host == "" || (location.Scheme != "http" && location.Scheme != "https") || location.User != nil {
			return fmt.Errorf("dpf.bfb_url must be an HTTP(S) artifact URL without embedded credentials")
		}
	}
	return nil
}

func renderDPFServicesPython(req LabConfigRequest) (string, error) {
	if !req.DPFEnabled {
		return "", nil
	}
	if err := validateDPFServices(req); err != nil {
		return "", err
	}
	tables := map[string]map[string]string{}
	if name := req.DPFBootstrapCAConfigMap; name != "" {
		if len(name) > 63 || !regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`).MatchString(name) {
			return "", fmt.Errorf("invalid DPF bootstrap CA ConfigMap name")
		}
		tables["dpf.dpu_agent_bootstrap_ca"] = map[string]string{
			"source": "mounted", "object_kind": "config_map", "name": name, "key": "ca.crt",
		}
	}
	if req.DPFServiceRegistry != "" {
		for _, service := range []struct{ name, chart, image string }{
			{"dpu_agent", "nico-dpu-agent", "forge-dpu-agent"},
			{"dhcp_server", "nico-dhcp-server", "forge-dhcp-server"},
			{"fmds", "nico-fmds", "carbide-fmds"},
			{"otel", "nico-otelcol", "otelcol-contrib"},
		} {
			tables["dpf.services."+service.name] = map[string]string{
				"helm_repo_url": strings.TrimRight(req.DPFHelmRepository, "/"), "helm_chart": service.chart,
				"helm_version": req.DPFChartVersion, "docker_repo_url": strings.TrimRight(req.DPFServiceRegistry, "/") + "/" + service.image,
				"docker_image_tag": req.DPFImageTag,
			}
		}
		tables["dpf.services.otel.extra_helm_values.transceiverExporter.image"] = map[string]string{
			"repository": strings.TrimRight(req.DPFServiceRegistry, "/") + "/transceiver-exporter", "tag": req.DPFImageTag,
		}
	}
	if req.DPFBFBURL != "" {
		tables["dpf.deployments.bf3"] = map[string]string{"bfb_url": req.DPFBFBURL}
	}
	if len(tables) == 0 {
		return "", nil
	}
	payload, err := json.Marshal(tables)
	if err != nil {
		return "", fmt.Errorf("encode DPF service configuration: %w", err)
	}
	return "\nimport base64, json, textwrap, tomllib\ndpf_tables = json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(payload) + "'))\n" + dpfServicesPython, nil
}

const dpfServicesPython = `core_lines = core_values.read_text().splitlines(keepends=True)
site = textwrap.dedent(''.join(core_lines[site_marker + 1:site_end]))
tomllib.loads(site)
lines = site.splitlines()
for table, values in sorted(dpf_tables.items()):
    matches = [i for i, line in enumerate(lines) if re.match(r'^\s*\[' + re.escape(table) + r'\]\s*(?:#.*)?$', line)]
    if len(matches) > 1:
        raise RuntimeError(f'duplicate DPF table: {table}')
    if not matches:
        lines.extend(['', '[' + table + ']'])
        matches = [len(lines) - 1]
    start = matches[0] + 1
    end = next((i for i in range(start, len(lines)) if re.match(r'^\s*\[', lines[i])), len(lines))
    # Required NICo names are supplied only when absent, preserving explicit names.
    if table == 'dpf.deployments.bf3':
        for key, value in {'flavor_name':'carbide-dpu-flavor', 'deployment_name':'nico-deployment-v2', 'node_label_key':'carbide.nvidia.com/controlled.node.v2'}.items():
            if not any(re.match(r'^\s*' + key + r'\s*=', line) for line in lines[start:end]):
                values[key] = value
    for key, value in sorted(values.items()):
        matches = [i for i in range(start, end) if re.match(r'^\s*' + re.escape(key) + r'\s*=', lines[i])]
        if len(matches) > 1:
            raise RuntimeError(f'duplicate DPF setting: {table}.{key}')
        rendered = key + ' = ' + json.dumps(value, ensure_ascii=False)
        if matches:
            lines[matches[0]] = rendered
        else:
            lines.insert(end, rendered)
            end += 1
site = '\n'.join(lines) + '\n'
tomllib.loads(site)
indent = len(core_lines[site_marker]) - len(core_lines[site_marker].lstrip()) + 2
core_lines[site_marker + 1:site_end] = [(' ' * indent + line + '\n') if line else '\n' for line in site.splitlines()]
core_values.write_text(''.join(core_lines))
`
