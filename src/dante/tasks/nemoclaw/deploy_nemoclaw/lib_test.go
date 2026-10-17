// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nemoclaw

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/gateway"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemoclaw/types"
	deploy_nim "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nim/types"
	deploy_ollama "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_ollama/types"
	deploy_vllm "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_vllm/types"
	provision_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	"gotest.tools/v3/assert"
)

/*
Default behavior: these tests run as pure unit tests and do not require a real SSH server, remote host, Docker daemon, or NemoClaw installation.
These tests validate task wiring and the generated remote shell script only.

** Option 1: MOCK UNIT TEST
Run manually from src/dante:
go test ./tasks/nemoclaw/deploy_nemoclaw -run 'Test.*' -v

** Option 2: MANUAL GO PROGRAM RUN AGAINST A REAL DGX SPARK
Create the dante.yaml file under $HOME/nemoclaw_workspace with the following content:
------
global:

	environment: "noop"
	exec_mode: "standard"
	block_on_exit: "never"
	visualizer:
	  enabled: false
	streamer:
	  enabled: false

ssh:

	ip_address: "spark-host.example.internal"
	user: ""
	ssh_key_path: ""
	password: ""

tasks:

	deploy-nemoclaw:
	  nemoclaw_credentials_file: ".nemoclaw_env"
	  sandbox_name: "nemoclaw"
	validate-nemoclaw:
	  nemoclaw_credentials_file: ".nemoclaw_env"
	  sandbox_name: "nemoclaw"
	destroy-nemoclaw:
	  sandbox_name: "nemoclaw"

workflows:

	deploy:
	  - name: deploy-nemoclaw
	  - name: validate-nemoclaw
	destroy:
	  - name: destroy-nemoclaw

------

Create both `$HOME/nemoclaw_workspace/.env` and `$HOME/nemoclaw_workspace/.nemoclaw_env` before running deploy. Deploy tries `ssh.ssh_key_path` and workspace keys in `.dante/ssh` first, then falls back to `ssh.password`. Keep `SSH_USER` and `SSH_PASSWORD` in `.env` when password fallback should work after a key attempt fails. `ssh.password` is also used as the sudo password by default, so you do not need a separate `sudo_password` task field when both passwords are the same.

Example `$HOME/nemoclaw_workspace/.env`:

------
SSH_USER="<ssh-user>"
SSH_PASSWORD="<ssh-password>"
NVIDIA_API_KEY="<nvidia-api-key>"
------

Example `$HOME/nemoclaw_workspace/.nemoclaw_env` if you want Dante to write provider credentials into both ~/.nemoclaw/credentials.json and ~/.openclaw/credentials.json during deploy:

------
OPENAI_API_KEY="<openai-api-key>"
ANTHROPIC_API_KEY="<anthropic-api-key>"
GITHUB_TOKEN="<github-token>"
ANY_OTHER_PROVIDER_TOKEN="<provider-token>"
------

Then execute the Go program accordingly from src/dante while exporting the workspace .env file:
cd src/dante
set -a && source "$HOME/nemoclaw_workspace/.env" && set +a
set -a && source "$HOME/nemoclaw_workspace/.nemoclaw_env" && set +a
DANTE_GLOBAL_BLOCKONEXIT=never \
go run . execute --workspace "$HOME/nemoclaw_workspace" --task deploy-nemoclaw

# OR

set -a && source "$HOME/nemoclaw_workspace/.env" && set +a
set -a && source "$HOME/nemoclaw_workspace/.nemoclaw_env" && set +a
DANTE_GLOBAL_BLOCKONEXIT=never \
go run . execute --workspace "$HOME/nemoclaw_workspace" --workflow deploy

** Option 3: FULL DANTE CONTAINER BUILD + RUN AGAINST A REAL DGX SPARK

cd dante

docker build --no-cache --progress=plain -t dante-local-run -f Dockerfile.dante .

	docker run --rm \
		--name dante-local-run \
		--network=host \
		--env-file "$HOME/nemoclaw_workspace/.env" \
		--env-file "$HOME/nemoclaw_workspace/.nemoclaw_env" \
		-v "$HOME/nemoclaw_workspace:/workspace" \
		dante-local-run \
		execute --workspace /workspace --workflow deploy

docker logs dante-local-run
docker stop dante-local-run
*/
func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestDashboardURLFromOutputUsesSelectedHostPort(t *testing.T) {
	publicForward := true
	task := Task{
		conf: types.Config{
			Hostname:               "spark-host",
			PublicDashboardForward: &publicForward,
		},
	}

	output := strings.Join([]string{
		"Dashboard: http://127.0.0.1:18790/",
		" - OpenClaw UI URL: http://spark-host:18790/#token=secret-token",
		"NemoClaw install completed for sandbox 'nemoclaw' at http://spark-host:18790/",
	}, "\n")

	assert.Equal(t, task.dashboardURLFromOutput(output), "http://spark-host:18790/")
	assert.Equal(t, task.dashboardLinkURLFromOutput(output), "http://spark-host:18790/#token=secret-token")
}

func TestDashboardURLFromOutputFallsBackToConfiguredMode(t *testing.T) {
	task := Task{}

	assert.Equal(t, task.dashboardURLFromOutput("no dashboard URL here"), "http://127.0.0.1:18789/")
	assert.Equal(t, task.dashboardLinkURLFromOutput("no dashboard URL here"), "http://127.0.0.1:18789/")
}

func TestDashboardPortAndTokenExtraction(t *testing.T) {
	assert.Equal(t, dashboardPortFromURL("http://spark-host:18789/#token=secret-token"), 18789)
	assert.Equal(t, dashboardPortFromURL("https://spark-host/dashboard"), 443)
	assert.Equal(t, dashboardTokenFromURL("http://spark-host:18789/#token=secret-token"), "secret-token")
	assert.Equal(t, dashboardTokenFromURL("http://spark-host:18789/"), "")
}

func TestDashboardProxyURLsPreserveHermesDashboardURLs(t *testing.T) {
	task := Task{
		conf: types.Config{
			AgentName: "hermes",
		},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				Visualizer: tasks.VisualizerConfig{
					Host: "127.0.0.1",
					Port: 8888,
				},
			},
		},
	}

	dashboardURL, dashboardLinkURL := task.dashboardProxyURLs("http://127.0.0.1:9119/", "http://127.0.0.1:9119/dashboard")

	assert.Equal(t, dashboardURL, "http://127.0.0.1:9119/")
	assert.Equal(t, dashboardLinkURL, "http://127.0.0.1:9119/dashboard")
}

func TestBuildDeployScriptSkipsOpenClawDashboardLinkForHermes(t *testing.T) {
	task := Task{
		conf: types.Config{
			AgentName:               "hermes",
			InstallTimeoutSeconds:   60,
			PolicyAnswer:            "accept",
			OnboardSessionMode:      "none",
			InferenceProvider:       "ollama",
			InferenceModel:          "test-model",
			InferenceEndpointURL:    "http://host.openshell.internal:11134/v1",
			InferenceProxyEnabled:   boolPtr(false),
			PublicDashboardForward:  boolPtr(false),
			HermesDashboardEnabled:  boolPtr(true),
			HermesDashboardPort:     9119,
			SandboxGPU:              boolPtr(false),
			NemoclawCredentialsFile: "",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, `agent_runtime="$(printf '%s' "${NEMOCLAW_AGENT_VALUE:-openclaw}" | tr '[:upper:]' '[:lower:]')"`))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_HERMES_DASHBOARD_VALUE=1"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_HERMES_DASHBOARD_PORT_VALUE=9119"))
	assert.Assert(t, strings.Contains(script, `nemoclaw_install_env+=("NEMOCLAW_HERMES_DASHBOARD=$NEMOCLAW_HERMES_DASHBOARD_VALUE")`))
	assert.Assert(t, strings.Contains(script, "enabling native Hermes dashboard on sandbox port"))
	assert.Assert(t, strings.Contains(script, "Hermes agent selected; skipping OpenClaw dashboard patching"))
	assert.Assert(t, strings.Contains(script, "Hermes agent selected; skipping OpenClaw dashboard link generation"))
	assert.Assert(t, strings.Contains(script, "NemoHermes install completed for sandbox '$SANDBOX_NAME' at $dashboard_url"))
}

func TestOpenClawAllowedOriginsIncludesVisualizerLoopbackAlias(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				Visualizer: tasks.VisualizerConfig{
					Host: "127.0.0.1",
					Port: 8888,
				},
			},
		},
	}

	assert.DeepEqual(t, task.openClawAllowedOrigins(), []string{"http://127.0.0.1:8888", "http://localhost:8888"})
}

func TestRunSkipsWhenSkipPointerIsTrue(t *testing.T) {
	task := Task{
		conf: types.Config{
			Skip: boolPtr(true),
		},
	}

	results, err := task.Run(tasks.WorkflowResults{})

	assert.NilError(t, err)
	assert.Assert(t, results.DeployNemoclaw == nil)
}

func TestApplySSHDefaults(t *testing.T) {
	task := Task{
		conf: types.Config{},
		workflowConf: tasks.WorkflowConfig{
			SSH: tasks.ClientConfig{}.SSH,
		},
	}
	task.workflowConf.SSH.IPAddress = "spark-host"
	task.workflowConf.SSH.User = "spark-user"

	task.applySSHDefaults()

	assert.Equal(t, task.conf.Hostname, "spark-host")
	assert.Equal(t, task.conf.User, "spark-user")
	assert.Equal(t, task.conf.SudoPassword, "")
	assert.Equal(t, task.conf.InstallDir, "/var/lib/dante/nemoclaw")
	assert.Equal(t, task.conf.StateDir, "~/.dante/nemoclaw")
}

func TestApplySSHDefaultsFallsBackToSSHPasswordForSudo(t *testing.T) {
	task := Task{
		conf: types.Config{},
		workflowConf: tasks.WorkflowConfig{
			SSH: tasks.ClientConfig{}.SSH,
		},
	}
	task.workflowConf.SSH.Password = "ssh-secret"

	task.applySSHDefaults()

	assert.Equal(t, task.conf.SudoPassword, "ssh-secret")
}

func TestResolveHostnameFallsBackToProvisionResult(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_types.Result{
			Hostname: "ec2-host.example.com",
			PublicIP: "198.51.100.10",
		},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "ec2-host.example.com")
}

func TestResolveHostnameFallsBackToProvisionPublicIP(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_types.Result{
			PublicIP: "198.51.100.10",
		},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "198.51.100.10")
}

// TestInitTaskMissingNVIDIAAPIKeySuggestionUsesWorkflowField protects env-only suggestion snippets.
func TestInitTaskMissingNVIDIAAPIKeySuggestionUsesWorkflowField(t *testing.T) {
	log.TestResetSuggestions()
	defer log.TestResetSuggestions()

	_, err := InitTask(tasks.WorkflowConfig{
		SSH: tasks.ClientConfig{}.SSH,
		Tasks: tasks.TasksConfig{
			DeployNemoclaw: types.Config{},
		},
	})
	assert.NilError(t, err)

	var found bool
	for _, suggestion := range log.LoadSuggestions() {
		if !strings.Contains(suggestion.Msg, "NVIDIA_API_KEY") {
			continue
		}
		found = true
		snippet, err := suggestion.Config.GenerateExampleSnippet(suggestion.Field, suggestion.Example)
		assert.NilError(t, err)
		assert.Assert(t, strings.Contains(strings.Join(snippet.EnvVars, "\n"), "NVIDIA_API_KEY"))
		assert.Equal(t, snippet.YAML, "")
	}
	assert.Assert(t, found, "expected NVIDIA_API_KEY suggestion")
}

