// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestAddMachineATronInstancesLegacyInstaller(t *testing.T) {
	root, capturePath := writeMachineATronCaptureInstaller(t)

	result, err := NewClient("/home/nico/.kube/config").AddMachineATronInstances(MachineATronRequest{
		SourcePath:           root,
		Instances:            10,
		ImageRegistry:        "registry.example/nico",
		ImageTag:             "abc123",
		Namespace:            "  custom-mat  ",
		RegistryPullUsername: "pull-user",
		RegistryPullSecret:   "pull-secret",
		HelmQPS:              12,
		HelmBurstLimit:       24,
	})
	assert.NilError(t, err)

	captured := readMachineATronCapture(t, capturePath)
	assert.Equal(t, captured["cwd"], filepath.Join(root, "helm-prereqs"))
	assert.Assert(t, strings.Contains(captured["args"], "<-y>"))
	assert.Assert(t, !strings.Contains(captured["args"], "<--scale>"))
	assert.Equal(t, captured["KUBECONFIG"], "/home/nico/.kube/config")
	assert.Equal(t, captured["HOST_COUNT"], "10")
	assert.Equal(t, captured["DPU_PER_HOST"], "")
	assert.Equal(t, captured["VALUES_FILE"], "")
	assert.Equal(t, captured["MAT_MULTIPOD"], "")
	assert.Equal(t, captured["MAT_NAMESPACE"], "custom-mat")
	assert.Equal(t, captured["NICO_IMAGE_REGISTRY"], "registry.example/nico")
	assert.Equal(t, captured["MAT_IMAGE_REPO"], "registry.example/nico/machine-a-tron")
	assert.Equal(t, captured["MAT_IMAGE_TAG"], "abc123")
	assert.Equal(t, captured["REGISTRY_PULL_USERNAME"], "pull-user")
	assert.Equal(t, captured["REGISTRY_PULL_SECRET"], "pull-secret")
	assert.Equal(t, captured["HELM_QPS"], "12")
	assert.Equal(t, captured["HELM_BURST"], "24")

	assert.Equal(t, result.SourcePath, root)
	assert.Equal(t, result.Instances, 10)
	assert.Equal(t, result.ValuesPath, "")
	assert.Equal(t, result.ImageRegistry, "registry.example/nico")
	assert.Equal(t, result.ImageTag, "abc123")
	assert.Equal(t, result.Mode, "override")
	assert.Equal(t, result.Release, "nico-machine-a-tron")
	assert.Equal(t, result.Namespace, "custom-mat")
}

func TestAddMachineATronInstancesCustomValuesInstaller(t *testing.T) {
	root, capturePath := writeMachineATronCaptureInstaller(t)
	valuesPath := filepath.Join(t.TempDir(), "custom values.yaml")
	assert.NilError(t, os.WriteFile(valuesPath, []byte("pods: {}\n"), 0o600))
	workingDirectory, err := os.Getwd()
	assert.NilError(t, err)
	relativeValuesPath, err := filepath.Rel(workingDirectory, valuesPath)
	assert.NilError(t, err)

	result, err := NewClient("/home/nico/.kube/config").AddMachineATronInstances(MachineATronRequest{
		SourcePath:     root,
		Instances:      99,
		ValuesPath:     relativeValuesPath,
		Namespace:      "nico-mat",
		HelmQPS:        13,
		HelmBurstLimit: 26,
	})
	assert.NilError(t, err)

	captured := readMachineATronCapture(t, capturePath)
	assert.Equal(t, captured["VALUES_FILE"], valuesPath)
	assert.Equal(t, captured["MAT_MULTIPOD"], "1")
	assert.Equal(t, captured["HOST_COUNT"], "", "the legacy instances default must not override custom values")
	assert.Equal(t, captured["DPU_PER_HOST"], "")
	assert.Equal(t, captured["HELM_QPS"], "13")
	assert.Equal(t, captured["HELM_BURST"], "26")
	assert.Assert(t, strings.Contains(captured["args"], "<-y>"))
	assert.Assert(t, !strings.Contains(captured["args"], "<--scale>"))

	assert.Equal(t, result.ValuesPath, valuesPath)
	assert.Equal(t, result.Instances, 0)
	assert.Equal(t, result.Mode, "override")
	assert.Equal(t, result.Release, "nico-machine-a-tron")
	assert.Equal(t, result.Namespace, "nico-mat")
}

