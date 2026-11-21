// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestNormalizeDiagnosticsTailLines(t *testing.T) {
	assert.Equal(t, normalizeDiagnosticsTailLines(-1), -1)
	assert.Equal(t, normalizeDiagnosticsTailLines(1), 1)
	assert.Equal(t, normalizeDiagnosticsTailLines(200), 200)
	assert.Equal(t, normalizeDiagnosticsTailLines(0), 200)
	assert.Equal(t, normalizeDiagnosticsTailLines(-2), 200)
}

func TestNormalizeDiagnosticsFollowSeconds(t *testing.T) {
	assert.Equal(t, normalizeDiagnosticsFollowSeconds(30), 30)
	assert.Equal(t, normalizeDiagnosticsFollowSeconds(0), 0)
	assert.Equal(t, normalizeDiagnosticsFollowSeconds(-1), 0)
}

func TestParseDiagnosticsResult(t *testing.T) {
	helmInventory := base64.StdEncoding.EncodeToString([]byte(`[{"name":"nico","namespace":"nico-system","revision":"4","status":"deployed","chart":"nico-1.2.3","app_version":"1.2.3"}]`))
	imageInventory := base64.StdEncoding.EncodeToString([]byte(`[{"namespace":"nico-rest","pod":"nico-rest-api-1","container":"api","image":"registry/nico-rest-api:abc","image_id":"registry/nico-rest-api@sha256:def"}]`))
	configPath := base64.StdEncoding.EncodeToString([]byte("/srv/nico/helm-prereqs/values.yaml"))
	output := `
DANTE_NICO_DIAG_CLUSTER_STATUS=microk8s is running
DANTE_NICO_DIAG_KUBERNETES_VERSION=v1.32.4
DANTE_NICO_DIAG_SOURCE_REVISION=0123456789abcdef
DANTE_NICO_DIAG_REGISTRY_PRESENT=1
DANTE_NICO_DIAG_NODE_COUNT=2
DANTE_NICO_DIAG_READY_NODE_COUNT=2
DANTE_NICO_DIAG_POD_COUNT=64
DANTE_NICO_DIAG_RUNNING_POD_COUNT=60
DANTE_NICO_DIAG_COMPLETED_POD_COUNT=3
DANTE_NICO_DIAG_PENDING_POD_COUNT=1
DANTE_NICO_DIAG_FAILED_POD_COUNT=0
DANTE_NICO_DIAG_TERMINATING_POD_COUNT=2
DANTE_NICO_DIAG_RESTARTING_POD_COUNT=4
DANTE_NICO_DIAG_DEPLOYMENT_COUNT=30
DANTE_NICO_DIAG_READY_DEPLOYMENT_COUNT=30
DANTE_NICO_DIAG_STATEFULSET_COUNT=6
DANTE_NICO_DIAG_READY_STATEFULSET_COUNT=6
DANTE_NICO_DIAG_DAEMONSET_COUNT=2
DANTE_NICO_DIAG_READY_DAEMONSET_COUNT=2
DANTE_NICO_DIAG_JOB_COUNT=4
DANTE_NICO_DIAG_FAILED_JOB_COUNT=0
DANTE_NICO_DIAG_PVC_COUNT=8
DANTE_NICO_DIAG_BOUND_PVC_COUNT=8
DANTE_NICO_DIAG_HELM_RELEASE_COUNT=11
DANTE_NICO_DIAG_DEPLOYED_HELM_RELEASE_COUNT=11
DANTE_NICO_DIAG_WARNING_EVENT_COUNT=7
` + "DANTE_NICO_DIAG_HELM_RELEASES_B64=" + helmInventory + "\n" +
		"DANTE_NICO_DIAG_CONTAINER_IMAGES_B64=" + imageInventory + "\n" +
		"DANTE_NICO_DIAG_CONFIG_0=" + configPath + ",abcdef123456\n"
	result := parseDiagnosticsResult(output, 1)
	assert.Equal(t, result.ClusterStatus, "microk8s is running")
	assert.Equal(t, result.KubernetesVersion, "v1.32.4")
	assert.Equal(t, result.SourceRevision, "0123456789abcdef")
	assert.Equal(t, result.RegistryPresent, true)
	assert.Equal(t, result.NodeCount, 2)
	assert.Equal(t, result.ReadyNodeCount, 2)
	assert.Equal(t, result.PodCount, 64)
	assert.Equal(t, result.RunningPodCount, 60)
	assert.Equal(t, result.CompletedPodCount, 3)
	assert.Equal(t, result.PendingPodCount, 1)
	assert.Equal(t, result.FailedPodCount, 0)
	assert.Equal(t, result.TerminatingPodCount, 2)
	assert.Equal(t, result.RestartingPodCount, 4)
	assert.Equal(t, result.DeploymentCount, 30)
	assert.Equal(t, result.ReadyDeploymentCount, 30)
	assert.Equal(t, result.StatefulSetCount, 6)
	assert.Equal(t, result.ReadyStatefulSetCount, 6)
	assert.Equal(t, result.DaemonSetCount, 2)
	assert.Equal(t, result.ReadyDaemonSetCount, 2)
	assert.Equal(t, result.JobCount, 4)
	assert.Equal(t, result.FailedJobCount, 0)
	assert.Equal(t, result.PVCCount, 8)
	assert.Equal(t, result.BoundPVCCount, 8)
	assert.Equal(t, result.HelmReleaseCount, 11)
	assert.Equal(t, result.DeployedHelmReleaseCount, 11)
	assert.Equal(t, result.WarningEventCount, 7)
	assert.Equal(t, len(result.HelmReleases), 1)
	assert.Equal(t, result.HelmReleases[0].Chart, "nico-1.2.3")
	assert.Equal(t, len(result.ContainerImages), 1)
	assert.Equal(t, result.ContainerImages[0].ImageID, "registry/nico-rest-api@sha256:def")
	assert.Equal(t, len(result.ConfigurationVersions), 1)
	assert.Equal(t, result.ConfigurationVersions[0].Path, "/srv/nico/helm-prereqs/values.yaml")
	assert.Equal(t, result.ConfigurationVersions[0].SHA256, "abcdef123456")
}

