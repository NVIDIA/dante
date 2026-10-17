// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package archive_nemoclaw_run

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	report_generator "github.com/nvidia/dante/src/dante/pkg/report_generator/types"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/archive_nemoclaw_run/types"
	deploy_nemoclaw "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemoclaw/types"
	deploy_nim "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nim/types"
	deploy_ollama "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_ollama/types"
	deploy_vllm "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_vllm/types"
	provision_nemoclaw_vm "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	validate_nemoclaw "github.com/nvidia/dante/src/dante/tasks/nemoclaw/validate_nemoclaw/types"
	"gotest.tools/v3/assert"
)

func TestTaskGetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestManifestUsesCurrentDeploymentAcrossProviderPasses(t *testing.T) {
	task := Task{}
	task.workflowConf.Tasks.DeployNemoclaw.InferenceModel = "stale-workspace-model"
	results := tasks.WorkflowResults{
		DeployNemoclaw: &deploy_nemoclaw.Result{SandboxName: "nemoclaw"},
		DeployOllama:   &deploy_ollama.Result{PreloadModels: []string{"old-ollama"}},
		DeployVllm:     &deploy_vllm.Result{VLLMArgs: map[string]any{"model": "old-vllm"}},
		DeployNim:      &deploy_nim.Result{ModelName: "old-nim"},
	}
	for _, provider := range []string{"ollama", "vllm", "nim"} {
		t.Run(provider, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "deploy", "deploy-nemoclaw-metrics.json")
			assert.NilError(t, os.MkdirAll(filepath.Dir(path), 0755))
			raw := []byte(`{"status":"success","sandbox":{"name":"nemoclaw"},"inference":{"selected_provider":"` + provider + `","model":"actual-` + provider + `"}}`)
			assert.NilError(t, os.WriteFile(path, raw, 0600))
			manifest := task.buildManifest(results, "run", root, nil)
			assert.Equal(t, manifest["model"], "", "accumulated results are ambiguous")
			assert.NilError(t, task.applyDeploymentProvenance(root, manifest))
			assert.Equal(t, manifest["backend"], provider)
			assert.Equal(t, manifest["model"], "actual-"+provider)
			assert.Equal(t, mapValue(manifest, "inference_provenance")["source"], "deploy/deploy-nemoclaw-metrics.json")
			captured, err := os.ReadFile(path)
			assert.NilError(t, err)
			assert.Equal(t, string(captured), string(raw), "raw evidence must remain unchanged")
			// Intentional archive labels do not conceal the recorded actual values.
			task.conf.Model, task.conf.Backend = "custom-label", "custom-backend"
			assert.NilError(t, task.applyDeploymentProvenance(root, manifest))
			labeled := task.buildManifest(results, "run", root, nil)
			assert.NilError(t, task.applyDeploymentProvenance(root, labeled))
			assert.Equal(t, labeled["model"], "custom-label")
			assert.Equal(t, labeled["backend"], "custom-backend")
			assert.Equal(t, mapValue(labeled, "inference_provenance")["model"], "actual-"+provider)
			task.conf.Model, task.conf.Backend = "", ""
		})
	}
	// A resumed archive without runtime deploy results must not use global defaults.
	manifest := task.buildManifest(tasks.WorkflowResults{DeployNemoclaw: results.DeployNemoclaw}, "run", t.TempDir(), nil)
	assert.Equal(t, manifest["model"], "")
	for _, raw := range []string{
		`{"status":"failed","inference":{"selected_provider":"nim","model":"attempted-model"}}`,
		`{"status":"success","inference":{"selected_provider":"nim"}}`,
	} {
		root := t.TempDir()
		assert.NilError(t, os.MkdirAll(filepath.Join(root, "deploy"), 0755))
		assert.NilError(t, os.WriteFile(filepath.Join(root, "deploy", "deploy-nemoclaw-metrics.json"), []byte(raw), 0600))
		assert.NilError(t, task.applyDeploymentProvenance(root, manifest))
		assert.Equal(t, manifest["model"], "")
		assert.Assert(t, manifest["inference_provenance"] == nil)
	}
}