func TestAddMachineATronInstancesScaleValuesUsesLifecycleCounts(t *testing.T) {
	root, capturePath := writeMachineATronCaptureInstaller(t)
	valuesPath := filepath.Join(t.TempDir(), "multipod.yaml")
	assert.NilError(t, os.WriteFile(valuesPath, []byte("pods: {}\n"), 0o600))
	hostCount, dpuPerHost := 200, 2

	result, err := NewClient("").AddMachineATronInstances(MachineATronRequest{
		SourcePath:          root,
		Instances:           10,
		ValuesPath:          valuesPath,
		LifecycleHostCount:  &hostCount,
		LifecycleDPUPerHost: &dpuPerHost,
		Mode:                " scale ",
	})
	assert.NilError(t, err)

	captured := readMachineATronCapture(t, capturePath)
	assert.Equal(t, captured["VALUES_FILE"], valuesPath)
	assert.Equal(t, captured["MAT_MULTIPOD"], "1")
	assert.Equal(t, captured["HOST_COUNT"], "200")
	assert.Equal(t, captured["DPU_PER_HOST"], "2")
	assert.Assert(t, strings.Contains(captured["args"], "<--scale>"))
	assert.Equal(t, result.Instances, 0)
	assert.Equal(t, result.ValuesPath, valuesPath)
	assert.Equal(t, result.Mode, "scale")
}

func TestAddMachineATronInstancesUsesInstallerBuiltInScaleValues(t *testing.T) {
	root, capturePath := writeMachineATronCaptureInstaller(t)

	result, err := NewClient("").AddMachineATronInstances(MachineATronRequest{
		SourcePath:    root,
		Instances:     99,
		Mode:          "scale",
		ImageRegistry: "registry.example/nico",
		ImageTag:      "abc123",
	})
	assert.NilError(t, err)

	captured := readMachineATronCapture(t, capturePath)
	assert.Equal(t, captured["VALUES_FILE"], "")
	assert.Equal(t, captured["MAT_MULTIPOD"], "1")
	assert.Equal(t, captured["HOST_COUNT"], "", "instances must not override the built-in scale topology")
	assert.Equal(t, captured["DPU_PER_HOST"], "")
	assert.Assert(t, strings.Contains(captured["args"], "<--scale>"))
	assert.Equal(t, result.Instances, 0)
	assert.Equal(t, result.ValuesPath, "")
	assert.Equal(t, result.Mode, "scale")
}

func TestAddMachineATronInstancesPreservesExplicitZeroDPUCount(t *testing.T) {
	root, capturePath := writeMachineATronCaptureInstaller(t)
	valuesPath := filepath.Join(t.TempDir(), "hosts-without-dpus.yaml")
	assert.NilError(t, os.WriteFile(valuesPath, []byte("pods: {}\n"), 0o600))
	hostCount, dpuPerHost := 20, 0

	_, err := NewClient("").AddMachineATronInstances(MachineATronRequest{
		SourcePath:          root,
		ValuesPath:          valuesPath,
		LifecycleHostCount:  &hostCount,
		LifecycleDPUPerHost: &dpuPerHost,
	})
	assert.NilError(t, err)

	captured := readMachineATronCapture(t, capturePath)
	assert.Equal(t, captured["HOST_COUNT"], "20")
	assert.Equal(t, captured["DPU_PER_HOST"], "0")
}

