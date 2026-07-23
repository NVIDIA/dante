// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_slim_kit_task

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_slim_kit_task/types"
	"gotest.tools/v3/assert"
)

/*
Default behavior: these tests run in mock mode and do not require a real helm binary, kubectl binary, or Kubernetes cluster.
These tests use mocked helm and mocked kubectl interactions only.

** Option 1: MOCK UNIT TEST
Run manually from src/dante with mocks:
go test ./tasks/deploy_slim_kit_task -run 'Test.*' -v

** Option 2: REAL K8S CLUSTER TEST MODE FUNCTIONAL TEST
Run the Go code against a real k8s cluster by first creating the dante.yaml file under /tmp/slim_kit_workspace with the following content:
------
global:

	environment: "noop"
	exec_mode: "standard"
	visualizer:
	  enabled: true
	  host: "127.0.0.1"
	  port: 8888
	streamer:
	  enabled: true
	  host: "127.0.0.1"
	  port: 8080
	  show_controls: true

tasks:

	deploy-slim-kit-task:
	  namespace: "omniverse"
	  image: "nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1"
	  helm_release_name: "slim-kit"
	  replicas: 1
	  start_index: 1
	  work_dir: "./slim-kit-helm-chart"
	  enable_clusterip_service: true
	  enable_nodeport_service: true
	  enable_envoy_tls: false
	  domain_names:
	    - "stream.omniverse.com"
	    - "*.omniverse.com"
	  ip_addresses:
	    - "127.0.0.1"
	    - "172.16.176.59"
	destroy-slim-kit-task:
	  namespace: "omniverse"
	  helm_release_name: "slim-kit"
	  work_dir: "./slim-kit-helm-chart"
	  replicas: 2
	  start_index: 1

k8s:

	kubeconfig_path: "~/.kube/config"

workflow:
  - deploy-slim-kit-task
  - destroy-slim-kit-task

------

Then execute the workflow Go code accordingly:
cd src/dante
go run . execute --workspace /tmp/slim_kit_workspace --task deploy-slim-kit-task
OR
go run . execute --workspace /tmp/slim_kit_workspace

	** Option 3: FULL DANTE CONTAINER BUILD + RUN IN K8S CLUSTER MODE INTEGRATION TEST

cd dante

docker build --no-cache --progress=plain -t dante-local-run -f Dockerfile.dante .

	docker run -d --rm \
		--name dante-local-run \
		--network=host \
		-v /tmp/slim_kit_workspace:/tmp/slim_kit_workspace \
		-v "$HOME/.kube/config:/root/.kube/config:ro" \
		dante-local-run \
		execute --workspace /tmp/slim_kit_workspace --task deploy-slim-kit-task

docker logs dante-local-run --follow
docker stop dante-local-run
*/
func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestExtractKitDebugPorts(t *testing.T) {
	svc := service{}
	svc.Metadata.Name = "kit-nodeport-1"
	svc.Spec.Ports = []servicePort{
		{Port: 80, Protocol: "UDP", NodePort: 31996},
		{Port: 443, Protocol: "TCP", NodePort: 31849},
		{Port: 8080, Protocol: "TCP", NodePort: 30080},
	}

	mediaPort, signalingPort, err := extractKitDebugPorts(svc)
	assert.NilError(t, err)
	assert.Equal(t, mediaPort, 31996)
	assert.Equal(t, signalingPort, 31849)
}

func TestBuildKitURL(t *testing.T) {
	url := buildKitURL(tasks.WorkflowConfig{}, "10.0.0.15", 31849, 31996)
	assert.Equal(t, url, "http://127.0.0.1:8080?authenticate=false&autoconnect=true&connectivityTimeout=10000&forceWSS=false&fps=60&height=1080&maxReconnects=0&mediaport=31996&mediaserver=&nativeTouchEvents=true&server=&showControls=true&signalingport=31849&signalingserver=10.0.0.15&useNVCF=false&width=1920")
}

func TestShellQuote(t *testing.T) {
	assert.Equal(t, shellQuote("/tmp/slim_kit_workspace"), "'/tmp/slim_kit_workspace'")
	assert.Equal(t, shellQuote(""), "''")
	assert.Equal(t, shellQuote("/tmp/it's-here"), `'/tmp/it'"'"'s-here'`)
}

func TestGenerateSelfSignedTLS(t *testing.T) {
	certPEM, keyPEM, err := generateSelfSignedTLS([]string{"stream.omniverse.com", "*.omniverse.com"}, []string{"10.0.0.15", "192.168.1.20"})
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(certPEM, "BEGIN CERTIFICATE"))
	assert.Assert(t, strings.Contains(keyPEM, "BEGIN PRIVATE KEY"))

	block, _ := pem.Decode([]byte(certPEM))
	assert.Assert(t, block != nil)
	cert, err := x509.ParseCertificate(block.Bytes)
	assert.NilError(t, err)
	assert.Equal(t, cert.Subject.CommonName, "stream.omniverse.com")
	assert.DeepEqual(t, cert.DNSNames, []string{"stream.omniverse.com", "*.omniverse.com"})
	assert.Assert(t, len(cert.IPAddresses) == 2)
	assert.Assert(t, cert.IPAddresses[0].Equal(net.ParseIP("10.0.0.15")))
	assert.Assert(t, cert.IPAddresses[1].Equal(net.ParseIP("192.168.1.20")))
}

