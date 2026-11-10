// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const equipment = `name: private-fixture
equipment:
  - label: compute-01
    type: dgx-h100
    protocols:
      - type: Redfish
        address: 0.0.0.0
        port: 12001
        endpoint_mode: direct
        password: private-dataset-password
`

// baseConfig returns the combined NICo configuration the generator emits for
// the requested target mode, derived from the canonical example so the test
// does not depend on regenerated CI snapshots.
func baseConfig(t *testing.T, selfTarget bool) []byte {
	t.Helper()
	// The non-DPF example is control-plane only (vm_lifecycle: false), the
	// shape --self-target composes. The tool checks only the lifecycle
	// selection, so the VM-lifecycle case flips it, as the generated DPF
	// workspace selects it.
	data := string(readFile(t, filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx", "dante-nico-microk8s.yaml")))
	if strings.Count(data, "    vm_lifecycle: false\n") != 2 || strings.Count(data, "      expected_machine_count: 0\n") != 1 {
		t.Fatal("canonical NICo example changed its VM lifecycle selection")
	}
	if !selfTarget {
		data = strings.ReplaceAll(data, "    vm_lifecycle: false\n", "    vm_lifecycle: true\n")
		data = strings.Replace(data, "      expected_machine_count: 0\n", "      expected_machine_count: 3\n", 1)
	}
	return []byte(data)
}

func inputs(t *testing.T) (options, map[string]string) {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "private-dataset.yaml")
	if err := os.WriteFile(source, []byte(equipment), 0600); err != nil {
		t.Fatal(err)
	}
	template, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "ci", "dsx-nico-workspace", "rms-stratumsim", "addons.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, "base.yaml")
	if err := os.WriteFile(base, baseConfig(t, false), 0600); err != nil {
		t.Fatal(err)
	}
	chart := filepath.Join(root, "chart.tgz")
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tarball := tar.NewWriter(gz)
	body := []byte("apiVersion: v2\nname: nv-rms\nversion: 1.2.3\n")
	if err := tarball.WriteHeader(&tar.Header{Name: "nv-rms/Chart.yaml", Mode: 0600, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarball.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tarball.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chart, buffer.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	opts := options{Template: template, BaseConfig: base, Workspace: filepath.Join(root, "workspace"), TargetHost: "lab.example:2222", RemoteUser: "nico-user", ExecMode: "dry-run", IACDirectory: filepath.Join(root, "iac"), Workflow: "deploy-nico-rms-stratumsim"}
	env := map[string]string{
		"DSX_STRATUMSIM_IMAGE":        "registry.example/stratumsim:0.2.0-rc10",
		"DSX_STRATUMSIM_DATASET_FILE": source,
		"DSX_RMS_CHART_ARCHIVE":       chart,
		"DSX_RMS_IMAGE_REPOSITORY":    "registry.example/rms-api",
		"DSX_RMS_IMAGE_TAG":           "1.2.3",
		"DSX_RMS_REPOSITORY":          "dsx-ai-factory/nv-rms",
		"DSX_RMS_REVISION":            "5db9c6b3c3805a8549920111c097358d67b4c2c4",
		"DSX_STRATUM_REVISION":        "7e3296a19ec584055b52c52e4f5ea60454ee4361",
	}
	return opts, env
}

func environment(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func document(t *testing.T, data []byte) *yaml.Node {
	t.Helper()
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		t.Fatal(err)
	}
	return node.Content[0]
}

func scalar(t *testing.T, node *yaml.Node, keys ...string) string {
	t.Helper()
	value, err := lookup(node, keys...)
	if err != nil {
		t.Fatal(err)
	}
	if value.Kind != yaml.ScalarNode {
		t.Fatalf("%v is not a scalar", keys)
	}
	return value.Value
}

func workflowNames(t *testing.T, root *yaml.Node, name string) []string {
	t.Helper()
	sequence, err := lookup(root, "workflows", name)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, step := range sequence.Content {
		name, err := taskName(step)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

func TestComposeSelectsRMSForBothNICoLifecycles(t *testing.T) {
	for _, selfTarget := range []bool{false, true} {
		t.Run(fmt.Sprint(selfTarget), func(t *testing.T) {
			opts, env := inputs(t)
			opts.SelfTarget = selfTarget
			machines := "3"
			if selfTarget {
				machines = "0"
			}
			base := baseConfig(t, selfTarget)
			if err := os.WriteFile(opts.BaseConfig, base, 0600); err != nil {
				t.Fatal(err)
			}
			env["DSX_KUBECONFIG_PATH"] = "/custom/kube/config"
			reused, err := prepare(opts, environment(env))
			if err != nil || reused {
				t.Fatalf("prepare: reused=%v err=%v", reused, err)
			}
			config := readFile(t, filepath.Join(opts.Workspace, configName))
			root := document(t, config)
			baseRoot := document(t, base)

			deploy := []string{"deploy-nico", "prepare-rms-stratumsim-assets", "deploy-stratum-sim", "deploy-rms", "populate-mock-aifactory-data"}
			destroy := []string{"destroy-mock-aifactory-data", "destroy-nico", "destroy-rms", "destroy-stratum-sim", "destroy-nico"}
			if got := workflowNames(t, root, "deploy-nico-rms-stratumsim"); !reflect.DeepEqual(got, deploy) {
				t.Fatalf("deploy graph wrong: %v", got)
			}
			if got := workflowNames(t, root, "destroy-nico-rms-stratumsim"); !reflect.DeepEqual(got, destroy) {
				t.Fatalf("destroy graph wrong: %v", got)
			}
			if got := workflowNames(t, root, "deploy-and-destroy-nico-rms-stratumsim"); !reflect.DeepEqual(got, append(append([]string{}, deploy...), destroy...)) {
				t.Fatalf("combined graph wrong: %v", got)
			}
			for _, workflow := range []string{"destroy-nico-rms-stratumsim", "deploy-and-destroy-nico-rms-stratumsim"} {
				sequence, _ := lookup(root, "workflows", workflow)
				var phases []string
				for _, step := range sequence.Content {
					if name, _ := taskName(step); name == destroyTask {
						phases = append(phases, scalar(t, step, "config", "phase"))
					}
				}
				if !reflect.DeepEqual(phases, []string{"applications", "infrastructure"}) {
					t.Fatalf("%s does not stop NICo before RMS while retaining the cluster: %v", workflow, phases)
				}
			}
			if _, err := lookup(root, "workflows", "deploy-and-destroy-nico-microk8s"); err == nil {
				t.Fatal("retained bypass workflow")
			}
			oldSteps, _ := lookup(baseRoot, "workflows", "deploy-and-destroy-nico-microk8s")
			newSteps, _ := lookup(root, "workflows", "deploy-and-destroy-nico-rms-stratumsim")
			before, _ := yaml.Marshal(oldSteps.Content[0])
			after, _ := yaml.Marshal(newSteps.Content[0])
			if !bytes.Equal(before, after) {
				t.Fatal("inline registry validation configuration changed")
			}
			if !strings.Contains(string(config), "# This combined template is intended only for an isolated demo deployment.") || !strings.Contains(string(config), "  deploy-nico-rms-stratumsim:\n    - name: deploy-nico") {
				t.Fatal("comments or CI-readable indentation lost")
			}
			for _, task := range []string{deployTask, destroyTask} {
				if _, err := lookup(root, "tasks", task, "rms_lifecycle"); err == nil {
					t.Fatalf("%s still selects an internal RMS lifecycle", task)
				}
				if scalar(t, root, "tasks", task, "vm_lifecycle") != fmt.Sprint(!selfTarget) {
					t.Fatalf("%s VM lifecycle changed", task)
				}
			}
			if scalar(t, root, "tasks", rmsDeployTask, "database_mode") != "memory" || scalar(t, root, "tasks", rmsDestroyTask, "release") != "rack-manager" {
				t.Fatal("RMS task settings not added")
			}
			for _, name := range []string{rmsDeployTask, rmsDestroyTask} {
				if _, err := lookup(root, "tasks", deployTask, name); err == nil {
					t.Fatalf("%s nested under %s", name, deployTask)
				}
				if _, err := lookup(root, "tasks", destroyTask, name); err == nil {
					t.Fatalf("%s nested under %s", name, destroyTask)
				}
			}
			for _, name := range standaloneAddons {
				if _, err := lookup(root, "tasks", name); err != nil {
					t.Fatalf("missing standalone add-on task %s", name)
				}
			}
			tasks, _ := lookup(root, "tasks")
			for i := 0; i < len(tasks.Content); i += 2 {
				name := tasks.Content[i].Value
				if strings.HasPrefix(name, "destroy-") || strings.HasPrefix(name, "deregister-") || strings.HasPrefix(name, "uninstall-") {
					if scalar(t, root, "tasks", name, "run_when") != "healthy" {
						t.Fatalf("unguarded destructive task %s", name)
					}
				}
			}
			if scalar(t, root, "tasks", destroyTask, "best_effort") != "false" {
				t.Fatal("teardown continues after a destructive failure")
			}
			if _, err := lookup(root, "tasks", deployTask, "analyze-nico-run", "skip"); err == nil {
				t.Fatal("deploy-only workflow does not analyze its run")
			}
			if scalar(t, root, "tasks", deployTask, "analyze-nico-run", "include_metrics") != "true" {
				t.Fatal("deploy analysis settings not copied")
			}
			if scalar(t, root, "tasks", deployTask, "validate-nico", "expected_machine_count") != machines {
				t.Fatal("machine expectation changed")
			}
			// diagnose-nico and validate-nico run inside deploy-nico, before
			// the standalone RMS and StratumSIM namespaces exist.
			for _, name := range []string{"diagnose-nico", "validate-nico"} {
				node, _ := lookup(root, "tasks", deployTask, name, "namespaces")
				baseNode, _ := lookup(baseRoot, "tasks", deployTask, name, "namespaces")
				raw, _ := yaml.Marshal(node)
				baseRaw, _ := yaml.Marshal(baseNode)
				if !bytes.Equal(raw, baseRaw) || !strings.Contains(string(raw), "nico-system") {
					t.Fatalf("%s namespace checks changed", name)
				}
			}
			if scalar(t, root, "tasks", deployTask, "prepare-nico-lab-config", "rms", "api_url") != "http://rms-api-server.rack-manager.svc.cluster.local:8801" || scalar(t, root, "tasks", deployTask, "prepare-nico-lab-config", "rms", "enforce_tls") != "false" {
				t.Fatal("NICo RMS endpoint missing")
			}
			if scalar(t, root, "tasks", deployTask, "deploy-nico-prerequisites", "environment", "NICO_SKIP_RMS") != "true" {
				t.Fatal("NICo native RMS installation not disabled")
			}
			if scalar(t, root, "global", "block_on_exit") != "always" || scalar(t, root, "global", "visualizer", "enabled") != "true" || scalar(t, root, "global", "exec_mode") != "dry-run" {
				t.Fatal("required runtime defaults changed")
			}
			if scalar(t, root, "ssh", "user") != "" || scalar(t, root, "ssh", "password") != "" {
				t.Fatal("SSH aliases changed")
			}
			if scalar(t, root, "k8s", "kubeconfig_path") != "/custom/kube/config" || scalar(t, root, "tasks", deployTask, "deploy-nico-microk8s", "kubeconfig_path") != "/custom/kube/config" {
				t.Fatal("cluster kubeconfig not updated")
			}
			for _, stage := range []struct{ task, name string }{{deployTask, "deploy-nico-vms"}, {destroyTask, "destroy-nico-vms"}} {
				// The control-plane-only example carries no VM stage blocks.
				if _, err := lookup(root, "tasks", stage.task, stage.name); err != nil {
					continue
				}
				if scalar(t, root, "tasks", stage.task, stage.name, "kubeconfig_path") != "/custom/kube/config" {
					t.Fatal("VM kubeconfig not updated")
				}
			}
			if scalar(t, root, "tasks", rmsDestroyTask, "clients_detached") != "false" {
				t.Fatal("RMS teardown bypasses verification that NICo callers have stopped")
			}
		})
	}
}

func TestNICoEndpointAndCleanupFollowRMSRelease(t *testing.T) {
	opts, env := inputs(t)
	template := string(readFile(t, opts.Template))
	template = strings.Replace(template, "    namespace: rack-manager\n    release: rack-manager\n", "    namespace: custom-rms\n    release: rack-api\n", 1)
	template = strings.Replace(template, "    insecure: true\n", "    insecure: false\n", 1)
	template = strings.Replace(template, "    values_path: \"\"\n", "    values_path: /etc/rms/tls-values.yaml\n", 1)
	opts.Template = filepath.Join(filepath.Dir(opts.Workspace), "addons.yaml")
	if err := os.WriteFile(opts.Template, []byte(template), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(opts, environment(env)); err != nil {
		t.Fatal(err)
	}
	root := document(t, readFile(t, filepath.Join(opts.Workspace, configName)))
	if got := scalar(t, root, "tasks", deployTask, "prepare-nico-lab-config", "rms", "api_url"); got != "https://rms-api-server.custom-rms.svc.cluster.local:8801" {
		t.Fatalf("NICo uses the wrong RMS endpoint: %s", got)
	}
	if scalar(t, root, "tasks", deployTask, "prepare-nico-lab-config", "rms", "enforce_tls") != "true" {
		t.Fatal("NICo transport does not match the RMS TLS configuration")
	}
	if scalar(t, root, "tasks", rmsDestroyTask, "namespace") != "custom-rms" || scalar(t, root, "tasks", rmsDestroyTask, "release") != "rack-api" {
		t.Fatal("RMS cleanup does not target the configured release")
	}
	namespaces, err := lookup(root, "tasks", "prepare-rms-stratumsim-assets", "namespaces")
	if err != nil || len(namespaces.Content) != 2 || namespaces.Content[1].Value != "custom-rms" {
		t.Fatal("RMS pull Secret targets the wrong namespace")
	}
}

func TestInlineHelmValuesSurviveWorkspacePreparation(t *testing.T) {
	opts, env := inputs(t)
	template := strings.Replace(string(readFile(t, opts.Template)), "    values: {}\n", "    values:\n      apiServer:\n        maxTrackedJobs: 321\n        logLevel: debug\n", 1)
	opts.Template = filepath.Join(filepath.Dir(opts.Workspace), "addons.yaml")
	if err := os.WriteFile(opts.Template, []byte(template), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(opts, environment(env)); err != nil {
		t.Fatal(err)
	}
	original := readFile(t, filepath.Join(opts.Workspace, configName))
	root := document(t, original)
	if scalar(t, root, "tasks", rmsDeployTask, "values", "apiServer", "maxTrackedJobs") != "321" || scalar(t, root, "tasks", rmsDeployTask, "values", "apiServer", "logLevel") != "debug" {
		t.Fatal("inline Helm values were lost while composing the NICo workspace")
	}
	opts.Workflow = "destroy-nico-rms-stratumsim"
	if reused, err := prepare(opts, environment(nil)); err != nil || !reused {
		t.Fatalf("reuse: reused=%v err=%v", reused, err)
	}
	if !bytes.Equal(original, readFile(t, filepath.Join(opts.Workspace, configName))) {
		t.Fatal("teardown changed the prepared Helm values")
	}
}

func TestReuseRejectsRetiredTaskWorkspace(t *testing.T) {
	opts, env := inputs(t)
	if _, err := prepare(opts, environment(env)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(opts.Workspace, identityName)
	var saved identity
	if err := json.Unmarshal(readFile(t, file), &saved); err != nil {
		t.Fatal(err)
	}
	saved.Version = 3
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	opts.Workflow = "destroy-nico-rms-stratumsim"
	if _, err := prepare(opts, environment(nil)); err == nil || !strings.Contains(err.Error(), "older RMS task schema") {
		t.Fatalf("retired task config was reused: %v", err)
	}
}

func TestTeardownPhasesPreserveInlineOverrides(t *testing.T) {
	original := document(t, []byte("name: destroy-nico\nconfig:\n  best_effort: true\n  run_when: always\n  analyze-nico-run:\n    include_metrics: false\n"))
	applications, err := teardownPhase(original, "applications")
	if err != nil {
		t.Fatal(err)
	}
	infrastructure, err := teardownPhase(original, "infrastructure")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []*yaml.Node{applications, infrastructure} {
		if scalar(t, step, "config", "best_effort") != "false" || scalar(t, step, "config", "run_when") != "healthy" {
			t.Fatal("inline overrides bypassed required teardown safety controls")
		}
		if scalar(t, step, "config", "analyze-nico-run", "include_metrics") != "false" {
			t.Fatal("splitting the teardown lost its inline configuration")
		}
	}
	if scalar(t, applications, "config", "phase") != "applications" || scalar(t, infrastructure, "config", "phase") != "infrastructure" {
		t.Fatal("phase configuration leaked between repeated task invocations")
	}
	if _, err := lookup(original, "config", "phase"); err == nil {
		t.Fatal("phase selection changed the base template")
	}
}

func TestDatasetCredentialsStayInPrivateStagedFile(t *testing.T) {
	opts, env := inputs(t)
	env["DSX_SIM_REGISTRY_CONFIG_JSON"] = `{"auths":{"registry.example":{"username":"test","password":"private-registry-password"}}}`
	var stdout, stderr bytes.Buffer
	args := []string{"--template", opts.Template, "--base-config", opts.BaseConfig, "--workspace", opts.Workspace, "--target-host", opts.TargetHost, "--remote-user", opts.RemoteUser, "--exec-mode", opts.ExecMode, "--iac-directory", opts.IACDirectory, "--workflow", opts.Workflow}
	if err := run(args, environment(env), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got := string(readFile(t, filepath.Join(opts.Workspace, datasetName))); got != equipment {
		t.Fatal("dataset changed during staging")
	}
	for _, name := range []string{configName, identityName, datasetName, chartName, registryName} {
		file := filepath.Join(opts.Workspace, name)
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("%s mode=%v", name, info.Mode().Perm())
		}
		if name != datasetName && bytes.Contains(readFile(t, file), []byte("private-dataset-password")) {
			t.Fatalf("dataset credentials leaked to %s", name)
		}
		if name != registryName && bytes.Contains(readFile(t, file), []byte("private-registry-password")) {
			t.Fatalf("registry credentials leaked to %s", name)
		}
	}
	if strings.Contains(stdout.String()+stderr.String(), "private-dataset-password") || strings.Contains(stdout.String()+stderr.String(), "private-registry-password") {
		t.Fatal("dataset credentials leaked to output")
	}
	root := document(t, readFile(t, filepath.Join(opts.Workspace, configName)))
	for _, keys := range [][]string{{"tasks", "prepare-rms-stratumsim-assets"}, {"tasks", rmsDeployTask}} {
		if scalar(t, root, append(keys, "chart_path")...) != "/home/username1/nico/.dante-rms/rack-manager.tgz" {
			t.Fatal("remote chart paths disagree")
		}
		if scalar(t, root, append(keys, "image_pull_secret")...) != "dante-simulator-registry" {
			t.Fatal("registry Secret not configured")
		}
	}
	secrets, _ := lookup(root, "tasks", "deploy-stratum-sim", "image_pull_secrets")
	if len(secrets.Content) != 1 || secrets.Content[0].Value != "dante-simulator-registry" {
		t.Fatal("simulator registry Secret not configured")
	}
}

func TestRuntimeStringsAreYAMLData(t *testing.T) {
	opts, env := inputs(t)
	env["DSX_KUBECONFIG_PATH"] = "/values/\"quoted\" $HOME $(touch ignored): a # config"
	env["DSX_RMS_IMAGE_TAG"] = "01"
	if _, err := prepare(opts, environment(env)); err != nil {
		t.Fatal(err)
	}
	root := document(t, readFile(t, filepath.Join(opts.Workspace, configName)))
	for key, variable := range map[string]string{"tag": "DSX_RMS_IMAGE_TAG"} {
		node, err := lookup(root, "tasks", rmsDeployTask, "image_registry", "images", "rms", key)
		if err != nil {
			t.Fatal(err)
		}
		if node.Tag != "!!str" || node.Value != env[variable] {
			t.Fatalf("%s was interpreted as YAML: %+v", key, node)
		}
	}
	if scalar(t, root, "k8s", "kubeconfig_path") != env["DSX_KUBECONFIG_PATH"] {
		t.Fatal("special characters changed in YAML")
	}
}

func TestTaskValidationPrecedesConfigPublication(t *testing.T) {
	for _, tc := range []struct{ name, variable, value string }{
		{"unpinned simulator", "DSX_STRATUMSIM_IMAGE", "registry.example/stratumsim"},
		{"moving simulator", "DSX_STRATUMSIM_IMAGE", "registry.example/stratumsim:latest"},
		{"moving RMS", "DSX_RMS_IMAGE_TAG", "main"},
		{"malformed RMS", "DSX_RMS_IMAGE_REPOSITORY", "registry.example/rms-api:1.2.3"},
		{"invalid registry", "DSX_SIM_REGISTRY_CONFIG_JSON", "not-json"},
		{"unsupported registry", "DSX_SIM_REGISTRY_CONFIG_JSON", `{"credsStore":"desktop"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, env := inputs(t)
			env[tc.variable] = tc.value
			if _, err := prepare(opts, environment(env)); err == nil {
				t.Fatal("invalid task settings accepted")
			}
			for _, name := range []string{configName, identityName} {
				if _, err := os.Stat(filepath.Join(opts.Workspace, name)); !os.IsNotExist(err) {
					t.Fatalf("published %s before task settings validated", name)
				}
			}
		})
	}
	t.Run("reserved simulator listener", func(t *testing.T) {
		opts, env := inputs(t)
		if err := os.WriteFile(env["DSX_STRATUMSIM_DATASET_FILE"], []byte(strings.Replace(equipment, "12001", "8088", 1)), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := prepare(opts, environment(env)); err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Fatalf("reserved API port accepted: %v", err)
		}
		if _, err := os.Stat(filepath.Join(opts.Workspace, configName)); !os.IsNotExist(err) {
			t.Fatal("published config with reserved API port")
		}
	})
}

