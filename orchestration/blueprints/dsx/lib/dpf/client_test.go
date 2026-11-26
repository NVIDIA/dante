// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dpf/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func testBuildConfig() types.BuildConfig {
	return types.BuildConfig{SourcePath: "/source", SourceRevision: strings.Repeat("a", 40), Registry: "registry.example/dpf", Tag: "v1", ChartVersion: "1.0.0", BuildVersion: "v1.0.0", BuilderName: "dante-dpf-test", TimeoutSeconds: 60}
}
func testDeployConfig(root string) types.DeployConfig {
	return types.DeployConfig{KubeconfigPath: filepath.Join(root, "kubeconfig"), KubectlPath: "kubectl", TimeoutSeconds: 60, Releases: []types.Release{
		{Name: "cert-manager", Namespace: "cert-manager", Chart: "oci://registry.example/cert-manager", Version: "1.0.0"},
		{Name: "dpf-operator", Namespace: "dpf-operator-system", Chart: "oci://registry.example/dpf-operator", Version: "1.0.0"},
	}, Manifests: []string{filepath.Join(root, "resources.yaml")}}
}
func TestBuildIsScopedToDPF(t *testing.T) {
	script, result, err := buildScript(testBuildConfig())
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"make images", "machine-a-tron", "vm stack", "packer", "kubectl", "rshim", "flint.go"} {
		if strings.Contains(script, forbidden) {
			t.Fatalf("build includes unrelated operation %q", forbidden)
		}
	}
	if len(result.Images) != 5 || len(result.Charts) != 4 || result.Complete {
		t.Fatalf("unexpected result: %+v", result)
	}
	if !strings.Contains(script, "cargo build --locked") || !strings.Contains(script, "DPF build requires a clean source checkout") {
		t.Fatal("missing DPF build or clean-source preflight")
	}
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("shell syntax: %v: %s", err, out)
	}
}
func TestRejectBuildInputs(t *testing.T) {
	for _, change := range []func(*types.BuildConfig){
		func(c *types.BuildConfig) { c.SourcePath = "relative" }, func(c *types.BuildConfig) { c.SourceRevision = "HEAD" }, func(c *types.BuildConfig) { c.Tag = "bad tag" }, func(c *types.BuildConfig) { c.BuilderName = "default" }, func(c *types.BuildConfig) { c.ChartVersion = "v1" }, func(c *types.BuildConfig) { c.TimeoutSeconds = 0 },
	} {
		conf := testBuildConfig()
		change(&conf)
		if _, _, err := buildScript(conf); err == nil {
			t.Fatalf("accepted invalid config: %+v", conf)
		}
	}
}
func TestDeployFetchFailureDoesNotMutateCluster(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "missing_chart"}[fail], func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "bin")
			if err := os.Mkdir(bin, 0700); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"kubeconfig", "resources.yaml"} {
				if err := os.WriteFile(filepath.Join(root, name), []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			helm := `#!/usr/bin/env bash
set -eu
printf 'helm %s\n' "$*" >>"$TRACE"
case "$1" in
pull)
 if [[ "$2" == *dpf-operator && "$FAIL_PULL" == true ]]; then exit 42; fi
 while [[ "$1" != --destination ]]; do shift; done
 touch "$2/chart.tgz" ;;
show) echo 'version: 1.0.0' ;;
template|upgrade) ;;
*) exit 99 ;;
esac
`
			kubectl := `#!/usr/bin/env bash
set -eu
test "$KUBECONFIG" = "$EXPECTED_KUBECONFIG"
printf 'kubectl %s\n' "$*" >>"$TRACE"
`
			for name, body := range map[string]string{"helm": helm, "kubectl": kubectl} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			conf := testDeployConfig(root)
			script, result, err := deployScript(conf)
			if err != nil {
				t.Fatal(err)
			}
			for _, forbidden := range []string{"docker", "buildx", "cargo", "make ", "git ", "vm ", "packer", "rshim", "dependency update", "dependency build"} {
				if strings.Contains(script, forbidden) {
					t.Fatalf("deployment includes builder %q", forbidden)
				}
			}
			// The fake HOME prevents user-local executables from preceding this fixture.
			trace := filepath.Join(root, "trace")
			command := exec.Command("bash", "-c", script)
			command.Env = append(os.Environ(), "HOME="+root, "PATH="+bin+":/usr/bin:/bin", "TRACE="+trace, "FAIL_PULL="+map[bool]string{false: "false", true: "true"}[fail], "EXPECTED_KUBECONFIG="+conf.KubeconfigPath)
			out, err := command.CombinedOutput()
			raw, readErr := os.ReadFile(trace)
			if readErr != nil {
				t.Fatal(readErr)
			}
			log := string(raw)
			if fail {
				if err == nil || strings.Contains(log, "upgrade") || strings.Contains(log, "kubectl") {
					t.Fatalf("missing chart mutated cluster: %v\n%s\n%s", err, out, log)
				}
			} else {
				if err != nil {
					t.Fatalf("deployment: %v\n%s\n%s", err, out, log)
				}
				if strings.Index(log, "helm upgrade") < strings.LastIndex(log, "helm pull") || !strings.Contains(log, "kubectl apply --server-side -f ") {
					t.Fatalf("wrong order: %s", log)
				}
				if len(result.Releases) != 2 {
					t.Fatalf("unexpected result %+v", result)
				}
			}
		})
	}
}
func TestDeployRequiresPreparedInputs(t *testing.T) {
	for _, change := range []func(*types.DeployConfig){func(c *types.DeployConfig) { c.Releases = nil }, func(c *types.DeployConfig) { c.Releases[1].Chart = "/source/chart" }, func(c *types.DeployConfig) { c.Releases[1].Version = "latest" }, func(c *types.DeployConfig) { c.Manifests = []string{"relative.yaml"} }, func(c *types.DeployConfig) { c.KubeconfigPath = "" }} {
		conf := testDeployConfig("/fixture")
		change(&conf)
		if _, _, err := deployScript(conf); err == nil {
			t.Fatalf("accepted invalid deployment: %+v", conf)
		}
	}
}
func TestDryRunDoesNotExecute(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	for _, client := range []Client{NewLocalClient(), NewClient(nil)} {
		build, err := client.Build(testBuildConfig())
		if err != nil || build.Complete {
			t.Fatalf("dry-run build: %+v %v", build, err)
		}
		deploy, err := client.Deploy(testDeployConfig("/does-not-exist"))
		if err != nil || deploy.Complete {
			t.Fatalf("dry-run deploy: %+v %v", deploy, err)
		}
	}
}

