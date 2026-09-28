// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nemoclaw

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemoclaw/types"
	deploy_nemohermes_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemohermes/types"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/validate_nemoclaw/types"
	"gotest.tools/v3/assert"
)

func TestChatSmokeUsesConfiguredTimeoutForBothTransports(t *testing.T) {
	task := Task{conf: types.Config{ValidationTimeoutSeconds: 237}}
	script := task.buildValidateScript()
	timeoutStart := strings.Index(script, "VALIDATION_TIMEOUT_SECONDS=")
	assert.Assert(t, timeoutStart >= 0)
	timeoutLine := strings.SplitN(script[timeoutStart:], "\n", 2)[0]
	functionStart := strings.Index(script, "sandbox_curl_chat() {")
	assert.Assert(t, functionStart >= 0)
	functionEnd := strings.Index(script[functionStart:], "\n}\n")
	assert.Assert(t, functionEnd > 0)
	sandboxFunction := script[functionStart : functionStart+functionEnd+3]
	hostStart := strings.Index(script, `candidate_response="$(curl --max-time`)
	assert.Assert(t, hostStart >= 0)
	hostEnd := strings.Index(script[hostStart:], `2>&1 || true)"`)
	assert.Assert(t, hostEnd > 0)
	hostCommand := script[hostStart : hostStart+hostEnd+len(`2>&1 || true)"`)]

	for _, transport := range []string{"host-forward", "sandbox-local"} {
		t.Run(transport, func(t *testing.T) {
			root := t.TempDir()
			argsPath := filepath.Join(root, "curl-args.txt")
			assert.NilError(t, os.WriteFile(filepath.Join(root, "curl"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$CURL_ARGS_FILE\"\nprintf 'OPENCLAW_OK\\n'\n"), 0755))
			setup := "set -eu\n" + timeoutLine + `
SANDBOX_NAME=nemoclaw
openclaw_token=fixture-token
candidate_url=http://127.0.0.1:18789/v1/chat/completions
sandbox_container_id() { printf 'fixture-container\n'; }
sandbox_network_exec() { shift; "$@"; }
`
			command := hostCommand
			if transport == "sandbox-local" {
				command = sandboxFunction + "\nsandbox_curl_chat /v1/chat/completions"
			}
			cmd := exec.Command("bash", "-c", setup+command)
			cmd.Env = append(os.Environ(), "PATH="+root+":"+os.Getenv("PATH"), "CURL_ARGS_FILE="+argsPath)
			output, err := cmd.CombinedOutput()
			assert.NilError(t, err, string(output))
			args, err := os.ReadFile(argsPath)
			assert.NilError(t, err)
			assert.Assert(t, strings.HasPrefix(string(args), "--max-time\n237\n-fsS\n"), string(args))
			assert.Assert(t, strings.Contains(string(args), "http://127.0.0.1:18789/v1/chat/completions\n"))
			assert.Assert(t, strings.Contains(string(args), `"max_tokens":8`))
			assert.Assert(t, strings.Contains(string(args), `"reasoning_effort":"none"`))
		})
	}
}

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestBuildValidateScriptContainsDanteValidationGates(t *testing.T) {
	keepForward := true
	task := Task{
		conf: types.Config{
			Hostname:                 "spark-host",
			User:                     "spark-user",
			SudoPassword:             "secret",
			StateDir:                 "~/.dante/nemoclaw",
			SandboxName:              "nemoclaw",
			ValidationTimeoutSeconds: 60,
			KeepDashboardForward:     &keepForward,
		},
		nemoclawCredentialsJSON: "{\"OPENAI_API_KEY\":\"test\"}",
	}

	script := task.buildValidateScript()

	expectedFragments := []string{
		"METRICS_PATH=\"$STATE_DIR/validate-nemoclaw-metrics.json\"",
		"VALIDATION_AGENT_CONFIG=",
		"log_step \"Preparing NemoClaw validation\"",
		"log_detail \"state directory: $STATE_DIR\"",
		"log_detail \"agent/runtime: $VALIDATION_AGENT\"",
		"start_openclaw_gateway_in_sandbox()",
		"HERMES_API_PORT_CONFIG=",
		"HERMES_DASHBOARD_PORT_CONFIG=",
		"wait_for_hermes_api_health()",
		"wait_for_hermes_dashboard()",
		`hermes_api_forward_port="$HERMES_API_PORT_CONFIG"`,
		`DASHBOARD_PORT="$hermes_dashboard_port"`,
		"Hermes validation selected; validating NemoHermes API health through VM-local OpenShell forward",
		"Hermes validation selected; validating NemoHermes dashboard through VM-local OpenShell forward",
		"NemoHermes dashboard check succeeded",
		"warning: NemoHermes dashboard did not answer",
		"native-openshell-forward",
		"Hermes validation selected; using NemoHermes API health as the post-install smoke gate",
		"Hermes validation selected; skipping OpenClaw gateway-token and OpenClaw API probes",
		"resolve_openshell_cli()",
		"resolve_sudo_nemoclaw_cli()",
		"resolve_user_nemoclaw_cli()",
		"openshell_cmd()",
		"deploy-nemoclaw. The user-level nemoclaw CLI can exist while the active",
		`sudo_cmd env PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" "$NEMOCLAW_CLI_BIN" "$@"`,
		"docker_sandbox_running()",
		"openclaw_api_route_status_ok()",
		"openclaw_api_route_probe()",
		"openclaw_api_route_summary()",
		"OpenClaw gateway already answers the JSON API",
		"OpenShell CLI resolved via $OPENSHELL_CLI_MODE path: $OPENSHELL_CLI_BIN",
		"trying Docker-based sandbox validation",
		"sandbox '$SANDBOX_NAME' was not found through OpenShell or Docker after deploy",
		"openclaw gateway restart --safe --skip-deferral --json",
		"start_docker_dashboard_proxy()",
		"start_openshell_dashboard_forward()",
		"start_container_dashboard_bridge()",
		"dashboard-container-bridge-proxy.py",
		"dashboard-forward-proxy.py",
		"trying OpenShell SSH local dashboard forward before Docker proxy fallback",
		"OpenShell SSH local dashboard forward did not become healthy; falling back to Docker dashboard proxy",
		"KEEP_DASHBOARD_FORWARD_CONFIG=true",
		"stale public-dashboard flag cannot reopen 0.0.0.0",
		`PUBLIC_DASHBOARD_FORWARD="$PUBLIC_DASHBOARD_FORWARD_CONFIG"`,
		`KEEP_DASHBOARD_FORWARD="$KEEP_DASHBOARD_FORWARD_CONFIG"`,
		"log_detail \"keep VM-local dashboard forward requested: $KEEP_DASHBOARD_FORWARD\"",
		"sandbox_curl_get()",
		"write_openai_chat_probe()",
		`"model":"openclaw/default"`,
		`curl --max-time "$VALIDATION_TIMEOUT_SECONDS" -fsS`,
		`"max_tokens":8`,
		`"reasoning_effort":"none"`,
		"resolve_direct_backend_base_url()",
		"openclaw-chat-completion-probe.json",
		"direct-backend-chat-completion-probe.json",
		"direct_backend_chat_completion",
		"openai_object_present",
		"collect_dashboard_forward_snapshot()",
		"dashboard-forward-snapshot.txt",
		"Failed validations should not leave a local or public SSH forward behind",
		"start_dashboard_forward 127.0.0.1:$DASHBOARD_PORT \"$SANDBOX_NAME\" \"$DASHBOARD_TARGET_PORT\"",
		"[ \"$PUBLIC_DASHBOARD_FORWARD\" != \"true\" ] && [ \"$KEEP_DASHBOARD_FORWARD\" != \"true\" ]",
		"leaving VM-local dashboard forward active for the DANTE Visualizer proxy",
		"leaving native NemoHermes OpenShell dashboard forward managed by NemoClaw",
		"log_step \"Running Dante post-install smoke tests\"",
		"log_detail \"probing $control_label root through host forward at $dashboard_local_url\"",
		"validation will fall back to sandbox-local probes",
		"status_needs_retry()",
		"does not take a sandbox name",
		"nemoclaw_cmd status --json",
		"nemoclaw_cmd \"$SANDBOX_NAME\" status",
		"nemoclaw_cmd status \"$SANDBOX_NAME\"",
		"\"Authorization: Bearer $openclaw_token\"",
		"OpenClaw token extracted successfully (value redacted)",
		"verify_credentials_file \"$HOME/.nemoclaw/credentials.json\"",
		"DASHBOARD_URL=%s",
		"OPENCLAW_DASHBOARD_URL=%s",
		"VALIDATED_AGENT=%s",
	}
	for index, fragment := range expectedFragments {
		fragment := fragment
		t.Run(fmt.Sprintf("contains_%02d", index), func(t *testing.T) {
			assert.Assert(t, strings.Contains(script, fragment), fragment)
		})
	}

	unexpectedFragments := []string{"kill \"$gateway_pid\"", "exec openclaw gateway run"}
	for index, fragment := range unexpectedFragments {
		fragment := fragment
		t.Run(fmt.Sprintf("omits_%02d", index), func(t *testing.T) {
			assert.Assert(t, !strings.Contains(script, fragment), fragment)
		})
	}
}

