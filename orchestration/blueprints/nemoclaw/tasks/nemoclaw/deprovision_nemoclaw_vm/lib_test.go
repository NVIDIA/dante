// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deprovision_nemoclaw_vm

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deprovision_nemoclaw_vm/types"
	provision_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	tasktypes "github.com/nvidia/dante/src/dante/tasks/types"
	"gotest.tools/v3/assert"
)

/*
Default behavior: these tests run in dry-run mode and do not require a real tofu binary, AWS credentials, or a live cloud account.
These tests use the built-in OpenTofu dry-run recording path only.

** Option 1: MOCK UNIT TEST
Run manually from src/dante with dry-run recording:
go test ./tasks/nemoclaw/deprovision_nemoclaw_vm -run 'Test.*' -v

** Option 2: REAL AWS FUNCTIONAL TEST MODE
Run the Go code against a real AWS account by first creating the dante.yaml file under $HOME/nemoclaw_workspace with the following content:
------
global:

	environment: "noop"
	exec_mode: "standard"
	block_on_exit: never
	visualizer:
	  enabled: false
	streamer:
	  enabled: false

tofu:

	binary_path: "tofu"
	iac_directory: "./iac"
	state_file: "terraform.tfstate"

aws:

	region: "us-west-2"
	profile: "default"
	sdk_load_config: true
	shared_config_file: "/root/.aws/config"

tasks:

	deprovision-nemoclaw-vm:
	  provider: "aws"
	  name: "nemoclaw-spark"
	  public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
	  allowed_cidrs:
	    - "203.0.113.10/32"
	  instance_type: "g5.4xlarge"

workflow:
  - deprovision-nemoclaw-vm

------

Make sure `$HOME/.aws/config` contains the configured profile.

Then execute the workflow Go code accordingly:
cd src/dante

export DANTE_GLOBAL_BLOCKONEXIT=never

aws sso login --profile <profile>
go run . execute --workspace "$HOME/nemoclaw_workspace" --task deprovision-nemoclaw-vm

# OR

export DANTE_GLOBAL_BLOCKONEXIT=never
go run . execute --workspace "$HOME/nemoclaw_workspace"

** Option 3: FULL DANTE CONTAINER BUILD + RUN IN AWS MODE

cd dante
docker build --progress=plain -t dante-local-run -f Dockerfile.dante .

aws sso login --profile <profile>

	docker run -d --rm \
		--name dante-local-run \
		-v "$HOME/.aws:/root/.aws:ro" \
		-v "$HOME/nemoclaw_workspace:/workspace" \
		dante-local-run \
		execute --workspace /workspace --task deprovision-nemoclaw-vm

docker logs dante-local-run
docker stop dante-local-run
*/
func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestTask_Run_DryRunDeprovisionAWSVM(t *testing.T) {
	tmpDir := t.TempDir()
	recordPath := filepath.Join(tmpDir, "actions.jsonl")
	iacDir, err := filepath.Abs("../../../../../iac")
	assert.NilError(t, err)
	withExecMode(t, "dry-run", recordPath)

	taskIface, err := InitTask(tasks.WorkflowConfig{
		Tofu: tasks.WorkflowConfig{}.Tofu,
		Tasks: tasks.TasksConfig{
			DeprovisionNemoclawVm: types.Config{
				Skip:         boolPtr(false),
				Provider:     "aws",
				Name:         "nemoclaw-spark",
				PublicKey:    "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB",
				AllowedCIDRs: []string{"10.0.0.0/24"},
				InstanceType: "g5.4xlarge",
				Tags: []tasktypes.KVP{
					{Key: "managed-by", Value: "dante"},
				},
			},
		},
	})
	assert.NilError(t, err)
	task := taskIface.(Task)
	task.clients.Tofu.BinaryPath = "tofu"
	task.clients.Tofu.IACDirectory = iacDir
	task.clients.Tofu.OutputDir = filepath.Join(tmpDir, "iac-out")

	results, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, results.DeprovisionNemoclawVm != nil)
	assert.Equal(t, results.DeprovisionNemoclawVm.Name, "nemoclaw-spark")
	assert.Equal(t, results.DeprovisionNemoclawVm.Provider, "aws")
	assert.Equal(t, results.DeprovisionNemoclawVm.IACModule, defaultAWSModule)

	record, err := os.ReadFile(recordPath)
	assert.NilError(t, err)
	recordText := string(record)
	assert.Assert(t, strings.Contains(recordText, `"action":"tofu"`))
	assert.Assert(t, strings.Contains(recordText, `"destroy"`))
}