func TestSelectedRuntimeContainerUsesDeploymentStateWithoutRuntimeResult(t *testing.T) {
	script := (Task{}).buildRemoteArchiveScript(tasks.WorkflowResults{DeployNemoclaw: &deploy_nemoclaw.Result{}})
	start := strings.Index(script, "selected_runtime_container() {")
	end := strings.Index(script[start:], "\nSTATE_DIR=")
	assert.Assert(t, start >= 0 && end > 0)
	root := t.TempDir()
	for _, provider := range []string{"ollama", "vllm", "nim"} {
		assert.NilError(t, os.Mkdir(filepath.Join(root, provider), 0755))
		assert.NilError(t, os.WriteFile(filepath.Join(root, provider, "container-name"), []byte("custom-"+provider+"\n"), 0600))
	}
	for _, test := range []struct{ provider, want string }{{"nim", "custom-nim"}, {"vllm", "custom-vllm"}, {"ollama", "custom-ollama"}, {"../outside", ""}} {
		assert.NilError(t, os.WriteFile(filepath.Join(root, "deploy-nemoclaw-metrics.json"), []byte(`{"inference":{"selected_provider":"`+test.provider+`"}}`), 0600))
		cmd := exec.Command("bash", "-c", "set -eu\nSTATE_DIR=$1\nARCHIVE_AGENT=openclaw\n"+script[start:start+end]+"\nselected_runtime_container", "test", root)
		output, err := cmd.CombinedOutput()
		assert.NilError(t, err, string(output))
		assert.Equal(t, strings.TrimSpace(string(output)), test.want)
	}
}

func TestRunSkipsWhenSkipPointerIsTrue(t *testing.T) {
	task := Task{
		conf: types.Config{
			Skip: boolPtr(true),
		},
	}

	results, err := task.Run(tasks.WorkflowResults{})

	assert.NilError(t, err)
	assert.Assert(t, results.ArchiveNemoclawRun == nil)
}

func TestBundleDirDefaultsToReportParent(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				Reporter: report_generator.Config{
					File: report_generator.FileConfig{
						Directory: "/workspace/reports/run-id/engine",
					},
				},
			},
		},
	}

	assert.Equal(t, task.bundleDir(), "/workspace/reports/run-id")
}

func TestBuildManifestInfersBackendAgentModelAndVMReuse(t *testing.T) {
	task := Task{
		conf: types.Config{},
		workflowConf: tasks.WorkflowConfig{
			WorkflowName: "bench",
			Workflows: tasks.WorkflowMap{
				"bench": {
					{Name: "provision-nemoclaw-vm"},
					{Name: "deploy-vllm"},
					{Name: "deploy-nemoclaw"},
					{Name: "aiperf"},
					{Name: TaskName},
				},
			},
		},
	}
	results := tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_nemoclaw_vm.Result{InstanceID: "i-123"},
		DeployVllm: &deploy_vllm.Result{
			ContainerName: "vllm",
			VLLMArgs: map[string]any{
				"model": "nvidia/Qwen3.6-35B-A3B-NVFP4",
			},
		},
	}

	manifest := task.buildManifest(results, "run-1", "/tmp/run-1", nil)

	assert.Equal(t, manifest["backend"], "vllm")
	assert.Equal(t, manifest["agent"], "")
	assert.Equal(t, manifest["model"], "nvidia/Qwen3.6-35B-A3B-NVFP4")
	assert.Equal(t, manifest["vm_preserved"], true)
	assert.DeepEqual(t, manifest["task_sequence"], []string{"provision-nemoclaw-vm", "deploy-vllm", "deploy-nemoclaw", "aiperf", TaskName})
	cloud := manifest["cloud_instance"].(map[string]any)
	assert.Equal(t, cloud["instance_id"], "i-123")
}

func TestBuildManifestIncludesSandboxName(t *testing.T) {
	task := Task{}
	results := tasks.WorkflowResults{
		DeployNemoclaw: &deploy_nemoclaw.Result{SandboxName: "nemoclaw-main"},
	}

	manifest := task.buildManifest(results, "run-1", "/tmp/run-1", nil)

	assert.Equal(t, manifest["sandbox_name"], "nemoclaw-main")
}

