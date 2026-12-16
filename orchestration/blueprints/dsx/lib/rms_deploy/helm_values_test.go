// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestInlineHelmValuesPreserveUserSettingsAndManagedContract(t *testing.T) {
	req := labRequest()
	req.Values = map[string]any{
		"namespace": "other-namespace", "dropDatabaseOnUninstall": true,
		"postgres": map[string]any{"enabled": true},
		"apiServer": map[string]any{
			"logLevel": "debug", "maxTrackedJobs": 321, "firmwarePersistentVolumeClaim": "firmware",
			"replicaCount": 3, "port": 9999, "image": map[string]any{"tag": "latest"},
		},
	}
	original, _ := json.Marshal(req.Values)
	normalized, err := normalizeDeploy(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := values(normalized)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err = yaml.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		path []string
		want any
	}{
		{[]string{"namespace"}, normalized.Namespace},
		{[]string{"dropDatabaseOnUninstall"}, false},
		{[]string{"postgres", "enabled"}, false},
		{[]string{"apiServer", "image", "tag"}, req.ImageTag},
		{[]string{"apiServer", "replicaCount"}, 1},
		{[]string{"apiServer", "port"}, 8801},
		{[]string{"apiServer", "logLevel"}, "debug"},
		{[]string{"apiServer", "maxTrackedJobs"}, 321},
		{[]string{"apiServer", "firmwarePersistentVolumeClaim"}, "firmware"},
	} {
		if got := field(decoded, check.path...); !reflect.DeepEqual(got, check.want) {
			t.Errorf("%v = %#v, want %#v", check.path, got, check.want)
		}
	}
	after, _ := json.Marshal(req.Values)
	if !bytes.Equal(original, after) {
		t.Fatal("rendering changed reusable task configuration")
	}
}

func TestSwitchMTLSWithPlaintextAPI(t *testing.T) {
	req := labRequest()
	req.SwitchMTLS = true
	if _, err := normalizeDeploy(req); err == nil {
		t.Fatal("expected switch certificate configuration to be required")
	}
	api := map[string]any{
		"defaultSwitchDomain": "rack", "dnsDomain": "rack.example",
		"switchCertCertificates": []any{map[string]any{"domain": "rack", "secret": "switch-server"}},
		"clientTlsCertificates":  []any{map[string]any{"domain": "rack", "secret": "rms-client"}},
	}
	req.Values = map[string]any{"apiServer": api}
	req, err := normalizeDeploy(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := values(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := yaml.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for key, want := range api {
		if got := field(decoded, "apiServer", key); !reflect.DeepEqual(got, want) {
			t.Errorf("apiServer.%s = %v, want %v", key, got, want)
		}
	}
	if field(decoded, "apiServer", "allowInsecure") != true || field(decoded, "apiServer", "tls", "enabled") != false || field(decoded, "apiServer", "insecureSwitch") != false {
		t.Fatal("mixed API and switch transports did not survive Helm rendering")
	}
}

func TestInlineValuesSupportSecureExternalConfiguration(t *testing.T) {
	req := labRequest()
	req.Insecure, req.DatabaseMode = false, "external"
	req.Values = map[string]any{
		"apiServer": map[string]any{"tls": map[string]any{"existingSecret": "rms-api-tls"}, "defaultSwitchDomain": "lab.example"},
		"database":  map[string]any{"host": "postgres.lab.svc.cluster.local", "name": "rms_lab", "credentialsSecret": "rms-database-credentials"},
	}
	req, err := normalizeDeploy(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := values(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err = yaml.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if field(decoded, "apiServer", "tls", "existingSecret") != "rms-api-tls" || field(decoded, "apiServer", "tls", "enabled") != true || field(decoded, "database", "credentialsSecret") != "rms-database-credentials" {
		t.Fatal("inline TLS or database configuration was lost")
	}
}

func TestHelmTemplateAndInstallUseIdenticalPrivateInlineValues(t *testing.T) {
	req := labRequest()
	req.ValuesPath = "/operator/site-values.yaml"
	req.Values = map[string]any{"apiServer": map[string]any{"logLevel": "debug"}, "private": "do-not-log-this-value"}
	fake := newFake()
	result, err := (Client{Kube: fake}).Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var rendered []byte
	for _, command := range fake.commands {
		if command[0] != "template" && command[0] != "upgrade" {
			continue
		}
		joined := strings.Join(command, " ")
		if !strings.HasSuffix(joined, "--values /operator/site-values.yaml --values -") || strings.Contains(joined, "do-not-log-this-value") {
			t.Fatalf("values precedence or private stdin contract changed: %s", joined)
		}
	}
	for _, input := range fake.inputs {
		if len(input) == 0 {
			continue
		}
		if !bytes.Contains(input, []byte("do-not-log-this-value")) {
			t.Fatal("inline values were not delivered to Helm")
		}
		if rendered == nil {
			rendered = input
		} else if !bytes.Equal(rendered, input) {
			t.Fatal("installation used different values from preflight rendering")
		}
	}
	if rendered == nil {
		t.Fatal("Helm received no values")
	}
	report, _ := json.Marshal(result)
	if bytes.Contains(report, []byte("do-not-log-this-value")) {
		t.Fatal("private chart values leaked into result")
	}
}

func TestInlineValuesRenderWithAuthoritativeChart(t *testing.T) {
	chart := os.Getenv("RMS_TEST_CHART_PATH")
	if chart == "" {
		t.Skip("set RMS_TEST_CHART_PATH to an nv-rms Helm chart checkout")
	}
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("Helm is unavailable")
	}
	req := labRequest()
	req.ChartPath = chart
	req.Values = map[string]any{"apiServer": map[string]any{"maxTrackedJobs": 321, "logLevel": "debug", "firmwarePersistentVolumeClaim": "rms-firmware"}}
	req, err := normalizeDeploy(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := values(req)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "helm", append([]string{"template", req.Release, req.ChartPath}, chartArgs(req)...)...)
	command.Stdin = bytes.NewReader(raw)
	output, err := command.Output()
	if err != nil {
		t.Fatalf("render authoritative RMS chart: %v", err)
	}
	if err = validateManifest(output, req); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"max_tracked_jobs = 321", `log_level = "debug"`, `claimName: "rms-firmware"`} {
		if !bytes.Contains(output, []byte(expected)) {
			t.Errorf("chart rendering did not contain %q", expected)
		}
	}
	postRendered := postRenderLifecycle(t, output, req.Namespace)
	if err = validateManifest(postRendered, req); err != nil {
		t.Fatal(err)
	}
	if err = validateLifecycle(postRendered); err != nil {
		t.Fatal(err)
	}
}
