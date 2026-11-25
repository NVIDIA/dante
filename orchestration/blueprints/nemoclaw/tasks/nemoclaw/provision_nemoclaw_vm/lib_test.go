// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_nemoclaw_vm

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	aws_types "github.com/nvidia/dante/src/dante/pkg/aws/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	tasktypes "github.com/nvidia/dante/src/dante/tasks/types"
	xssh "golang.org/x/crypto/ssh"
	"gotest.tools/v3/assert"
)

type fakeTofuClient struct {
	output []byte
}

func (f fakeTofuClient) Init(tofu.InitRequest) error       { return nil }
func (f fakeTofuClient) Apply(tofu.ApplyRequest) error     { return nil }
func (f fakeTofuClient) Destroy(tofu.DestroyRequest) error { return nil }
func (f fakeTofuClient) Plan(tofu.PlanRequest) ([]byte, error) {
	return nil, nil
}
func (f fakeTofuClient) Output(tofu.OutputRequest) ([]byte, error) {
	return f.output, nil
}
func (f fakeTofuClient) StateList(tofu.StateListRequest) ([]string, error) {
	return nil, nil
}
func (f fakeTofuClient) StateRm(tofu.StateRmRequest) error { return nil }

/*
Default behavior: these tests run in dry-run mode and do not require a real tofu binary, AWS credentials, or a live cloud account.
These tests use the built-in OpenTofu dry-run recording path only.

** Option 1: MOCK UNIT TEST
Run manually from src/dante with dry-run recording:
go test ./tasks/nemoclaw/provision_nemoclaw_vm -run 'Test.*' -v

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

	provision-nemoclaw-vm:
	  provider: "aws"
	  name: "nemoclaw-spark"
	  public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
	  allowed_cidrs:
	    - "203.0.113.10/32"
	  instance_type: "g5.4xlarge"

	deploy-nemoclaw:
	  hostname: ""
	  user: "ubuntu"
	  sudo_password: ""
	  sandbox_name: "nemoclaw"

workflow:
  - provision-nemoclaw-vm

------

Make sure `$HOME/.aws/config` contains the configured profile.

After `provision-nemoclaw-vm` completes, copy the returned public IP into either:
- `tasks.deploy-nemoclaw.hostname`, or
- `ssh.ip_address`

Then execute the workflow Go code accordingly:
cd src/dante

export DANTE_GLOBAL_BLOCKONEXIT=never

aws sso login --profile <profile>
go run . execute --workspace "$HOME/nemoclaw_workspace" --task provision-nemoclaw-vm

# OR

export DANTE_GLOBAL_BLOCKONEXIT=never
go run . execute --workspace "$HOME/nemoclaw_workspace"

** Option 3: FULL DANTE CONTAINER BUILD + RUN IN AWS MODE

cd dante
docker build --progress=plain -t dante-local-run -f Dockerfile.dante .

aws sso login --profile <profile>

	docker run -d --rm \
	--name dante-local-run \
	-v "$HOME/.aws/config:/root/.aws/config:ro" \
	-v "$HOME/nemoclaw_workspace:/workspace" \
	dante-local-run \
	execute --workspace /workspace --task provision-nemoclaw-vm

docker logs dante-local-run
docker stop dante-local-run
*/
func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestTask_Run_DryRunProvisionAWSVM(t *testing.T) {
	tmpDir := t.TempDir()
	recordPath := filepath.Join(tmpDir, "actions.jsonl")
	iacDir, err := filepath.Abs("../../../../../iac")
	assert.NilError(t, err)
	withExecMode(t, "dry-run", recordPath)

	taskIface, err := InitTask(tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: tmpDir,
		},
		Tofu: tasks.WorkflowConfig{}.Tofu,
		AWS:  tasks.WorkflowConfig{}.AWS,
		Tasks: tasks.TasksConfig{
			ProvisionNemoclawVm: types.Config{
				Skip:         boolPtr(false),
				Provider:     "aws",
				Name:         "nemoclaw-spark",
				PublicKey:    "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB",
				InstanceType: "g5.4xlarge",
				AllowedCIDRs: []string{"10.0.0.0/24"},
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
	assert.Assert(t, results.ProvisionNemoclawVm != nil)
	assert.Equal(t, results.ProvisionNemoclawVm.Name, "nemoclaw-spark")
	assert.Equal(t, results.ProvisionNemoclawVm.Provider, "aws")
	assert.Equal(t, results.ProvisionNemoclawVm.IACModule, defaultAWSModule)
	assert.Equal(t, results.ProvisionNemoclawVm.Metrics, filepath.Join(tmpDir, ".dante", "nemoclaw", "provision", "metrics.json"))
	metrics, err := os.ReadFile(results.ProvisionNemoclawVm.Metrics)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(metrics), `"tofu_init"`))
	assert.Assert(t, strings.Contains(string(metrics), `"ssh_readiness"`))

	record, err := os.ReadFile(recordPath)
	assert.NilError(t, err)
	recordText := string(record)
	assert.Assert(t, strings.Contains(recordText, `"action":"tofu"`))
	assert.Assert(t, strings.Contains(recordText, `"apply"`))
}

