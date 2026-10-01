// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestLabChartHydrationPrecedesSitePatches(t *testing.T) {
	req := LabConfigRequest{ChartRegistry: charttypes.Config{Repository: "nvcr.io/org/team"}}
	script, err := BuildPrepareLabConfigScript(req, "/source", "/output with space", "site")
	if err != nil {
		t.Fatal(err)
	}
	hydrate := strings.Index(script, chartcache.HydrationCommand("/output with space"))
	checkout := strings.Index(script, "submodule update --init --recursive")
	patch := strings.Index(script, "python3 - \"${output}\"")
	if hydrate <= checkout || hydrate >= patch {
		t.Fatal("chart cache must run after pristine checkout and before site values are changed")
	}
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("invalid shell: %v: %s", err, output)
	}
	req.ChartRegistry = charttypes.Config{}
	original, err := BuildPrepareLabConfigScript(req, "/source", "/output", "site")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(original, "DANTE_CHART_HELPER") {
		t.Fatal("unconfigured chart cache injected a helper")
	}
}

func TestDPFChartHydrationFailureStopsPatchAndPublication(t *testing.T) {
	for _, denied := range []bool{false, true} {
		t.Run(map[bool]string{false: "available-or-missing", true: "denied"}[denied], func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "source")
			work := filepath.Join(dir, "work")
			bin := filepath.Join(dir, "bin")
			if err := os.MkdirAll(bin, 0755); err != nil {
				t.Fatal(err)
			}
			for _, chart := range dpfServiceCharts {
				p := filepath.Join(source, "bluefield/charts", chart)
				if err := os.MkdirAll(p, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(p, "values.yaml"), []byte("pristine\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			trace := filepath.Join(dir, "trace")
			fake := `#!/bin/bash
set -eu
if [[ $1 == helper && $2 == hydrate ]]; then
 [[ $(cat nico-dpu-agent/values.yaml) == pristine ]]
 printf 'hydrate\n' >>"$TRACE"
 [[ $DENIED != true ]] || exit 19
 exit 0
fi
printf 'patch\n' >>"$TRACE"
printf 'patched\n' >"$2/values.yaml"
`
			if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(fake), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bin, "helm"), []byte("#!/bin/sh\nprintf '%s\\n' \"$1\" >>\"$TRACE\"\n"), 0755); err != nil {
				t.Fatal(err)
			}
			req := BuildImagesRequest{ChartRegistry: charttypes.Config{Repository: "nvcr.io/org/team"}, Registry: "localhost:5000/nico", Tag: "revision", DPFChartVersion: "0.1.0"}
			script := "set -euo pipefail\nroot=" + shellQuote(source) + "\ndpf_work=" + shellQuote(work) + "\n" + renderDPFChartCommands(req)
			command := exec.Command("bash", "-c", script)
			command.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DANTE_CHART_HELPER=helper", "TRACE="+trace, "DENIED="+shellBool(denied))
			output, err := command.CombinedOutput()
			if (err != nil) != denied {
				t.Fatalf("unexpected result: %v %s", err, output)
			}
			data, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			if denied && string(data) != "hydrate\n" {
				t.Fatalf("registry error reached source patch/publication: %s", data)
			}
			if !denied && (!strings.HasPrefix(string(data), "hydrate\npatch\n") || strings.Count(string(data), "push\n") != 4) {
				t.Fatalf("successful hydration did not retain four local patched packages: %s", data)
			}
			data, err = os.ReadFile(filepath.Join(source, "bluefield/charts/nico-dpu-agent/values.yaml"))
			if err != nil || string(data) != "pristine\n" {
				t.Fatal("authoritative source chart was modified")
			}
		})
	}
}

func TestLabChartHydrationDryRunDoesNotRecordKey(t *testing.T) {
	previous, record := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = previous, record })
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	key := "private-nico-chart-test-key"
	_, err := NewClient().PrepareLabConfig(LabConfigRequest{
		ChartRegistry: charttypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: key},
		SourcePath:    "/absent/pristine", OutputPath: "/absent/generated", SiteName: "test-site",
		MetalLBInternalRange: "192.168.49.200-192.168.49.220", MetalLBExternalRange: "192.168.49.221-192.168.49.230",
		LabAdminCIDR: "192.168.176.0/24", LabOOBCIDR: "10.96.64.0/24", SchedulableNodes: 1, PostgresReplicas: 1, VaultReplicas: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(danteexec.DefaultRecordFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), key) {
		t.Fatal("NGC chart key appeared in dry-run record")
	}
	if len(data) == 0 {
		t.Fatal("dry-run recorded no action")
	}
}