func TestMachineATronEnvironmentOverridesAmbientInstallerContract(t *testing.T) {
	contract := func(overrides map[string]string) map[string]string {
		environment := map[string]string{
			"DPU_PER_HOST": "", "HELM_BURST": "", "HELM_QPS": "", "HOST_COUNT": "",
			"MAT_IMAGE_REPO": "", "MAT_IMAGE_TAG": "", "MAT_MODE": "", "MAT_MULTIPOD": "",
			"MAT_NAMESPACE": "", "NICO_IMAGE_REGISTRY": "", "REGISTRY_PULL_SECRET": "",
			"REGISTRY_PULL_USERNAME": "", "VALUES_FILE": "",
		}
		for name, value := range overrides {
			environment[name] = value
		}
		return environment
	}
	for name := range contract(nil) {
		t.Setenv(name, "ambient-"+name)
	}
	hostCount, dpuPerHost := 20, 0
	tests := []struct {
		name     string
		request  MachineATronRequest
		expected map[string]string
	}{
		{
			name:    "built-in override",
			request: MachineATronRequest{Instances: 10, Mode: "override", Namespace: "nico-mat"},
			expected: contract(map[string]string{
				"HOST_COUNT": "10", "MAT_MODE": "override", "MAT_NAMESPACE": "nico-mat",
			}),
		},
		{
			name:    "custom values derive lifecycle counts",
			request: MachineATronRequest{Instances: 99, ValuesPath: "/config/mat.yaml", Mode: "override", Namespace: "nico-mat"},
			expected: contract(map[string]string{
				"VALUES_FILE": "/config/mat.yaml", "MAT_MULTIPOD": "1",
				"MAT_MODE": "override", "MAT_NAMESPACE": "nico-mat",
			}),
		},
		{
			name: "custom values select lifecycle counts",
			request: MachineATronRequest{
				ValuesPath: "/config/mat.yaml", Mode: "scale", Namespace: "custom-mat",
				LifecycleHostCount: &hostCount, LifecycleDPUPerHost: &dpuPerHost,
				ImageRegistry: "registry.example/nico/", ImageTag: "abc123",
				RegistryPullUsername: "pull-user", RegistryPullSecret: "pull-secret",
				HelmQPS: 12, HelmBurstLimit: 24,
			},
			expected: contract(map[string]string{
				"VALUES_FILE": "/config/mat.yaml", "HOST_COUNT": "20", "DPU_PER_HOST": "0",
				"MAT_MULTIPOD": "1", "MAT_MODE": "scale", "MAT_NAMESPACE": "custom-mat",
				"NICO_IMAGE_REGISTRY": "registry.example/nico",
				"MAT_IMAGE_REPO":      "registry.example/nico/machine-a-tron", "MAT_IMAGE_TAG": "abc123",
				"REGISTRY_PULL_USERNAME": "pull-user", "REGISTRY_PULL_SECRET": "pull-secret",
				"HELM_QPS": "12", "HELM_BURST": "24",
			}),
		},
		{
			name:    "built-in scale",
			request: MachineATronRequest{Instances: 99, Mode: "scale", Namespace: "nico-mat"},
			expected: contract(map[string]string{
				"MAT_MULTIPOD": "1", "MAT_MODE": "scale", "MAT_NAMESPACE": "nico-mat",
			}),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			environment := machineATronEnvironment(test.request)
			assert.DeepEqual(t, environment, test.expected)
		})
	}
}