func TestTask_Run_DryRunDeprovisionWithCSPCredentialsFile(t *testing.T) {
	tmpDir := t.TempDir()
	recordPath := filepath.Join(tmpDir, "actions.jsonl")
	iacDir, err := filepath.Abs("../../../../../iac")
	assert.NilError(t, err)
	credentialsPath := filepath.Join(tmpDir, ".aws_credentials")
	assert.NilError(t, os.WriteFile(credentialsPath, []byte("AWS_ACCESS_KEY_ID=test-access\nAWS_SECRET_ACCESS_KEY=test-secret\nAWS_SESSION_TOKEN=test-session\n"), 0o644))
	withExecMode(t, "dry-run", recordPath)

	taskIface, err := InitTask(tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: tmpDir,
		},
		Tofu: tasks.WorkflowConfig{}.Tofu,
		Tasks: tasks.TasksConfig{
			DeprovisionNemoclawVm: types.Config{
				Skip:               boolPtr(false),
				Provider:           "aws",
				CSPCredentialsFile: ".aws_credentials",
				Name:               "nemoclaw-spark",
				PublicKey:          "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB",
				AllowedCIDRs:       []string{"10.0.0.0/24"},
				InstanceType:       "g5.4xlarge",
				Tags: []tasktypes.KVP{
					{Key: "managed-by", Value: "dante"},
				},
			},
		},
	})
	assert.NilError(t, err)
	task := taskIface.(Task)
	task.clients.Tofu.BinaryPath = "tofu"
	task.clients.Tofu.IACDirectory = iacDir
	task.clients.Tofu.OutputDir = filepath.Join(tmpDir, "iac-out")

	assert.Equal(t, os.Getenv("AWS_ACCESS_KEY_ID"), "")
	_, err = task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, os.Getenv("AWS_ACCESS_KEY_ID"), "")
}

func TestLoadCSPCredentialsFallsBackToEnvironment(t *testing.T) {
	for _, key := range cspCredentialEnvKeys {
		t.Setenv(key, "")
	}
	t.Setenv("AWS_ACCESS_KEY_ID", "env-access")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "env-secret")
	t.Setenv("AWS_SESSION_TOKEN", "env-session")
	t.Setenv("AWS_CREDENTIAL_EXPIRATION", "2026-05-08T02:04:32+00:00")

	creds, err := loadCSPCredentials("", "")
	assert.NilError(t, err)
	assert.DeepEqual(t, creds, map[string]string{
		"AWS_ACCESS_KEY_ID":         "env-access",
		"AWS_SECRET_ACCESS_KEY":     "env-secret",
		"AWS_SESSION_TOKEN":         "env-session",
		"AWS_CREDENTIAL_EXPIRATION": "2026-05-08T02:04:32+00:00",
	})
}

func TestLoadCSPCredentialsPrefersConfiguredFile(t *testing.T) {
	tmpDir := t.TempDir()
	assert.NilError(t, os.WriteFile(filepath.Join(tmpDir, ".aws_credentials"), []byte("AWS_ACCESS_KEY_ID=file-access\nAWS_SECRET_ACCESS_KEY=file-secret\n"), 0o600))
	t.Setenv("AWS_ACCESS_KEY_ID", "env-access")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "env-secret")

	creds, err := loadCSPCredentials(tmpDir, ".aws_credentials")
	assert.NilError(t, err)
	assert.DeepEqual(t, creds, map[string]string{
		"AWS_ACCESS_KEY_ID":     "file-access",
		"AWS_SECRET_ACCESS_KEY": "file-secret",
	})
}