func TestBuildTimelineUsesLifecycleStats(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			WorkflowName: "bench",
			Workflows: tasks.WorkflowMap{
				"bench": {
					{Name: "deploy-vllm"},
					{Name: TaskName},
				},
			},
		},
	}
	statsJSON := lifecycleStatsJSON("deploy-vllm", 1, 1700000000000, 1250, "success")

	timeline := task.buildTimeline(tasks.WorkflowResults{}, statsJSON)

	assert.Equal(t, timeline[0].Phase, "deploy-vllm")
	assert.Equal(t, timeline[0].Status, "started")
	assert.Equal(t, timeline[1].Phase, "deploy-vllm")
	assert.Equal(t, timeline[1].Status, "completed")
	assert.Equal(t, timeline[1].DurationMS, int64(1250))
	assert.Equal(t, timeline[2].Phase, TaskName)
	assert.Equal(t, timeline[2].Status, "running")
}

func TestBuildRemoteArchiveScriptCapturesOpenClawGatewayLog(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:          "~/.dante/nemoclaw",
			AIPerfArtifactDir: "~/.dante/nemoclaw/aiperf/artifacts",
		},
	}
	results := tasks.WorkflowResults{
		ValidateNemoclaw: &validate_nemoclaw.Result{SandboxName: "nemoclaw-main"},
	}

	script := task.buildRemoteArchiveScript(results)

	assert.Assert(t, strings.Contains(script, "SANDBOX_NAME='nemoclaw-main'"))
	assert.Assert(t, strings.Contains(script, "capture_openclaw_gateway_artifacts \"$SANDBOX_NAME\""))
	assert.Assert(t, strings.Contains(script, "sandbox_container_id_with_docker \"$sandbox_name\" docker_cmd"))
	assert.Assert(t, strings.Contains(script, "for log_path in /tmp/gateway.log /sandbox/.openclaw/logs/gateway-persistent.log"))
	assert.Assert(t, strings.Contains(script, "openshell-${sandbox_name}-"))
}

func TestRemoteArchiveUsesSharedSandboxDiscoveryAndCapturesNativeLogs(t *testing.T) {
	for _, tc := range []struct {
		name, labeled, legacy, logMode string
		ambiguous                      bool
	}{
		{name: "native", labeled: "native123", logMode: "both"},
		{name: "persistent only", labeled: "native123", logMode: "persistent"},
		{name: "legacy", legacy: "native123\topenshell-nemoclaw-uuid", logMode: "both"},
		{name: "ambiguous", labeled: "native123\nnative456", logMode: "both", ambiguous: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			assert.NilError(t, os.Mkdir(filepath.Join(root, "telemetry"), 0755))
			script := (Task{}).buildRemoteArchiveScript(tasks.WorkflowResults{})
			boundary := strings.Index(script, "\nSTATE_DIR=\"$(expand_path")
			assert.Assert(t, boundary > 0)
			mock := `
ARCHIVE_ROOT=$1
docker_cmd() {
  case "$1" in
    ps)
      if [[ "$*" == *"--filter"* ]]; then
        [[ "$*" == *"label=openshell.ai/managed-by=openshell"* ]] || return 1
        [[ "$*" == *"label=openshell.ai/sandbox-name=nemoclaw"* ]] || return 1
        [[ "$*" == *"label=openshell.ai/sandbox-workspace=default"* ]] || return 1
        [[ "$*" != *"sandbox-namespace="* ]] || return 1
        printf '%s\n' "$LABELED"
      else
        printf '%s\n' "$LEGACY"
      fi
      ;;
    inspect) printf '{}\n' ;;
    exec)
      [ "$2" = native123 ] || return 1
      printf '%s\n' "$*" >> "$ARCHIVE_ROOT/exec-events.txt"
      shift 2
      case "$1" in
        test)
          [ "$3" = /sandbox/.openclaw/logs/gateway-persistent.log ] || [ "$LOG_MODE" = both ]
          ;;
        cat)
          case "$2" in
            /tmp/gateway.log) printf 'native gateway log\n' ;;
            /sandbox/.openclaw/logs/gateway-persistent.log) printf 'persistent gateway history\n' ;;
            *) return 1 ;;
          esac
          ;;
        sh) printf 'diagnostic fixture\n' ;;
        *) return 1 ;;
      esac
      ;;
    *) return 1 ;;
  esac
}
capture_openclaw_gateway_artifacts nemoclaw
`
			cmd := exec.Command("bash", "-c", script[:boundary]+mock, "test", root)
			cmd.Env = append(os.Environ(), "LABELED="+tc.labeled, "LEGACY="+tc.legacy, "LOG_MODE="+tc.logMode)
			output, err := cmd.CombinedOutput()
			assert.NilError(t, err, string(output))
			if tc.ambiguous {
				_, err := os.Stat(filepath.Join(root, "exec-events.txt"))
				assert.Assert(t, os.IsNotExist(err), "ambiguous discovery must not execute inside any candidate")
				diagnostic, err := os.ReadFile(filepath.Join(root, "telemetry/sandbox-discovery.stderr"))
				assert.NilError(t, err)
				assert.Assert(t, strings.Contains(string(diagnostic), "Ambiguous OpenShell sandbox"))
				return
			}
			id, err := os.ReadFile(filepath.Join(root, "runtime/openclaw/sandbox-container-id.txt"))
			assert.NilError(t, err)
			assert.Equal(t, strings.TrimSpace(string(id)), "native123")
			persistent, err := os.ReadFile(filepath.Join(root, "runtime/openclaw/gateway-persistent.log"))
			assert.NilError(t, err)
			assert.Equal(t, string(persistent), "persistent gateway history\n")
			gateway, err := os.ReadFile(filepath.Join(root, "runtime/openclaw/gateway.log"))
			if tc.logMode == "both" {
				assert.NilError(t, err)
				assert.Equal(t, string(gateway), "native gateway log\n")
			} else {
				assert.Assert(t, os.IsNotExist(err))
			}
		})
	}
}