func TestAddMachineATronInstancesRemoteDryRunRecordsInstallerEnvironmentNamesOnly(t *testing.T) {
	originalMode := exec.DefaultExecMode
	originalRecordFile := exec.DefaultRecordFile
	exec.DefaultExecMode = "dry-run"
	recordFile := filepath.Join(t.TempDir(), "dante-actions.jsonl")
	exec.DefaultRecordFile = recordFile
	t.Cleanup(func() {
		exec.DefaultExecMode = originalMode
		exec.DefaultRecordFile = originalRecordFile
	})

	result, err := NewRemoteClient(nil, "/home/nico/.kube/config").AddMachineATronInstances(MachineATronRequest{
		SourcePath:           "/home/nico/infra-controller",
		Instances:            10,
		ValuesPath:           "/home/nico/machine-a-tron/simple-hosts.yaml",
		RegistryPullUsername: "pull-user",
		RegistryPullSecret:   "must-not-be-recorded",
		HelmQPS:              15,
		HelmBurstLimit:       30,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Mode, "override")
	assert.Equal(t, result.ValuesPath, "/home/nico/machine-a-tron/simple-hosts.yaml")

	recorded, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(recorded), `"action":"ssh run script"`), 1)
	environment := recordedMachineATronEnvironment(t, recorded)
	assert.DeepEqual(t, environment, []string{
		"DPU_PER_HOST", "HELM_BURST", "HELM_QPS", "HOST_COUNT", "MAT_IMAGE_REPO",
		"MAT_IMAGE_TAG", "MAT_MODE", "MAT_MULTIPOD", "MAT_NAMESPACE", "NICO_IMAGE_REGISTRY",
		"REGISTRY_PULL_SECRET", "REGISTRY_PULL_USERNAME", "VALUES_FILE",
	})
	assert.Assert(t, !strings.Contains(string(recorded), "must-not-be-recorded"))
	assert.Assert(t, !strings.Contains(string(recorded), "/home/nico/machine-a-tron/simple-hosts.yaml"))
}

func TestAddMachineATronInstancesValidatesRequest(t *testing.T) {
	client := NewRemoteClient(nil, "/home/nico/.kube/config")
	validLegacy := MachineATronRequest{
		SourcePath: "/src", Instances: 10,
		ImageRegistry: "registry.example/nico", ImageTag: "abc123",
	}

	tests := []struct {
		name    string
		request MachineATronRequest
		error   string
	}{
		{
			name:    "source path",
			request: MachineATronRequest{Instances: 10, ImageRegistry: "registry.example/nico", ImageTag: "abc123"},
			error:   "source path",
		},
		{
			name:    "legacy instances",
			request: MachineATronRequest{SourcePath: "/src", ImageRegistry: "registry.example/nico", ImageTag: "abc123"},
			error:   "greater than zero",
		},
		{
			name:    "legacy image registry",
			request: MachineATronRequest{SourcePath: "/src", Instances: 10, ImageTag: "abc123"},
			error:   "image registry",
		},
		{
			name:    "legacy image tag",
			request: MachineATronRequest{SourcePath: "/src", Instances: 10, ImageRegistry: "registry.example/nico"},
			error:   "image tag",
		},
		{
			name:    "mode",
			request: withMachineATronMode(validLegacy, "controller"),
			error:   "mode",
		},
		{
			name: "remote values path",
			request: MachineATronRequest{
				SourcePath: "/src", ValuesPath: "relative/mat.yaml",
			},
			error: "absolute path on the NICo SSH host",
		},
		{
			name: "negative Helm QPS",
			request: MachineATronRequest{
				SourcePath: "/src", ValuesPath: "/config/mat.yaml", HelmQPS: -1,
			},
			error: "must not be negative",
		},
		{
			name: "negative Helm burst",
			request: MachineATronRequest{
				SourcePath: "/src", ValuesPath: "/config/mat.yaml", HelmBurstLimit: -1,
			},
			error: "must not be negative",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := client.AddMachineATronInstances(test.request)
			assert.ErrorContains(t, err, test.error)
		})
	}

	negativeHostCount, negativeDPUCount := -1, -1
	validHostCount, validDPUCount := 1, 0
	lifecycleTests := []struct {
		name    string
		request MachineATronRequest
		error   string
	}{
		{
			name: "host count without DPU count",
			request: MachineATronRequest{
				SourcePath: "/src", ValuesPath: "/config/mat.yaml",
				LifecycleHostCount: &validHostCount,
			},
			error: "must be set together",
		},
		{
			name: "DPU count without host count",
			request: MachineATronRequest{
				SourcePath: "/src", ValuesPath: "/config/mat.yaml",
				LifecycleDPUPerHost: &validDPUCount,
			},
			error: "must be set together",
		},
		{
			name: "lifecycle counts without values path",
			request: MachineATronRequest{
				SourcePath: "/src", Instances: 10,
				ImageRegistry: "registry.example/nico", ImageTag: "abc123",
				LifecycleHostCount: &validHostCount, LifecycleDPUPerHost: &validDPUCount,
			},
			error: "require a values path",
		},
		{
			name: "lifecycle host count",
			request: MachineATronRequest{
				SourcePath: "/src", ValuesPath: "/config/mat.yaml",
				LifecycleHostCount: &negativeHostCount, LifecycleDPUPerHost: &validDPUCount,
			},
			error: "greater than zero",
		},
		{
			name: "lifecycle DPU count",
			request: MachineATronRequest{
				SourcePath: "/src", ValuesPath: "/config/mat.yaml",
				LifecycleHostCount: &validHostCount, LifecycleDPUPerHost: &negativeDPUCount,
			},
			error: "must not be negative",
		},
	}
	for _, test := range lifecycleTests {
		t.Run(test.name, func(t *testing.T) {
			_, err := client.AddMachineATronInstances(test.request)
			assert.ErrorContains(t, err, test.error)
		})
	}
}