func TestInitTaskDoesNotRequireNVIDIAAPIKeyForLocalInferenceProviders(t *testing.T) {
	for _, provider := range []string{"ollama", "vllm", "custom"} {
		t.Run(provider, func(t *testing.T) {
			log.TestResetSuggestions()
			defer log.TestResetSuggestions()

			_, err := InitTask(tasks.WorkflowConfig{
				SSH: tasks.ClientConfig{}.SSH,
				Tasks: tasks.TasksConfig{
					DeployNemoclaw: types.Config{
						InferenceProvider:    provider,
						InferenceModel:       "test-model",
						InferenceEndpointURL: "http://localhost:8000/v1",
					},
				},
			})
			assert.NilError(t, err)

			for _, suggestion := range log.LoadSuggestions() {
				assert.Assert(t, !strings.Contains(suggestion.Msg, "NVIDIA_API_KEY"), suggestion.Msg)
			}
		})
	}
}

func TestNormalizeRemoteInstallDir(t *testing.T) {
	assert.Equal(t, normalizeRemoteInstallDir(""), "/var/lib/dante/nemoclaw")
	assert.Equal(t, normalizeRemoteInstallDir("~/NemoClaw"), "/var/lib/dante/nemoclaw")
	assert.Equal(t, normalizeRemoteInstallDir("/home/example-user/~/NemoClaw"), "/var/lib/dante/nemoclaw")
	assert.Equal(t, normalizeRemoteInstallDir("/custom/root/~/nested/path"), "/var/lib/dante/nemoclaw")
}

func TestNormalizeRemoteStateDir(t *testing.T) {
	assert.Equal(t, normalizeRemoteStateDir(""), "~/.dante/nemoclaw")
	assert.Equal(t, normalizeRemoteStateDir("~/.dante/nemoclaw"), "~/.dante/nemoclaw")
	assert.Equal(t, normalizeRemoteStateDir("/home/example-user/~/.dante/nemoclaw"), "~/.dante/nemoclaw")
}

func TestRemoteReadFailureDiagnosticsCommandDumpsAllArtifactFiles(t *testing.T) {
	command := remoteReadFailureDiagnosticsCommand("~/.dante/nemoclaw")

	assert.Assert(t, strings.Contains(command, `try_failure_dir "$state_dir"`))
	assert.Assert(t, strings.Contains(command, `try_failure_dir "$HOME/.dante/nemoclaw"`))
	assert.Assert(t, strings.Contains(command, `/home/*/.dante/nemoclaw/failure-artifacts`))
	assert.Assert(t, strings.Contains(command, `printf 'DANTE_FAILURE_DIAGNOSTICS_ROOT=%s\n' "$failure_dir"`))
	assert.Assert(t, strings.Contains(command, `find "$failure_dir" -type f | LC_ALL=C sort`))
	assert.Assert(t, strings.Contains(command, `===== DANTE_DIAGNOSTIC_FILE %s =====`))
	assert.Assert(t, strings.Contains(command, `cat "$diagnostic_file" 2>&1 || true`))
	assert.Assert(t, strings.Contains(command, `rm -rf "$failure_dir" 2>/dev/null || true`))
}