func TestContainerNamesIncludeResultsAndConfig(t *testing.T) {
	task := Task{
		conf: types.Config{
			ContainerNames: []string{"custom", "nim"},
		},
	}
	results := tasks.WorkflowResults{
		DeployNim: &deploy_nim.Result{ContainerName: "nim"},
	}

	names := task.containerNames(results)

	assert.DeepEqual(t, names, []string{"custom", "nim"})
}

func TestExtractArchivePayloadReadsMarkedBase64(t *testing.T) {
	payload := []byte("archive-bytes")
	output := []byte("noise\n" + archiveBeginMarker + "\n" + base64.StdEncoding.EncodeToString(payload) + "\n" + archiveEndMarker + "\n")

	got, err := extractArchivePayload(output)

	assert.NilError(t, err)
	assert.DeepEqual(t, got, payload)
}

func TestExtractTarGzRejectsUnsafePath(t *testing.T) {
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	err := tarWriter.WriteHeader(&tar.Header{Name: "../escape.txt", Mode: 0644, Size: int64(len("bad"))})
	assert.NilError(t, err)
	_, err = tarWriter.Write([]byte("bad"))
	assert.NilError(t, err)
	assert.NilError(t, tarWriter.Close())
	assert.NilError(t, gzipWriter.Close())

	err = extractTarGz(t.TempDir(), bytes.NewReader(buffer.Bytes()))

	assert.ErrorContains(t, err, "unsafe archive path")
}

func TestRedactBundleMasksConfiguredAndCommonSecrets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "secret.log")
	assert.NilError(t, os.MkdirAll(filepath.Dir(path), 0755))
	content := "password: hunter2\nAuthorization: Bearer abc123\nurl=http://x.test/?token=tok123\nliteral secret-value\n"
	assert.NilError(t, os.WriteFile(path, []byte(content), 0644))

	err := redactBundle(dir, []string{"secret-value"})

	assert.NilError(t, err)
	redacted, err := os.ReadFile(path)
	assert.NilError(t, err)
	text := string(redacted)
	assert.Assert(t, !strings.Contains(text, "hunter2"))
	assert.Assert(t, !strings.Contains(text, "abc123"))
	assert.Assert(t, !strings.Contains(text, "tok123"))
	assert.Assert(t, !strings.Contains(text, "secret-value"))
	assert.Assert(t, strings.Contains(text, "<redacted>"))
}