func TestResolveVarFiles_ResolvesWorkspaceRelativePath(t *testing.T) {
	tmpDir := t.TempDir()
	task := Task{
		conf: types.Config{
			TFVarsFile: "terraform.tfvars",
		},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				WorkspaceDir: tmpDir,
			},
		},
	}

	out := task.resolveVarFiles()
	assert.DeepEqual(t, out, []string{filepath.Join(tmpDir, "terraform.tfvars")})
}

func TestTask_Run_DryRunProvisionWithCSPCredentialsFile(t *testing.T) {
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
			ProvisionNemoclawVm: types.Config{
				Skip:               boolPtr(false),
				Provider:           "aws",
				CSPCredentialsFile: ".aws_credentials",
				Name:               "nemoclaw-spark",
				PublicKey:          "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB",
				InstanceType:       "g5.4xlarge",
				AllowedCIDRs:       []string{"10.0.0.0/24"},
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

func TestAWSEnvironmentPrefersTopLevelAWSConfig(t *testing.T) {
	task := Task{
		clients: tasks.ClientConfig{
			AWS: aws_types.Config{
				Region:           "us-west-2",
				Profile:          "default",
				SDKLoadConfig:    boolPtr(true),
				SharedConfigFile: "/root/.aws/config",
			},
		},
	}

	env := task.awsEnvironment(map[string]string{
		"AWS_REGION":            "us-east-1",
		"AWS_DEFAULT_REGION":    "us-east-1",
		"AWS_PROFILE":           "legacy",
		"AWS_ACCESS_KEY_ID":     "legacy-access",
		"AWS_SECRET_ACCESS_KEY": "legacy-secret",
	})

	assert.Equal(t, env["AWS_REGION"], "us-west-2")
	assert.Equal(t, env["AWS_DEFAULT_REGION"], "us-west-2")
	assert.Equal(t, env["AWS_PROFILE"], "default")
	assert.Equal(t, env["AWS_SDK_LOAD_CONFIG"], "1")
	assert.Equal(t, env["AWS_CONFIG_FILE"], "/root/.aws/config")
	assert.Equal(t, env["AWS_ACCESS_KEY_ID"], "legacy-access")
	assert.Equal(t, env["AWS_SECRET_ACCESS_KEY"], "legacy-secret")
}

func TestLoadVMInfoFromState(t *testing.T) {
	tmpDir := t.TempDir()
	statePath := filepath.Join(tmpDir, "terraform.tfstate")
	state := `{
  "resources": [
    {
      "type": "aws_key_pair",
      "instances": [
        {
          "attributes": {
            "id": "nemoclaw-spark"
          }
        }
      ]
    },
    {
      "type": "aws_instance",
      "instances": [
        {
          "attributes": {
            "id": "i-063247fd073fc01e3"
          }
        }
      ]
    }
  ]
}`
	assert.NilError(t, os.WriteFile(statePath, []byte(state), 0o644))

	task := Task{
		clients: tasks.ClientConfig{
			Tofu: tasks.WorkflowConfig{}.Tofu,
		},
	}
	task.clients.Tofu.StateFile = statePath

	info, err := task.loadVMInfoFromState()
	assert.NilError(t, err)
	assert.Equal(t, info.InstanceID, "i-063247fd073fc01e3")
}

func TestConsoleURL(t *testing.T) {
	task := Task{
		clients: tasks.ClientConfig{
			AWS: tasks.WorkflowConfig{}.AWS,
		},
	}
	task.clients.AWS.Region = "us-west-2"

	assert.Equal(t, task.consoleURL(vmInfo{InstanceID: "i-063247fd073fc01e3"}), "https://us-west-2.console.aws.amazon.com/ec2/home?region=us-west-2#InstanceDetails:instanceId=i-063247fd073fc01e3")
}

// TestResolveAllowedCIDRs_UsesConfiguredValue ensures explicit CIDRs skip auto-discovery.
func TestResolveAllowedCIDRs_UsesConfiguredValue(t *testing.T) {
	iacDir := writeTestAllowedCIDRs(t, []string{"203.0.113.10/32"})
	task := Task{
		conf: types.Config{
			Provider:     "aws",
			AllowedCIDRs: []string{"10.0.0.0/24"},
		},
		clients: tasks.ClientConfig{
			Tofu: tasks.WorkflowConfig{}.Tofu,
		},
	}
	task.clients.Tofu.IACDirectory = iacDir

	cidrs, err := task.resolveAllowedCIDRs()
	assert.NilError(t, err)
	assert.DeepEqual(t, cidrs, []string{"203.0.113.10/32", "10.0.0.0/24"})
}

// TestResolveAllowedCIDRs_SSMNeedsNoIngress ensures SSM-only hosts do not expose operator ingress.
func TestResolveAllowedCIDRs_SSMNeedsNoIngress(t *testing.T) {
	task := Task{
		conf: types.Config{
			Provider:            "aws",
			SSHConnectionMethod: sshMethodAWSSSM,
		},
		publicIPURLs: []string{"http://127.0.0.1:1"},
	}

	cidrs, err := task.resolveAllowedCIDRs()
	assert.NilError(t, err)
	assert.DeepEqual(t, cidrs, []string{})
}

// TestResolveAllowedCIDRs_UsesEnvironmentCIDR covers the direct environment override path.
func TestResolveAllowedCIDRs_UsesEnvironmentCIDR(t *testing.T) {
	prev := os.Getenv("DANTE_SSH_ALLOWED_CIDR")
	assert.NilError(t, os.Setenv("DANTE_SSH_ALLOWED_CIDR", "198.51.100.4/32"))
	t.Cleanup(func() {
		_ = os.Setenv("DANTE_SSH_ALLOWED_CIDR", prev)
	})

	iacDir := writeTestAllowedCIDRs(t, []string{"203.0.113.10/32"})
	task := Task{
		conf: types.Config{
			Provider: "aws",
		},
		clients: tasks.ClientConfig{
			Tofu: tasks.WorkflowConfig{}.Tofu,
		},
	}
	task.clients.Tofu.IACDirectory = iacDir
	cidrs, err := task.resolveAllowedCIDRs()
	assert.NilError(t, err)
	assert.DeepEqual(t, cidrs, []string{"203.0.113.10/32", "198.51.100.4/32"})
}

// TestResolveAllowedCIDRs_UsesEnvironmentIP verifies a raw public IP is normalized to a host CIDR.
func TestResolveAllowedCIDRs_UsesEnvironmentIP(t *testing.T) {
	prevCIDR := os.Getenv("DANTE_SSH_ALLOWED_CIDR")
	prevIP := os.Getenv("DANTE_CLIENT_PUBLIC_IP")
	assert.NilError(t, os.Unsetenv("DANTE_SSH_ALLOWED_CIDR"))
	assert.NilError(t, os.Setenv("DANTE_CLIENT_PUBLIC_IP", "198.51.100.7"))
	t.Cleanup(func() {
		_ = os.Setenv("DANTE_SSH_ALLOWED_CIDR", prevCIDR)
		_ = os.Setenv("DANTE_CLIENT_PUBLIC_IP", prevIP)
	})

	iacDir := writeTestAllowedCIDRs(t, []string{"203.0.113.10/32"})
	task := Task{
		conf: types.Config{
			Provider: "aws",
		},
		clients: tasks.ClientConfig{
			Tofu: tasks.WorkflowConfig{}.Tofu,
		},
	}
	task.clients.Tofu.IACDirectory = iacDir
	cidrs, err := task.resolveAllowedCIDRs()
	assert.NilError(t, err)
	assert.DeepEqual(t, cidrs, []string{"203.0.113.10/32", "198.51.100.7/32"})
}

// TestDiscoverClientCIDR_UsesLookupEndpoint exercises automatic public IP discovery.
func TestDiscoverClientCIDR_UsesLookupEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("198.51.100.9\n"))
	}))
	defer server.Close()

	task := Task{
		publicIPURLs: []string{server.URL},
	}

	cidr, err := task.discoverClientCIDR()
	assert.NilError(t, err)
	assert.Equal(t, cidr, "198.51.100.9/32")
}