// TestBuildDeployScriptIncludesExpectedSteps verifies the generated SSH script keeps required safety checks.
func TestBuildDeployScriptIncludesExpectedSteps(t *testing.T) {
	task := Task{
		conf: types.Config{
			Hostname:        "spark-host",
			User:            "spark-user",
			SudoPassword:    "secret",
			NVIDIAAPIKey:    "test-nvidia-api-key",
			RepoURL:         "https://github.com/NVIDIA/NemoClaw.git",
			NemoclawRepoRef: "latest",
			InstallDir:      "/var/lib/dante/nemoclaw",
			StateDir:        "~/.dante/nemoclaw",
			SandboxName:     "nemoclaw",
			PolicyAnswer:    "",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "git clone --no-checkout"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd rm -rf \"$INSTALL_DIR\""))
	assert.Assert(t, strings.Contains(script, "sudo -n env XDG_RUNTIME_DIR=/run/user/0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/0/bus \"$@\""))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_CREDENTIALS_JSON_B64=''"))
	assert.Assert(t, !strings.Contains(script, "OPENSHELL_VERSION="))
	assert.Assert(t, !strings.Contains(script, "install_openshell_release()"))
	assert.Assert(t, !strings.Contains(script, "log_step \"Installing requested openshell version\""))
	assert.Assert(t, !strings.Contains(script, "log_step \"Running post-deploy smoke tests\""))
	assert.Assert(t, !strings.Contains(script, "start_dashboard_forward()"))
	assert.Assert(t, !strings.Contains(script, "\nstart_openclaw_gateway_in_sandbox()"))
	assert.Assert(t, strings.Contains(script, "log_step \"Running upstream NemoClaw installer\""))
	cleanup := strings.Index(script, `cleanup_nemoclaw_host_cli_wrappers "$HOME/.local/bin" /root/.local/bin`)
	install := strings.Index(script, `bash "$INSTALL_DIR/install.sh" "${nemoclaw_install_args[@]}"`)
	assert.Assert(t, cleanup >= 0 && install > cleanup, "managed wrapper cleanup must precede the installer")
	assert.Assert(t, strings.Contains(script, "INSTALLER_VERIFIED_DASHBOARD=$installer_verified_dashboard"))
	assert.Assert(t, strings.Contains(script, "Run validate-nemoclaw to execute Dante-owned post-install checks."))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PROVIDER_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PROVIDER_SELECTED='nvidia'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_MODEL_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ENDPOINT_URL_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ENDPOINT_SOURCE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_SANDBOX_GPU_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "COMPATIBLE_API_KEY_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PREFERRED_API_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_EXPERIMENTAL_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_YES_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "INFERENCE_CONFIG_ERROR=''"))
	assert.Assert(t, strings.Contains(script, "INFERENCE_PROXY_ENABLED=false"))
	assert.Assert(t, strings.Contains(script, "stop_stale_dante_inference_proxy()"))
	assert.Assert(t, strings.Contains(script, "start_dante_inference_proxy()"))
	assert.Assert(t, strings.Contains(script, "inference-forward-proxy.py"))
	assert.Assert(t, strings.Contains(script, "apply_dante_policy_preset_overrides()"))
	assert.Assert(t, strings.Contains(script, "patch_nemoclaw_ollama_tool_override()"))
	assert.Assert(t, strings.Contains(script, `process.env.NEMOCLAW_OLLAMA_REQUIRE_TOOLS === "0"`))
	assert.Assert(t, strings.Contains(script, "$INSTALL_DIR/nemoclaw-blueprint/policies/presets/local-inference.yaml"))
	assert.Assert(t, strings.Contains(script, "policy override: allowing OpenShell sandbox access to"))
	assert.Assert(t, strings.Contains(script, "setup_spark_script=\"$INSTALL_DIR/scripts/setup-spark.sh\""))
	assert.Assert(t, strings.Contains(script, "if [ -f \"$setup_spark_script\" ]; then"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd env NVIDIA_API_KEY=\"$NVIDIA_API_KEY\" bash \"$setup_spark_script\""))
	assert.Assert(t, strings.Contains(script, "scripts/setup-spark.sh not found; skipping legacy setup-spark.sh pre-step and using install.sh onboard flow"))
	assert.Assert(t, !strings.Contains(script, "npm unlink -g nemoclaw"))
	assert.Assert(t, !strings.Contains(script, "npm uninstall -g nemoclaw"))
	assert.Assert(t, strings.Contains(script, "stop_stale_dante_dashboard_proxy()"))
	assert.Assert(t, strings.Contains(script, "stopping stale Dante dashboard proxy on port 18789 before NemoClaw install"))
	assert.Assert(t, strings.Contains(script, "pkill -f \"[d]ashboard-forward-proxy[.]py .* 18789 \""))
	assert.Assert(t, strings.Contains(script, "repair_stale_openshell_docker_gateway()"))
	assert.Assert(t, strings.Contains(script, "docker network inspect openshell-docker"))
	assert.Assert(t, strings.Contains(script, "OpenShell Docker network openshell-docker is missing; resetting stale OpenShell gateway state"))
	assert.Assert(t, strings.Contains(script, "openshell gateway destroy -g \"$SANDBOX_NAME\""))
	assert.Assert(t, strings.Contains(script, "CURRENT_PHASE=\"openshell_gateway_preflight\""))
	assert.Assert(t, strings.Contains(script, "stop_stale_dante_dashboard_proxy\nrepair_stale_openshell_docker_gateway"))
	assert.Assert(t, strings.Contains(script, "CURRENT_PHASE=\"local_inference_proxy\""))
	assert.Assert(t, strings.Contains(script, "start_dante_inference_proxy"))
	assert.Assert(t, strings.Contains(script, "CURRENT_PHASE=\"policy_preset_overrides\""))
	assert.Assert(t, strings.Contains(script, "apply_dante_policy_preset_overrides"))
	assert.Assert(t, strings.Contains(script, "CURRENT_PHASE=\"policy_preset_overrides\"\napply_dante_policy_preset_overrides\nCURRENT_PHASE=\"nemoclaw_source_overrides\"\npatch_nemoclaw_ollama_tool_override\npatch_deepagents_tool_call_streaming_override\npatch_nemoclaw_rebuild_catalog_revision\n\n# Older NemoClaw refs"))
	assert.Assert(t, strings.Contains(script, `NEMOCLAW_SOURCE_REVISION="$(git -C "$INSTALL_DIR" rev-parse HEAD)"`))
	assert.Assert(t, strings.Contains(script, `"NEMOCLAW_REPO_ROOT=$INSTALL_DIR"`))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_SOURCE_REVISION=$NEMOCLAW_SOURCE_REVISION\n"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_NON_INTERACTIVE=1"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ACCEPT_THIRD_PARTY_SOFTWARE=1"))
	assert.Assert(t, strings.Contains(script, "\"NEMOCLAW_SANDBOX_NAME=$SANDBOX_NAME\""))
	assert.Assert(t, strings.Contains(script, "\"NEMOCLAW_POLICY_MODE=$NEMOCLAW_POLICY_MODE\""))
	assert.Assert(t, strings.Contains(script, "if [ -n \"$NEMOCLAW_SANDBOX_GPU_VALUE\" ]; then"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_SANDBOX_GPU=$NEMOCLAW_SANDBOX_GPU_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "if [ -n \"$NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE\" ]; then"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_OLLAMA_REQUIRE_TOOLS=$NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "DASHBOARD_TARGET_PORT=18789"))
	assert.Assert(t, strings.Contains(script, "CHAT_UI_URL=\"http://127.0.0.1:$DASHBOARD_TARGET_PORT\""))
	assert.Assert(t, strings.Contains(script, "ACCESS_HOST='spark-host'"))
	assert.Assert(t, strings.Contains(script, "PUBLIC_DASHBOARD_FORWARD=false"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd env"))
	assert.Assert(t, strings.Contains(script, "NVIDIA_API_KEY='test-nvidia-api-key'"))
	assert.Assert(t, strings.Contains(script, "mkdir -p \"$HOME/.nemoclaw\""))
	assert.Assert(t, strings.Contains(script, "base64 --decode > \"$HOME/.nemoclaw/credentials.json\""))
	assert.Assert(t, strings.Contains(script, "chmod 600 \"$HOME/.nemoclaw/credentials.json\""))
	assert.Assert(t, strings.Contains(script, "mkdir -p \"$HOME/.openclaw\""))
	assert.Assert(t, strings.Contains(script, "base64 --decode > \"$HOME/.openclaw/credentials.json\""))
	assert.Assert(t, strings.Contains(script, "chmod 600 \"$HOME/.openclaw/credentials.json\""))
	assert.Assert(t, strings.Contains(script, "mkdir -p /root/.nemoclaw"))
	assert.Assert(t, strings.Contains(script, "base64 --decode > /root/.nemoclaw/credentials.json"))
	assert.Assert(t, strings.Contains(script, "mkdir -p /root/.openclaw"))
	assert.Assert(t, strings.Contains(script, "base64 --decode > /root/.openclaw/credentials.json"))
	assert.Assert(t, strings.Contains(script, "install_log=\"$(mktemp)\""))
	assert.Assert(t, strings.Contains(script, "install_heartbeat_seconds=30"))
	assert.Assert(t, strings.Contains(script, "INSTALL_TIMEOUT_SECONDS=1200"))
	assert.Assert(t, strings.Contains(script, "install_timeout_seconds=\"$INSTALL_TIMEOUT_SECONDS\""))
	assert.Assert(t, strings.Contains(script, "log_step \"Running upstream NemoClaw installer\""))
	assert.Assert(t, strings.Contains(script, "install.sh output is being captured and will be printed after completion"))
	assert.Assert(t, strings.Contains(script, "install_start_epoch=\"$(date +%s)\""))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env=("))
	assert.Assert(t, strings.Contains(script, "\"NVIDIA_API_KEY=$NVIDIA_API_KEY\""))
	assert.Assert(t, strings.Contains(script, "\"CHAT_UI_URL=$CHAT_UI_URL\""))
	assert.Assert(t, strings.Contains(script, "if [ -n \"$NEMOCLAW_PROVIDER_VALUE\" ]; then"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_PROVIDER=$NEMOCLAW_PROVIDER_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_MODEL=$NEMOCLAW_MODEL_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_ENDPOINT_URL=$NEMOCLAW_ENDPOINT_URL_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"COMPATIBLE_API_KEY=$COMPATIBLE_API_KEY_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_PREFERRED_API=$NEMOCLAW_PREFERRED_API_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_EXPERIMENTAL=$NEMOCLAW_EXPERIMENTAL_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_YES=$NEMOCLAW_YES_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "ONBOARD_SESSION_MODE='auto'"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_args=()"))
	assert.Assert(t, strings.Contains(script, "onboarding session mode: auto"))
	assert.Assert(t, strings.Contains(script, "onboarding session mode: auto (--fresh because a recorded session exists)"))
	assert.Assert(t, strings.Contains(script, "onboarding session mode: fresh (--fresh)"))
	assert.Assert(t, strings.Contains(script, "onboarding session mode: resume (will run nemoclaw onboard --resume if the installer finds a recorded session)"))
	assert.Assert(t, strings.Contains(script, "should_resume_onboard_after_install_failure()"))
	assert.Assert(t, strings.Contains(script, "Previous onboarding session failed|onboard --resume"))
	assert.Assert(t, strings.Contains(script, "run_nemoclaw_onboard_resume()"))
	assert.Assert(t, strings.Contains(script, "nemoclaw onboard --resume"))
	assert.Assert(t, strings.Contains(script, "onboard --resume --non-interactive --yes-i-accept-third-party-software --yes"))
	assert.Assert(t, strings.Contains(script, "env PATH=\"$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH\" \"${nemoclaw_install_env[@]}\" \"$NEMOCLAW_CLI_BIN\" onboard --resume"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd env PATH=\"/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH\" \"${nemoclaw_install_env[@]}\" \"$NEMOCLAW_CLI_BIN\" onboard --resume"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd env \"${nemoclaw_install_env[@]}\" bash \"$INSTALL_DIR/install.sh\" \"${nemoclaw_install_args[@]}\""))
	assert.Assert(t, strings.Contains(script, "bash \"$INSTALL_DIR/install.sh\" \"${nemoclaw_install_args[@]}\" >\"$install_log\" 2>&1 &"))
	assert.Assert(t, strings.Contains(script, "install_pid=$!"))
	assert.Assert(t, strings.Contains(script, "install.sh still running (${elapsed}s elapsed)"))
	assert.Assert(t, strings.Contains(script, "tail -n 20 \"$install_log\" | sed 's/^/   | /'"))
	assert.Assert(t, strings.Contains(script, "LIVE_SANDBOX_ARTIFACTS_CAPTURED=false"))
	assert.Assert(t, strings.Contains(script, "collect_live_sandbox_artifacts \"install.sh reported sandbox startup failure before readiness\""))
	assert.Assert(t, strings.Contains(script, "Create stream exited with code 1 after sandbox was created|Container is restarting after a failure|Sandbox failed to become ready|Waiting for sandbox to become ready"))
	assert.Assert(t, strings.Contains(script, "install.sh exceeded timeout (${install_timeout_seconds}s); terminating"))
	assert.Assert(t, strings.Contains(script, "install.sh timed out during NemoClaw deploy"))
	assert.Assert(t, strings.Contains(script, "install_status=0"))
	assert.Assert(t, strings.Contains(script, "wait \"$install_pid\" || install_status=\"$?\""))
	assert.Assert(t, strings.Contains(script, "should_resume_onboard_after_install_failure \"$install_log\""))
	assert.Assert(t, strings.Contains(script, "if run_nemoclaw_onboard_resume \"$install_log\"; then"))
	assert.Assert(t, strings.Contains(script, "if [ \"$install_status\" -ne 0 ]; then"))
	assert.Assert(t, strings.Contains(script, "echo \"install.sh failed during NemoClaw deploy\" >&2"))
	assert.Assert(t, strings.Contains(script, "cat \"$install_log\""))
	assert.Assert(t, strings.Contains(script, "detect_dashboard_port()"))
	assert.Assert(t, strings.Contains(script, "Dashboard: http://127[.]0[.]0[.]1:[0-9]+/"))
	assert.Assert(t, strings.Contains(script, "Port [0-9]+ must be forwarded"))
	assert.Assert(t, strings.Contains(script, "DASHBOARD_PORT=\"$(detect_dashboard_port \"$install_log\")\""))
	assert.Assert(t, strings.Contains(script, "DASHBOARD_TARGET_PORT=\"$DASHBOARD_PORT\""))
	assert.Assert(t, strings.Contains(script, "selected OpenClaw dashboard port: $DASHBOARD_PORT"))
	assert.Assert(t, strings.Contains(script, "installer_verified_dashboard=false"))
	assert.Assert(t, strings.Contains(script, "Deployment verified.*gateway.*dashboard.*healthy"))
	assert.Assert(t, strings.Contains(script, "METRICS_PATH=\"$STATE_DIR/deploy-nemoclaw-metrics.json\""))
	assert.Assert(t, strings.Contains(script, "\"sandbox_gpu\": \"${NEMOCLAW_SANDBOX_GPU_VALUE:-auto}\""))
	assert.Assert(t, strings.Contains(script, "\"sandbox_gpu\": os.environ.get(\"NEMOCLAW_SANDBOX_GPU_VALUE\") or \"auto\""))
	assert.Assert(t, strings.Contains(script, "rm -rf \"$STATE_DIR/failure-artifacts\" 2>/dev/null || true"))
	assert.Assert(t, strings.Contains(script, "collect_failure_artifacts()"))
	assert.Assert(t, strings.Contains(script, "collect_live_sandbox_artifacts()"))
	assert.Assert(t, strings.Contains(script, "docker logs --tail 500 \"$container_id\""))
	assert.Assert(t, strings.Contains(script, "container-${artifact_label}.logs.txt"))
	assert.Assert(t, strings.Contains(script, "live-sandbox-files.txt"))
	assert.Assert(t, strings.Contains(script, "openshell-gateway.tail.log"))
	assert.Assert(t, strings.Contains(script, "\"live_sandbox_dir\": \"$STATE_DIR/failure-artifacts/live-sandbox\""))
	assert.Assert(t, strings.Contains(script, "collect_failure_artifacts \"$install_log\" || true"))
	assert.Assert(t, strings.Contains(script, "if ! command -v python3 >/dev/null 2>&1; then"))
	assert.Assert(t, strings.Contains(script, "\"install_log\": \"$STATE_DIR/failure-artifacts/install.log\""))
	assert.Assert(t, strings.Contains(script, "write_minimal_failure_metrics()"))
	assert.Assert(t, strings.Contains(script, "write_deploy_metrics \"success\""))
	assert.Assert(t, strings.Contains(script, "write_failure_metrics_once \"$install_status\""))
	assert.Assert(t, strings.Contains(script, "trap on_exit EXIT"))
	assert.Assert(t, strings.Contains(script, "resolve_nemoclaw_cli()"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_cmd()"))
	assert.Assert(t, strings.Contains(script, "extract_openclaw_token()"))
	assert.Assert(t, strings.Contains(script, "openclaw_dashboard_url=\"${dashboard_url}#token=$openclaw_token\""))
	assert.Assert(t, strings.Contains(script, "OpenClaw UI URL: $openclaw_dashboard_url"))
	assert.Assert(t, strings.Contains(script, "PUBLIC_DASHBOARD_FORWARD=$PUBLIC_DASHBOARD_FORWARD"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_SANDBOX_GPU=${NEMOCLAW_SANDBOX_GPU_VALUE:-auto}"))
	assert.Assert(t, strings.Contains(script, "DASHBOARD_PORT=$DASHBOARD_PORT"))
	assert.Assert(t, strings.Contains(script, "DASHBOARD_TARGET_PORT=$DASHBOARD_TARGET_PORT"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_API_BASE_PATH="))
	assert.Assert(t, strings.Contains(script, "dashboard_url=\"http://127.0.0.1:$DASHBOARD_PORT/\""))
	assert.Assert(t, strings.Contains(script, "rm -f \"$install_log\""))
	assert.Assert(t, strings.Contains(script, "exit 0"))
	assert.Assert(t, strings.Contains(script, "http://127.0.0.1:$DASHBOARD_PORT/"))
	assert.Assert(t, strings.Contains(script, `INSTALL_DIR='/var/lib/dante/nemoclaw'`))
	assert.Assert(t, strings.Contains(script, `STATE_DIR='~/.dante/nemoclaw'`))
	assert.Assert(t, strings.Contains(script, `NEMOCLAW_POLICY_MODE="suggested"`))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_POLICY_PRESETS_VALUE='"+defaultPolicyPresets+"'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_POLICY_PRESETS=$NEMOCLAW_POLICY_PRESETS_VALUE"))
	assert.Assert(t, strings.Contains(script, "enabling NemoClaw policy presets: $NEMOCLAW_POLICY_PRESETS_VALUE"))
	assert.Assert(t, !strings.Contains(script, "http_endpoint_responds()"))
	assert.Assert(t, !strings.Contains(script, "TOKEN_EXTRACTED="))
	assert.Assert(t, !strings.Contains(script, "openclaw_api_base_path="))
}

func TestBuildDeployScriptPassesConfiguredPolicyPresets(t *testing.T) {
	task := Task{
		conf: types.Config{
			PolicyPresets: "local-inference,npm,pypi,github,huggingface",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_POLICY_PRESETS_VALUE='local-inference,npm,pypi,github,huggingface'"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_POLICY_PRESETS=$NEMOCLAW_POLICY_PRESETS_VALUE\")"))
}

func TestBuildVerifyCredentialsScriptIncludesExpectedChecks(t *testing.T) {
	task := Task{
		conf: types.Config{
			SudoPassword: "secret",
		},
		nemoclawCredentialsJSON: "{\n  \"NVIDIA_API_KEY\": \"test-nvidia-api-key\",\n  \"SLACK_BOT_TOKEN\": \"test-slack-token\"\n}",
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "SUDO_PASSWORD='secret'"))
	assert.Assert(t, strings.Contains(script, "base64 --decode > \"$HOME/.nemoclaw/credentials.json\""))
	assert.Assert(t, strings.Contains(script, "base64 --decode > \"$HOME/.openclaw/credentials.json\""))
	assert.Assert(t, strings.Contains(script, "base64 --decode > /root/.nemoclaw/credentials.json"))
	assert.Assert(t, strings.Contains(script, "base64 --decode > /root/.openclaw/credentials.json"))
	assert.Assert(t, !strings.Contains(script, "verify_credentials_file"))
	assert.Assert(t, !strings.Contains(script, "verify_root_credentials_file"))
}

func TestBuildDeployScriptNormalizesLegacyInstallDir(t *testing.T) {
	task := Task{
		conf: types.Config{
			Hostname:        "spark-host",
			User:            "spark-user",
			SudoPassword:    "secret",
			NVIDIAAPIKey:    "test-nvidia-api-key",
			RepoURL:         "https://github.com/NVIDIA/NemoClaw.git",
			NemoclawRepoRef: "latest",
			InstallDir:      "/home/example-user/~/NemoClaw",
			StateDir:        "~/.dante/nemoclaw",
			SandboxName:     "nemoclaw",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "INSTALL_DIR='/var/lib/dante/nemoclaw'"))
}

// TestBuildDeployScriptEnablesPublicDashboardForward ensures public UI exposure is configured before API diagnostics.
func TestBuildDeployScriptEnablesPublicDashboardForward(t *testing.T) {
	publicForward := true
	task := Task{
		conf: types.Config{
			Hostname:               "spark-host",
			User:                   "spark-user",
			SudoPassword:           "secret",
			NVIDIAAPIKey:           "test-nvidia-api-key",
			RepoURL:                "https://github.com/NVIDIA/NemoClaw.git",
			NemoclawRepoRef:        "latest",
			InstallDir:             "/var/lib/dante/nemoclaw",
			StateDir:               "~/.dante/nemoclaw",
			SandboxName:            "nemoclaw",
			PublicDashboardForward: &publicForward,
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "PUBLIC_DASHBOARD_FORWARD=true"))
	assert.Assert(t, strings.Contains(script, "CHAT_UI_URL=\"http://$ACCESS_HOST:$DASHBOARD_TARGET_PORT\""))
	assert.Assert(t, strings.Contains(script, "dashboard_url=\"http://$ACCESS_HOST:$DASHBOARD_PORT/\""))
	assert.Assert(t, strings.Contains(script, "Run validate-nemoclaw to execute Dante-owned post-install checks."))
	assert.Assert(t, !strings.Contains(script, "start_dashboard_forward 0.0.0.0:$DASHBOARD_PORT"))
	assert.Equal(t, task.dashboardURL(), "http://spark-host:18789/")
	assert.Assert(t, !strings.Contains(script, "public dashboard forward started"))
	assert.Assert(t, strings.Contains(script, "OpenClaw UI URL: $openclaw_dashboard_url"))
}

func TestBuildDeployScriptPatchesOpenClawAllowedOriginsForVisualizerProxy(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				Visualizer: tasks.VisualizerConfig{
					Host: "127.0.0.1",
					Port: 8888,
				},
			},
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "OPENCLAW_ALLOWED_ORIGINS='http://127.0.0.1:8888,http://localhost:8888'"))
	assert.Assert(t, strings.Contains(script, "patch_openclaw_allowed_origins()"))
	assert.Assert(t, strings.Contains(script, `control_ui = gateway.setdefault("controlUi", {})`))
	assert.Assert(t, strings.Contains(script, `control_ui["allowedOrigins"] = normalized`))
	assert.Assert(t, strings.Contains(script, `restart_openclaw_gateway_in_sandbox "$container_id" "allowedOrigins patch"`))
	assert.Assert(t, strings.Contains(script, "could not add Dante Visualizer origin to OpenClaw allowedOrigins"))
}

func TestBuildDeployScriptEnablesOpenClawOpenAIHTTPAPI(t *testing.T) {
	task := Task{}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "patch_openclaw_openai_http_api()"))
	assert.Assert(t, strings.Contains(script, `http = mapping(gateway, "http")`))
	assert.Assert(t, strings.Contains(script, `endpoints = mapping(http, "endpoints")`))
	assert.Assert(t, strings.Contains(script, `chat_completions = mapping(endpoints, "chatCompletions")`))
	assert.Assert(t, strings.Contains(script, `chat_completions["enabled"] = True`))
	assert.Assert(t, strings.Contains(script, `restart_openclaw_gateway_in_sandbox "$container_id" "OpenAI-compatible HTTP API patch"`))
	assert.Assert(t, strings.Contains(script, "could not enable the OpenClaw OpenAI-compatible HTTP API"))
}

func TestBuildDeployScriptConvergesOpenClawInferenceProviderConfig(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:              "ollama",
			InferenceModel:                 "gpt-oss:20b",
			InferenceEndpointURL:           "http://host.openshell.internal:11434",
			OpenClawProviderTimeoutSeconds: 420,
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "OPENCLAW_PROVIDER_TIMEOUT_SECONDS=420"))
	assert.Assert(t, strings.Contains(script, "patch_openclaw_inference_provider_config()"))
	assert.Assert(t, strings.Contains(script, `def normalized_openai_base_url(raw):`))
	assert.Assert(t, strings.Contains(script, `return f"{value}/v1"`))
	assert.Assert(t, strings.Contains(script, `provider["baseUrl"] = endpoint_url`))
	assert.Assert(t, strings.Contains(script, `provider["timeoutSeconds"] = timeout_seconds`))
	assert.Assert(t, strings.Contains(script, `model["id"] = model_id`))
	assert.Assert(t, strings.Contains(script, `model["name"] = desired_name`))
	assert.Assert(t, strings.Contains(script, "patched OpenClaw inference provider config"))
	assert.Assert(t, strings.Contains(script, `restart_openclaw_gateway_in_sandbox "$container_id" "inference provider config patch"`))
	assert.Assert(t, strings.Contains(script, "could not converge OpenClaw inference provider config"))
}

func TestBuildDeployScriptCanForceCPUSandbox(t *testing.T) {
	task := Task{
		conf: types.Config{
			SandboxGPU: boolPtr(false),
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_SANDBOX_GPU_VALUE='0'"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_SANDBOX_GPU=$NEMOCLAW_SANDBOX_GPU_VALUE\")"))
}

func TestBuildDeployScriptUsesConfiguredInstallTimeout(t *testing.T) {
	task := Task{
		conf: types.Config{
			InstallTimeoutSeconds: 2400,
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "INSTALL_TIMEOUT_SECONDS=2400"))
	assert.Assert(t, strings.Contains(script, "install_timeout_seconds=\"$INSTALL_TIMEOUT_SECONDS\""))
}

func TestBuildDeployScriptMapsOllamaInferenceProvider(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider: "ollama",
			InferenceModel:    "nemotron-3-nano:30b",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PROVIDER_VALUE='ollama'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_MODEL_VALUE='nemotron-3-nano:30b'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ENDPOINT_URL_VALUE='http://localhost:11434'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE='1'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_YES_VALUE='1'"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_PROVIDER=$NEMOCLAW_PROVIDER_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_OLLAMA_REQUIRE_TOOLS=$NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_ENDPOINT_URL=$NEMOCLAW_ENDPOINT_URL_VALUE\")"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_YES=$NEMOCLAW_YES_VALUE\")"))
}

