// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nemoclaw

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_nemoclaw/types"
	provision_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	"gotest.tools/v3/assert"
)

/*
Default behavior: these tests run as pure unit tests and do not require a real SSH server, remote host, Docker daemon, or NemoClaw installation.
These tests validate task wiring and the generated remote shell script only.

** Option 1: MOCK UNIT TEST
Run manually from src/dante:
go test ./tasks/nemoclaw/destroy_nemoclaw -run 'Test.*' -v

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

	ip_address: "spark-01.example.internal"
	user: ""
	ssh_key_path: ""
	password: ""

tasks:

	deploy-nemoclaw:
	  nemoclaw_credentials_file: ".nemoclaw_env"
	  sandbox_name: "my-assistant"
	validate-nemoclaw:
	  nemoclaw_credentials_file: ".nemoclaw_env"
	  sandbox_name: "my-assistant"
	destroy-nemoclaw:
	  sandbox_name: "my-assistant"

workflows:

	deploy:
	  - name: deploy-nemoclaw
	  - name: validate-nemoclaw
	destroy:
	  - name: destroy-nemoclaw

------

Create `$HOME/nemoclaw_workspace/.env` before running destroy. Destroy tries `ssh.ssh_key_path` and workspace keys in `.dante/ssh` first, then falls back to `ssh.password`. Keep `SSH_USER` and `SSH_PASSWORD` in `.env` when password fallback should work after a key attempt fails. `ssh.password` is also used as the sudo password by default, so you do not need a separate `sudo_password` task field when both passwords are the same.

Example `$HOME/nemoclaw_workspace/.env`:

------
SSH_USER="<ssh-user>"
SSH_PASSWORD="<ssh-password>"
------

Create `$HOME/nemoclaw_workspace/.nemoclaw_env` if you want the paired deploy workspace to also provide provider credentials for ~/.nemoclaw/credentials.json:

------
OPENAI_API_KEY="<openai-api-key>"
ANTHROPIC_API_KEY="<anthropic-api-key>"
GITHUB_TOKEN="<github-token>"
------

Then execute the Go program accordingly from src/dante while exporting the workspace .env file:
cd src/dante
set -a && source "$HOME/nemoclaw_workspace/.env" && set +a
DANTE_GLOBAL_BLOCKONEXIT=never \
go run . execute --workspace "$HOME/nemoclaw_workspace" --task destroy-nemoclaw

# OR

set -a && source "$HOME/nemoclaw_workspace/.env" && set +a
DANTE_GLOBAL_BLOCKONEXIT=never \
go run . execute --workspace "$HOME/nemoclaw_workspace" --workflow destroy

** Option 3: FULL DANTE CONTAINER BUILD + RUN AGAINST A REAL DGX SPARK

cd dante

docker build --no-cache --progress=plain -t dante-local-run -f Dockerfile.dante .

	docker run --rm \
		--name dante-local-run \
		--network=host \
		--env-file "$HOME/nemoclaw_workspace/.env" \
		-v "$HOME/nemoclaw_workspace:/workspace" \
		dante-local-run \
		execute --workspace /workspace --workflow destroy

docker logs dante-local-run
docker stop dante-local-run
*/
func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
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

func TestNormalizeRemoteInstallDir(t *testing.T) {
	assert.Equal(t, normalizeRemoteInstallDir(""), "/var/lib/dante/nemoclaw")
	assert.Equal(t, normalizeRemoteInstallDir("~/NemoClaw"), "/var/lib/dante/nemoclaw")
	assert.Equal(t, normalizeRemoteInstallDir("/home/example-user/~/NemoClaw"), "/var/lib/dante/nemoclaw")
}

func TestNormalizeRemoteStateDir(t *testing.T) {
	assert.Equal(t, normalizeRemoteStateDir(""), "~/.dante/nemoclaw")
	assert.Equal(t, normalizeRemoteStateDir("~/.dante/nemoclaw"), "~/.dante/nemoclaw")
	assert.Equal(t, normalizeRemoteStateDir("/home/example-user/~/.dante/nemoclaw"), "~/.dante/nemoclaw")
}