func TestDeployPublishedChartFormats(t *testing.T) {
	for _, tc := range []struct {
		chart, version string
		valid          bool
	}{
		{"https://helm.ngc.nvidia.com/nvidia/doca/charts/dpf-operator-v26.4.0.tgz", "v26.4.0", true},
		{"oci://registry.example/dpf-operator", "26.4.0", true},
		{"https://charts.example/dpf-operator.tgz", "1", false},
		{"https://charts.example/dpf-operator.tgz", "v1.0", false},
		{"https://charts.example/index.yaml", "1.0.0", false},
		{"http://charts.example/dpf-operator.tgz", "1.0.0", false},
		{"https://user:password@charts.example/dpf-operator.tgz", "1.0.0", false},
		{"oci://", "1.0.0", false},
	} {
		conf := testDeployConfig("/fixture")
		conf.Releases = conf.Releases[1:]
		conf.Releases[0].Chart = tc.chart
		conf.Releases[0].Version = tc.version
		script, _, err := deployScript(conf)
		if (err == nil) != tc.valid {
			t.Fatalf("chart %q version %q: %v", tc.chart, tc.version, err)
		}
		if tc.valid && !strings.Contains(script, "--version "+shellQuote(tc.version)) {
			t.Fatal("upstream version spelling was not preserved")
		}
	}
}