func TestBuildDeployScriptCanRelaxOllamaToolProbe(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:  "ollama",
			InferenceModel:     "nemotron-3-nano:30b",
			OllamaRequireTools: boolPtr(false),
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE='0'"))
	assert.Assert(t, strings.Contains(script, "nemoclaw_install_env+=(\"NEMOCLAW_OLLAMA_REQUIRE_TOOLS=$NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE\")"))
}

func TestBuildDeployScriptMapsDanteManagedVLLMToLocalProvider(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider: "vllm",
			InferenceModel:    "nvidia/Qwen3.6-35B-A3B-NVFP4",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PROVIDER_VALUE='vllm'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_MODEL_VALUE='nvidia/Qwen3.6-35B-A3B-NVFP4'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ENDPOINT_URL_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_EXPERIMENTAL_VALUE='1'"))
	assert.Assert(t, strings.Contains(script, "COMPATIBLE_API_KEY_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PREFERRED_API_VALUE=''"))
}

func TestBuildDeployScriptMapsNativeVLLMAliasToLocalProvider(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider: "native-vllm",
			InferenceModel:    "nvidia/Qwen3.6-35B-A3B-NVFP4",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PROVIDER_VALUE='vllm'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_MODEL_VALUE='nvidia/Qwen3.6-35B-A3B-NVFP4'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ENDPOINT_URL_VALUE=''"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_EXPERIMENTAL_VALUE='1'"))
}

func TestBuildDeployScriptMapsExplicitVLLMEndpointToCustomEndpoint(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:    "vllm",
			InferenceModel:       "nvidia/Qwen3.6-35B-A3B-NVFP4",
			InferenceEndpointURL: "http://127.0.0.1:8000/v1",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PROVIDER_VALUE='custom'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_MODEL_VALUE='nvidia/Qwen3.6-35B-A3B-NVFP4'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ENDPOINT_URL_VALUE='http://127.0.0.1:8000/v1'"))
	assert.Assert(t, strings.Contains(script, "COMPATIBLE_API_KEY_VALUE='dummy'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PREFERRED_API_VALUE='openai-completions'"))
}

func TestBuildDeployScriptMapsLocalNIMEndpointToCustomEndpoint(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:    "nim",
			InferenceModel:       "meta/llama-3.1-8b-instruct",
			InferenceEndpointURL: "http://127.0.0.1:8000/v1",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PROVIDER_VALUE='custom'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_MODEL_VALUE='meta/llama-3.1-8b-instruct'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ENDPOINT_URL_VALUE='http://127.0.0.1:8000/v1'"))
	assert.Assert(t, strings.Contains(script, "COMPATIBLE_API_KEY_VALUE='dummy'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PREFERRED_API_VALUE='openai-completions'"))
}

func TestBuildDeployScriptPatchesNIMOpenClawToolCompatibility(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:    "nim",
			InferenceModel:       "meta/llama-3.1-8b-instruct",
			InferenceEndpointURL: "http://127.0.0.1:8000/v1",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "patch_nim_openclaw_tool_compat()"))
	assert.Assert(t, strings.Contains(script, `if [ "$NEMOCLAW_PROVIDER_SELECTED" != "nim" ]; then`))
	assert.Assert(t, strings.Contains(script, `"supportsTools"] = False`))
	assert.Assert(t, strings.Contains(script, "patched OpenClaw model compat: supportsTools=false"))
	assert.Assert(t, strings.Contains(script, "Dante/NIM compatibility: omit empty tools arrays because NIM rejects tools: []"))
	assert.Assert(t, strings.Contains(script, "Dante/NIM compatibility: disable Qwen chat-template thinking"))
	assert.Assert(t, strings.Contains(script, "chat_template_kwargs"))
	assert.Assert(t, strings.Contains(script, "patched OpenClaw NIM compatibility handling"))
	assert.Assert(t, strings.Contains(script, "openclaw gateway restart --safe --skip-deferral --json"))
	assert.Assert(t, strings.Contains(script, `restart_openclaw_gateway_in_sandbox "$container_id" "NIM compatibility patch"`))
	assert.Assert(t, strings.Contains(script, "could not patch OpenClaw NIM model compatibility"))
}

func TestBuildDeployScriptKeepsExperimentalNIMProviderWithoutEndpoint(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider: "nim",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_PROVIDER_VALUE='nim'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_EXPERIMENTAL_VALUE='1'"))
	assert.Assert(t, strings.Contains(script, "NEMOCLAW_ENDPOINT_URL_VALUE=''"))
}