func TestAddMachineATronInstancesValuesFileDoesNotRequireLegacyInputs(t *testing.T) {
	originalMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = originalMode })

	result, err := NewRemoteClient(nil, "/home/nico/.kube/config").AddMachineATronInstances(MachineATronRequest{
		SourcePath: "/src",
		ValuesPath: "/config/machine-a-tron.yaml",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Mode, "override")
	assert.Equal(t, result.Namespace, "nico-mat")
}

func TestAddMachineATronInstancesCustomValuesRequiresInstallerCapabilities(t *testing.T) {
	valuesPath := filepath.Join(t.TempDir(), "values.yaml")
	assert.NilError(t, os.WriteFile(valuesPath, []byte("pods: {}\n"), 0o600))
	tests := []struct {
		name      string
		installer string
		mode      string
		error     string
	}{
		{
			name:      "values file",
			installer: "#!/usr/bin/env bash\nset -euo pipefail\nexit 0\n",
			error:     "VALUES_FILE",
		},
		{
			name:      "multipod overlay suppression",
			installer: "#!/usr/bin/env bash\nset -euo pipefail\nVALUES_FILE=\"${VALUES_FILE:-}\"\nexit 0\n",
			error:     "MAT_MULTIPOD",
		},
		{
			name: "scale mode",
			installer: `#!/usr/bin/env bash
set -euo pipefail
VALUES_FILE="${VALUES_FILE:-}"
if [[ "${MAT_MULTIPOD:-0}" != "1" ]]; then
  :
fi
exit 0
`,
			mode:  "scale",
			error: "--scale",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := writeMachineATronInstaller(t, test.installer)
			_, err := NewClient("").AddMachineATronInstances(MachineATronRequest{
				SourcePath: root, ValuesPath: valuesPath, Mode: test.mode,
			})
			assert.ErrorContains(t, err, test.error)
		})
	}
}

func TestAddMachineATronInstancesPropagatesInstallerFailure(t *testing.T) {
	root := writeMachineATronInstaller(t, `#!/usr/bin/env bash
set -euo pipefail
VALUES_FILE="${VALUES_FILE:-}"
if [[ "${MAT_MULTIPOD:-0}" != "1" ]]; then
  :
fi
echo "installer failed" >&2
exit 7
`)
	valuesPath := filepath.Join(t.TempDir(), "values.yaml")
	assert.NilError(t, os.WriteFile(valuesPath, []byte("pods: {}\n"), 0o600))

	_, err := NewClient("").AddMachineATronInstances(MachineATronRequest{
		SourcePath: root, ValuesPath: valuesPath,
	})
	assert.ErrorContains(t, err, "add machine-a-tron")
}