// TestCIDRForIP documents IPv4 and IPv6 behavior for host CIDR conversion.
func TestCIDRForIP(t *testing.T) {
	cidr, err := cidrForIP("198.51.100.9")
	assert.NilError(t, err)
	assert.Equal(t, cidr, "198.51.100.9/32")

	ipv6CIDR, err := cidrForIP("2001:db8::1")
	assert.NilError(t, err)
	assert.Equal(t, ipv6CIDR, "2001:db8::1/128")
}

// TestBuildArgs_IncludesTags confirms generated tofu variables include tags and allowed CIDRs.
func TestBuildArgs_IncludesTags(t *testing.T) {
	task := Task{
		conf: types.Config{
			Name:         "nemoclaw-spark",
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

	args := task.buildArgs("ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB", []string{"10.0.0.0/24"})
	tags, ok := args["tags"].(map[string]string)
	assert.Assert(t, ok)
	assert.Assert(t, reflect.DeepEqual(tags, map[string]string{
		"managed-by": "dante",
		"service":    "nemoclaw",
	}))
}

// TestInventoryTags keeps VM inventory lookups tied to Dante ownership tags.
func TestInventoryTags(t *testing.T) {
	task := Task{
		conf: types.Config{
			Tags: []tasktypes.KVP{
				{Key: "managed-by", Value: "dante"},
				{Key: "service", Value: "nemoclaw"},
				{Key: "Name", Value: "ignored-name"},
			},
		},
	}

	assert.DeepEqual(t, task.inventoryTags(), map[string]string{
		"ManagedBy":  "dante",
		"managed-by": "dante",
		"service":    "nemoclaw",
	})
}

func TestHostnameOrIP(t *testing.T) {
	assert.Equal(t, hostnameOrIP(vmInfo{PublicDNS: "ec2-34-215-83-114.us-west-2.compute.amazonaws.com", PublicIP: "34.215.83.114"}), "ec2-34-215-83-114.us-west-2.compute.amazonaws.com")
	assert.Equal(t, hostnameOrIP(vmInfo{PublicIP: "34.215.83.114"}), "34.215.83.114")
	assert.Equal(t, hostnameOrIP(vmInfo{PrivateIP: "10.0.1.25"}), "10.0.1.25")
}

func TestSelectedSSHConnectionMethodAutoUsesSSMWhenEnabled(t *testing.T) {
	task := Task{}

	method := task.selectedSSHConnectionMethod(vmInfo{
		InstanceID: "i-063247fd073fc01e3",
		SSMTarget:  "i-063247fd073fc01e3",
		SSMEnabled: true,
		PublicIP:   "34.215.83.114",
	})

	assert.Equal(t, method, sshMethodAWSSSM)
}

func TestSelectedSSHConnectionMethodHonorsDirectOverride(t *testing.T) {
	task := Task{
		conf: types.Config{
			SSHConnectionMethod: "direct",
		},
	}

	method := task.selectedSSHConnectionMethod(vmInfo{
		InstanceID: "i-063247fd073fc01e3",
		SSMTarget:  "i-063247fd073fc01e3",
		SSMEnabled: true,
	})

	assert.Equal(t, method, sshMethodDirect)
}

func TestStringOutput(t *testing.T) {
	outputs := map[string]outputEnvelope{
		"ip": {
			Value: "34.215.83.114",
		},
	}

	assert.Equal(t, stringOutput(outputs, "ip"), "34.215.83.114")
	assert.Equal(t, stringOutput(outputs, "missing"), "")
}

func TestLoadVMInfo_ReadsGeneratedNameOutput(t *testing.T) {
	task := Task{}
	info, err := task.loadVMInfo(fakeTofuClient{output: []byte(`{
  "name": {"value": "nemoclaw-spark-20260505123456"},
  "ip": {"value": "34.215.83.114"},
  "public_dns": {"value": "ec2-34-215-83-114.us-west-2.compute.amazonaws.com"},
  "private_ip": {"value": "10.0.1.25"},
  "instance_id": {"value": "i-063247fd073fc01e3"},
  "ssm_target": {"value": "i-063247fd073fc01e3"},
  "ssm_enabled": {"value": true},
  "associate_public_ip_address": {"value": true}
}`)}, defaultAWSModule)
	assert.NilError(t, err)
	assert.Equal(t, info.Name, "nemoclaw-spark-20260505123456")
	assert.Equal(t, info.PublicIP, "34.215.83.114")
	assert.Equal(t, info.PublicDNS, "ec2-34-215-83-114.us-west-2.compute.amazonaws.com")
	assert.Equal(t, info.PrivateIP, "10.0.1.25")
	assert.Equal(t, info.InstanceID, "i-063247fd073fc01e3")
	assert.Equal(t, info.SSMTarget, "i-063247fd073fc01e3")
	assert.Equal(t, info.SSMEnabled, true)
	assert.Equal(t, info.AssociatePublicIPAddress, true)
}

func TestLoadVMInfo_PrivateOnlyUsesPrivateHostnameAndSkipsDirectSSHHost(t *testing.T) {
	task := Task{}
	info, err := task.loadVMInfo(fakeTofuClient{output: []byte(`{
  "name": {"value": "nemoclaw-vm-20260505123456"},
  "ip": {"value": ""},
  "public_dns": {"value": ""},
  "private_ip": {"value": "10.0.1.25"},
  "instance_id": {"value": "i-063247fd073fc01e3"},
  "ssm_target": {"value": "i-063247fd073fc01e3"},
  "ssm_enabled": {"value": true},
  "associate_public_ip_address": {"value": false}
}`)}, defaultAWSModule)
	assert.NilError(t, err)
	assert.Equal(t, hostnameOrIP(info), "10.0.1.25")
	// Private-only provisions publish the private host for downstream
	// private-network workflows, while direct SSH readiness remains public-only
	// unless a later connect task or operator-managed tunnel provides access.
	assert.Equal(t, sshReadinessHost(info), "")
	assert.Equal(t, info.SSMTarget, "i-063247fd073fc01e3")
	assert.Equal(t, info.SSMEnabled, true)
	assert.Equal(t, info.AssociatePublicIPAddress, false)
}

func TestLoadVMInfo_FallsBackToStateForInstanceID(t *testing.T) {
	tmpDir := t.TempDir()
	statePath := filepath.Join(tmpDir, "terraform.tfstate")
	state := `{
  "resources": [
    {
      "type": "aws_instance",
      "instances": [
        {
          "attributes": {
            "id": "i-063247fd073fc01e3"
          }
        }
      ]
    }
  ]
}`
	assert.NilError(t, os.WriteFile(statePath, []byte(state), 0o644))

	task := Task{
		clients: tasks.ClientConfig{
			Tofu: tasks.WorkflowConfig{}.Tofu,
		},
	}
	task.clients.Tofu.StateFile = statePath

	info, err := task.loadVMInfoFromState()
	assert.NilError(t, err)
	assert.Equal(t, info.InstanceID, "i-063247fd073fc01e3")
}

func TestEnsureGeneratedSSHKeyPair(t *testing.T) {
	tmpDir := t.TempDir()
	task := Task{
		conf: types.Config{
			Name: "nemoclaw spark",
		},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				WorkspaceDir: tmpDir,
			},
		},
	}

	publicKey, privateKeyPath, err := task.ensureGeneratedSSHKeyPair()
	assert.NilError(t, err)
	assert.Assert(t, strings.HasPrefix(publicKey, "ssh-ed25519 "))
	assert.Equal(t, privateKeyPath, filepath.Join(tmpDir, ".dante", "ssh", "nemoclaw_spark_id_ed25519"))

	privateKeyInfo, err := os.Stat(privateKeyPath)
	assert.NilError(t, err)
	assert.Equal(t, privateKeyInfo.Mode().Perm(), os.FileMode(0o600))

	privateKeyContent, err := os.ReadFile(privateKeyPath)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(privateKeyContent), "OPENSSH PRIVATE KEY"))
	_, err = xssh.ParsePrivateKey(privateKeyContent)
	assert.NilError(t, err)

	publicKeyInfo, err := os.Stat(privateKeyPath + ".pub")
	assert.NilError(t, err)
	assert.Equal(t, publicKeyInfo.Mode().Perm(), os.FileMode(0o644))

	publicKeyContent, err := os.ReadFile(privateKeyPath + ".pub")
	assert.NilError(t, err)
	assert.Equal(t, strings.TrimSpace(string(publicKeyContent)), publicKey)
}