func TestLateDPFOperatorChartHydrationIsGuardedAndFailClosed(t *testing.T) {
	anchor := "    helm upgrade --install dpf-operator \\\n        \"${NICO_DPF_SRC_DIR}/deploy/charts/dpf-operator\" \\\n        --namespace dpf-operator-system\n"
	for _, tc := range []struct {
		name      string
		helper    bool
		status    string
		badAnchor bool
	}{
		{"cache-hit-or-source-miss", true, "0", false}, {"cache-disabled-at-prerequisite-stage", false, "0", false},
		{"registry-denied", true, "17", false}, {"changed-upstream-install", true, "0", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			setup := filepath.Join(root, "helm-prereqs/setup.sh")
			if err := os.MkdirAll(filepath.Dir(setup), 0755); err != nil {
				t.Fatal(err)
			}
			original := "#!/bin/bash\nset -euo pipefail\nprintf 'clone\\n' >>\"$TRACE\"\n" + anchor
			if tc.badAnchor {
				original = strings.Replace(original, "/deploy/charts/dpf-operator", "/unsupported/chart", 1)
			}
			if err := os.WriteFile(setup, []byte(original), 0700); err != nil {
				t.Fatal(err)
			}
			patch := "from pathlib import Path\nimport sys\nroot=Path(sys.argv[1])\n" + nicoDPFOperatorChartHydrationPython
			output, err := exec.Command("python3", "-c", patch, root).CombinedOutput()
			if tc.badAnchor {
				if err == nil {
					t.Fatal("changed install anchor accepted")
				}
				actual, _ := os.ReadFile(setup)
				if string(actual) != original {
					t.Fatal("rejected upstream source was modified")
				}
				return
			}
			if err != nil {
				t.Fatalf("patch: %v %s", err, output)
			}
			script, err := os.ReadFile(setup)
			if err != nil {
				t.Fatal(err)
			}
			// Reapplying to a modified source must fail instead of duplicating the hook.
			if out, err := exec.Command("python3", "-c", patch, root).CombinedOutput(); err == nil {
				t.Fatalf("modified source was accepted: %s", out)
			}
			bin := filepath.Join(root, "bin")
			if err := os.MkdirAll(bin, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bin, "helm"), []byte("#!/bin/sh\nprintf 'helm\\n' >>\"$TRACE\"\n"), 0755); err != nil {
				t.Fatal(err)
			}
			helper := filepath.Join(root, "helper.py")
			if err := os.WriteFile(helper, []byte("import os,sys\nassert sys.argv[1:]==['hydrate',os.environ['NICO_DPF_SRC_DIR']+'/deploy/charts/dpf-operator']\nwith open(os.environ['TRACE'],'a') as f:f.write('hydrate\\n')\nsys.exit(int(os.environ['CACHE_STATUS']))\n"), 0600); err != nil {
				t.Fatal(err)
			}
			trace := filepath.Join(root, "trace")
			if !tc.helper {
				helper = ""
			}
			cmd := exec.Command("bash", "-c", string(script))
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "TRACE="+trace, "NICO_DPF_SRC_DIR="+filepath.Join(root, "pristine DPF checkout"), "DANTE_CHART_HELPER="+helper, "CACHE_STATUS="+tc.status)
			out, err := cmd.CombinedOutput()
			if (err != nil) != (tc.status != "0") {
				t.Fatalf("unexpected hook result: %v %s", err, out)
			}
			data, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			want := "clone\n"
			if tc.helper {
				want += "hydrate\n"
			}
			if tc.status == "0" {
				want += "helm\n"
			}
			if string(data) != want {
				t.Fatalf("unsafe operator installation order: got %q want %q", data, want)
			}
		})
	}
}

func TestLateDPFChartHookRequiresBothDPFAndChartCache(t *testing.T) {
	for _, dpf := range []bool{false, true} {
		for _, cached := range []bool{false, true} {
			req := LabConfigRequest{DPFEnabled: dpf}
			if cached {
				req.ChartRegistry.Repository = "nvcr.io/org/team"
			}
			script, err := BuildPrepareLabConfigScript(req, "/source", "/output", "site")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(script, nicoDPFOperatorChartHydrationPython) != (dpf && cached) {
				t.Fatalf("unexpected DPF hook selection dpf=%v cache=%v", dpf, cached)
			}
		}
	}
}
