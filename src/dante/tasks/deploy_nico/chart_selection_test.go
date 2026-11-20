// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	release "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
	"github.com/nvidia/dante/src/dante/tasks"
	prep_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/prepare_nico_lab_config/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
)

func chartSelectionWorkflow() tasks.WorkflowConfig {
	c := workflowConfig(types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false)}, nil)
	c.Global.ChartRegistry.Repository = "nvcr.io/global/team"
	c.Tasks.DeployNico.PrepareNicoLabConfig.OutputPath = "/srv/prepared"
	c.Tasks.DeployNico.PrepareNicoLabConfig.SourcePath = "/srv/source"
	return c
}

func initializedChartTask(t *testing.T, c tasks.WorkflowConfig) *Task {
	t.Helper()
	initialized, err := InitTask(c)
	if err != nil {
		t.Fatal(err)
	}
	return initialized.(*Task)
}

func TestReleaseChartSelectionsReachPristinePreparation(t *testing.T) {
	for _, name := range []string{"nico", "nico-rest", "nico-flow", "nico-rest-site-agent"} {
		t.Run(name, func(t *testing.T) {
			c := chartSelectionWorkflow()
			conf := &c.Tasks.DeployNico
			configs := map[string]*release.Config{
				"nico": &conf.DeployNicoCore.Config, "nico-rest": &conf.DeployNicoRest.Config,
				"nico-flow": &conf.DeployNicoFlow.Config, "nico-rest-site-agent": &conf.DeployNicoSiteAgent.Config,
			}
			configs[name].ChartRegistry = charttypes.Config{Repository: "nvcr.io/release/team", Version: "2.3.4", Charts: map[string]charttypes.Reference{name: {Version: "3.4.5"}}}
			prepared := initializedChartTask(t, c).conf.PrepareNicoLabConfig
			ref, version, err := prepared.ChartRegistry.Resolve(name, "0.0.1")
			if err != nil || ref != "oci://nvcr.io/release/team/"+name || version != "3.4.5" || prepared.RequiredChartSelection == "" {
				t.Fatalf("selection did not reach preparation: %q %q %v", ref, version, err)
			}
			other, version, err := prepared.ChartRegistry.Resolve("unrelated", "0.0.1")
			if err != nil || other != "oci://nvcr.io/global/team/unrelated" || version != "0.0.1" {
				t.Fatalf("release default escaped its chart: %q %q %v", other, version, err)
			}
			if len(conf.PrepareNicoLabConfig.ChartRegistry.Charts) != 0 {
				t.Fatal("initialization mutated the input preparation config")
			}
		})
	}
}

func TestReleaseChartSelectionPreservesPreparationDefaults(t *testing.T) {
	c := chartSelectionWorkflow()
	c.Global.ChartRegistry.Charts = map[string]charttypes.Reference{"nico": {Repository: "nvcr.io/global/override", Version: "1.0.0"}}
	c.Tasks.DeployNico.PrepareNicoLabConfig.ChartRegistry.Charts = map[string]charttypes.Reference{"nico": {Repository: "nvcr.io/preparation/team", Version: "2.0.0", Enabled: boolPtr(false)}}
	// Default-initialized true pointers are not user overrides.
	c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.InitializeDefaults()
	prepared := initializedChartTask(t, c).conf.PrepareNicoLabConfig
	ref := prepared.ChartRegistry.Charts["nico"]
	if ref.Repository != "nvcr.io/preparation/team" || ref.Version != "2.0.0" || ref.Enabled == nil || *ref.Enabled || prepared.RequiredChartSelection != "" {
		t.Fatalf("unset release replaced preparation selection: %+v", ref)
	}
	c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.Version = "3.0.0"
	prepared = initializedChartTask(t, c).conf.PrepareNicoLabConfig
	ref = prepared.ChartRegistry.Charts["nico"]
	if ref.Repository != "nvcr.io/preparation/team" || ref.Version != "3.0.0" || ref.Enabled == nil || *ref.Enabled {
		t.Fatalf("partial release override lost unrelated preparation fields: %+v", ref)
	}
}