func TestBuildValidateScriptIsBashSyntaxValid(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not available")
	}

	task := Task{
		conf: types.Config{
			Hostname:                 "spark-host",
			User:                     "spark-user",
			SudoPassword:             "secret",
			StateDir:                 "~/.dante/nemoclaw",
			SandboxName:              "nemoclaw",
			ValidationTimeoutSeconds: 60,
		},
		nemoclawCredentialsJSON: "{\"OPENAI_API_KEY\":\"test\"}",
	}

	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(task.buildValidateScript())
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
}

func TestResolveHostnameUsesDeployResult(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		DeployNemoclaw: &deploy_types.Result{Hostname: "spark-host"},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "spark-host")
}

func TestResolveHostnameUsesDeployNemoHermesResult(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		DeployNemohermes: &deploy_nemohermes_types.Result{Hostname: "hermes-host"},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "hermes-host")
}

func TestResolveValidationAgentUsesDeployNemoHermesResult(t *testing.T) {
	task := Task{}

	agent := task.resolveValidationAgent(tasks.WorkflowResults{
		DeployNemohermes: &deploy_nemohermes_types.Result{Hostname: "hermes-host"},
	})

	assert.Equal(t, agent, "hermes")
}

func TestResolveValidationAgentHonorsExplicitConfig(t *testing.T) {
	task := Task{
		conf: types.Config{AgentName: "openclaw"},
	}

	agent := task.resolveValidationAgent(tasks.WorkflowResults{
		DeployNemohermes: &deploy_nemohermes_types.Result{Hostname: "hermes-host"},
	})

	assert.Equal(t, agent, "openclaw")
}