func TestBuildDestroyScriptIncludesExpectedCleanupSteps(t *testing.T) {
	task := Task{
		conf: types.Config{
			Hostname:                     "spark-host",
			User:                         "spark-user",
			SudoPassword:                 "secret",
			InstallDir:                   "/var/lib/dante/nemoclaw",
			StateDir:                     "~/.dante/nemoclaw",
			SandboxName:                  "nemoclaw",
			DashboardPort:                18789,
			RemoveInstallDir:             boolPtr(true),
			RemoveRelatedDockerArtifacts: boolPtr(true),
			RemoveDockerGroupMembership:  boolPtr(true),
		},
	}

	script := task.buildDestroyScript()

	assert.Assert(t, strings.Contains(script, "log_step \"Stopping local tunnel and proxy processes\""))
	assert.Assert(t, strings.Contains(script, "sudo -n env XDG_RUNTIME_DIR=/run/user/0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/0/bus \"$@\""))
	assert.Assert(t, strings.Contains(script, "DASHBOARD_PORT_CONFIG=18789"))
	assert.Assert(t, strings.Contains(script, "read_dashboard_port_from_env()"))
	assert.Assert(t, strings.Contains(script, "read_inference_proxy_from_env()"))
	assert.Assert(t, strings.Contains(script, "read_dashboard_port_from_env \"$STATE_DIR/deploy.env\""))
	assert.Assert(t, strings.Contains(script, "read_dashboard_port_from_env \"$STATE_DIR/validate.env\""))
	assert.Assert(t, strings.Contains(script, "read_inference_proxy_from_env \"$STATE_DIR/deploy.env\""))
	assert.Assert(t, strings.Contains(script, "printf 'Dashboard forward port: %s\\n' \"$DASHBOARD_PORT\""))
	assert.Assert(t, strings.Contains(script, "printf 'Inference proxy port: %s\\n' \"$INFERENCE_PROXY_PORT\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop root-owned openshell forward on port $DASHBOARD_PORT\" sudo_cmd openshell forward stop \"$DASHBOARD_PORT\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop user-owned openshell forward on port $DASHBOARD_PORT\" openshell forward stop \"$DASHBOARD_PORT\""))
	assert.Assert(t, strings.Contains(script, "dashboard-forward.pid"))
	assert.Assert(t, strings.Contains(script, "stop Dante dashboard forward pid"))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale Dante dashboard forward proxy processes on port $DASHBOARD_PORT\" sudo_cmd pkill -f \"[d]ashboard-forward-proxy[.]py .*(:| )${DASHBOARD_PORT}( |$)\""))
	assert.Assert(t, strings.Contains(script, "inference-forward.pid"))
	assert.Assert(t, strings.Contains(script, "stop Dante inference proxy pid"))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale Dante inference proxy processes on port $INFERENCE_PROXY_PORT\" sudo_cmd pkill -f \"[i]nference-forward-proxy[.]py .*(:| )${INFERENCE_PROXY_PORT}( |$)\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale sandbox create processes\" sudo_cmd pkill -f \"openshell sandbox create .* --name ${SANDBOX_NAME}\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale openshell ssh-proxy processes\" sudo_cmd pkill -f \"openshell ssh-proxy.*--gateway-name ${SANDBOX_NAME}\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale dashboard ssh forwards\" sudo_cmd pkill -f \"ssh .* -L (127[.]0[.]0[.]1|0[.]0[.]0[.]0):[0-9]+:127[.]0[.]0[.]1:[0-9]+ .*openshell-${SANDBOX_NAME}\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale OpenShell gateway processes\" sudo_cmd pkill -f \"[o]penshell-gateway\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale NemoClaw onboarding processes\" sudo_cmd pkill -f \"node /usr/bin/nemoclaw onboard\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale NemoHermes forward processes\" sudo_cmd pkill -f \"[h]ermes-${SANDBOX_NAME}-[0-9]+[.]forward[.]pid[.]js\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"stop stale Ollama auth proxy processes\" sudo_cmd pkill -f \"[o]llama-auth-proxy[.](js|mts)( |$)\""))
	assert.Assert(t, strings.Contains(script, "pkill -f \"openshell ssh-proxy"))
	assert.Assert(t, strings.Contains(script, "pkill -f \"[h]ermes-${SANDBOX_NAME}-[0-9]+[.]forward[.]pid[.]js\""))
	assert.Assert(t, strings.Contains(script, "pkill -f \"[o]llama-auth-proxy[.](js|mts)( |$)\""))
	assert.Assert(t, strings.Contains(script, "export PATH=\"$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH\""))
	assert.Assert(t, strings.Contains(script, "openshell sandbox delete \"$SANDBOX_NAME\""))
	assert.Assert(t, strings.Contains(script, "openshell gateway destroy -g \"$SANDBOX_NAME\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"delete root-owned sandbox '$SANDBOX_NAME'\" sudo_cmd openshell sandbox delete \"$SANDBOX_NAME\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"destroy root-owned gateway '$SANDBOX_NAME'\" sudo_cmd openshell gateway destroy -g \"$SANDBOX_NAME\""))
	assert.Assert(t, strings.Contains(script, "npm uninstall -g nemoclaw"))
	cleanupIndex := strings.Index(script, `cleanup_nemoclaw_host_cli_wrappers "$HOME/.local/bin" /root/.local/bin`)
	assert.Assert(t, cleanupIndex >= 0)
	assert.Assert(t, cleanupIndex < strings.Index(script, "npm unlink -g nemoclaw"))
	assert.Assert(t, strings.Contains(script, "run_cleanup \"remove /root/.nemoclaw\" sudo_cmd rm -rf /root/.nemoclaw"))
	assert.Assert(t, strings.Contains(script, "run_cleanup \"remove /root/.config/openshell\" sudo_cmd rm -rf /root/.config/openshell"))
	assert.Assert(t, strings.Contains(script, "run_cleanup \"remove /root/.config/nemoclaw\" sudo_cmd rm -rf /root/.config/nemoclaw"))
	assert.Assert(t, strings.Contains(script, "run_cleanup \"remove /root/.openclaw\" sudo_cmd rm -rf /root/.openclaw"))
	assert.Assert(t, strings.Contains(script, "run_cleanup \"remove /root/.cache/nemoclaw\" sudo_cmd rm -rf /root/.cache/nemoclaw"))
	assert.Assert(t, strings.Contains(script, "run_cleanup \"remove /root/.cache/openclaw\" sudo_cmd rm -rf /root/.cache/openclaw"))
	assert.Assert(t, strings.Contains(script, "run_cleanup \"remove NemoClaw temp build directories\" sudo_cmd find /tmp -maxdepth 1 -type d -name 'nemoclaw-build-*' -exec rm -rf {} +"))
	assert.Assert(t, strings.Contains(script, "docker volume ls"))
	assert.Assert(t, strings.Contains(script, "docker network ls"))
	assert.Assert(t, strings.Contains(script, "systemctl reload docker"))
	assert.Assert(t, strings.Contains(script, "INSTALL_DIR='/var/lib/dante/nemoclaw'"))
	assert.Assert(t, strings.Contains(script, "STATE_DIR='~/.dante/nemoclaw'"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd rm -rf -- \"$INSTALL_DIR\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"delete provider '$provider'\" openshell provider delete \"$provider\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"delete root-owned provider '$provider'\" sudo_cmd openshell provider delete \"$provider\""))
	assert.Assert(t, strings.Contains(script, "run_cleanup_quiet \"npm unlink global nemoclaw package\" sudo_cmd npm unlink -g nemoclaw"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd openshell sandbox list || true"))
	assert.Assert(t, strings.Contains(script, `home_tilde_prefix="$HOME/~/"`))
	assert.Assert(t, strings.Contains(script, `"~/"*) printf '%s/%s\n' "$HOME" "${raw:2}"; return ;;`))
	assert.Assert(t, strings.Contains(script, `STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"`))
	assert.Assert(t, strings.Contains(script, "Remaining related artifacts"))
	assert.Assert(t, strings.Contains(script, "NemoClaw cleanup completed for sandbox"))
}

func TestBuildDestroyScriptIsBashSyntaxValid(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not available")
	}

	task := Task{
		conf: types.Config{
			Hostname:                     "spark-host",
			User:                         "spark-user",
			SudoPassword:                 "secret",
			InstallDir:                   "/var/lib/dante/nemoclaw",
			StateDir:                     "~/.dante/nemoclaw",
			SandboxName:                  "nemoclaw",
			DashboardPort:                18789,
			RemoveInstallDir:             boolPtr(true),
			RemoveRelatedDockerArtifacts: boolPtr(true),
			RemoveDockerGroupMembership:  boolPtr(false),
		},
	}

	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(task.buildDestroyScript())
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
}