func TestImageCacheRetainsRequestedImagesAndMatchingFallbackSources(t *testing.T) {
	opts, env := inputs(t)
	if _, err := prepare(opts, environment(env)); err != nil {
		t.Fatal(err)
	}
	root := document(t, readFile(t, filepath.Join(opts.Workspace, configName)))
	if scalar(t, root, "tasks", "deploy-stratum-sim", "build_image") != "true" || scalar(t, root, "tasks", rmsDeployTask, "image_repository") != "" {
		t.Fatal("source-image cache path was bypassed")
	}
	if scalar(t, root, "tasks", rmsDeployTask, "repository") != "https://github.com/dsx-ai-factory/nv-rms.git" {
		t.Fatal("RMS source repository was not resolved")
	}
	for _, item := range []struct{ task, key, repository, imagePath, tag string }{
		{"deploy-stratum-sim", "stratumsim", "registry.example", "stratumsim", "0.2.0-rc10"},
		{rmsDeployTask, "rms", "registry.example", "rms-api", "1.2.3"},
	} {
		keys := []string{"tasks", item.task, "image_registry", "images", item.key}
		if scalar(t, root, append(keys, "repository")...) != item.repository || scalar(t, root, append(keys, "path")...) != item.imagePath || scalar(t, root, append(keys, "tag")...) != item.tag {
			t.Fatalf("%s image reference changed", item.key)
		}
	}
}