func TestBundleCheckValidatesRequiredArtifactsAndSecretScan(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, ensureBundleLayout(dir))
	for _, relative := range []string{
		"manifest.json",
		"timeline.json",
		"logs/workflow-results-before-archive.json",
		"logs/log-before-archive.json",
		"logs/stats-before-archive.json",
		"environment/host-snapshot-after.json",
		"environment/host-snapshot-before.json",
		"runtime/docker-ps.json",
	} {
		assert.NilError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, relative)), 0755))
		assert.NilError(t, os.WriteFile(filepath.Join(dir, relative), []byte("{}\n"), 0644))
	}
	assert.NilError(t, os.MkdirAll(filepath.Join(dir, "benchmark", "aiperf-artifacts"), 0755))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "telemetry", "ports.txt"), []byte("ports\n"), 0644))

	check := bundleCheck(dir, nil, bundleCheckOptions{RemoteExtracted: true, IncludeAIPerf: true, Redaction: true})

	assert.Equal(t, check["status"], "ok")
}

func TestBundleCheckMarksUnredactedSecretsUnsafe(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, ensureBundleLayout(dir))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "leak.txt"), []byte("AWS_ACCESS_KEY_ID=AKIA1234567890ABCDEF\n"), 0644))

	check := bundleCheck(dir, nil, bundleCheckOptions{})

	assert.Equal(t, check["status"], "unsafe")
}

func TestWriteNemoDeepCodeAnalysisPublishesVisualizerArtifacts(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, ensureBundleLayout(dir))
	assert.NilError(t, writeJSON(filepath.Join(dir, "nemo-deep-code", "metrics.json"), map[string]any{
		"status":                        "success",
		"prompt_count":                  1,
		"total_runs":                    2,
		"successful_runs":               2,
		"failed_runs":                   0,
		"repetitions":                   2,
		"parallel_workers":              1,
		"pass_rate":                     1.0,
		"prompt_wall_clock_p50_seconds": 8.5,
		"prompt_wall_clock_p90_seconds": 9.5,
		"wall_clock_seconds":            18.0,
		"dcode_available":               true,
		"deepagents_config_present":     true,
		"summary_rows": []map[string]any{{
			"name":                   "smoke",
			"total_runs":             2,
			"successful_runs":        2,
			"failed_runs":            0,
			"pass_rate":              1.0,
			"wall_clock_p50_seconds": 8.5,
			"wall_clock_p90_seconds": 9.5,
		}},
	}))
	assert.NilError(t, writeJSON(filepath.Join(dir, "deploy", "deploy-nemoclaw-metrics.json"), map[string]any{
		"duration_ms": 42000,
		"inference": map[string]any{
			"selected_provider": "nvidia",
			"model":             "nvidia/nemotron-3-ultra-550b-a55b",
		},
	}))

	manifest := map[string]any{
		"run_id":        "2026-07-09_00-15-56-test",
		"hostname":      "spark-1",
		"workflow_name": "deploy-nvidia-hosted-deepcode",
		"model":         "nvidia/nemotron-3-ultra-550b-a55b",
	}

	assert.NilError(t, writeNemoDeepCodeAnalysis(dir, manifest))

	manifestBytes, err := os.ReadFile(filepath.Join(dir, "analysis", "manifest.json"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(manifestBytes), "Spark1 Nemo Deep Code Perf Analysis"))
	summaryBytes, err := os.ReadFile(filepath.Join(dir, "analysis", "perf-summary.json"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(summaryBytes), `"total_runs": 2`))
	htmlBytes, err := os.ReadFile(filepath.Join(dir, "analysis", "perf-summary.html"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(htmlBytes), "Prompt Rows"))
}

