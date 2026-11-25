// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestMicroK8sManifestRunsTheStackInOnePod(t *testing.T) {
	req := validRequest(t.TempDir())
	req.RuntimeDir = filepath.Join(t.TempDir(), "runtime")
	runtime, _, err := stageRuntime(req)
	assert.NilError(t, err)
	device := "localhost:32000/dante-rms-device@sha256:" + strings.Repeat("b", 64)
	runner := "localhost:32000/dante-rms-test-runner@sha256:" + strings.Repeat("c", 64)
	micro := MicroK8sRequest{Request: req, Namespace: "rms-tests", RMSImage: "localhost:32000/rms@sha256:" + strings.Repeat("a", 64), DeviceImage: device, RunnerImage: runner}
	manifest, err := microK8sManifest(micro, runtime)
	assert.NilError(t, err)
	var resources struct {
		Items []struct {
			Kind string `json:"kind"`
			Spec struct {
				Template struct {
					Spec struct {
						InitContainers []struct {
							Name          string `json:"name"`
							RestartPolicy string `json:"restartPolicy"`
						} `json:"initContainers"`
						Containers []struct {
							Name string `json:"name"`
						} `json:"containers"`
					} `json:"spec"`
				} `json:"template"`
			} `json:"spec"`
		} `json:"items"`
	}
	assert.NilError(t, json.Unmarshal(manifest, &resources))
	assert.Equal(t, len(resources.Items), 3)
	assert.Equal(t, resources.Items[2].Kind, "Job")
	init := resources.Items[2].Spec.Template.Spec.InitContainers
	assert.Equal(t, len(init), 6)
	assert.Equal(t, init[0].Name, "device-environment")
	assert.Equal(t, init[0].RestartPolicy, "Always")
	assert.Equal(t, init[1].Name, "deploy-device-environment")
	assert.Equal(t, init[2].Name, "tls-setup")
	assert.Equal(t, init[3].Name, "seed-selected-rack")
	assert.Equal(t, init[4].Name, "rms-primary")
	assert.Equal(t, init[5].Name, "rms-secure-switch")
	assert.Equal(t, resources.Items[2].Spec.Template.Spec.Containers[0].Name, "rms-test-runner")
}

func TestMicroK8sRunDryRunDoesNotBuildOrDeploy(t *testing.T) {
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecord
	})
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	req := MicroK8sRequest{
		Request:       validRequest(t.TempDir()),
		RuntimeSHA256: strings.Repeat("d", 64), DeviceRevision: strings.Repeat("e", 40),
		RMSImage:    "localhost:32000/rms@sha256:" + strings.Repeat("a", 64),
		DeviceImage: "localhost:32000/dante-rms-device@sha256:" + strings.Repeat("b", 64),
		RunnerImage: "localhost:32000/dante-rms-test-runner@sha256:" + strings.Repeat("c", 64), Namespace: "rms-tests",
	}
	result, err := NewMicroK8sClient(nil).Run(context.Background(), req)
	assert.NilError(t, err)
	assert.Assert(t, !result.Executed)
	contents, err := os.ReadFile(dante_exec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(contents), "run RMS MicroK8s tests"))
}

func TestMicroK8sPublishDryRunDoesNotBuildOrPublish(t *testing.T) {
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecord
	})
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	result, err := NewMicroK8sClient(nil).Publish(context.Background(), MicroK8sPublishRequest{
		RuntimeDir: "/runtime", DanteSourcePath: "/src/dante", DeviceSourcePath: "/src/device", DeviceRevision: "main",
	})
	assert.NilError(t, err)
	assert.Assert(t, !result.Executed)
	assert.Assert(t, !result.Published)
	contents, err := os.ReadFile(dante_exec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(contents), "publish RMS MicroK8s test images"))
}

func TestMicroK8sRunRequiresPublishedDigests(t *testing.T) {
	req := MicroK8sRequest{Request: validRequest(t.TempDir()), Namespace: "rms-tests", RMSImage: "localhost:32000/rms@sha256:" + strings.Repeat("a", 64)}
	assert.ErrorContains(t, validateMicroK8sRequest(req), "device and runner images")
}

type stoppingMicroK8sRemote struct {
	calls int
}

func (r *stoppingMicroK8sRemote) Run(string, map[string]string) ([]byte, error) {
	r.calls++
	return nil, errors.New("stop before Job creation")
}

func (*stoppingMicroK8sRemote) Input(string, []byte) ([]byte, error) {
	return nil, errors.New("unexpected manifest upload")
}

func (*stoppingMicroK8sRemote) Stream(string, io.Reader) ([]byte, error) {
	return nil, errors.New("unexpected image upload")
}

func TestMicroK8sRunUsesPublishedImagesWithoutBuilding(t *testing.T) {
	req := validRequest(t.TempDir())
	req.RuntimeDir = filepath.Join(t.TempDir(), "runtime")
	_, digest, err := stageRuntime(req)
	assert.NilError(t, err)
	remote := &stoppingMicroK8sRemote{}
	result, err := (MicroK8sClient{remote: remote}).Run(context.Background(), MicroK8sRequest{
		Request: req, RuntimeSHA256: digest, DeviceRevision: strings.Repeat("e", 40),
		RMSImage:    "localhost:32000/rms@sha256:" + strings.Repeat("a", 64),
		DeviceImage: "localhost:32000/dante-rms-device@sha256:" + strings.Repeat("b", 64),
		RunnerImage: "localhost:32000/dante-rms-test-runner@sha256:" + strings.Repeat("c", 64),
		Namespace:   "rms-tests",
	})
	assert.ErrorContains(t, err, "remove prior RMS test Job")
	assert.Equal(t, remote.calls, 1)
	assert.Equal(t, result.DeviceImage, "localhost:32000/dante-rms-device@sha256:"+strings.Repeat("b", 64))
	assert.Equal(t, result.RunnerImage, "localhost:32000/dante-rms-test-runner@sha256:"+strings.Repeat("c", 64))
}

func TestMicroK8sDestroyDryRunDoesNotDelete(t *testing.T) {
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecord
	})
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	result, err := NewMicroK8sClient(nil).Destroy("rms-tests")
	assert.NilError(t, err)
	assert.Assert(t, !result.Executed)
	assert.Assert(t, !result.Destroyed)
}