// The namespaces are read at the same time and printed in the configured
// order. The stub holds the first namespace until the second has started, so
// reading them one after another would time out.
func TestDiagnosticsNamespaceScriptReadsNamespacesTogetherAndPrintsThemInOrder(t *testing.T) {
	directory := t.TempDir()
	stub := `#!/bin/bash
namespace=""
arguments=("$@")
for index in "${!arguments[@]}"; do
  if [[ ${arguments[$index]} == -n ]]; then namespace=${arguments[$((index + 1))]}; fi
done
case "$1 $2" in
  "get all")
    if [[ $namespace == first ]]; then
      for attempt in $(seq 1 100); do
        [[ -e "` + directory + `/second.started" ]] && break
        sleep 0.1
      done
      [[ -e "` + directory + `/second.started" ]] || echo "first was not read together with second"
    else
      touch "` + directory + `/second.started"
    fi
    echo "resources of $namespace" ;;
  "get pods") echo "pod/$namespace-pod" ;;
  "describe pod") echo "description of $5" ;;
  "logs -n")
    if [[ " $* " == *" --previous "* ]]; then echo "no previous container" >&2; exit 1; fi
    echo "logs of $4 $7" ;;
esac
`
	assert.NilError(t, os.WriteFile(filepath.Join(directory, "kubectl"), []byte(stub), 0o755))
	command := exec.Command("bash", "-c", diagnosticsNamespaceScript([]string{"first", " ", "second"}, 200))
	command.Env = append(os.Environ(), "PATH="+directory+string(os.PathListSeparator)+os.Getenv("PATH"), "TMPDIR="+directory)
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
	assert.Equal(t, string(output), strings.Join([]string{
		"=== Namespace first: resources ===",
		"resources of first",
		"=== Namespace first: describe pod first-pod ===",
		"description of first-pod",
		"=== Namespace first: logs for pod first-pod ===",
		"logs of first-pod --tail=200",
		"=== Namespace first: previous logs for pod first-pod ===",
		"no previous container",
		"=== Namespace second: resources ===",
		"resources of second",
		"=== Namespace second: describe pod second-pod ===",
		"description of second-pod",
		"=== Namespace second: logs for pod second-pod ===",
		"logs of second-pod --tail=200",
		"=== Namespace second: previous logs for pod second-pod ===",
		"no previous container",
		"",
	}, "\n"))
	// Each namespace's file is removed once it has been printed.
	left, err := filepath.Glob(filepath.Join(directory, "tmp.*"))
	assert.NilError(t, err)
	assert.Equal(t, len(left), 0)
}