func TestWriteAIPerfAnalysisPublishesVisualizerArtifacts(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, ensureBundleLayout(dir))
	assert.NilError(t, writeJSON(filepath.Join(dir, "benchmark", "aiperf-summary.json"), map[string]any{
		"status":           "success",
		"benchmark_status": "success",
		"matrix": map[string]any{
			"concurrency":   []any{1},
			"endpoint_type": "chat",
			"input_tokens":  []any{32},
			"output_tokens": []any{16},
			"request_count": 1,
			"streaming":     false,
		},
		"runs": []any{
			map[string]any{
				"target":                     "ollama-direct",
				"runtime":                    "ollama-direct",
				"provider":                   "ollama",
				"group":                      "direct",
				"benchmark_role":             "primary",
				"model":                      "nemotron-3-nano:30b",
				"tokenizer":                  "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-NVFP4",
				"concurrency":                1,
				"status":                     "success",
				"failed_requests":            0,
				"requests_per_second":        0.045,
				"output_tokens_per_second":   73.4,
				"tokens_per_second_per_user": 73.4,
				"request_latency_p50":        22152.8,
				"request_latency_p90":        22152.8,
				"duration_ms":                33765.0,
				"input_tokens_mean":          32,
				"output_tokens_mean":         16,
			},
			map[string]any{
				"target":                     "openclaw-agent",
				"runtime":                    "openclaw-agent",
				"provider":                   "ollama",
				"group":                      "agent",
				"benchmark_role":             "primary",
				"model":                      "openclaw/default",
				"concurrency":                1,
				"status":                     "success",
				"failed_requests":            0,
				"requests_per_second":        0.133,
				"output_tokens_per_second":   3.85,
				"tokens_per_second_per_user": 3.85,
				"request_latency_p50":        7528.5,
				"request_latency_p90":        7528.5,
			},
		},
		"targets": []any{
			map[string]any{"name": "ollama-direct", "runtime": "ollama", "provider": "ollama", "group": "direct"},
			map[string]any{"name": "openclaw-agent", "runtime": "ollama", "provider": "ollama", "group": "agent"},
		},
	}))
	manifest := map[string]any{
		"run_id":        "2026-07-09_03-59-00-test",
		"hostname":      "spark-1",
		"workflow_name": "deploy-nemoclaw-with-ollama",
	}

	assert.NilError(t, writeAIPerfAnalysis(dir, manifest))

	manifestBytes, err := os.ReadFile(filepath.Join(dir, "analysis", "manifest.json"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(manifestBytes), "Spark1 NemoClaw Perf Analysis"))
	summaryBytes, err := os.ReadFile(filepath.Join(dir, "analysis", "perf-summary.json"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(summaryBytes), `"target": "ollama-direct"`))
	htmlBytes, err := os.ReadFile(filepath.Join(dir, "analysis", "perf-summary.html"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(htmlBytes), "Primary AIPerf Cells"))
	assert.Assert(t, strings.Contains(string(htmlBytes), "Raw AIPerf Minutiae"))
	assert.Assert(t, strings.Contains(string(htmlBytes), "openclaw-agent"))
}

func TestWriteAIPerfAnalysisAccumulatesProviderPassesWithoutDuplicatingRetries(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, ensureBundleLayout(dir))
	manifest := map[string]any{
		"run_id":        "2026-07-13_15-02-31-test",
		"hostname":      "spark-1",
		"workflow_name": "deploy-nemoclaw-all",
	}

	writeProvider := func(provider, directTarget, agentTarget string) {
		t.Helper()
		assert.NilError(t, writeJSON(filepath.Join(dir, "benchmark", "aiperf-summary.json"), map[string]any{
			"status": "success",
			"matrix": map[string]any{
				"concurrency":   []any{1},
				"input_tokens":  []any{32},
				"output_tokens": []any{16},
				"request_count": 1,
				"streaming":     false,
			},
			"runs": []any{
				map[string]any{"provider": provider, "target": directTarget, "runtime": directTarget, "model": provider + "-model", "benchmark_role": "primary", "concurrency": 1, "input_tokens_mean": 32, "output_tokens_mean": 16, "status": "success"},
				map[string]any{"provider": provider, "target": agentTarget, "runtime": agentTarget, "model": "openclaw/default", "benchmark_role": "primary", "concurrency": 1, "input_tokens_mean": 32, "output_tokens_mean": 16, "status": "success"},
			},
			"targets": []any{
				map[string]any{"provider": provider, "name": directTarget, "models": []any{provider + "-model"}},
				map[string]any{"provider": provider, "name": agentTarget, "models": []any{"openclaw/default"}},
			},
		}))
		assert.NilError(t, writeAIPerfAnalysis(dir, manifest))
	}

	writeProvider("ollama", "ollama-direct", "openclaw-agent")
	writeProvider("vllm", "vllm-direct", "openclaw-agent")
	writeProvider("vllm", "vllm-direct", "openclaw-agent")

	summary, err := readLocalJSONMap(filepath.Join(dir, "analysis", "perf-summary.json"))
	assert.NilError(t, err)
	assert.Equal(t, len(anySlice(summary["summary_rows"])), 4)
	metrics := mapValue(summary, "aiperf_summary")
	assert.Equal(t, intMapValue(metrics, "run_count"), 4)
	assert.Equal(t, intMapValue(metrics, "successful_runs"), 4)

	htmlBytes, err := os.ReadFile(filepath.Join(dir, "analysis", "perf-summary.html"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(htmlBytes), "ollama-direct"))
	assert.Assert(t, strings.Contains(string(htmlBytes), "vllm-direct"))
}

