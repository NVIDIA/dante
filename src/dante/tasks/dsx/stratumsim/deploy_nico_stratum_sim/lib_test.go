// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_stratum_sim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images"

	buildtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"

	deploy_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"

	types "github.com/nvidia/dante/src/dante/tasks/dsx/stratumsim/deploy_nico_stratum_sim/types"

	hosttypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/validate_nico_build_host/types"

	registrytypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/validate_nico_registry/types"
	"gotest.tools/v3/assert"
)

func TestStratumSIMProxyDefaultsArePrivate(t *testing.T) {
	conf := report_visualizer.NormalizeStratumSIMProxyConfig(tasks.VisualizerHTTPProxyConfig{})
	assert.Equal(t, conf.Path, "/proxy/stratumsim/")
	assert.Equal(t, conf.LocalHost, "127.0.0.1")
	assert.Equal(t, conf.LocalPort, 18089)
}

func TestDeployStratumSIMDryRunReturnsSharedEndpoints(t *testing.T) {
	previous := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previous })
	enabled := true
	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
			Enabled: &enabled, Port: 8888,
			StratumSIMProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled},
		}},
	}
	task := Task{workflowConf: conf, conf: types.Config{
		Image:     "spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64",
		Namespace: "stratumsim", Name: "stratumsim", APIHost: "0.0.0.0",
		APIPort: 8088, WebTransportPort: 8089, DatabaseMode: "memory", RunAsUser: 10001,
		RegistryInsecure: &enabled, RemoteForwardPort: 18089, WaitTimeoutSeconds: 300,
		RedfishEnabled: &enabled,
	}}

	disabled := false
	buildConfig := buildtypes.Config{
		SourcePath: "/tmp/nico-source", Registry: "registry.example/nico", Tag: "revision1",
		Target: "images", BuilderName: "dante-nico", IncludeMachineATron: &disabled,
	}
	prior := &stages.Results{}
	built, err := build_nico_images.Run(conf, buildConfig, prior)
	assert.NilError(t, err)
	assert.Equal(t, built.Architecture, "remote")
	results := tasks.WorkflowResults{DeployNico: &deploy_nico.Result{BuildNicoImages: built}}
	results, err = task.Run(results)
	assert.NilError(t, err)
	t.Cleanup(func() { assert.NilError(t, stratumsim.StopRetainedStratumSIMTunnel("127.0.0.1", 18089)) })
	assert.Equal(t, results.DeployNicoStratumSim.RedfishProxyImage, "registry.example/nico/nico-runtime-container:revision1-remote")
	assert.Equal(t, results.DeployNicoStratumSim.InClusterEndpoint, "http://stratumsim.stratumsim.svc.cluster.local:8088")
	assert.Equal(t, results.DeployNicoStratumSim.PrivateEndpoint, "http://127.0.0.1:18089")
	assert.Equal(t, results.DeployNicoStratumSim.URL, "http://127.0.0.1:8888/proxy/stratumsim/docs/")
	assert.NilError(t, stratumsim.StopRetainedStratumSIMTunnel("127.0.0.1", 18089))
}

func TestRedfishProxyImageTaskSelection(t *testing.T) {
	enabled, disabled := true, false
	for _, tc := range []struct {
		name          string
		enabled       *bool
		override      string
		build         *buildtypes.Result
		want          string
		errorContains string
	}{
		{name: "disabled without build", enabled: &disabled},
		{name: "unset without build"},
		{name: "disabled ignores override", enabled: &disabled, override: "invalid"},
		{name: "missing build", enabled: &enabled, errorContains: "explicit redfish_proxy_image"},
		{name: "incomplete build", enabled: &enabled, build: &buildtypes.Result{Registry: "registry.example/nico"}, errorContains: "completed build-nico-images result"},
		{name: "build result", enabled: &enabled, build: &buildtypes.Result{Registry: "registry.example/nico", Tag: "revision1", Architecture: "arm64"}, want: "registry.example/nico/nico-runtime-container:revision1-arm64"},
		{name: "standalone override", enabled: &enabled, override: "registry.example/custom:v2", want: "registry.example/custom:v2"},
		{name: "override wins", enabled: &enabled, override: "registry.example/custom:v2", build: &buildtypes.Result{Registry: "registry.example/nico", Tag: "revision1", Architecture: "arm64"}, want: "registry.example/custom:v2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := Task{conf: types.Config{RedfishEnabled: tc.enabled, RedfishProxyImage: tc.override}}
			var results tasks.WorkflowResults
			if tc.build != nil {
				results = tasks.WorkflowResults{DeployNico: &deploy_nico.Result{BuildNicoImages: tc.build}}
			}
			image, err := task.redfishProxyImage(results)
			if tc.errorContains != "" {
				assert.ErrorContains(t, err, tc.errorContains)
				return
			}
			assert.NilError(t, err)
			assert.Equal(t, image, tc.want)
		})
	}
}