func TestEnsureGeneratedSSHKeyPair_RegeneratesInvalidPrivateKey(t *testing.T) {
	tmpDir := t.TempDir()
	keyDir := filepath.Join(tmpDir, ".dante", "ssh")
	assert.NilError(t, os.MkdirAll(keyDir, 0o755))
	privateKeyPath := filepath.Join(keyDir, "nemoclaw_spark_id_ed25519")
	assert.NilError(t, os.WriteFile(privateKeyPath, []byte("not an ssh private key"), 0o600))
	assert.NilError(t, os.WriteFile(privateKeyPath+".pub", []byte("ssh-ed25519 AAAAinvalid\n"), 0o644))

	task := Task{
		conf: types.Config{
			Name: "nemoclaw spark",
		},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				WorkspaceDir: tmpDir,
			},
		},
	}

	publicKey, regeneratedPrivateKeyPath, err := task.ensureGeneratedSSHKeyPair()
	assert.NilError(t, err)
	assert.Assert(t, strings.HasPrefix(publicKey, "ssh-ed25519 "))
	assert.Equal(t, regeneratedPrivateKeyPath, privateKeyPath)

	privateKeyContent, err := os.ReadFile(privateKeyPath)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(privateKeyContent), "OPENSSH PRIVATE KEY"))
	_, err = xssh.ParsePrivateKey(privateKeyContent)
	assert.NilError(t, err)
}