func TestAnalysisIndexPreservesAIPerfAndDeepCodeArtifacts(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, ensureBundleLayout(dir))
	assert.NilError(t, writeJSON(filepath.Join(dir, "benchmark", "aiperf-summary.json"), map[string]any{
		"matrix": map[string]any{"streaming": true},
		"runs": []any{map[string]any{
			"target": "ollama-direct", "runtime": "ollama-direct", "provider": "ollama",
			"benchmark_role": "primary", "model": "test-model", "concurrency": 1, "status": "success",
		}},
	}))
	assert.NilError(t, writeJSON(filepath.Join(dir, "nemo-deep-code", "metrics.json"), map[string]any{
		"status": "success", "total_runs": 1, "successes": 1, "failures": 0,
	}))
	manifest := map[string]any{"run_id": "combined-run", "workflow_name": "combined"}

	assert.NilError(t, writeAIPerfAnalysis(dir, manifest))
	assert.NilError(t, writeNemoDeepCodeAnalysis(dir, manifest))

	for _, name := range []string{
		"aiperf-summary.json", "aiperf-summary.html",
		"nemo-deep-code-summary.json", "nemo-deep-code-summary.html",
		"perf-summary.json", "perf-summary.html", "manifest.json",
	} {
		assert.Assert(t, localFileExists(filepath.Join(dir, "analysis", name)), "missing %s", name)
	}
	combined, err := os.ReadFile(filepath.Join(dir, "analysis", "perf-summary.html"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(combined), "Primary Streaming AIPerf Cells"))
	assert.Assert(t, strings.Contains(string(combined), "Nemo Deep Code Perf Analysis"))
}

func boolPtr(value bool) *bool {
	return &value
}

func lifecycleStatsJSON(taskName string, occurrence int, startedMS int64, durationMS int64, state string) []byte {
	entries := []metricEntry{
		{
			Name:  "nemoclaw_" + strings.ReplaceAll(taskName, "-", "_") + "_dante_started_unix_ms",
			Value: float64(startedMS),
			Attributes: map[string]any{
				"path":            "dante_started_unix_ms",
				"task":            taskName,
				"task_occurrence": float64(occurrence),
			},
		},
		{
			Name:  "nemoclaw_" + strings.ReplaceAll(taskName, "-", "_") + "_dante_duration_ms",
			Value: float64(durationMS),
			Attributes: map[string]any{
				"path":            "dante_duration_ms",
				"task":            taskName,
				"task_occurrence": float64(occurrence),
			},
		},
		{
			Name:  "nemoclaw_" + strings.ReplaceAll(taskName, "-", "_") + "_dante_task_state_info",
			Value: 1,
			Attributes: map[string]any{
				"path":            "dante_task_state",
				"task":            taskName,
				"task_occurrence": float64(occurrence),
				"value":           state,
			},
		},
	}
	content, _ := json.Marshal(entries)
	return content
}

func TestTimelineDoesNotReuseEarlierResultForLaterOccurrence(t *testing.T) {
	task := Task{workflowConf: tasks.WorkflowConfig{WorkflowName: "bench", Workflows: tasks.WorkflowMap{"bench": {{Name: "deploy-vllm"}, {Name: TaskName}, {Name: "deploy-vllm"}}}}}
	timeline := task.buildTimeline(tasks.WorkflowResults{DeployVllm: &deploy_vllm.Result{}}, nil)
	assert.Equal(t, timeline[0].Status, "completed")
	assert.Equal(t, timeline[2].Status, "configured")
}