func writeMachineATronCaptureInstaller(t *testing.T) (string, string) {
	t.Helper()
	capturePath := filepath.Join(t.TempDir(), "machine-a-tron-environment.txt")
	installer := `#!/usr/bin/env bash
set -euo pipefail
# Capability contract exercised by custom values mode.
VALUES_FILE="${VALUES_FILE:-}"
if [[ "${MAT_MULTIPOD:-0}" != "1" ]]; then
  :
fi
case "${1:-}" in
  --scale) MAT_MODE="scale" ;;
esac
{
  printf 'cwd=%s\n' "$PWD"
  printf 'args='
  printf '<%s>' "$@"
  printf '\n'
  printf 'KUBECONFIG=%s\n' "${KUBECONFIG-}"
  printf 'HOST_COUNT=%s\n' "${HOST_COUNT-}"
  printf 'DPU_PER_HOST=%s\n' "${DPU_PER_HOST-}"
  printf 'VALUES_FILE=%s\n' "${VALUES_FILE-}"
  printf 'MAT_MULTIPOD=%s\n' "${MAT_MULTIPOD-}"
  printf 'MAT_NAMESPACE=%s\n' "${MAT_NAMESPACE-}"
	  printf 'NICO_IMAGE_REGISTRY=%s\n' "${NICO_IMAGE_REGISTRY-}"
	  printf 'MAT_IMAGE_REPO=%s\n' "${MAT_IMAGE_REPO-}"
  printf 'MAT_IMAGE_TAG=%s\n' "${MAT_IMAGE_TAG-}"
  printf 'REGISTRY_PULL_USERNAME=%s\n' "${REGISTRY_PULL_USERNAME-}"
  printf 'REGISTRY_PULL_SECRET=%s\n' "${REGISTRY_PULL_SECRET-}"
  printf 'HELM_QPS=%s\n' "${HELM_QPS-}"
  printf 'HELM_BURST=%s\n' "${HELM_BURST-}"
} > ` + shellQuote(filepath.ToSlash(capturePath)) + "\n"
	return writeMachineATronInstaller(t, installer), capturePath
}

func writeMachineATronInstaller(t *testing.T, content string) string {
	t.Helper()
	root := t.TempDir()
	installer := filepath.Join(root, "helm-prereqs", "setup-machine-a-tron.sh")
	assert.NilError(t, os.MkdirAll(filepath.Dir(installer), 0o755))
	assert.NilError(t, os.WriteFile(installer, []byte(content), 0o700))
	return root
}

func readMachineATronCapture(t *testing.T, path string) map[string]string {
	t.Helper()
	content, err := os.ReadFile(path)
	assert.NilError(t, err)
	result := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		key, value, found := strings.Cut(line, "=")
		assert.Assert(t, found, "capture line has no separator: %q", line)
		result[key] = value
	}
	return result
}

func recordedMachineATronEnvironment(t *testing.T, recorded []byte) []string {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(string(recorded)), "\n") {
		event := struct {
			Action  string `json:"action"`
			Payload string `json:"payload"`
		}{}
		assert.NilError(t, json.Unmarshal([]byte(line), &event))
		if event.Action != "ssh run script" {
			continue
		}
		payload := struct {
			Environment []string `json:"env"`
		}{}
		assert.NilError(t, json.Unmarshal([]byte(event.Payload), &payload))
		return payload.Environment
	}
	t.Fatal("dry-run did not record an SSH script action")
	return nil
}

func withMachineATronMode(request MachineATronRequest, mode string) MachineATronRequest {
	request.Mode = mode
	return request
}