func TestUnmappedImageVersionRequiresFallbackSource(t *testing.T) {
	for _, variable := range []string{"DSX_RMS_REVISION", "DSX_STRATUM_REVISION"} {
		t.Run(variable, func(t *testing.T) {
			opts, env := inputs(t)
			delete(env, variable)
			if _, err := prepare(opts, environment(env)); err == nil || !strings.Contains(err.Error(), variable) {
				t.Fatalf("unmapped image accepted without source revision: %v", err)
			}
		})
	}
}

func TestDestroyOnlyWorkspaceCannotBeReusedForDeploy(t *testing.T) {
	opts, env := inputs(t)
	opts.Workflow = "destroy-nico-rms-stratumsim"
	if _, err := prepare(opts, environment(nil)); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, filepath.Join(opts.Workspace, configName))
	for _, workflow := range []string{"deploy-nico-rms-stratumsim", "deploy-and-destroy-nico-rms-stratumsim"} {
		opts.Workflow = workflow
		if _, err := prepare(opts, environment(env)); err == nil || !strings.Contains(err.Error(), "destroy only") {
			t.Fatalf("reused unvalidated deployment inputs: %v", err)
		}
	}
	if !bytes.Equal(before, readFile(t, filepath.Join(opts.Workspace, configName))) {
		t.Fatal("rewrote destroy config during rejected reuse")
	}
}

