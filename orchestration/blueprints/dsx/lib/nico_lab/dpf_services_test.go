// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDPFServiceConfiguration(t *testing.T) {
	root := t.TempDir()
	values := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
	if err := os.MkdirAll(filepath.Dir(values), 0o755); err != nil {
		t.Fatal(err)
	}
	site := "sitename = \"test\"\n[dpf]\nenabled = false\n[dpf.services.dpu_agent]\nhelm_version = \"old\"\n[dpf.services.dpu_agent.extra_helm_values]\nexisting = true\n[dpf.deployments.bf3]\ndeployment_name = \"keep-this-name\"\n"
	original := "nico-api:\n  siteConfig:\n    nicoApiSiteConfig: |\n      " + strings.ReplaceAll(strings.TrimSuffix(site, "\n"), "\n", "\n      ") + "\nother-component:\n  enabled: false\n"
	if err := os.WriteFile(values, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	snippet, err := renderDPFServicesPython(LabConfigRequest{DPFEnabled: true,
		DPFBootstrapCAConfigMap: "test-bootstrap-ca",
		DPFServiceRegistry:      "registry.example/nico", DPFImageTag: "test", DPFHelmRepository: "oci://charts.example/nico", DPFChartVersion: "0.2.0", DPFBFBURL: "http://pxe.example/dpu.qcow2"})
	if err != nil {
		t.Fatal(err)
	}
	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" + nicoCoreDPFConfigurationPython + snippet
	if out, err := exec.Command("python3", "-c", python, root).CombinedOutput(); err != nil {
		t.Fatalf("transform: %v\n%s", err, out)
	}
	first, err := os.ReadFile(values)
	if err != nil {
		t.Fatal(err)
	}
	check := `import pathlib, sys, textwrap, tomllib
values = pathlib.Path(sys.argv[1]).read_text()
site = values.split('nicoApiSiteConfig: |\n', 1)[1].split('other-component:', 1)[0]
config = tomllib.loads(textwrap.dedent(site))
assert config['allow_insecure_discovery'] is False
dpf = config['dpf']
assert dpf['enabled'] is True
assert dpf['dpu_agent_bootstrap_ca'] == {'source':'mounted','object_kind':'config_map','key':'ca.crt','name':'test-bootstrap-ca'}
for service, image in [('dpu_agent','forge-dpu-agent'), ('dhcp_server','forge-dhcp-server'), ('fmds','carbide-fmds'), ('otel','otelcol-contrib')]:
    values = dpf['services'][service]
    assert values['helm_repo_url'] == 'oci://charts.example/nico'
    assert values['helm_version'] == '0.2.0'
    assert values['docker_repo_url'] == 'registry.example/nico/' + image
    assert values['docker_image_tag'] == 'test'
assert dpf['services']['dpu_agent']['extra_helm_values']['existing'] is True
assert dpf['services']['otel']['extra_helm_values']['transceiverExporter']['image']['repository'] == 'registry.example/nico/transceiver-exporter'
assert dpf['deployments']['bf3']['deployment_name'] == 'keep-this-name'
assert dpf['deployments']['bf3']['bfb_url'] == 'http://pxe.example/dpu.qcow2'
assert dpf['deployments']['bf3']['flavor_name'] == 'carbide-dpu-flavor'
`
	if out, err := exec.Command("python3", "-c", check, values).CombinedOutput(); err != nil {
		t.Fatalf("verify TOML: %v\n%s", err, out)
	}
	if out, err := exec.Command("python3", "-c", python, root).CombinedOutput(); err != nil {
		t.Fatalf("repeat: %v\n%s", err, out)
	}
	second, err := os.ReadFile(values)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatal("DPF configuration is not idempotent")
	}
	if !strings.HasSuffix(string(second), "other-component:\n  enabled: false\n") {
		t.Fatal("unrelated YAML changed")
	}
}

func TestDPFServiceValidation(t *testing.T) {
	for _, req := range []LabConfigRequest{
		{DPFEnabled: true, DPFImageTag: "partial"},
		{DPFEnabled: true, DPFBFBURL: "file:///tmp/image"},
		{DPFEnabled: true, DPFBFBURL: "https://user:password@example.com/image"},
		{DPFEnabled: true, DPFServiceRegistry: "registry.example/nico", DPFImageTag: "test", DPFChartVersion: "0.2.0", DPFHelmRepository: "https://charts.example/nico"},
		{DPFEnabled: true, DPFServiceRegistry: "https://registry.example/nico", DPFImageTag: "test", DPFChartVersion: "0.2.0", DPFHelmRepository: "oci://charts.example/nico"},
		{DPFEnabled: true, DPFServiceRegistry: "registry.example/nico", DPFImageTag: "bad/tag", DPFChartVersion: "0.2.0", DPFHelmRepository: "oci://charts.example/nico"},
	} {
		if _, err := renderDPFServicesPython(req); err == nil {
			t.Fatalf("invalid settings accepted: %+v", req)
		}
		req.DPFEnabled = false
		if output, err := renderDPFServicesPython(req); err != nil || output != "" {
			t.Fatal("disabled DPF must not render service configuration")
		}
	}
}