func TestApplyDefaultsFromDeployResultOverridesTaskDefaults(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:    defaultStateDir,
			SandboxName: defaultSandboxName,
		},
	}

	task.applyDefaultsFromDeployResult(tasks.WorkflowResults{
		DeployNemoclaw: &deploy_types.Result{
			Hostname:    "spark-host",
			User:        "spark-user",
			StateDir:    "~/.custom/nemoclaw",
			SandboxName: "nemoclaw",
		},
	})

	assert.Equal(t, task.conf.Hostname, "spark-host")
	assert.Equal(t, task.conf.User, "spark-user")
	assert.Equal(t, task.conf.StateDir, "~/.custom/nemoclaw")
	assert.Equal(t, task.conf.SandboxName, "nemoclaw")
}

func TestApplyDefaultsFromDeployNemoHermesResultOverridesTaskDefaults(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:    defaultStateDir,
			SandboxName: defaultSandboxName,
		},
	}

	task.applyDefaultsFromDeployResult(tasks.WorkflowResults{
		DeployNemohermes: &deploy_nemohermes_types.Result{
			Hostname:    "hermes-host",
			User:        "hermes-user",
			StateDir:    "~/.custom/hermes",
			SandboxName: "hermes-sandbox",
		},
	})

	assert.Equal(t, task.conf.Hostname, "hermes-host")
	assert.Equal(t, task.conf.User, "hermes-user")
	assert.Equal(t, task.conf.StateDir, "~/.custom/hermes")
	assert.Equal(t, task.conf.SandboxName, "hermes-sandbox")
}

func TestLoadNemoclawCredentialsJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".nemoclaw_env")
	assert.NilError(t, os.WriteFile(path, []byte("OPENAI_API_KEY=\"test-openai\"\nGITHUB_TOKEN='test-github'\n"), 0600))

	task := Task{
		conf: types.Config{NemoclawCredentialsFile: ".nemoclaw_env"},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{WorkspaceDir: dir},
		},
	}

	payload, err := task.loadNemoclawCredentialsJSON()
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(payload, "\"OPENAI_API_KEY\": \"test-openai\""))
	assert.Assert(t, strings.Contains(payload, "\"GITHUB_TOKEN\": \"test-github\""))
}

func TestExpectedCredentialKeysSortsKeys(t *testing.T) {
	keys := expectedCredentialKeys("{\"Z_TOKEN\":\"z\",\"A_TOKEN\":\"a\"}")
	assert.DeepEqual(t, keys, []string{"A_TOKEN", "Z_TOKEN"})
}

func TestDashboardProxyURLsUseVisualizerProxy(t *testing.T) {
	enabled := true
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				Visualizer: tasks.VisualizerConfig{
					Enabled: &enabled,
					Host:    "0.0.0.0",
					Port:    8899,
					OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
						Enabled:   &enabled,
						Path:      "/openclaw",
						LocalHost: "127.0.0.1",
						LocalPort: 18790,
					},
				},
			},
		},
	}

	dashboardURL, dashboardLinkURL := task.dashboardProxyURLs("http://127.0.0.1:18789/", "http://127.0.0.1:18789/#token=secret-token")

	assert.Equal(t, dashboardURL, "http://127.0.0.1:8899/openclaw/")
	assert.Equal(t, dashboardLinkURL, "http://127.0.0.1:8899/openclaw/#token=secret-token")
}

