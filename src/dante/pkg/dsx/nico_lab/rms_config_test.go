// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

const rmsDefaultsFixture = "rms:\n  enabled: true\n  apiUrl: https://rms-default:8801\n  enforceTls: true\n"
const rmsCoreFixture = `# Keep the site and certificate settings.
nico-api:
  hostname: nico-api.example
  rms:
    rootCaPath: /var/run/site/ca.crt
  componentManager:
    enabled: false
  siteConfig:
    enabled: true
    nicoApiSiteConfig: |
      sitename = "test"
      [component_manager]
      compute_tray_backend = "mock"
other-component:
  enabled: true
`

func TestRMSConnectionValidation(t *testing.T) {
	for _, test := range []struct {
		endpoint     string
		tls, wantErr bool
	}{
		{"", true, false}, {"http://rms-api-server.rack-manager.svc.cluster.local:8801", false, false},
		{"https://rms.example:8801", true, false}, {"http://rms.example:8801", true, true},
		{"https://user:secret@rms.example", true, true}, {"https://rms.example?token=secret", true, true},
		{"https://rms.example/rpc", true, true}, {"https://rms.example:70000", true, true},
		{"grpc://rms.example", false, true}, {"https://rms.example\n", true, true},
	} {
		err := validateRMSConnection(test.endpoint, test.tls)
		if (err != nil) != test.wantErr {
			t.Fatalf("endpoint=%q tls=%v error=%v", test.endpoint, test.tls, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatal("endpoint credential leaked")
		}
	}
}

func TestRMSValuesUseChartContractAndPreserveSiteConfiguration(t *testing.T) {
	endpoint := "http://rms-api-server.rack-manager.svc.cluster.local:8801"
	rendered, err := renderRMSValues([]byte(rmsCoreFixture), []byte(rmsDefaultsFixture), endpoint, false)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]any
	if err := yaml.Unmarshal(rendered, &values); err != nil {
		t.Fatal(err)
	}
	api := values["nico-api"].(map[string]any)
	rms := api["rms"].(map[string]any)
	if rms["enabled"] != true || rms["apiUrl"] != endpoint || rms["enforceTls"] != false || rms["rootCaPath"] != "/var/run/site/ca.crt" {
		t.Fatalf("unexpected RMS chart settings: %#v", rms)
	}
	if api["componentManager"].(map[string]any)["enabled"] != false || !strings.Contains(api["siteConfig"].(map[string]any)["nicoApiSiteConfig"].(string), "compute_tray_backend = \"mock\"") {
		t.Fatal("changed controller or site configuration")
	}
	if !strings.Contains(string(rendered), "# Keep the site and certificate settings.") {
		t.Fatal("lost YAML comment")
	}
	repeated, err := renderRMSValues(rendered, []byte(rmsDefaultsFixture), endpoint, false)
	if err != nil || !bytes.Equal(rendered, repeated) {
		t.Fatalf("RMS configuration is not idempotent: %v", err)
	}
	unchanged, err := renderRMSValues([]byte(rmsCoreFixture), nil, "", true)
	if err != nil || string(unchanged) != rmsCoreFixture {
		t.Fatal("default behavior changed")
	}
}

func TestRMSValuesRejectUnsupportedOrCompetingConfiguration(t *testing.T) {
	for _, test := range []struct{ name, core, defaults string }{
		{"missing chart contract", rmsCoreFixture, "rms:\n  enabled: true\n"},
		{"malformed values", "password: [secret-value\n", rmsDefaultsFixture},
		{"duplicate API mapping", rmsCoreFixture + "nico-api: {}\n", rmsDefaultsFixture},
		{"aliased API mapping", "base: &base {}\nnico-api: *base\n", rmsDefaultsFixture},
		{"YAML merge", strings.Replace(rmsCoreFixture, "  hostname:", "  <<: {}\n  hostname:", 1), rmsDefaultsFixture},
		{"competing table", strings.Replace(rmsCoreFixture, "      [component_manager]", "      [rms]\n      api_url = \"http://old:8801\"\n      [component_manager]", 1), rmsDefaultsFixture},
		{"quoted table", strings.Replace(rmsCoreFixture, "      [component_manager]", "      [\"rms\"]\n      api_url = \"http://old:8801\"\n      [component_manager]", 1), rmsDefaultsFixture},
		{"dotted setting", strings.Replace(rmsCoreFixture, "      sitename", "      rms.api_url = \"http://old:8801\"\n      sitename", 1), rmsDefaultsFixture},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := renderRMSValues([]byte(test.core), []byte(test.defaults), "http://rms:8801", false)
			if err == nil {
				t.Fatal("accepted unsupported or overridden RMS values")
			}
			if strings.Contains(err.Error(), "secret-value") {
				t.Fatal("values leaked in parser error")
			}
		})
	}
}

// Optional read-only integration against a local pinned NICo chart checkout.
// This checks the actual chart's TOML output, not just the generated YAML keys.
func TestRMSPinnedNICoChartRendering(t *testing.T) {
	root := os.Getenv("NICO_RMS_TEST_SOURCE")
	if root == "" {
		t.Skip("set NICO_RMS_TEST_SOURCE to a NICo checkout")
	}
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("Helm is unavailable")
	}
	chart := filepath.Join(root, "helm/charts/nico-api")
	defaults, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	core, err := os.ReadFile(filepath.Join(root, "helm-prereqs/values/nico-core.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://rms-api-server.rack-manager.svc.cluster.local:8801"
	rendered, err := renderRMSValues(core, defaults, endpoint, false)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]any
	if err := yaml.Unmarshal(rendered, &values); err != nil {
		t.Fatal(err)
	}
	apiValues, err := yaml.Marshal(values["nico-api"])
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "helm", "template", "nico", chart, "--namespace", "nico-system", "--values", "-", "--set", "global.image.repository=registry.example/nico", "--set", "global.image.tag=test", "--show-only", "templates/configmap.yaml")
	command.Stdin = bytes.NewReader(apiValues)
	output, err := command.Output()
	if err != nil {
		t.Fatalf("render pinned NICo chart: %v", err)
	}
	if !strings.Contains(string(output), "api_url = "+strconv.Quote(endpoint)) || !strings.Contains(string(output), "enforce_tls = false") {
		t.Fatal("NICo chart did not render the requested RMS connection")
	}
}
