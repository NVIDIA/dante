// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	catalogtypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcatalog/types"
)

const testWorkspace = `global:
  exec_mode: standard
  block_on_exit: always
  visualizer:
    enabled: true
  chart_registry:
    repository: oci://nvcr.io/org/team
tasks:
  publish-dsx-charts:
    work_dir: build
workflows:
  charts-inventory:
    - name: publish-dsx-charts
      config:
        inventory_only: true
  charts-publish:
    - publish-dsx-charts
  charts-two:
    - publish-dsx-charts
    - name: publish-dsx-charts
      config:
        work_dir: build-second
        chart_registry:
          charts:
            vault: {repository: oci://nvcr.io/other/team, version: 0.25.0}
`

func workspace(t *testing.T, extra string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dante.yaml"), []byte(testWorkspace+extra), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestChartBatchInheritsConfigurationWithoutLeakingKey(t *testing.T) {
	const secret = "chart-test-yaml-secret"
	t.Setenv("NGC_LAUNCHLAYER_API_KEY", "source-launchlayer-test-key")
	t.Setenv("NGC_EXCHANGE_API_KEY", "source-exchange-test-key")
	dir := workspace(t, "ngc:\n  api_key: "+secret+"\n")
	var output bytes.Buffer
	err := run(context.Background(), []string{"--workspace", dir}, &output, &output, func(_ context.Context, cfg catalogtypes.Config) (catalogtypes.Result, error) {
		if cfg.ChartRegistry.NGCAPIKey != secret || cfg.ChartRegistry.Repository != "oci://nvcr.io/org/team" || cfg.InventoryOnly == nil || !*cfg.InventoryOnly {
			t.Fatal("configuration inheritance failed")
		}
		if cfg.WorkDir != filepath.Join(dir, "build") {
			t.Fatal("relative workspace path unresolved")
		}
		if cfg.NGCLaunchlayerAPIKey != "source-launchlayer-test-key" || cfg.NGCExchangeAPIKey != "source-exchange-test-key" {
			t.Fatal("source credential aliases not loaded")
		}
		data, err := json.Marshal(cfg)
		if err != nil || bytes.Contains(data, []byte(secret)) {
			t.Fatal("secret serialized")
		}
		if bytes.Contains(data, []byte("source-launchlayer-test-key")) || bytes.Contains(data, []byte("source-exchange-test-key")) {
			t.Fatal("source credential serialized")
		}
		return catalogtypes.Result{Planned: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "reports", "chart-publication.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(secret)) || strings.Contains(output.String(), secret) {
		t.Fatal("secret exposed")
	}
}

func TestChartBatchResetsOldReportAndAggregatesProfileFailures(t *testing.T) {
	dir := workspace(t, "")
	path := filepath.Join(dir, "reports", "chart-publication.json")
	if err := writeReport(path, batchReport{Result: catalogtypes.Result{Complete: true}}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	err := run(context.Background(), []string{"--workspace", dir, "--workflow", "charts-two"}, io.Discard, io.Discard, func(_ context.Context, cfg catalogtypes.Config) (catalogtypes.Result, error) {
		calls++
		if calls == 1 {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var current batchReport
			if err = json.Unmarshal(data, &current); err != nil {
				t.Fatal(err)
			}
			if current.Complete || len(current.Profiles) != 2 {
				t.Fatal("stale complete report was not reset before first profile")
			}
			return catalogtypes.Result{}, errors.New("upstream unavailable")
		}
		if cfg.ChartRegistry.Charts["vault"].Repository != "oci://nvcr.io/other/team" {
			t.Fatal("invocation override lost")
		}
		return catalogtypes.Result{Complete: true, Charts: []catalogtypes.Chart{{Name: "vault", Version: "0.25.0", Reference: "oci://nvcr.io/other/team/vault:0.25.0", Status: "available"}}}, nil
	})
	if err == nil || calls != 2 {
		t.Fatalf("expected independent profile continuation: calls=%d err=%v", calls, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result batchReport
	if err = json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Failures) != 1 || len(result.Charts) != 1 {
		t.Fatalf("incorrect aggregate %+v", result)
	}
}