func TestDashboardURLsForHermesUseHermesProxy(t *testing.T) {
	enabled := true
	task := Task{
		conf: types.Config{SandboxName: "nemoclaw"},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				Visualizer: tasks.VisualizerConfig{
					Enabled: &enabled,
					Host:    "0.0.0.0",
					Port:    8899,
					OpenClawProxy: tasks.VisualizerOpenClawProxyConfig{
						Enabled:   &enabled,
						Path:      "/proxy/openclaw/",
						LocalHost: "127.0.0.1",
						LocalPort: 18790,
					},
					HermesProxy: tasks.VisualizerHermesProxyConfig{
						Enabled:   &enabled,
						Path:      "/proxy/nemohermes/",
						LocalHost: "127.0.0.1",
						LocalPort: 18791,
					},
				},
			},
		},
	}

	dashboardURL, dashboardLinkURL := task.dashboardURLsForAgent("hermes", "http://127.0.0.1:18789/", "")

	assert.Equal(t, dashboardURL, "http://127.0.0.1:8899/proxy/nemohermes/")
	assert.Equal(t, dashboardLinkURL, "http://127.0.0.1:8899/proxy/nemohermes/")
	assert.DeepEqual(t, task.dashboardLinkForAgent("hermes", dashboardLinkURL), log.Link{
		Name:        "NemoHermes Dashboard",
		URL:         "http://127.0.0.1:8899/proxy/nemohermes/",
		Description: "NemoHermes dashboard for sandbox nemoclaw",
	})
}

func TestDashboardURLsForHermesUseAPIBaseWithoutVisualizerProxy(t *testing.T) {
	disabled := false
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				Visualizer: tasks.VisualizerConfig{
					Enabled: &disabled,
				},
			},
		},
	}

	dashboardURL, dashboardLinkURL := task.dashboardURLsForAgent("hermes", "http://127.0.0.1:18789/", "")

	assert.Equal(t, dashboardURL, "http://127.0.0.1:18789/")
	assert.Equal(t, dashboardLinkURL, "http://127.0.0.1:18789/")
}

func TestReadinessUsesOpenShellPhaseRatherThanRunningContainer(t *testing.T) {
	script := (Task{}).buildValidateScript()
	start := strings.Index(script, "ready=0\n")
	end := strings.Index(script[start:], `log_detail "sandbox '$SANDBOX_NAME' is Ready"`)
	check := script[start : start+end]
	for _, phase := range []string{"Ready", "Error"} {
		t.Run(phase, func(t *testing.T) {
			mock := `set -eu
SANDBOX_NAME=nemoclaw
VALIDATION_TIMEOUT_SECONDS=1
OPENSHELL_CLI_MODE=sudo
openshell_has_sandbox=true
openshell_cmd() { printf '\033[2mPhase:\033[0m \033[32m%s\033[0m\n' "$1_PHASE"; }
sandbox_container_id() { echo container; }
docker_sandbox_running() { return 0; }
log_detail() { :; }
sleep() { :; }
fail_validation() { exit 1; }
`
			mock = strings.ReplaceAll(mock, "$1_PHASE", phase)
			output, err := exec.Command("bash", "-c", mock+check).CombinedOutput()
			if phase == "Ready" {
				assert.NilError(t, err, string(output))
			} else {
				assert.Assert(t, err != nil, string(output))
			}
		})
	}
}

func TestNativeForwardUsesRecoveryWithoutReplacingListener(t *testing.T) {
	script := (Task{}).buildValidateScript()
	start := strings.Index(script, "start_dashboard_forward() {")
	end := strings.Index(script[start:], "\nstart_openclaw_gateway_in_sandbox()")
	function := script[start : start+end]
	for _, status := range []string{"0", "1"} {
		t.Run(status, func(t *testing.T) {
			mock := `set -eu
sandbox_container_id() { echo container; }
sudo_cmd() { echo openshell; }
resolve_nemoclaw_cli() { return 0; }
nemoclaw_cmd() { [ "$*" = "sandbox recover nemoclaw" ] || exit 98; return ` + status + `; }
probe_dashboard_forward() { return 0; }
stop_dashboard_forward() { exit 99; }
`
			cmd := exec.Command("bash", "-c", mock+function+"\nstart_dashboard_forward 127.0.0.1:18789 nemoclaw 18789\n[ \"$dashboard_forward_method\" = native-openshell-forward ]")
			output, err := cmd.CombinedOutput()
			if status == "0" {
				assert.NilError(t, err, string(output))
			} else {
				assert.Assert(t, err != nil, string(output))
			}
		})
	}
}