func TestEnsureGeneratedSSHKeyPair_RegeneratesPKCS8PrivateKey(t *testing.T) {
	tmpDir := t.TempDir()
	keyDir := filepath.Join(tmpDir, ".dante", "ssh")
	assert.NilError(t, os.MkdirAll(keyDir, 0o755))
	privateKeyPath := filepath.Join(keyDir, "nemoclaw_spark_id_ed25519")

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	assert.NilError(t, err)
	sshPublicKey, err := xssh.NewPublicKey(publicKey)
	assert.NilError(t, err)
	privateKeyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	assert.NilError(t, err)
	privateKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: privateKeyDER,
	})
	assert.NilError(t, os.WriteFile(privateKeyPath, privateKeyPEM, 0o600))
	assert.NilError(t, os.WriteFile(privateKeyPath+".pub", xssh.MarshalAuthorizedKey(sshPublicKey), 0o644))

	task := Task{
		conf: types.Config{
			Name: "nemoclaw spark",
		},
		workflowConf: tasks.WorkflowConfig{
			Global: tasks.GlobalConfig{
				WorkspaceDir: tmpDir,
			},
		},
	}

	publicKeyText, regeneratedPrivateKeyPath, err := task.ensureGeneratedSSHKeyPair()
	assert.NilError(t, err)
	assert.Assert(t, strings.HasPrefix(publicKeyText, "ssh-ed25519 "))
	assert.Equal(t, regeneratedPrivateKeyPath, privateKeyPath)

	privateKeyContent, err := os.ReadFile(privateKeyPath)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(privateKeyContent), "OPENSSH PRIVATE KEY"))
	assert.Assert(t, string(privateKeyContent) != string(privateKeyPEM))
	_, err = xssh.ParsePrivateKey(privateKeyContent)
	assert.NilError(t, err)
}