func TestBuildHelmValues(t *testing.T) {
	cfg := types.Config{
		Namespace:              "omni-streaming",
		Image:                  "nvcr.io/example/kit:latest",
		Replicas:               2,
		StartIndex:             7,
		KitMemory:              "12Gi",
		GPUResourceName:        "nvidia.com/mig-1g.24gb",
		GPUResourceQuantity:    "1",
		NodeSelector:           map[string]string{"workload-type": "mig"},
		EnableClusterIPService: true,
		EnableNodePortService:  false,
		EnableEnvoyTLS:         true,
	}

	values := buildHelmValues(cfg, "cert-data", "key-data")
	assert.Equal(t, values["namespace"], "omni-streaming")
	assert.Equal(t, values["image"], "nvcr.io/example/kit:latest")
	assert.Equal(t, values["replicas"], 2)
	assert.Equal(t, values["startIndex"], 7)
	assert.Equal(t, values["kitMemory"], "12Gi")
	assert.Equal(t, values["gpuResourceName"], "nvidia.com/mig-1g.24gb")
	assert.Equal(t, values["gpuResourceQuantity"], "1")
	assert.DeepEqual(t, values["nodeSelector"], map[string]string{"workload-type": "mig"})
	assert.Equal(t, values["enableClusterIPService"], true)
	assert.Equal(t, values["enableNodePortService"], false)
	assert.Equal(t, values["enableEnvoyTLS"], true)
	assert.Equal(t, values["tlsCert"], "cert-data")
	assert.Equal(t, values["tlsKey"], "key-data")
}

func TestRenderHelmChart_DryRunWritesActionLog(t *testing.T) {
	tmpDir := testWorkspaceDir(t, "/tmp/deploy_slim_kit_task")
	recordPath := filepath.Join(tmpDir, "dante-actions.jsonl")
	renderedPath := filepath.Join(tmpDir, "helm-rendered.yaml")
	withExecMode(t, "dry-run", recordPath)

	err := renderHelmChart("slim-kit", "/tmp/chart", "omni-streaming", "/tmp/values.yaml", renderedPath)
	assert.NilError(t, err)

	out, err := os.ReadFile(renderedPath)
	assert.NilError(t, err)
	assert.Equal(t, string(out), "")

	record, err := os.ReadFile(recordPath)
	assert.NilError(t, err)
	recordText := string(record)
	assert.Assert(t, strings.Contains(recordText, `"action":"helm Template"`))
	assert.Assert(t, strings.Contains(recordText, `"action":"helm"`))
}

func TestRenderHelmChart_ReturnsHelpfulErrorWithoutHelmInPath(t *testing.T) {
	tmpDir := testWorkspaceDir(t, "/tmp/deploy_slim_kit_task")
	renderedPath := filepath.Join(tmpDir, "helm-rendered.yaml")
	missingPath := filepath.Join(tmpDir, "missing-bin")
	assert.NilError(t, os.MkdirAll(missingPath, 0o755))
	t.Setenv("PATH", missingPath)
	withExecMode(t, "standard", "")

	err := renderHelmChart("slim-kit", "/tmp/chart", "omni-streaming", "/tmp/values.yaml", renderedPath)
	assert.ErrorContains(t, err, "failed to render slim kit helm chart")
	assert.ErrorContains(t, err, "executable file not found")
}

func TestPrintRuntimeInfo_DryRunUsesBuiltInKubectlMock(t *testing.T) {
	tmpDir := testWorkspaceDir(t, "/tmp/deploy_slim_kit_task")
	recordPath := filepath.Join(tmpDir, "dante-actions.jsonl")
	withExecMode(t, "dry-run", recordPath)

	k, err := kubectl.NewClient()
	assert.NilError(t, err)

	err = printRuntimeInfo(tasks.WorkflowConfig{}, k, "omni-streaming")
	assert.NilError(t, err)

	record, err := os.ReadFile(recordPath)
	assert.NilError(t, err)
	recordText := string(record)
	assert.Assert(t, strings.Contains(recordText, `"action":"kubectl Exec"`))
	assert.Assert(t, strings.Contains(recordText, `"action":"kubectl ListPodsByLabel"`))
}

func testWorkspaceDir(t *testing.T, fixedPath string) string {
	t.Helper()
	_ = fixedPath
	return t.TempDir()
}

func withExecMode(t *testing.T, mode, recordFile string) {
	t.Helper()
	prevMode := dante_exec.DefaultExecMode
	prevFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = mode
	dante_exec.DefaultRecordFile = recordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
		dante_exec.DefaultRecordFile = prevFile
	})
}