func TestDeployRequiresInputsButStandaloneDestroyDoesNot(t *testing.T) {
	for _, name := range []string{"DSX_STRATUMSIM_IMAGE", "DSX_STRATUMSIM_DATASET_FILE", "DSX_RMS_CHART_ARCHIVE", "DSX_RMS_IMAGE_REPOSITORY", "DSX_RMS_IMAGE_TAG"} {
		t.Run(name, func(t *testing.T) {
			opts, env := inputs(t)
			delete(env, name)
			if _, err := prepare(opts, environment(env)); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("missing required input accepted: %v", err)
			}
			if _, err := os.Stat(filepath.Join(opts.Workspace, configName)); !os.IsNotExist(err) {
				t.Fatal("published config before validation completed")
			}
		})
	}
	opts, _ := inputs(t)
	opts.Workflow = "destroy-nico-rms-stratumsim"
	env := map[string]string{"DSX_RMS_CLIENTS_DETACHED": "true", "DSX_STRATUMSIM_DATASET_FILE": "not-a-file"}
	if _, err := prepare(opts, environment(env)); err != nil {
		t.Fatal(err)
	}
	root := document(t, readFile(t, filepath.Join(opts.Workspace, configName)))
	if scalar(t, root, "tasks", rmsDestroyTask, "clients_detached") != "false" {
		t.Fatal("client-detachment environment override bypassed the caller check")
	}
	if _, err := os.Stat(filepath.Join(opts.Workspace, datasetName)); !os.IsNotExist(err) {
		t.Fatal("destroy staged a dataset")
	}
}