func boolPtr(v bool) *bool {
	return &v
}

func TestDockerCleanupRetainsImagesUntilPurge(t *testing.T) {
	for _, purge := range []string{"false", "true"} {
		t.Run(purge, func(t *testing.T) {
			body := (Task{}).buildDestroyScript()
			start := strings.Index(body, `if { [ "$REMOVE_DOCKER_ARTIFACTS"`)
			end := strings.Index(body[start:], `log_step "Restoring Docker daemon configuration"`) + start
			calls := filepath.Join(t.TempDir(), "docker-calls")
			mock := `
log_step() { :; }
docker() {
  case "$1 $2" in
    'info ') return 0 ;;
    'ps -a') printf 'agent-container nemoclaw:build openshell-default\nregistry-container registry:2 nico-registry\n' ;;
    'images --format') printf 'agent-image nemoclaw:build\nregistry-image registry:2\n' ;;
    'volume ls') printf 'openshell-state\nollama\nnim-cache\n' ;;
    'network ls') printf 'agent-network openshell-network\nother-network bridge\n' ;;
    *) printf '%s\n' "$*" >> "$CALL_LOG" ;;
  esac
}
`
			cmd := exec.Command("bash", "-e", "-c", mock+body[start:end])
			cmd.Env = append(os.Environ(), "PURGE_CACHE="+purge, "REMOVE_DOCKER_ARTIFACTS=true", "REMOVE_DOCKER_IMAGES=false", "CALL_LOG="+calls)
			output, err := cmd.CombinedOutput()
			assert.NilError(t, err, string(output))
			data, err := os.ReadFile(calls)
			assert.NilError(t, err)
			got := string(data)
			assert.Assert(t, strings.Contains(got, "rm -f agent-container"), got)
			assert.Assert(t, strings.Contains(got, "volume rm -f openshell-state"), got)
			assert.Assert(t, strings.Contains(got, "network rm agent-network"), got)
			assert.Equal(t, strings.Contains(got, "rmi -f agent-image"), purge == "true", got)
			for _, unrelated := range []string{"registry", "ollama", "nim-cache", "other-network", "prune"} {
				assert.Assert(t, !strings.Contains(got, unrelated), got)
			}
		})
	}
}