func TestReleaseChartSelectionEnablementAndConflicts(t *testing.T) {
	for _, disabledScope := range []string{"global", "task", "preparation"} {
		t.Run(disabledScope, func(t *testing.T) {
			c := chartSelectionWorkflow()
			scopes := map[string]*charttypes.Config{"global": &c.Global.ChartRegistry, "task": &c.Tasks.DeployNico.ChartRegistry, "preparation": &c.Tasks.DeployNico.PrepareNicoLabConfig.ChartRegistry}
			scopes[disabledScope].Enabled = boolPtr(false)
			c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.Enabled = boolPtr(true)
			if _, err := InitTask(c); err == nil || !strings.Contains(err.Error(), "enable preparation chart_registry") {
				t.Fatalf("contradictory enablement must be actionable: %v", err)
			}
		})
	}
	c := chartSelectionWorkflow()
	c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.Enabled = boolPtr(false)
	c.Tasks.DeployNico.DeployNicoFlow.ChartRegistry = charttypes.Config{Enabled: boolPtr(true), Repository: "nvcr.io/flow/team"}
	prepared := initializedChartTask(t, c).conf.PrepareNicoLabConfig
	core, _, err := prepared.ChartRegistry.Resolve("nico", "0.1.0")
	if err != nil || core != "" {
		t.Fatalf("core opt-out ignored: %q %v", core, err)
	}
	flow, _, err := prepared.ChartRegistry.Resolve("nico-flow", "0.1.0")
	if err != nil || flow != "oci://nvcr.io/flow/team/nico-flow" {
		t.Fatalf("independent flow selection ignored: %q %v", flow, err)
	}
	c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.Charts = map[string]charttypes.Reference{"nico-flow": {Repository: "nvcr.io/conflict/team"}}
	if _, err := InitTask(c); err == nil || !strings.Contains(err.Error(), "conflicting chart_registry") {
		t.Fatalf("inconsistent shared chart selections accepted: %v", err)
	}
}