func TestReusePreservesSourcesAndDoesNotReadDeploymentInputs(t *testing.T) {
	opts, env := inputs(t)
	env["DSX_RMS_CLIENTS_DETACHED"] = "true"
	if _, err := prepare(opts, environment(env)); err != nil {
		t.Fatal(err)
	}
	originalConfig := readFile(t, filepath.Join(opts.Workspace, configName))
	originalDataset := readFile(t, filepath.Join(opts.Workspace, datasetName))
	if err := os.Remove(env["DSX_STRATUMSIM_DATASET_FILE"]); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(env["DSX_RMS_CHART_ARCHIVE"]); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(opts.BaseConfig); err != nil {
		t.Fatal(err)
	}
	opts.Template = filepath.Join(filepath.Dir(opts.Workspace), "missing-template.yaml")
	for key := range env {
		delete(env, key)
	}
	env["DSX_RMS_CLIENTS_DETACHED"] = "false"
	env["DSX_STRATUMSIM_IMAGE"] = "different-image:2"
	env["DSX_STRATUMSIM_DATASET_FILE"] = "missing"
	for _, workflow := range []string{"destroy-nico-rms-stratumsim", "deploy-nico-rms-stratumsim"} {
		opts.Workflow = workflow
		reused, err := prepare(opts, environment(env))
		if err != nil || !reused {
			t.Fatalf("reuse %s: %v %v", workflow, reused, err)
		}
		if !bytes.Equal(originalConfig, readFile(t, filepath.Join(opts.Workspace, configName))) {
			t.Fatal("reuse rewrote prepared config")
		}
		if !bytes.Equal(originalDataset, readFile(t, filepath.Join(opts.Workspace, datasetName))) {
			t.Fatal("reuse replaced private dataset")
		}
	}
}

