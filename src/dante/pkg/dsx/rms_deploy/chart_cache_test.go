// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
)

type chartCacheKube struct {
	*fakeKube
	paths []string
	err   error
}

func (k *chartCacheKube) HydrateCharts(_ context.Context, root string, _ charttypes.Config) error {
	k.paths = append(k.paths, root)
	return k.err
}

type chartCacheRemote struct {
	scripts []string
	envs    []map[string]string
}

func (r *chartCacheRemote) Run(_ context.Context, script string, env map[string]string) ([]byte, error) {
	r.scripts = append(r.scripts, script)
	r.envs = append(r.envs, env)
	switch script {
	case checkoutScript:
		return []byte("DANTE_RMS_REVISION=" + strings.Repeat("a", 40) + "\n"), nil
	case stageDeploymentChartScript:
		return []byte("DANTE_RMS_CHART_PATH=/tmp/dante-rms-chart.12345678/chart\n"), nil
	case buildScript:
		return []byte("DANTE_RMS_IMAGE=localhost:32000/rms-api@sha256:" + strings.Repeat("b", 64) + "\n"), nil
	default:
		if !strings.Contains(script, "DANTE_RMS_CHART_WORK") {
			return nil, errors.New("unexpected remote operation")
		}
		return nil, nil
	}
}

func TestSourceChartCacheUsesStagingAndFailsBeforeBuild(t *testing.T) {
	for _, denied := range []bool{false, true} {
		t.Run(map[bool]string{false: "available-or-missing", true: "registry-error"}[denied], func(t *testing.T) {
			remote := &chartCacheRemote{}
			cluster := &chartCacheKube{fakeKube: newFake()}
			cluster.manifest = strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "localhost:32000/rms-api:"+strings.Repeat("a", 40)+"@sha256:"+strings.Repeat("b", 64))
			if denied {
				cluster.err = errors.New("registry authentication rejected")
			}
			req := testRequest()
			req.ChartRegistry = charttypes.Config{Repository: "nvcr.io/org/team"}
			result, err := (Client{Kube: cluster, remote: remote}).Deploy(context.Background(), req)
			if (err != nil) != denied {
				t.Fatalf("result=%+v error=%v", result, err)
			}
			if len(cluster.paths) != 1 || cluster.paths[0] != "/tmp/dante-rms-chart.12345678/chart" || remote.envs[1]["DANTE_RMS_CHART_SOURCE"] != req.SourcePath+"/helm" {
				t.Fatalf("chart was not hydrated from a private source copy: paths=%v", cluster.paths)
			}
			built := false
			for _, script := range remote.scripts {
				built = built || script == buildScript
			}
			if built == denied || denied && cluster.mutations != 0 {
				t.Fatalf("registry failure did not stop image/deployment work: built=%v mutations=%d", built, cluster.mutations)
			}
			if !denied && result.ChartPath != req.SourcePath+"/helm" {
				t.Fatalf("result must retain its source chart path, got %s", result.ChartPath)
			}
			for _, args := range cluster.commands {
				if args[0] == "upgrade" && args[3] != cluster.paths[0] {
					t.Fatalf("deployment ignored hydrated chart: %v", args)
				}
			}
			last := remote.envs[len(remote.envs)-1]
			if last["DANTE_RMS_CHART_WORK"] != "/tmp/dante-rms-chart.12345678" {
				t.Fatal("private chart copy was not cleaned up")
			}
		})
	}
}

func TestExplicitRMSChartPathBypassesRegistry(t *testing.T) {
	req := testRequest()
	req.ChartPath = "/custom/rack-manager.tgz"
	req.ChartRegistry = charttypes.Config{Repository: "nvcr.io/org/team"}
	req, _, err := prepareRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	got, cleanup, err := (Client{}).prepareDeploymentChart(context.Background(), req)
	if err != nil || got.ChartPath != req.ChartPath {
		t.Fatalf("explicit override required registry/remote support: %v", err)
	}
	cleanup()
}

func TestRMSChartStagingPreservesSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source chart")
	if err := os.MkdirAll(filepath.Join(source, "templates"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Chart.yaml", "values.yaml", "templates/deploy.yaml"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte("pristine\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "-c", stageDeploymentChartScript)
	cmd.Env = append(os.Environ(), "TMPDIR="+root, "DANTE_RMS_CHART_SOURCE="+source)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("stage source chart: %v: %s", err, output)
	}
	staged := marker(output, "DANTE_RMS_CHART_PATH")
	if staged == source || !strings.HasPrefix(staged, root+"/dante-rms-chart.") {
		t.Fatalf("unexpected staged path: %s", staged)
	}
	if err := os.WriteFile(filepath.Join(staged, "values.yaml"), []byte("hydrated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(source, "values.yaml"))
	if err != nil || string(data) != "pristine\n" {
		t.Fatalf("hydration mutated checkout: %q, %v", data, err)
	}
}