func TestReleaseCustomChartPathOptOut(t *testing.T) {
	for _, tc := range []struct {
		path, disabledName       string
		cacheDisabled, wantError bool
	}{
		{path: "/srv/custom/core"},
		{path: "/srv/prepared-other/helm"},
		{path: "/srv/prepared/helm/nico-flow", disabledName: "nico-flow"},
		{path: "/srv/prepared/helm/charts/nico-flow", disabledName: "nico-flow"},
		{path: "/srv/prepared/helm", wantError: true},
		{path: "/srv/prepared/helm/custom", wantError: true},
		{path: "/srv/prepared/helm", cacheDisabled: true},
	} {
		t.Run(tc.path+map[bool]string{true: "-disabled", false: ""}[tc.cacheDisabled], func(t *testing.T) {
			c := chartSelectionWorkflow()
			c.Tasks.DeployNico.DeployNicoCore.ChartPath = tc.path
			c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.Repository = "nvcr.io/ignored/team"
			if tc.cacheDisabled {
				c.Tasks.DeployNico.PrepareNicoLabConfig.ChartRegistry.Enabled = boolPtr(false)
			}
			initialized, err := InitTask(c)
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "outside the prepared worktree") {
					t.Fatalf("unsafe custom path: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			prepared := initialized.(*Task).conf.PrepareNicoLabConfig
			if tc.disabledName != "" {
				if ref, _, err := prepared.ChartRegistry.Resolve(tc.disabledName, "0.1.0"); err != nil || ref != "" {
					t.Fatalf("custom leaf was not protected: %q %v", ref, err)
				}
			} else if prepared.RequiredChartSelection != "" {
				t.Fatal("external or cache-disabled custom path requires preparation")
			}
		})
	}
}

func TestSkippedPreparationRejectsNewReleaseSelectionButRetainsMatchingResult(t *testing.T) {
	c := chartSelectionWorkflow()
	c.Tasks.DeployNico = skippedDeployConfig()
	c.Tasks.DeployNico.DeployNicoCore.Skip = boolPtr(false)
	c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.Repository = "nvcr.io/selected/team"
	initialized := initializedChartTask(t, c)
	if _, err := initialized.Run(tasks.WorkflowResults{}); err == nil || !strings.Contains(err.Error(), "prepare-nico-lab-config.skip: false") {
		t.Fatalf("new skipped selection must fail before any stage action: %v", err)
	}
	prepared := initialized.conf.PrepareNicoLabConfig
	previous := &prep_types.Result{SourcePath: "/existing/prepared", ChartSelection: prepared.ChartSelectionFingerprint()}
	if err := prepared.ValidateSkippedChartSelection(previous); err != nil {
		t.Fatalf("identical prepared rerun rejected: %v", err)
	}
	prepared.ChartRegistry.NGCAPIKey = "different-private-key"
	prepared.ChartRegistry.SourceCredentials = map[string]string{"https://helm.ngc.nvidia.com/org/team": "private-source-key"}
	if prepared.ChartSelectionFingerprint() != previous.ChartSelection {
		t.Fatal("credential change invalidated non-secret selection identity")
	}
	c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.Version = "2.0.0"
	changed := initializedChartTask(t, c).conf.PrepareNicoLabConfig
	if err := changed.ValidateSkippedChartSelection(previous); err == nil {
		t.Fatal("new version reused old preparation")
	}
	c.Tasks.DeployNico.DeployNicoCore.Skip = boolPtr(true)
	if _, err := initializedChartTask(t, c).Run(tasks.WorkflowResults{}); err != nil {
		t.Fatalf("inactive release override blocked ordinary stage skipping: %v", err)
	}
	c.Tasks.DeployNico.DeployNicoCore.Skip = boolPtr(false)
	c.Tasks.DeployNico.DeployNicoCore.Manage = boolPtr(false)
	if got := initializedChartTask(t, c).conf.PrepareNicoLabConfig.RequiredChartSelection; got != "" {
		t.Fatal("unmanaged release requires preparation")
	}
	c.Tasks.DeployNico.DeployNicoCore.Manage = boolPtr(true)
	c.Tasks.DeployNico.DeployNicoCore.ChartRegistry = charttypes.Config{}
	if got := initializedChartTask(t, c).conf.PrepareNicoLabConfig.RequiredChartSelection; got != "" {
		t.Fatal("legacy externally prepared worktree now requires a marker")
	}
}

func TestReleaseSelectionRejectsUnrelatedSourceWorktree(t *testing.T) {
	for _, explicitReleaseSource := range []bool{false, true} {
		c := chartSelectionWorkflow()
		c.Tasks.DeployNico.DeployNicoCore.ChartRegistry.Version = "2.0.0"
		if explicitReleaseSource {
			c.Tasks.DeployNico.DeployNicoCore.SourcePath = "/different/tree"
		} else {
			c.Tasks.DeployNico.ConfigureNico.SourcePath = "/different/tree"
		}
		if _, err := InitTask(c); err == nil || !strings.Contains(err.Error(), "match prepare-nico-lab-config.output_path") {
			t.Fatalf("selection would hydrate an unused tree: %v", err)
		}
		c.Tasks.DeployNico.DeployNicoCore.SourcePath = "/srv/prepared"
		if _, err := InitTask(c); err != nil {
			t.Fatalf("explicit prepared source should override configure source: %v", err)
		}
	}
}

func TestPreparedReleaseSelectionHydratesParentAndProtectsFlow(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	if err := exec.Command(python, "-c", "import yaml").Run(); err != nil {
		t.Skip("PyYAML unavailable")
	}
	c := chartSelectionWorkflow()
	c.Tasks.DeployNico.DeployNicoCore.ChartRegistry = charttypes.Config{Repository: "nvcr.io/core/team", Version: "2.0.0"}
	c.Tasks.DeployNico.DeployNicoFlow.ChartRegistry.Enabled = boolPtr(false)
	prepared := initializedChartTask(t, c).conf.PrepareNicoLabConfig
	payload, err := json.Marshal(prepared.ChartRegistry)
	if err != nil {
		t.Fatal(err)
	}
	helper, err := filepath.Abs("../../pkg/dsx/chartcache/assets/chart-cache.py")
	if err != nil {
		t.Fatal(err)
	}
	script := `
import importlib.util, io, os, sys, tarfile, tempfile
from pathlib import Path
from unittest.mock import patch
spec=importlib.util.spec_from_file_location("cache",sys.argv[1])
cache=importlib.util.module_from_spec(spec); spec.loader.exec_module(cache)
with tempfile.TemporaryDirectory() as temporary:
 root=Path(temporary)/"helm"; child=root/"charts/nico-flow"; child.mkdir(parents=True)
 (root/"Chart.yaml").write_text("name: nico\nversion: 1.0.0\n")
 (child/"Chart.yaml").write_text("name: nico-flow\nversion: 1.0.0\n")
 (child/"values.yaml").write_text("pristine_flow: true\n")
 package=Path(temporary)/"nico.tgz"
 with tarfile.open(package,"w:gz") as out:
  for name,raw in {"nico/Chart.yaml":"name: nico\nversion: 2.0.0\n", "nico/values.yaml":"selected_core: true\n", "nico/charts/nico-flow/Chart.yaml":"name: nico-flow\nversion: 9.0.0\n", "nico/charts/nico-flow/values.yaml":"wrong_parent_flow: true\n"}.items():
   data=raw.encode(); entry=tarfile.TarInfo(name); entry.size=len(data); out.addfile(entry,io.BytesIO(data))
 with patch.object(cache,"pull_reference",return_value=package) as pull:
  cache.hydrate(root)
 assert pull.call_count==1, pull.call_args_list
 assert pull.call_args.args[:2]==("oci://nvcr.io/core/team/nico","2.0.0"), pull.call_args
 assert (child/"values.yaml").read_text()=="pristine_flow: true\n"
 assert (root/"values.yaml").read_text()=="selected_core: true\n"
 # Site-specific mutation follows cache selection and is never replaced later.
 (root/"values.yaml").write_text("selected_core: true\nsite: my-lab\n")
 assert cache.cached_command(["template","release",str(root)])==["template","release",str(root)]
 assert "site: my-lab" in (root/"values.yaml").read_text()
`
	command := exec.Command(python, "-c", script, helper)
	command.Env = append(os.Environ(), "DANTE_CHART_CONFIG="+string(payload))
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("resolved release policy did not preserve actual hydration boundary: %v\n%s", err, out)
	}
}