func TestReuseRefusesChangedTargetIdentity(t *testing.T) {
	for _, field := range []string{"host", "user", "kubeconfig", "mode", "self-target"} {
		t.Run(field, func(t *testing.T) {
			opts, env := inputs(t)
			if _, err := prepare(opts, environment(env)); err != nil {
				t.Fatal(err)
			}
			before := readFile(t, filepath.Join(opts.Workspace, configName))
			switch field {
			case "host":
				opts.TargetHost = "another-host"
			case "user":
				opts.RemoteUser = "another-user"
			case "kubeconfig":
				env["DSX_KUBECONFIG_PATH"] = "/another/cluster"
			case "mode":
				opts.ExecMode = "standard"
			case "self-target":
				opts.SelfTarget = true
			}
			if _, err := prepare(opts, environment(env)); err == nil {
				t.Fatal("reused workspace for a different identity")
			}
			if !bytes.Equal(before, readFile(t, filepath.Join(opts.Workspace, configName))) {
				t.Fatal("mismatch changed old config")
			}
		})
	}
}

func TestReuseRejectsEditedOrUnownedConfig(t *testing.T) {
	for _, scenario := range []string{"edited", "unowned"} {
		t.Run(scenario, func(t *testing.T) {
			opts, env := inputs(t)
			if _, err := prepare(opts, environment(env)); err != nil {
				t.Fatal(err)
			}
			if scenario == "edited" {
				file := filepath.Join(opts.Workspace, configName)
				if err := os.WriteFile(file, append(readFile(t, file), []byte("\n# changed\n")...), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Remove(filepath.Join(opts.Workspace, identityName)); err != nil {
				t.Fatal(err)
			}
			if _, err := prepare(opts, environment(env)); err == nil {
				t.Fatal("unverified config reused")
			}
		})
	}
}

func TestInvalidDatasetOrRackDoesNotPublishWorkspace(t *testing.T) {
	for _, scenario := range []string{"invalid YAML", "unknown rack", "relative file", "directory", "oversized"} {
		t.Run(scenario, func(t *testing.T) {
			opts, env := inputs(t)
			source := env["DSX_STRATUMSIM_DATASET_FILE"]
			switch scenario {
			case "invalid YAML":
				if err := os.WriteFile(source, []byte("equipment: ["), 0600); err != nil {
					t.Fatal(err)
				}
			case "unknown rack":
				env["DSX_STRATUMSIM_RACKS"] = "rack-not-present"
			case "relative file":
				env["DSX_STRATUMSIM_DATASET_FILE"] = "equipment.yaml"
			case "directory":
				env["DSX_STRATUMSIM_DATASET_FILE"] = filepath.Dir(source)
			case "oversized":
				if err := os.Truncate(source, 33<<20); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := prepare(opts, environment(env)); err == nil {
				t.Fatal("invalid input accepted")
			}
			for _, name := range []string{configName, identityName, datasetName} {
				if _, err := os.Stat(filepath.Join(opts.Workspace, name)); !os.IsNotExist(err) {
					t.Fatalf("published %s after invalid input", name)
				}
			}
		})
	}
}

func TestDatasetSecretAlternative(t *testing.T) {
	opts, env := inputs(t)
	env["DSX_STRATUMSIM_DATASET_YAML"] = equipment
	if _, err := prepare(opts, environment(env)); err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("ambiguous dataset sources accepted: %v", err)
	}
	delete(env, "DSX_STRATUMSIM_DATASET_FILE")
	if _, err := prepare(opts, environment(env)); err != nil {
		t.Fatal(err)
	}
	if string(readFile(t, filepath.Join(opts.Workspace, datasetName))) != equipment {
		t.Fatal("secret dataset changed")
	}
	if bytes.Contains(readFile(t, filepath.Join(opts.Workspace, configName)), []byte("private-dataset-password")) {
		t.Fatal("secret dataset leaked to config")
	}
}

func TestInvalidArchivesAndRegistryNeverPublishConfig(t *testing.T) {
	for _, scenario := range []string{"invalid chart", "large chart", "large registry", "large dataset secret"} {
		t.Run(scenario, func(t *testing.T) {
			opts, env := inputs(t)
			switch scenario {
			case "invalid chart":
				if err := os.WriteFile(env["DSX_RMS_CHART_ARCHIVE"], []byte("not a chart"), 0600); err != nil {
					t.Fatal(err)
				}
			case "large chart":
				if err := os.Truncate(env["DSX_RMS_CHART_ARCHIVE"], 33<<20); err != nil {
					t.Fatal(err)
				}
			case "large registry":
				env["DSX_SIM_REGISTRY_CONFIG_JSON"] = strings.Repeat(" ", (1<<20)+1)
			case "large dataset secret":
				delete(env, "DSX_STRATUMSIM_DATASET_FILE")
				env["DSX_STRATUMSIM_DATASET_YAML"] = strings.Repeat(" ", (32<<20)+1)
			}
			if _, err := prepare(opts, environment(env)); err == nil {
				t.Fatal("invalid artifact accepted")
			}
			for _, name := range []string{configName, identityName} {
				if _, err := os.Stat(filepath.Join(opts.Workspace, name)); !os.IsNotExist(err) {
					t.Fatalf("published %s before artifact validation", name)
				}
			}
		})
	}
}

func TestBaseConfigMustHaveReviewedShape(t *testing.T) {
	for _, scenario := range []string{"missing deploy-nico step", "missing teardown", "nonterminal teardown", "self-target mismatch", "RMS task already configured"} {
		t.Run(scenario, func(t *testing.T) {
			opts, env := inputs(t)
			base := string(readFile(t, opts.BaseConfig))
			switch scenario {
			case "missing deploy-nico step":
				base = strings.Replace(base, "    - name: deploy-nico\n", "    - name: populate-mock-aifactory-data\n", 1)
			case "missing teardown":
				base = strings.Replace(base, "    - destroy-mock-aifactory-data\n    - destroy-nico\n", "", 1)
			case "nonterminal teardown":
				base = strings.Replace(base, "    - destroy-mock-aifactory-data\n    - destroy-nico\n", "    - destroy-nico\n    - destroy-mock-aifactory-data\n", 1)
			case "self-target mismatch":
				opts.SelfTarget = true
			case "RMS task already configured":
				base = strings.Replace(base, "\n  destroy-nico:\n", "\n  destroy-rms:\n    clients_detached: true\n  destroy-nico:\n", 1)
			}
			if base == string(readFile(t, opts.BaseConfig)) && scenario != "self-target mismatch" {
				t.Fatal("scenario did not change the base config")
			}
			if err := os.WriteFile(opts.BaseConfig, []byte(base), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := prepare(opts, environment(env)); err == nil {
				t.Fatal("unreviewed base config accepted")
			}
			if _, err := os.Stat(filepath.Join(opts.Workspace, configName)); !os.IsNotExist(err) {
				t.Fatal("published unreviewed config")
			}
		})
	}
}

func TestStagingRefusesSymlinkEscape(t *testing.T) {
	opts, env := inputs(t)
	outside := filepath.Join(filepath.Dir(opts.Workspace), "outside")
	if err := os.WriteFile(outside, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(opts.Workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(opts.Workspace, datasetName)); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(opts, environment(env)); err == nil {
		t.Fatal("staging accepted a symlink destination")
	}
	if got := string(readFile(t, outside)); got != "untouched" {
		t.Fatal("staging wrote outside workspace")
	}
	if _, err := os.Stat(filepath.Join(opts.Workspace, configName)); !os.IsNotExist(err) {
		t.Fatal("published config after staging failure")
	}
}

func TestArgumentsAndEnvironmentErrorsStayActionable(t *testing.T) {
	opts, env := inputs(t)
	for _, entry := range []struct{ variable, value string }{
		{"DSX_KUBECONFIG_PATH", "relative"}, {"DSX_RMS_CHART_ARCHIVE", "relative"}, {"DSX_SIM_REGISTRY_CONFIG_JSON", "{"},
	} {
		t.Run(entry.variable, func(t *testing.T) {
			copyEnv := map[string]string{}
			for key, value := range env {
				copyEnv[key] = value
			}
			copyEnv[entry.variable] = entry.value
			if _, err := prepare(opts, environment(copyEnv)); err == nil || !strings.Contains(err.Error(), entry.variable) {
				t.Fatalf("unhelpful validation error: %v", err)
			}
		})
	}
	for i, change := range []func(*options){
		func(o *options) { o.RemoteUser = "../another" },
		func(o *options) { o.IACDirectory = "relative" },
		func(o *options) { o.ExecMode = "typo" },
		func(o *options) { o.Workflow = "destroy-nico-microk8s" },
	} {
		t.Run(fmt.Sprintf("option%d", i), func(t *testing.T) {
			copy := opts
			change(&copy)
			if _, err := prepare(copy, environment(env)); err == nil {
				t.Fatal("invalid option accepted")
			}
		})
	}
}