// A namespace whose file cannot be created is read at once, after the
// namespaces ahead of it have been printed, so the configured order holds.
func TestDiagnosticsNamespaceScriptKeepsTheOrderWhenALaterFileCannotBeCreated(t *testing.T) {
	directory := t.TempDir()
	stubs := map[string]string{
		// The first file is created; the second is refused.
		"mktemp": "#!/bin/sh\nif [ -e \"" + directory + "/made\" ]; then echo 'no space left on device' >&2; exit 1; fi\ntouch \"" + directory + "/made\"\nexec /usr/bin/mktemp \"$@\"\n",
		"kubectl": `#!/bin/bash
case "$1 $2" in
  "get all") [[ $4 != first ]] || sleep 1; echo "resources of $4" ;;
esac
`,
	}
	for name, stub := range stubs {
		assert.NilError(t, os.WriteFile(filepath.Join(directory, name), []byte(stub), 0o755))
	}
	command := exec.Command("bash", "-c", diagnosticsNamespaceScript([]string{"first", "second"}, 200))
	command.Env = append(os.Environ(), "PATH="+directory+string(os.PathListSeparator)+os.Getenv("PATH"), "TMPDIR="+directory)
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
	assert.Equal(t, string(output), strings.Join([]string{
		"no space left on device",
		"=== Namespace first: resources ===",
		"resources of first",
		"=== Namespace second: resources ===",
		"resources of second",
		"",
	}, "\n"))
}

func TestDiagnosticsNamespaceScriptPrintsANamespaceWhoseFileCannotBeCreated(t *testing.T) {
	directory := t.TempDir()
	stubs := map[string]string{
		"mktemp": "#!/bin/sh\necho 'no space left on device' >&2\nexit 1\n",
		"kubectl": `#!/bin/bash
case "$1 $2" in
  "get all") echo "resources of $4" ;;
esac
`,
	}
	for name, stub := range stubs {
		assert.NilError(t, os.WriteFile(filepath.Join(directory, name), []byte(stub), 0o755))
	}
	command := exec.Command("bash", "-c", diagnosticsNamespaceScript([]string{"first", "second"}, 200))
	command.Env = append(os.Environ(), "PATH="+directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
	assert.Equal(t, string(output), strings.Join([]string{
		"no space left on device",
		"=== Namespace first: resources ===",
		"resources of first",
		"no space left on device",
		"=== Namespace second: resources ===",
		"resources of second",
		"",
	}, "\n"))
}

// The cleanup runs under the remote script's errexit: it leaves the script's
// exit status alone when no reader is running, and removes the report files
// when collection stops early.
func TestDiagnosticsCleanupKeepsTheExitStatusAndRemovesReportFiles(t *testing.T) {
	directory := t.TempDir()
	output, err := exec.Command("bash", "-c", "set -euo pipefail\n"+diagnosticsCleanup+"true\n").CombinedOutput()
	assert.NilError(t, err, string(output))

	docker, namespace := filepath.Join(directory, "docker"), filepath.Join(directory, "namespace")
	for _, file := range []string{docker, namespace} {
		assert.NilError(t, os.WriteFile(file, nil, 0o600))
	}
	script := "set -euo pipefail\n" + diagnosticsCleanup + "docker_usage='" + docker + "'\nsleep 30 >'" + docker + "' &\nnamespace_outputs+=('" + namespace + "')\nexit 7\n"
	err = exec.Command("bash", "-c", script).Run()
	var exit *exec.ExitError
	assert.Assert(t, errors.As(err, &exit))
	assert.Equal(t, exit.ExitCode(), 7)
	left, err := os.ReadDir(directory)
	assert.NilError(t, err)
	assert.Equal(t, len(left), 0)
}