func TestMissingRedfishProxyImageFailsBeforeReplacingTunnel(t *testing.T) {
	enabled := true
	closed := false
	const port = 18090
	assert.NilError(t, stratumsim.RetainStratumSIMTunnel("127.0.0.1", port, nil, func() { closed = true }))
	t.Cleanup(func() { assert.NilError(t, stratumsim.StopRetainedStratumSIMTunnel("127.0.0.1", port)) })
	task := Task{
		conf: types.Config{RedfishEnabled: &enabled, RemoteForwardPort: port},
		workflowConf: tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
			Enabled: &enabled, StratumSIMProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalPort: port},
		}}},
	}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "completed build-nico-images result")
	assert.Assert(t, !closed, "missing image must not replace a retained tunnel or attempt SSH")
}

func TestCachedProxyImageTaskSelection(t *testing.T) {
	enabled := true
	results := tasks.WorkflowResults{DeployNico: &deploy_nico.Result{
		ValidateNicoRegistry:  &registrytypes.Result{Endpoint: "http://registry.example:5000", Reachable: true, VerifiedImages: []string{"nico/nico:revision1"}},
		ValidateNicoBuildHost: &hosttypes.Result{Architecture: "arm64"},
	}}
	for _, conf := range []types.Config{{RedfishEnabled: &enabled}, {DatasetFile: "datasets/equipment.yaml"}} {
		task := Task{conf: conf}
		image, err := task.redfishProxyImage(results)
		assert.NilError(t, err)
		assert.Equal(t, image, "registry.example:5000/nico/nico-runtime-container:revision1-arm64")
	}
}

func TestDeployStratumSIMPrivateImageCredentialsInDryRun(t *testing.T) {
	previous, previousRecord := exec.DefaultExecMode, exec.DefaultRecordFile
	t.Cleanup(func() { exec.DefaultExecMode, exec.DefaultRecordFile = previous, previousRecord })
	exec.DefaultExecMode = "dry-run"
	for _, tc := range []struct {
		name    string
		secrets []string
		auto    bool
	}{
		{name: "automatic", auto: true},
		{name: "explicit", secrets: []string{"caller-owned"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
			enabled, disabled := true, false
			conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
				Enabled: &enabled, Port: 8888,
				StratumSIMProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled},
			}}}
			conf.NGC.APIKey = "private-test-ngc-credential"
			task := Task{workflowConf: conf, conf: types.Config{
				Image: "nvcr.io/org/team/dsx-stratumsim:version", ImagePullSecrets: tc.secrets,
				Namespace: "stratumsim", Name: "stratumsim", APIHost: "0.0.0.0",
				APIPort: 8088, WebTransportPort: 8089, DatabaseMode: "memory", RunAsUser: 10001,
				RemoteForwardPort: 18089, WaitTimeoutSeconds: 300, RedfishEnabled: &disabled,
			}}
			results, err := task.Run(tasks.WorkflowResults{})
			assert.NilError(t, err)
			assert.Equal(t, results.DeployNicoStratumSim.Image, task.conf.Image)
			assert.NilError(t, stratumsim.StopRetainedStratumSIMTunnel("127.0.0.1", 18089))
			record, err := os.ReadFile(exec.DefaultRecordFile)
			assert.NilError(t, err)
			assert.Equal(t, strings.Contains(string(record), "prepare DSX image-pull secret"), tc.auto)
			assert.Assert(t, !strings.Contains(string(record), conf.NGC.APIKey))
		})
	}
}