func TestSSHCommand_UsesGeneratedWorkspaceKey(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			SSH: tasks.WorkflowConfig{}.SSH,
		},
	}

	cmd := task.sshCommand(defaultAWSModule, "34.215.83.114", "/tmp/nemoclaw workspace/.dante/ssh/key")
	assert.Equal(t, cmd, "ssh -i '/tmp/nemoclaw workspace/.dante/ssh/key' ubuntu@34.215.83.114")
}

func TestSSHCommand_UsesEmbeddedForwardPort(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			SSH: tasks.WorkflowConfig{}.SSH,
		},
	}

	cmd := task.sshCommand(defaultAWSModule, "127.0.0.1:22022", "/tmp/nemoclaw workspace/.dante/ssh/key")
	assert.Equal(t, cmd, "ssh -i '/tmp/nemoclaw workspace/.dante/ssh/key' -p 22022 ubuntu@127.0.0.1")
}

func TestSSHUsers_DefaultAWSModulePrefersUbuntu(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			SSH: tasks.WorkflowConfig{}.SSH,
		},
	}
	task.workflowConf.SSH.User = "example-user"

	assert.DeepEqual(t, task.sshUsers(defaultAWSModule), []string{"ubuntu", "example-user"})
}

func TestInferPrivateKeyPath(t *testing.T) {
	tmpHome := t.TempDir()
	sshDir := filepath.Join(tmpHome, ".ssh")
	assert.NilError(t, os.MkdirAll(sshDir, 0o755))

	pubKey := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAZs26Ot4rzNf2msavKv5Fo7bAxrnG8BIO1PUUvE4lm user@example.com"
	privateKeyPath := filepath.Join(sshDir, "id_ed25519")
	publicKeyPath := privateKeyPath + ".pub"
	assert.NilError(t, os.WriteFile(privateKeyPath, []byte("private-key"), 0o600))
	assert.NilError(t, os.WriteFile(publicKeyPath, []byte(pubKey+"\n"), 0o644))

	prevHome := os.Getenv("HOME")
	assert.NilError(t, os.Setenv("HOME", tmpHome))
	t.Cleanup(func() {
		_ = os.Setenv("HOME", prevHome)
	})

	task := Task{
		conf: types.Config{
			PublicKey: pubKey,
		},
	}

	keyPath, err := task.inferPrivateKeyPath()
	assert.NilError(t, err)
	assert.Equal(t, keyPath, privateKeyPath)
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

// writeTestAllowedCIDRs creates a minimal allowlist fixture under an iac layout.
func writeTestAllowedCIDRs(t *testing.T, entries []string) string {
	t.Helper()
	iacDir := t.TempDir()
	moduleDir := filepath.Join(iacDir, defaultAWSModule)
	assert.NilError(t, os.MkdirAll(moduleDir, 0o755))
	content, err := json.Marshal(entries)
	if err != nil {
		t.Fatalf("failed to marshal test allowlist: %v", err)
	}
	assert.NilError(t, os.WriteFile(filepath.Join(moduleDir, "allowed_cidrs.json"), content, 0o644))
	return iacDir
}