func TestNIMCompatibilityRemovesOnlyGeneratedMCPAllowance(t *testing.T) {
	script := (&Task{}).buildDeployScript()
	start := strings.Index(script, "patch_nim_openclaw_tool_compat() {")
	assert.Assert(t, start >= 0)
	function := script[start:]
	pythonStart := strings.Index(function, "import hashlib\n")
	pythonEnd := strings.Index(function, "\ndef patch_file(")
	assert.Assert(t, pythonStart >= 0 && pythonEnd > pythonStart)
	for _, test := range []struct {
		name     string
		tools    string
		expected string
	}{
		{"generated", `{"alsoAllow":["bundle-mcp"],"web":{"search":{"enabled":false}},"toolSearch":{"mode":"tools"}}`, `{"web":{"search":{"enabled":false}},"toolSearch":{"mode":"tools"}}`},
		{"operator_additions", `{"alsoAllow":["bundle-mcp","custom-tool"],"deny":["exec"]}`, `{"alsoAllow":["custom-tool"],"deny":["exec"]}`},
		{"operator_allowlist", `{"allow":["read"],"byProvider":{"other":{"allow":["exec"]}}}`, `{"allow":["read"],"byProvider":{"other":{"allow":["exec"]}}}`},
		{"already_compatible", `{"web":{"fetch":{"enabled":true}}}`, `{"web":{"fetch":{"enabled":true}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			configPath := filepath.Join(root, "openclaw.json")
			original := `{"models":{"providers":{"inference":{"models":[{"id":"nim-model","compat":{"supportsTools":false,"supportsStore":false}}]},"other":{"models":[{"id":"other-model","compat":{"supportsTools":true}}]}}},"tools":` + test.tools + `}`
			assert.NilError(t, os.WriteFile(configPath, []byte(original), 0600))
			python := strings.ReplaceAll(function[pythonStart:pythonEnd], "/sandbox/.openclaw", filepath.ToSlash(root))
			var first []byte
			for attempt := 0; attempt < 2; attempt++ {
				cmd := exec.Command("python3", "-c", python)
				cmd.Env = append(os.Environ(), "DANTE_NIM_MODEL=nim-model")
				output, err := cmd.CombinedOutput()
				assert.NilError(t, err, string(output))
				data, err := os.ReadFile(configPath)
				assert.NilError(t, err)
				var actual, want map[string]any
				assert.NilError(t, json.Unmarshal(data, &actual))
				assert.NilError(t, json.Unmarshal([]byte(strings.Replace(original, test.tools, test.expected, 1)), &want))
				assert.DeepEqual(t, actual, want)
				if attempt == 0 {
					first = data
				} else {
					assert.Equal(t, string(data), string(first), "second application must not rewrite config")
				}
			}
		})
	}
	end := strings.Index(function, "\n# Normalise any legacy")
	assert.Assert(t, end > 0)
	for _, provider := range []string{"ollama", "vllm", "nvidia", "custom"} {
		t.Run(provider+"_unchanged", func(t *testing.T) {
			// Any sandbox lookup or mutation fails; non-NIM must return first.
			cmd := exec.Command("bash", "-c", "set -eu\nNEMOCLAW_PROVIDER_SELECTED=$1\nsandbox_container_id() { exit 91; }\nsudo_cmd() { exit 92; }\n"+function[:end]+"\npatch_nim_openclaw_tool_compat", "test", provider)
			output, err := cmd.CombinedOutput()
			assert.NilError(t, err, string(output))
		})
	}
}

func TestBuildDeployScriptStartsConfiguredInferenceProxy(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:    "nim",
			InferenceModel:       "meta/llama-3.1-8b-instruct",
			InferenceEndpointURL: "http://host.openshell.internal:18000/v1",
		},
		inferenceProxy: inferenceProxyConfig{
			Enabled:     true,
			Provider:    "nim",
			BindHost:    "0.0.0.0",
			EndpointURL: "http://host.openshell.internal:18000/v1",
			TargetHost:  "127.0.0.1",
			TargetPort:  8000,
			ProxyHost:   "host.openshell.internal",
			ProxyPort:   18000,
		},
		inferencePolicyOverride: inferencePolicyOverrideConfig{
			Enabled: true,
			Host:    "host.openshell.internal",
			Port:    18000,
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "INFERENCE_PROXY_ENABLED=true"))
	assert.Assert(t, strings.Contains(script, "INFERENCE_PROXY_PROVIDER='nim'"))
	assert.Assert(t, strings.Contains(script, "INFERENCE_PROXY_BIND_HOST='0.0.0.0'"))
	assert.Assert(t, strings.Contains(script, "INFERENCE_PROXY_TARGET_HOST='127.0.0.1'"))
	assert.Assert(t, strings.Contains(script, "INFERENCE_PROXY_TARGET_PORT=8000"))
	assert.Assert(t, strings.Contains(script, "INFERENCE_PROXY_ENDPOINT_URL='http://host.openshell.internal:18000/v1'"))
	assert.Assert(t, strings.Contains(script, "starting Dante inference proxy for $INFERENCE_PROXY_PROVIDER"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd python3 \"$proxy_script\" \"$INFERENCE_PROXY_BIND_HOST\" \"$INFERENCE_PROXY_PORT\" \"$INFERENCE_PROXY_TARGET_HOST\" \"$INFERENCE_PROXY_TARGET_PORT\""))
	assert.Assert(t, strings.Contains(script, "Dante inference proxy endpoint for OpenShell: $INFERENCE_PROXY_ENDPOINT_URL"))
	assert.Assert(t, strings.Contains(script, "LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED=true"))
	assert.Assert(t, strings.Contains(script, "LOCAL_INFERENCE_POLICY_HOST='host.openshell.internal'"))
	assert.Assert(t, strings.Contains(script, "LOCAL_INFERENCE_POLICY_PORT=18000"))
	assert.Assert(t, strings.Contains(script, "python3 - \"$preset_path\" \"$LOCAL_INFERENCE_POLICY_HOST\" \"$LOCAL_INFERENCE_POLICY_PORT\""))
	assert.Assert(t, strings.Contains(script, "policy override: allowing OpenShell sandbox access to {host}:{port}"))
	assert.Assert(t, strings.Contains(script, "INFERENCE_PROXY_ENDPOINT_URL=$INFERENCE_PROXY_ENDPOINT_URL"))
}

func TestBuildDeployScriptAppliesPolicyOverrideForExplicitSandboxEndpoint(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:    "ollama",
			InferenceModel:       "gpt-oss:20b",
			InferenceEndpointURL: "http://host.openshell.internal:11434",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED=true"))
	assert.Assert(t, strings.Contains(script, "LOCAL_INFERENCE_POLICY_HOST='host.openshell.internal'"))
	assert.Assert(t, strings.Contains(script, "LOCAL_INFERENCE_POLICY_PORT=11434"))
	assert.Assert(t, strings.Contains(script, "python3 - \"$preset_path\" \"$LOCAL_INFERENCE_POLICY_HOST\" \"$LOCAL_INFERENCE_POLICY_PORT\""))
}

func TestApplyInferenceDefaultsFromDeployResults(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider: "vllm",
		},
	}

	task.applyInferenceDefaultsFromResults(tasks.WorkflowResults{
		DeployVllm: &deploy_vllm.Result{
			ListenHost:    "127.0.0.1",
			OpenAIBaseURL: "http://127.0.0.1:8000/v1",
			VLLMArgs: map[string]any{
				"model": "nvidia/Qwen3.6-35B-A3B-NVFP4",
			},
		},
	})

	assert.Equal(t, task.conf.InferenceModel, "nvidia/Qwen3.6-35B-A3B-NVFP4")
	assert.Equal(t, task.conf.InferenceEndpointURL, "http://host.openshell.internal:18000/v1")
	assert.Assert(t, task.inferenceProxy.Enabled)
	assert.Equal(t, task.inferenceProxy.TargetHost, "127.0.0.1")
	assert.Equal(t, task.inferenceProxy.TargetPort, 8000)
	assert.Equal(t, task.inferenceProxy.ProxyPort, 18000)
	assert.Assert(t, task.inferencePolicyOverride.Enabled)
	assert.Equal(t, task.inferencePolicyOverride.Host, "host.openshell.internal")
	assert.Equal(t, task.inferencePolicyOverride.Port, 18000)

	task = Task{
		conf: types.Config{
			InferenceProvider: "nim",
		},
	}

	task.applyInferenceDefaultsFromResults(tasks.WorkflowResults{
		DeployNim: &deploy_nim.Result{
			ListenHost:    "127.0.0.1",
			ModelName:     "meta/llama-3.1-8b-instruct",
			OpenAIBaseURL: "http://127.0.0.1:8000/v1",
			Port:          8000,
		},
	})

	assert.Equal(t, task.conf.InferenceModel, "meta/llama-3.1-8b-instruct")
	assert.Equal(t, task.conf.InferenceEndpointURL, "http://host.openshell.internal:18000/v1")
	assert.Assert(t, task.inferenceProxy.Enabled)
	assert.Equal(t, task.inferenceProxy.TargetHost, "127.0.0.1")
	assert.Equal(t, task.inferenceProxy.TargetPort, 8000)
	assert.Equal(t, task.inferenceProxy.ProxyPort, 18000)
	assert.Assert(t, task.inferencePolicyOverride.Enabled)
	assert.Equal(t, task.inferencePolicyOverride.Host, "host.openshell.internal")
	assert.Equal(t, task.inferencePolicyOverride.Port, 18000)

	task = Task{
		conf: types.Config{
			InferenceProvider: "ollama",
		},
	}

	task.applyInferenceDefaultsFromResults(tasks.WorkflowResults{
		DeployOllama: &deploy_ollama.Result{
			ListenHost:    "127.0.0.1",
			Port:          11434,
			NativeBaseURL: "http://127.0.0.1:11434",
			PreloadModels: []string{
				"gpt-oss:20b",
			},
		},
	})

	assert.Equal(t, task.conf.InferenceModel, "gpt-oss:20b")
	assert.Equal(t, task.conf.InferenceEndpointURL, "http://127.0.0.1:11434")
}

func TestApplyInferenceDefaultsUsesDirectSandboxEndpointForWildcardProviders(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider: "vllm",
		},
	}

	task.applyInferenceDefaultsFromResults(tasks.WorkflowResults{
		DeployVllm: &deploy_vllm.Result{
			ListenHost:    "0.0.0.0",
			Port:          8000,
			OpenAIBaseURL: "http://127.0.0.1:8000/v1",
			VLLMArgs: map[string]any{
				"model": "nvidia/Qwen3.6-35B-A3B-NVFP4",
			},
		},
	})

	assert.Equal(t, task.conf.InferenceEndpointURL, "http://host.openshell.internal:8000/v1")
	assert.Equal(t, task.conf.InferenceModel, "nvidia/Qwen3.6-35B-A3B-NVFP4")
	assert.Assert(t, !task.inferenceProxy.Enabled)
	assert.Assert(t, task.inferencePolicyOverride.Enabled)
	assert.Equal(t, task.inferencePolicyOverride.Host, "host.openshell.internal")
	assert.Equal(t, task.inferencePolicyOverride.Port, 8000)

	task = Task{
		conf: types.Config{
			InferenceProvider: "nim",
		},
	}

	task.applyInferenceDefaultsFromResults(tasks.WorkflowResults{
		DeployNim: &deploy_nim.Result{
			ListenHost:    "0.0.0.0",
			ModelName:     "meta/llama-3.1-8b-instruct",
			OpenAIBaseURL: "http://127.0.0.1:8000/v1",
			Port:          8000,
		},
	})

	assert.Equal(t, task.conf.InferenceEndpointURL, "http://host.openshell.internal:8000/v1")
	assert.Equal(t, task.conf.InferenceModel, "meta/llama-3.1-8b-instruct")
	assert.Assert(t, !task.inferenceProxy.Enabled)
	assert.Assert(t, task.inferencePolicyOverride.Enabled)
	assert.Equal(t, task.inferencePolicyOverride.Host, "host.openshell.internal")
	assert.Equal(t, task.inferencePolicyOverride.Port, 8000)

	task = Task{
		conf: types.Config{
			InferenceProvider: "ollama",
		},
	}

	task.applyInferenceDefaultsFromResults(tasks.WorkflowResults{
		DeployOllama: &deploy_ollama.Result{
			ListenHost:    "0.0.0.0",
			Port:          11434,
			NativeBaseURL: "http://127.0.0.1:11434",
			PreloadModels: []string{
				"gpt-oss:20b",
			},
		},
	})

	assert.Equal(t, task.conf.InferenceEndpointURL, "http://host.openshell.internal:11434")
	assert.Equal(t, task.conf.InferenceModel, "gpt-oss:20b")
	assert.Assert(t, !task.inferenceProxy.Enabled)
	assert.Assert(t, task.inferencePolicyOverride.Enabled)
	assert.Equal(t, task.inferencePolicyOverride.Host, "host.openshell.internal")
	assert.Equal(t, task.inferencePolicyOverride.Port, 11434)
}

func TestApplyInferenceDefaultsRewritesExplicitLoopbackForWildcardRuntime(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:    "ollama",
			InferenceEndpointURL: "http://127.0.0.1:11434",
		},
	}

	task.applyInferenceDefaultsFromResults(tasks.WorkflowResults{
		DeployOllama: &deploy_ollama.Result{
			ListenHost:    "0.0.0.0",
			Port:          11434,
			NativeBaseURL: "http://127.0.0.1:11434",
			PreloadModels: []string{
				"gpt-oss:20b",
			},
		},
	})

	assert.Equal(t, task.conf.InferenceEndpointURL, "http://host.openshell.internal:11434")
	assert.Equal(t, task.conf.InferenceModel, "gpt-oss:20b")
	assert.Assert(t, task.inferencePolicyOverride.Enabled)
	assert.Equal(t, task.inferencePolicyOverride.Port, 11434)
}

func TestAutoInferenceProviderFollowsWorkflowRuntime(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider: "auto",
		},
		workflowConf: tasks.WorkflowConfig{
			WorkflowName: "deploy-nemoclaw-with-vllm",
			Workflows: tasks.WorkflowMap{
				"deploy-nemoclaw-with-vllm": {
					{Name: "deploy-vllm"},
					{Name: TaskName},
				},
			},
		},
	}
	results := tasks.WorkflowResults{
		DeployVllm: &deploy_vllm.Result{
			VLLMArgs: map[string]any{
				"model": "nvidia/Qwen3.6-35B-A3B-NVFP4",
			},
		},
	}

	task.applyAutoInferenceProviderFromResults(results)
	task.applyInferenceDefaultsFromResults(results)

	assert.Equal(t, task.conf.InferenceProvider, "vllm")
	assert.Equal(t, task.conf.InferenceModel, "nvidia/Qwen3.6-35B-A3B-NVFP4")
	assert.Equal(t, task.conf.InferenceEndpointURL, "")
}

func TestAutoInferenceProviderFallsBackToOllamaResult(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider: "auto",
		},
	}
	results := tasks.WorkflowResults{
		DeployOllama: &deploy_ollama.Result{
			NativeBaseURL: "http://127.0.0.1:11434",
			PreloadModels: []string{
				"gpt-oss:20b",
			},
		},
	}

	task.applyAutoInferenceProviderFromResults(results)
	task.applyInferenceDefaultsFromResults(results)

	assert.Equal(t, task.conf.InferenceProvider, "ollama")
	assert.Equal(t, task.conf.InferenceModel, "gpt-oss:20b")
	assert.Equal(t, task.conf.InferenceEndpointURL, "http://127.0.0.1:11434")
}

func TestApplyInferenceDefaultsFromDeployNIMKeepsExplicitEndpoint(t *testing.T) {
	task := Task{
		conf: types.Config{
			InferenceProvider:    "nim",
			InferenceEndpointURL: "http://external-nim.example.test:8000/v1",
		},
	}

	task.applyInferenceDefaultsFromResults(tasks.WorkflowResults{
		DeployNim: &deploy_nim.Result{
			ModelName:     "meta/llama-3.1-8b-instruct",
			OpenAIBaseURL: "http://127.0.0.1:8000/v1",
			Port:          8000,
		},
	})

	assert.Equal(t, task.conf.InferenceEndpointURL, "http://external-nim.example.test:8000/v1")
	assert.Equal(t, task.conf.InferenceModel, "meta/llama-3.1-8b-instruct")
}

func TestSandboxHostOpenAIBaseURLFallsBackWithoutPort(t *testing.T) {
	assert.Equal(t, sandboxHostOpenAIBaseURL(8001, "http://spark-host:8001/v1"), "http://host.openshell.internal:8001/v1")
	assert.Equal(t, sandboxHostOpenAIBaseURL(0, " http://spark-host:8000/v1 "), "http://spark-host:8000/v1")
}

func TestLocalInferenceProxyEndpointHelpers(t *testing.T) {
	host, port, path, ok := localInferenceTarget("http://localhost:8000/v1", 0)

	assert.Assert(t, ok)
	assert.Equal(t, host, "127.0.0.1")
	assert.Equal(t, port, 8000)
	assert.Equal(t, path, "/v1")
	assert.Equal(t, derivedInferenceProxyPort(port), 18000)
	assert.Equal(t, sandboxProxyURL("host.openshell.internal", 18000, path, ""), "http://host.openshell.internal:18000/v1")
}

func TestLoadNemoclawCredentialsJSON(t *testing.T) {
	tmpDir := t.TempDir()
	credentialsPath := filepath.Join(tmpDir, ".nemoclaw_env")
	err := os.WriteFile(credentialsPath, []byte(strings.Join([]string{
		"# comment",
		"OPENAI_API_KEY=\"test-openai-api-key\"",
		"ANTHROPIC_API_KEY='test-anthropic-api-key'",
		"UNRELATED_KEY=skip-me",
		"GITHUB_TOKEN=test-github-token",
	}, "\n")), 0o600)
	assert.NilError(t, err)

	task := Task{
		conf: types.Config{
			NemoclawCredentialsFile: credentialsPath,
		},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				WorkspaceDir: tmpDir,
			},
		},
	}

	credentialsJSON, err := task.loadNemoclawCredentialsJSON()
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(credentialsJSON, "\"OPENAI_API_KEY\": \"test-openai-api-key\""))
	assert.Assert(t, strings.Contains(credentialsJSON, "\"ANTHROPIC_API_KEY\": \"test-anthropic-api-key\""))
	assert.Assert(t, strings.Contains(credentialsJSON, "\"GITHUB_TOKEN\": \"test-github-token\""))
	assert.Assert(t, strings.Contains(credentialsJSON, "\"UNRELATED_KEY\": \"skip-me\""))
}

func TestLoadNemoclawCredentialsJSONRequiresPairs(t *testing.T) {
	tmpDir := t.TempDir()
	credentialsPath := filepath.Join(tmpDir, ".nemoclaw_env")
	err := os.WriteFile(credentialsPath, []byte("# comment only\n\n"), 0o600)
	assert.NilError(t, err)

	task := Task{
		conf: types.Config{
			NemoclawCredentialsFile: credentialsPath,
		},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				WorkspaceDir: tmpDir,
			},
		},
	}

	_, err = task.loadNemoclawCredentialsJSON()
	assert.ErrorContains(t, err, "did not contain any key-value pairs")
}

func TestBuildDeployScriptIncludesNemoclawCredentialsPayload(t *testing.T) {
	task := Task{
		conf: types.Config{
			Hostname:        "spark-host",
			User:            "spark-user",
			SudoPassword:    "secret",
			NVIDIAAPIKey:    "test-nvidia-api-key",
			RepoURL:         "https://github.com/NVIDIA/NemoClaw.git",
			NemoclawRepoRef: "latest",
			InstallDir:      "/var/lib/dante/nemoclaw",
			StateDir:        "~/.dante/nemoclaw",
			SandboxName:     "nemoclaw",
		},
		nemoclawCredentialsJSON: "{\n  \"OPENAI_API_KEY\": \"test-openai-api-key\",\n  \"UNRELATED_KEY\": \"generic-test\"\n}",
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "NEMOCLAW_CREDENTIALS_JSON_B64="))
	assert.Assert(t, !strings.Contains(script, "NEMOCLAW_CREDENTIALS_JSON_B64=''"))
	assert.Assert(t, strings.Contains(script, ".nemoclaw/credentials.json"))
	assert.Assert(t, strings.Contains(script, ".openclaw/credentials.json"))
}

func TestDeployTaskDoesNotRunCredentialValidation(t *testing.T) {
	task := Task{
		nemoclawCredentialsJSON: "{\"OPENAI_API_KEY\":\"test\"}",
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, ".nemoclaw/credentials.json"))
	assert.Assert(t, !strings.Contains(script, "missing credential key"))
	assert.Assert(t, !strings.Contains(script, "verified credentials keys in NemoClaw and OpenClaw stores"))
}

func TestBuildDeployScriptIncludesOpenClawOTELEnvironment(t *testing.T) {
	sampleRate := 0.5
	task := Task{
		conf: types.Config{
			InferenceProvider:       "ollama",
			InferenceModel:          "test-model",
			InferenceEndpointURL:    "http://host.openshell.internal:11434",
			OpenClawOTELEndpoint:    "http://host.openshell.internal:4318",
			OpenClawOTELServiceName: "openclaw-test",
			OpenClawOTELSampleRate:  &sampleRate,
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_ENABLED=true"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_ENDPOINT='http://host.openshell.internal:4318'"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_SERVICE_NAME='openclaw-test'"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_SAMPLE_RATE='0.5'"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_OUTPUT_DIR_RAW='~/.dante/nemoclaw/otel'"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_COLLECTOR_IMAGE='otel/opentelemetry-collector-contrib@sha256:125bdbeb7590cc1952c5b3430ecf14063568980c2c93d5b38676cc0446ed8108'"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME='openclaw-otel-collector'"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST='0.0.0.0'"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT=4318"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_TRACES_FILE='openclaw-traces.jsonl'"))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_PULL_IMAGE=true"))
	assert.Assert(t, strings.Contains(script, `OPENCLAW_OTEL_COLLECTOR_LOG_PATH="$OPENCLAW_OTEL_OUTPUT_DIR/collector.log"`))
	assert.Assert(t, strings.Contains(script, "start_openclaw_otel_collector"))
	assert.Assert(t, strings.Contains(script, `--user "${collector_uid}:${collector_gid}"`))
	assert.Assert(t, strings.Contains(script, "openclaw_otel_collector_accepts_tcp"))
	assert.Assert(t, strings.Contains(script, "capture_openclaw_otel_collector_logs"))
	assert.Assert(t, strings.Contains(script, `nemoclaw_install_env+=("NEMOCLAW_OPENCLAW_OTEL=1")`))
	assert.Assert(t, strings.Contains(script, `nemoclaw_install_env+=("NEMOCLAW_OPENCLAW_OTEL_ENDPOINT=$OPENCLAW_OTEL_ENDPOINT")`))
	assert.Assert(t, strings.Contains(script, `nemoclaw_install_env+=("NEMOCLAW_OPENCLAW_OTEL_SERVICE_NAME=$OPENCLAW_OTEL_SERVICE_NAME")`))
	assert.Assert(t, strings.Contains(script, `nemoclaw_install_env+=("NEMOCLAW_OPENCLAW_OTEL_SAMPLE_RATE=$OPENCLAW_OTEL_SAMPLE_RATE")`))
	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_ENABLED=$OPENCLAW_OTEL_ENABLED"))
	assert.Assert(t, strings.Contains(script, `"logs_file": os.environ.get("OPENCLAW_OTEL_COLLECTOR_LOG_PATH")`))
	assert.Assert(t, strings.Contains(script, `"openclaw_otel": {`))
	assert.Assert(t, strings.Contains(script, `"component": "openclaw-otel-collector"`))
}

func TestOpenClawOTELSampleRatePreservesExplicitZero(t *testing.T) {
	sampleRate := 0.0
	task := Task{conf: types.Config{OpenClawOTELSampleRate: &sampleRate}}
	task.applySSHDefaults()

	assert.Equal(t, task.openClawOTELSampleRate(), "0")
}

func TestOpenClawOTELEndpointFollowsCustomCollectorPort(t *testing.T) {
	task := Task{conf: types.Config{OpenClawOTELCollectorListenPort: 14318}}
	task.applySSHDefaults()

	assert.Equal(t, task.openClawOTELEndpoint(), "http://host.openshell.internal:14318")
}

func TestBuildDeployScriptDisablesOpenClawOTELForHermes(t *testing.T) {
	task := Task{
		conf: types.Config{
			AgentName:            "hermes",
			InferenceProvider:    "ollama",
			InferenceModel:       "test-model",
			InferenceEndpointURL: "http://host.openshell.internal:11434",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_ENABLED=false"))
}

func TestBuildDeployScriptDisablesOpenClawOTELForDeepCode(t *testing.T) {
	task := Task{
		conf: types.Config{
			AgentName:            "langchain-deepagents-code",
			InferenceProvider:    "nvidia",
			InferenceModel:       "nvidia/nemotron-3-ultra-550b-a55b",
			InferenceEndpointURL: "",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "OPENCLAW_OTEL_ENABLED=false"))
}

func TestBuildDeployScriptPatchesDeepAgentsToolCallStreaming(t *testing.T) {
	task := Task{
		conf: types.Config{
			AgentName:            "langchain-deepagents-code",
			InferenceProvider:    "nim",
			InferenceModel:       "nvidia/nvidia-nemotron-nano-9b-v2",
			InferenceEndpointURL: "http://127.0.0.1:8000/v1",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "patch_deepagents_tool_call_streaming_override()"))
	assert.Assert(t, strings.Contains(script, `"disable_streaming": "tool_calling"`))
	assert.Assert(t, strings.Contains(script, "Dante/NIM compatibility: NIM Nemotron tool parsers do not support"))
	assert.Assert(t, strings.Contains(script, "patched Deep Agents Code to disable streaming when tool calls are present"))
	assert.Assert(t, strings.Contains(script, "patch_deepagents_tool_call_streaming_override"))
}

func TestDeepAgentsStreamingPatchPreservesProviderOptions(t *testing.T) {
	for name, source := range map[string]string{
		"legacy": `def provider():
    return {
        "api_key": "nemoclaw-managed-inference",
        "base_url": managed_inference_base_url(),
        "use_responses_api": False,
    }
`,
		"current": `def provider():
    kwargs = {
        "api_key": "nemoclaw-managed-inference",
        "base_url": managed_inference_base_url(),
    }
    kwargs["use_responses_api"] = False
    kwargs["extra_body"] = {"reasoning_effort": "low"}
    return kwargs
`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "agents", "langchain-deepagents-code", "patch-managed-deepagents-code.py")
			assert.NilError(t, os.MkdirAll(filepath.Dir(path), 0755))
			assert.NilError(t, os.WriteFile(path, []byte(source), 0644))
			task := Task{}
			script := task.buildDeployScript()
			start := strings.Index(script, "patch_deepagents_tool_call_streaming_override() {")
			assert.Assert(t, start >= 0)
			end := strings.Index(script[start:], "\nrestart_openclaw_gateway_in_sandbox()")
			assert.Assert(t, end > 0)
			patch := script[start : start+end]
			// Run twice to check idempotence, then evaluate the resulting provider
			// options to catch a patch that drops new upstream configuration.
			cmd := exec.Command("bash", "-c", "set -eu\nINSTALL_DIR=$1\nrequire_cmd() { command -v \"$1\" >/dev/null; }\n"+patch+"\npatch_deepagents_tool_call_streaming_override\npatch_deepagents_tool_call_streaming_override", "test", root)
			output, err := cmd.CombinedOutput()
			assert.NilError(t, err, string(output))
			check := `import runpy, sys
ns = runpy.run_path(sys.argv[1], init_globals={"managed_inference_base_url": lambda: "http://managed/v1"})
value = ns["provider"]()
assert value["disable_streaming"] == "tool_calling"
assert value["base_url"] == "http://managed/v1"
assert value["use_responses_api"] is False
if sys.argv[2] == "current":
    assert value["extra_body"] == {"reasoning_effort": "low"}
assert open(sys.argv[1]).read().count('"disable_streaming": "tool_calling"') == 1
`
			output, err = exec.Command("python3", "-c", check, path, name).CombinedOutput()
			assert.NilError(t, err, string(output))
		})
	}
}

func TestCheckoutRefreshPreservesInstalledCLIAndUpdatesSource(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin")
	checkout := filepath.Join(root, "checkout")
	assert.NilError(t, os.Mkdir(origin, 0755))
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", origin}, args...)...)
		output, err := cmd.CombinedOutput()
		assert.NilError(t, err, string(output))
		return strings.TrimSpace(string(output))
	}
	git("init", "-b", "main")
	assert.NilError(t, os.WriteFile(filepath.Join(origin, ".gitignore"), []byte("dist/\nnode_modules/\n"), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(origin, "source.txt"), []byte("first"), 0644))
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "initial")
	task := Task{}
	script := task.buildDeployScript()
	start := strings.Index(script, "prepare_nemoclaw_checkout() {")
	assert.Assert(t, start >= 0)
	end := strings.Index(script[start:], "\nresolve_nemoclaw_cli()")
	assert.Assert(t, end > 0)
	prepare := func() {
		t.Helper()
		// Ownership repair is unnecessary for this non-root fixture.
		cmd := exec.Command("bash", "-c", "set -eu\nREPO_URL=$1\nINSTALL_DIR=$2\nREPO_REF=main\nTARGET_USER=$(id -un)\nsudo_cmd() { if [ \"$1\" = chown ]; then return; fi; \"$@\"; }\n"+script[start:start+end]+"\nprepare_nemoclaw_checkout", "test", origin, checkout)
		output, err := cmd.CombinedOutput()
		assert.NilError(t, err, string(output))
	}
	prepare()
	assert.NilError(t, os.MkdirAll(filepath.Join(checkout, "dist"), 0755))
	artifact := filepath.Join(checkout, "dist", "cli.js")
	assert.NilError(t, os.WriteFile(artifact, []byte("installed CLI"), 0644))
	link := filepath.Join(root, "nemoclaw-acp")
	assert.NilError(t, os.Symlink(artifact, link))
	assert.NilError(t, os.WriteFile(filepath.Join(checkout, "source.txt"), []byte("local override"), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(checkout, "stale-source.txt"), []byte("remove"), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(origin, "source.txt"), []byte("updated main"), 0644))
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "update")
	prepare()
	data, err := os.ReadFile(filepath.Join(checkout, "source.txt"))
	assert.NilError(t, err)
	assert.Equal(t, string(data), "updated main")
	data, err = os.ReadFile(link)
	assert.NilError(t, err)
	assert.Equal(t, string(data), "installed CLI")
	_, err = os.Stat(filepath.Join(checkout, "stale-source.txt"))
	assert.Assert(t, os.IsNotExist(err))
}

func TestFreshCheckoutSupportsBranchTagCommitAndRejectsInvalidRef(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin")
	assert.NilError(t, os.Mkdir(origin, 0755))
	git := func(args ...string) string {
		t.Helper()
		output, err := exec.Command("git", append([]string{"-C", origin}, args...)...).CombinedOutput()
		assert.NilError(t, err, string(output))
		return strings.TrimSpace(string(output))
	}
	git("init", "-b", "main")
	assert.NilError(t, os.WriteFile(filepath.Join(origin, "source.txt"), []byte("pinned"), 0644))
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "pinned")
	pinned := git("rev-parse", "HEAD")
	git("tag", "v-fixture")
	git("branch", "fixture-branch")
	assert.NilError(t, os.WriteFile(filepath.Join(origin, "source.txt"), []byte("new main"), 0644))
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-am", "advance main")

	task := Task{}
	script := task.buildDeployScript()
	start := strings.Index(script, "prepare_nemoclaw_checkout() {")
	assert.Assert(t, start >= 0)
	end := strings.Index(script[start:], "\nresolve_nemoclaw_cli()")
	assert.Assert(t, end > 0)
	for _, ref := range []string{"fixture-branch", "v-fixture", pinned, "missing-ref"} {
		t.Run(ref, func(t *testing.T) {
			checkout := filepath.Join(t.TempDir(), "checkout")
			cmd := exec.Command("bash", "-c", "set -eu\nREPO_URL=$1\nINSTALL_DIR=$2\nREPO_REF=$3\nTARGET_USER=$(id -un)\nsudo_cmd() { if [ \"$1\" = chown ]; then return; fi; \"$@\"; }\n"+script[start:start+end]+"\nprepare_nemoclaw_checkout", "test", origin, checkout, ref)
			output, err := cmd.CombinedOutput()
			if ref == "missing-ref" {
				assert.Assert(t, err != nil, "unavailable ref must fail instead of deploying default branch")
				_, statErr := os.Stat(filepath.Join(checkout, "source.txt"))
				assert.Assert(t, os.IsNotExist(statErr))
				return
			}
			assert.NilError(t, err, string(output))
			output, err = exec.Command("git", "-C", checkout, "rev-parse", "HEAD").CombinedOutput()
			assert.NilError(t, err, string(output))
			assert.Equal(t, strings.TrimSpace(string(output)), pinned)
			data, err := os.ReadFile(filepath.Join(checkout, "source.txt"))
			assert.NilError(t, err)
			assert.Equal(t, string(data), "pinned")
		})
	}
}

func TestOllamaConfigPatchPreservesAuthenticatedSandboxRoute(t *testing.T) {
	for _, provider := range []string{"ollama", "custom"} {
		t.Run(provider, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "openclaw.json")
			assert.NilError(t, os.WriteFile(path, []byte(`{"models":{"providers":{"inference":{"baseUrl":"https://inference.local/v1","apiKey":"managed-token","models":[{"id":"target-model","compat":{"maxTokensField":"max_completion_tokens","supportsReasoningEffort":false}},{"id":"other-model","compat":{"maxTokensField":"max_completion_tokens"}}]}}}}`), 0600))
			task := Task{}
			script := task.buildDeployScript()
			start := strings.Index(script, "patch_openclaw_inference_provider_config() {")
			assert.Assert(t, start >= 0)
			python := strings.SplitN(script[start:], "<<'PY'\n", 2)[1]
			python = strings.SplitN(python, "\nPY\n", 2)[0]
			python = strings.ReplaceAll(python, "/sandbox/.openclaw", root)
			cmd := exec.Command("python3", "-c", python)
			cmd.Env = append(os.Environ(),
				"DANTE_OPENCLAW_INFERENCE_PROVIDER="+provider,
				"DANTE_OPENCLAW_INFERENCE_ENDPOINT_URL=http://127.0.0.1:11434",
				"DANTE_OPENCLAW_INFERENCE_MODEL=target-model",
				"DANTE_OPENCLAW_INFERENCE_PREFERRED_API=",
				"DANTE_OPENCLAW_PROVIDER_TIMEOUT_SECONDS=300")
			output, err := cmd.CombinedOutput()
			assert.NilError(t, err, string(output))
			data, err := os.ReadFile(path)
			assert.NilError(t, err)
			expected := "http://127.0.0.1:11434/v1"
			if provider == "ollama" {
				expected = "https://inference.local/v1"
			}
			assert.Assert(t, strings.Contains(string(data), `"baseUrl": "`+expected+`"`))
			assert.Assert(t, strings.Contains(string(data), `"apiKey": "managed-token"`))
			var config struct {
				Models struct {
					Providers map[string]struct {
						Models []struct {
							Compat map[string]any `json:"compat"`
						} `json:"models"`
					} `json:"providers"`
				} `json:"models"`
			}
			assert.NilError(t, json.Unmarshal(data, &config))
			models := config.Models.Providers["inference"].Models
			expectedField := "max_completion_tokens"
			if provider == "ollama" {
				expectedField = "max_tokens"
			}
			assert.Equal(t, models[0].Compat["maxTokensField"], any(expectedField))
			assert.Equal(t, models[0].Compat["supportsReasoningEffort"], any(false))
			assert.Equal(t, models[1].Compat["maxTokensField"], any("max_completion_tokens"))
		})
	}
}

func TestNemotronOllamaCapabilitiesPreserveConfiguredThinkingMode(t *testing.T) {
	script := (&Task{}).buildDeployScript()
	start := strings.Index(script, "patch_openclaw_inference_provider_config() {")
	assert.Assert(t, start >= 0)
	python := strings.SplitN(script[start:], "<<'PY'\n", 2)[1]
	python = strings.SplitN(python, "\nPY\n", 2)[0]
	for _, provider := range []string{"ollama", "custom"} {
		for _, model := range []string{"nemotron-3-nano:30b", "nemotron-3.5-lightning:30b", "other-model"} {
			for _, mode := range []string{"off", "high"} {
				t.Run(provider+"/"+model+"/"+mode, func(t *testing.T) {
					root := t.TempDir()
					path := filepath.Join(root, "openclaw.json")
					fixture := fmt.Sprintf(`{"agents":{"defaults":{"thinkingDefault":%q}},"models":{"providers":{"inference":{"baseUrl":"https://inference.local/v1","models":[{"id":%q,"reasoning":false,"compat":{"supportsUsageInStreaming":true,"reasoningEffortMap":{"low":"low"}}}]}}}}`, mode, model)
					assert.NilError(t, os.WriteFile(path, []byte(fixture), 0600))
					cmd := exec.Command("python3", "-c", strings.ReplaceAll(python, "/sandbox/.openclaw", root))
					cmd.Env = append(os.Environ(), "DANTE_OPENCLAW_INFERENCE_PROVIDER="+provider, "DANTE_OPENCLAW_INFERENCE_MODEL="+model, "DANTE_OPENCLAW_INFERENCE_ENDPOINT_URL=", "DANTE_OPENCLAW_INFERENCE_PREFERRED_API=", "DANTE_OPENCLAW_PROVIDER_TIMEOUT_SECONDS=300")
					output, err := cmd.CombinedOutput()
					assert.NilError(t, err, string(output))
					data, err := os.ReadFile(path)
					assert.NilError(t, err)
					var config map[string]any
					assert.NilError(t, json.Unmarshal(data, &config))
					defaults := config["agents"].(map[string]any)["defaults"].(map[string]any)
					assert.Equal(t, defaults["thinkingDefault"], any(mode))
					inference := config["models"].(map[string]any)["providers"].(map[string]any)["inference"].(map[string]any)
					selected := inference["models"].([]any)[0].(map[string]any)
					compat := selected["compat"].(map[string]any)
					effortMap := compat["reasoningEffortMap"].(map[string]any)
					assert.Equal(t, compat["supportsUsageInStreaming"], any(true))
					assert.Equal(t, effortMap["low"], any("low"))
					expected := provider == "ollama" && (model == "nemotron-3-nano:30b" || model == "nemotron-3.5-lightning:30b")
					assert.Equal(t, selected["reasoning"], any(expected))
					if expected {
						assert.Equal(t, compat["supportsReasoningEffort"], any(true))
						assert.Equal(t, effortMap["off"], any("none"))
						assert.DeepEqual(t, compat["supportedReasoningEfforts"], []any{"none", "low", "medium", "high"})
					} else {
						assert.Equal(t, effortMap["off"], nil)
						assert.Equal(t, compat["supportsReasoningEffort"], nil)
					}
				})
			}
		}
	}
}

func boolPtr(v bool) *bool {
	return &v
}

func TestGatewayRestartUsesNativeHandoffAndPropagatesFailure(t *testing.T) {
	script := (&Task{}).buildDeployScript()
	start := strings.Index(script, "restart_openclaw_gateway_in_sandbox() {")
	end := strings.Index(script[start:], "\npatch_openclaw_allowed_origins()")
	function := script[start : start+end]
	for _, status := range []string{"0", "7"} {
		t.Run(status, func(t *testing.T) {
			cmd := exec.Command("bash", "-c", gateway.RestartScript+gateway.ManagedRestartScript+function+`
SANDBOX_NAME=nemoclaw
resolve_root_nemoclaw_cli() { return 0; }
sandbox_network_exec() {
 if [ "$2" = "sh" ]; then echo '{"ready":true}'; return 0; fi
 [ "$*" = "container env -u OPENCLAW_HOME -u OPENCLAW_STATE_DIR -u OPENCLAW_CONFIG_PATH openclaw gateway restart --safe --skip-deferral --json" ] || exit 99
 return `+status+`
}

# Any direct process manipulation would fail this fixture.
sudo_cmd() { exit 98; }
restart_openclaw_gateway_in_sandbox container "config update"
`)
			output, err := cmd.CombinedOutput()
			if status == "0" {
				assert.NilError(t, err, string(output))
			} else {
				assert.Assert(t, err != nil, string(output))
			}
		})
	}
}

func TestDeployScriptCLIAdminPolicyAndShellSyntax(t *testing.T) {
	for _, policy := range []string{"", "manual", "managed-local-cli"} {
		t.Run(policy, func(t *testing.T) {
			task := Task{conf: types.Config{OpenClawCLIAdminPolicy: policy}}
			script := task.buildDeployScript()
			assert.Assert(t, strings.Contains(script, "OPENCLAW_CLI_ADMIN_POLICY="+shellQuote(policy)+"\n"))
			assert.Assert(t, strings.Contains(script, `gateway_restart_with_cli_policy "${OPENCLAW_CLI_ADMIN_POLICY:-manual}"`))
			command := exec.Command("bash", "-n")
			command.Stdin = strings.NewReader(script)
			output, err := command.CombinedOutput()
			assert.NilError(t, err, string(output))
		})
	}
}

func TestRebuildCatalogPatchPreservesValidationAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "src/lib/onboard/workload/rebuild.ts")
	assert.NilError(t, os.MkdirAll(filepath.Dir(path), 0755))
	original := `import { isDeepStrictEqual } from "node:util";
import {
  liveE2eManagedImageCatalog,
} from "./preparation";
    const qualificationRevision = liveE2eManagedImageRevision(process.env);
        policy: "require-managed",
        ...(qualificationRevision ? { catalogRevision: qualificationRevision } : {}),
`
	assert.NilError(t, os.WriteFile(path, []byte(original), 0644))
	script := (&Task{}).buildDeployScript()
	start := strings.Index(script, "patch_nemoclaw_rebuild_catalog_revision() {")
	end := strings.Index(script[start:], "\npatch_deepagents_tool_call_streaming_override()")
	function := script[start : start+end]
	cmd := exec.Command("bash", "-c", "set -eu\nINSTALL_DIR=$1\n"+function+"\npatch_nemoclaw_rebuild_catalog_revision\npatch_nemoclaw_rebuild_catalog_revision", "test", root)
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
	data, err := os.ReadFile(path)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(data), "// DANTE: resolve rebuild catalogs"), 1)
	assert.Assert(t, strings.Contains(string(data), `policy: "require-managed"`))
	// Upstream now implements the same source-revision resolution itself.
	upstream := `import {
  installedManagedImageCatalogRevision,
  liveE2eManagedImageCatalog,
} from "./preparation";
    const qualificationRevision = liveE2eManagedImageRevision(process.env);
      const rootDir = options.rootDir ?? REPOSITORY_ROOT;
      const catalogRevision =
        qualificationRevision ??
        (liveCatalog ? null : installedManagedImageCatalogRevision(process.env, rootDir));
        policy: "require-managed",
        ...(catalogRevision ? { catalogRevision } : {}),
`
	assert.NilError(t, os.WriteFile(path, []byte(upstream), 0644))
	cmd = exec.Command("bash", "-c", "set -eu\nINSTALL_DIR=$1\n"+function+"\npatch_nemoclaw_rebuild_catalog_revision\npatch_nemoclaw_rebuild_catalog_revision", "test", root)
	output, err = cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
	data, err = os.ReadFile(path)
	assert.NilError(t, err)
	assert.Equal(t, string(data), upstream)
	// Unknown upstream layouts must fail without partially overwriting source.
	assert.NilError(t, os.WriteFile(path, []byte("unexpected upstream shape"), 0644))
	cmd = exec.Command("bash", "-c", "set -eu\nINSTALL_DIR=$1\n"+function+"\npatch_nemoclaw_rebuild_catalog_revision", "test", root)
	assert.Assert(t, cmd.Run() != nil)
	data, err = os.ReadFile(path)
	assert.NilError(t, err)
	assert.Equal(t, string(data), "unexpected upstream shape")
}

func TestRestartApprovalTimeoutPreservesExplicitZero(t *testing.T) {
	for _, timeout := range []int{0, 5, 300} {
		task := Task{conf: types.Config{OpenClawRestartApprovalTimeoutSeconds: &timeout}}
		assert.Equal(t, task.openClawRestartApprovalTimeoutSeconds(), timeout)
		assert.Assert(t, strings.Contains(task.buildDeployScript(), fmt.Sprintf("OPENCLAW_RESTART_APPROVAL_TIMEOUT_SECONDS=%d\n", timeout)))
	}
	assert.Equal(t, (Task{}).openClawRestartApprovalTimeoutSeconds(), 300)
}

func TestInferenceContextWindowMatchesConfiguredRuntime(t *testing.T) {
	for _, value := range []string{"0", "65536", "-1"} {
		t.Run(value, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "openclaw.json")
			original := []byte(`{"models":{"providers":{"inference":{"models":[{"id":"target-model","contextWindow":262144},{"id":"other-model","contextWindow":131072}]}}}}`)
			assert.NilError(t, os.WriteFile(path, original, 0600))
			task := Task{conf: types.Config{OpenClawContextWindow: 65536}}
			script := task.buildDeployScript()
			assert.Assert(t, strings.Contains(script, "OPENCLAW_CONTEXT_WINDOW=65536"))
			start := strings.Index(script, "patch_openclaw_inference_provider_config() {")
			python := strings.SplitN(strings.SplitN(script[start:], "<<'PY'\n", 2)[1], "\nPY\n", 2)[0]
			python = strings.ReplaceAll(python, "/sandbox/.openclaw", root)
			cmd := exec.Command("python3", "-c", python)
			cmd.Env = append(os.Environ(), "DANTE_OPENCLAW_INFERENCE_MODEL=target-model", "DANTE_OPENCLAW_CONTEXT_WINDOW="+value)
			output, err := cmd.CombinedOutput()
			data, readErr := os.ReadFile(path)
			assert.NilError(t, readErr)
			if value == "-1" {
				assert.Assert(t, err != nil)
				assert.Equal(t, string(data), string(original))
				return
			}
			assert.NilError(t, err, string(output))
			var config struct {
				Models struct {
					Providers map[string]struct {
						Models []struct {
							ContextWindow int `json:"contextWindow"`
						} `json:"models"`
					} `json:"providers"`
				} `json:"models"`
			}
			assert.NilError(t, json.Unmarshal(data, &config))
			expected := 262144
			if value != "0" {
				expected = 65536
			}
			models := config.Models.Providers["inference"].Models
			assert.Equal(t, models[0].ContextWindow, expected)
			assert.Equal(t, models[1].ContextWindow, 131072)
		})
	}
}