// TestTask_Run_UsesProvisionResultModuleAndStateFile ensures destroy follows prior provision output.
func TestTask_Run_UsesProvisionResultModuleAndStateFile(t *testing.T) {
	tmpDir := t.TempDir()
	recordPath := filepath.Join(tmpDir, "actions.jsonl")
	iacDir, err := filepath.Abs("../../../../../iac")
	assert.NilError(t, err)
	withExecMode(t, "dry-run", recordPath)

	taskIface, err := InitTask(tasks.WorkflowConfig{
		Tofu: tasks.WorkflowConfig{}.Tofu,
		Tasks: tasks.TasksConfig{
			DeprovisionNemoclawVm: types.Config{
				Skip:         boolPtr(false),
				Provider:     "aws",
				Name:         "nemoclaw-spark",
				PublicKey:    "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB",
				AllowedCIDRs: []string{"10.0.0.0/24"},
				InstanceType: "g5.4xlarge",
				Tags: []tasktypes.KVP{
					{Key: "managed-by", Value: "dante"},
				},
			},
		},
	})
	assert.NilError(t, err)
	task := taskIface.(Task)
	task.clients.Tofu.BinaryPath = "tofu"
	task.clients.Tofu.IACDirectory = iacDir
	task.clients.Tofu.OutputDir = filepath.Join(tmpDir, "iac-out")
	task.clients.Tofu.StateFile = filepath.Join(tmpDir, "fallback.tfstate")

	results, err := task.Run(tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_types.Result{
			IACModule: "one_shots/aws/nemoclaw-vm",
			StateFile: filepath.Join(tmpDir, "provision.tfstate"),
		},
	})
	assert.NilError(t, err)
	assert.Assert(t, results.DeprovisionNemoclawVm != nil)
	assert.Equal(t, results.DeprovisionNemoclawVm.IACModule, "one_shots/aws/nemoclaw-vm")
	assert.Equal(t, results.DeprovisionNemoclawVm.StateFile, filepath.Join(tmpDir, "provision.tfstate"))
}

// TestSharedNetworkResources documents which AWS network resources are detached from tofu state.
func TestSharedNetworkResources(t *testing.T) {
	resources := []string{
		"aws_instance.test",
		"aws_key_pair.test",
		"aws_security_group.nemoclaw",
		"aws_vpc.shared[0]",
		"aws_subnet.shared[0]",
		"aws_internet_gateway.shared[0]",
		"aws_default_route_table.shared[0]",
	}

	assert.DeepEqual(t, sharedNetworkResources(resources), []string{
		"aws_vpc.shared[0]",
		"aws_subnet.shared[0]",
		"aws_internet_gateway.shared[0]",
		"aws_default_route_table.shared[0]",
	})
}

func TestConsoleURL(t *testing.T) {
	tmpDir := t.TempDir()
	statePath := filepath.Join(tmpDir, "terraform.tfstate")
	state := `{
  "resources": [
    {
      "type": "aws_instance",
      "instances": [
        {
          "attributes": {
            "id": "i-08c1c053dd11fa90f"
          }
        }
      ]
    }
  ]
}`
	assert.NilError(t, os.WriteFile(statePath, []byte(state), 0o644))

	task := Task{
		clients: tasks.ClientConfig{
			AWS: tasks.WorkflowConfig{}.AWS,
		},
	}
	task.clients.AWS.Region = "us-west-2"

	url := task.consoleURL(tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_types.Result{
			StateFile: statePath,
		},
	})
	assert.Equal(t, url, "https://us-west-2.console.aws.amazon.com/ec2/home?region=us-west-2#InstanceDetails:instanceId=i-08c1c053dd11fa90f")
}

func TestBuildArgs_IncludesTags(t *testing.T) {
	task := Task{
		conf: types.Config{
			Name:         "nemoclaw-spark",
			PublicKey:    "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB",
			AllowedCIDRs: []string{"10.0.0.0/24"},
			InstanceType: "g5.4xlarge",
			Tags: []tasktypes.KVP{
				{Key: "managed-by", Value: "dante"},
				{Key: "service", Value: "nemoclaw"},
			},
		},
		clients: tasks.ClientConfig{
			AWS: tasks.WorkflowConfig{}.AWS,
		},
	}
	task.clients.AWS.Region = "us-west-2"

	args := task.buildArgs(task.conf.PublicKey)
	tags, ok := args["tags"].(map[string]string)
	assert.Assert(t, ok)
	assert.Assert(t, reflect.DeepEqual(tags, map[string]string{
		"managed-by": "dante",
		"service":    "nemoclaw",
	}))
}

func TestBuildArgs_OmitsAllowedCIDRsWhenUnset(t *testing.T) {
	task := Task{
		conf: types.Config{
			Name:         "nemoclaw-vm",
			PublicKey:    "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB",
			InstanceType: "g5.4xlarge",
		},
	}

	args := task.buildArgs(task.conf.PublicKey)
	_, exists := args["allowed_cidrs"]
	assert.Equal(t, exists, false)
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

func boolPtr(v bool) *bool {
	return &v
}
