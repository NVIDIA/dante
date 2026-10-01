// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	cryptossh "golang.org/x/crypto/ssh"
	"gotest.tools/v3/assert"
)

func TestConfigureResolvesConventionalPaths(t *testing.T) {
	root := t.TempDir()
	assert.NilError(t, os.MkdirAll(filepath.Join(root, "helm"), 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(root, "helm", "Chart.yaml"), []byte("apiVersion: v2\n"), 0o644))

	result, err := NewClient("").Configure(ConfigureRequest{SourcePath: root})
	assert.NilError(t, err)
	assert.Equal(t, result.Paths.Core, filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml"))
	assert.Equal(t, result.Paths.Flow, filepath.Join(root, "helm", "charts", "nico-flow", "values.yaml"))
}

func TestConfigureRejectsNonNicoCheckout(t *testing.T) {
	_, err := NewClient("").Configure(ConfigureRequest{SourcePath: t.TempDir()})
	assert.ErrorContains(t, err, "helm/Chart.yaml")
}

func TestBootstrapRESTDryRunUsesUnifiedAssets(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	root := t.TempDir()
	for _, path := range []string{
		"rest-api/scripts/gen-site-ca.sh",
		"rest-api/temporal-helm/temporal/Chart.yaml",
	} {
		full := filepath.Join(root, filepath.FromSlash(path))
		assert.NilError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		assert.NilError(t, os.WriteFile(full, []byte("test\n"), 0o644))
	}
	_, err := NewClient("").BootstrapREST(RESTBootstrapRequest{SourcePath: root, KeycloakEnabled: true})
	assert.NilError(t, err)
}

func TestTemporalWebServiceHelmOverridesDisableNodePort(t *testing.T) {
	assert.Equal(t, temporalWebServiceHelmOverrides(),
		"--set web.service.type=ClusterIP --set web.service.nodePort=null")
}

func TestFlowDependencySecretsMatchCurrentFlowOnlyChart(t *testing.T) {
	assert.DeepEqual(t, flowDependencySecrets(), []string{
		"flow.nico.nico-pg-cluster.credentials",
	})
}

func TestDeployRESTDryRunKeepsOriginalValuesPath(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	root := t.TempDir()
	chart := filepath.Join(root, "chart")
	assert.NilError(t, os.MkdirAll(chart, 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: nico-rest\nversion: 0.1.0\n"), 0o644))
	values := filepath.Join(root, "values.yaml")
	assert.NilError(t, os.WriteFile(values, []byte("global:\n  image:\n    tag: test\n"), 0o644))

	result, err := NewClient("").DeployREST(RESTRequest{ChartRequest: ChartRequest{
		Name: "nico-rest", ChartPath: chart, Namespace: "nico-rest", ValuesPath: values,
	}})
	assert.NilError(t, err)
	assert.Equal(t, result.ValuesPath, values)
}

func TestMergeChartValuesPrecedence(t *testing.T) {
	values := mergeChartValues(
		map[string]any{
			"global.image.repository": "build/repository",
			"global.image.tag":        "build-tag",
		},
		map[string]any{
			"global": map[string]any{
				"image": map[string]any{
					"repository": "values-file/repository",
					"tag":        "values-file-tag",
				},
			},
		},
		map[string]any{"global.image.tag": "inline-tag"},
	)
	global := values["global"].(map[string]any)
	image := global["image"].(map[string]any)
	assert.Equal(t, image["repository"], "values-file/repository")
	assert.Equal(t, image["tag"], "inline-tag")
}

func TestHelmValuesFilesPutBuildDefaultsBeforeExplicitValues(t *testing.T) {
	args := helmValuesFileArguments(true, "/site/values.yaml", true)
	assert.DeepEqual(t, args, []string{
		"--values", `"${dante_default_values_file}"`,
		"--values", "/site/values.yaml",
		"--values", `"${dante_values_file}"`,
	})
}

func TestConfigureDevelopmentAuthDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	err := NewRemoteClient(nil, "/tmp/kubeconfig").ConfigureDevelopmentAuth(DevelopmentAuthRequest{
		Organization: "test-org", ClientID: "ncx-service", AdminUser: "admin", AdminPassword: "admin",
	})
	assert.NilError(t, err)
}

func TestConfigureDevelopmentAuthRejectsUnsafeOrganization(t *testing.T) {
	err := NewRemoteClient(nil, "/tmp/kubeconfig").ConfigureDevelopmentAuth(DevelopmentAuthRequest{
		Organization: "../test-org", ClientID: "ncx-service", AdminUser: "admin", AdminPassword: "admin",
	})
	assert.ErrorContains(t, err, "organization")
}

func TestRestartRESTAPIDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	assert.NilError(t, NewRemoteClient(nil, "/tmp/kubeconfig").RestartRESTAPI())
}

func TestDeployFlowDryRunForcesAbsoluteServiceDNS(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	chart := filepath.Join(t.TempDir(), "chart")
	assert.NilError(t, os.MkdirAll(chart, 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: flow\nversion: 0.1.0\n"), 0o644))

	result, err := NewClient("").DeployFlow(FlowRequest{
		ChartRequest: ChartRequest{
			Name: "flow", ChartPath: chart, Namespace: "flow",
		},
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Release, "flow")
}

func TestResolveSiteUUIDDryRunIsStable(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	client := NewClient("")
	first, err := client.resolveSiteUUID("", "test-site", "ncx")
	assert.NilError(t, err)
	second, err := client.resolveSiteUUID("", "test-site", "ncx")
	assert.NilError(t, err)
	assert.Equal(t, first, second)
}

func TestFilteredEnvironmentRedactsDryRunSecrets(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	t.Setenv("REGISTRY_PULL_SECRET", "must-not-appear")
	environment := strings.Join(filteredEnvironment(true), "\n")
	assert.Assert(t, !strings.Contains(environment, "must-not-appear"))
	assert.Assert(t, strings.Contains(environment, "REGISTRY_PULL_SECRET=DRY_RUN_REDACTED"))
}

func TestDestroyReleaseRequiresConfirmation(t *testing.T) {
	_, err := NewRemoteClient(nil, "").DestroyRelease(DestroyReleaseRequest{
		Phase: "flow", Release: "flow", Namespace: "flow",
	})
	assert.ErrorContains(t, err, "confirm: true")
}

func TestDestroyReleaseDryRunSupportsNamespaceCleanup(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	result, err := NewRemoteClient(nil, "/tmp/kubeconfig").DestroyRelease(DestroyReleaseRequest{
		Phase: "flow", Release: "flow", Namespace: "flow",
		DeleteNamespace: true, Confirm: true,
	})
	assert.NilError(t, err)
	assert.Assert(t, result.Removed)
	assert.Assert(t, result.NamespaceRemoved)
}

func TestDestroyMachineATronRequiresConfirmation(t *testing.T) {
	_, err := NewRemoteClient(nil, "").DestroyMachineATron(DestroyMachineATronRequest{
		SourcePath: "/srv/nico",
	})
	assert.ErrorContains(t, err, "confirm: true")
	assert.ErrorContains(t, err, "simulation-only")
}

func TestDestroyMachineATronRequiresSourcePath(t *testing.T) {
	originalMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = originalMode })
	_, err := NewRemoteClient(nil, "").DestroyMachineATron(DestroyMachineATronRequest{Confirm: true})
	assert.ErrorContains(t, err, "source_path")
}

func TestDestroyMachineATronDryRunSupportsFullCleanup(t *testing.T) {
	originalMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = originalMode })
	result, err := NewRemoteClient(nil, "/tmp/kubeconfig").DestroyMachineATron(DestroyMachineATronRequest{
		SourcePath:      "/srv/nico",
		Namespace:       "nico-mat-test",
		DeleteNamespace: true,
		Confirm:         true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Release, "nico-machine-a-tron")
	assert.Equal(t, result.Namespace, "nico-mat-test")
	assert.Assert(t, result.Removed)
	assert.Assert(t, result.NamespaceRemoved)
}

func TestDestroyMachineATronRejectsNamespaceDeletionWithKeptState(t *testing.T) {
	originalMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = originalMode })

	for _, test := range []struct {
		name string
		keep func(*DestroyMachineATronRequest)
	}{
		{name: "database", keep: func(req *DestroyMachineATronRequest) { req.KeepDatabase = true }},
		{name: "NICo Core config", keep: func(req *DestroyMachineATronRequest) { req.KeepNicoCoreConfig = true }},
		{name: "Vault credential", keep: func(req *DestroyMachineATronRequest) { req.KeepVaultCredential = true }},
		{name: "DPF custom resources", keep: func(req *DestroyMachineATronRequest) { req.KeepDPFCustomResources = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := DestroyMachineATronRequest{
				SourcePath:      "/srv/nico",
				DeleteNamespace: true,
				Confirm:         true,
			}
			test.keep(&request)

			_, err := NewRemoteClient(nil, "/tmp/kubeconfig").DestroyMachineATron(request)
			assert.ErrorContains(t, err, "cannot delete")
			assert.ErrorContains(t, err, "retaining")
		})
	}
}

func TestDestroyMachineATronPublicClientPassesExactCleanupEnvironment(t *testing.T) {
	client, capture := newMachineATronCaptureSSHClient(t)
	type callResult struct {
		result DestroyPhaseResult
		err    error
	}
	completed := make(chan callResult, 1)
	go func() {
		result, err := NewRemoteClient(client, "/tmp/mat-kubeconfig").DestroyMachineATron(DestroyMachineATronRequest{
			SourcePath: "/srv/nico",
			Namespace:  "mat-custom",
			Confirm:    true,
		})
		completed <- callResult{result: result, err: err}
	}()

	var call callResult
	select {
	case call = <-completed:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out running the Machine-a-Tron public client")
	}
	assert.NilError(t, call.err)
	assert.Assert(t, call.result.Removed)

	var execution machineATronSSHExecution
	select {
	case execution = <-capture:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the Machine-a-Tron SSH execution")
	}
	assert.NilError(t, execution.err)

	names := []string{"DPF_NAMESPACE", "MAT_NAMESPACE", "NICO_SYSTEM_NS", "POSTGRES_NS", "VAULT_NS"}
	assert.Equal(t, bytes.Count(execution.stdin, []byte{0}), len(names),
		"public client passed an unexpected number of cleanup environment values")
	parts := bytes.SplitN(execution.stdin, []byte{0}, len(names)+1)
	assert.Equal(t, len(parts), len(names)+1, "SSH environment input did not contain five NUL-delimited values")
	environment := make(map[string]string, len(names))
	for index, name := range names {
		environment[name] = string(parts[index])
		assert.Assert(t, strings.Contains(execution.command, name),
			"SSH bootstrap command does not import %s: %s", name, execution.command)
	}
	assert.DeepEqual(t, environment, map[string]string{
		"DPF_NAMESPACE":  "dpf-operator-system",
		"MAT_NAMESPACE":  "mat-custom",
		"NICO_SYSTEM_NS": "nico-system",
		"POSTGRES_NS":    "postgres",
		"VAULT_NS":       "vault",
	})
	script := string(parts[len(names)])
	assert.Assert(t, strings.Contains(script, "export KUBECONFIG='/tmp/mat-kubeconfig'"),
		"public client did not apply its remote kubeconfig: %s", script)
}

func TestBuildDestroyMachineATronScriptIncludesCleanupContract(t *testing.T) {
	script := buildDestroyMachineATronScript(DestroyMachineATronRequest{
		DeleteNamespace:        true,
		WaitTimeoutSeconds:     421,
		KeepDatabase:           true,
		KeepNicoCoreConfig:     true,
		KeepVaultCredential:    true,
		KeepDPFCustomResources: true,
	}, "/srv/nico/helm-prereqs/cleanup-machine-a-tron.sh", "nico-mat-test")
	for _, expected := range []string{
		"--yes", "--keep-db", "--keep-nico-core-config", "--keep-vault-cred", "--keep-dpf-crs",
		"helm list --all --all-namespaces --filter '^nico-machine-a-tron$' --no-headers",
		"nico-machine-a-tron exists outside configured namespace",
		"dante\\.nvidia\\.com/machine-a-tron-cleanup", "--selector='dante.nvidia.com/machine-a-tron-cleanup=true'",
		"kubectl wait --for=delete \"namespace/${_mat_namespace}\"", "'421s'",
	} {
		assert.Assert(t, strings.Contains(script, expected), "cleanup script does not contain %q", expected)
	}
	assert.Assert(t, !strings.Contains(script, "--delete-namespace"),
		"upstream must not delete the namespace before DANTE verifies postconditions")

	verificationScript := buildDestroyMachineATronScript(DestroyMachineATronRequest{},
		"/srv/nico/helm-prereqs/cleanup-machine-a-tron.sh", "nico-mat-test")
	for _, expected := range []string{
		"_mat_force_cleanup_without_release=false",
		"0/0/0/0/0/1", "nico-machine-a-tron-certificate", "bmc_proxy|override_target_",
		`go-template='{{range .data}}{{.}}{{"\n"}}{{end}}'`,
		"dpudevices.provisioning.dpu.nvidia.com", "dpunodes.provisioning.dpu.nvidia.com",
		"dpus.provisioning.dpu.nvidia.com", "dpunodemaintenances.provisioning.dpu.nvidia.com",
		"vault token lookup", "_mat_vault_normalized_output", "command terminated with exit code [0-9][0-9]*",
		`[ "${_mat_vault_normalized_output}" = '{}' ]`, "per-MAC Machine-a-Tron credentials remain",
		"Machine-a-Tron cleanup postconditions verified",
	} {
		assert.Assert(t, strings.Contains(verificationScript, expected),
			"cleanup verification script does not contain %q", expected)
	}
	assert.Assert(t, !strings.Contains(verificationScript, "range .data[*]"),
		"cleanup verification must not range over ConfigMap data as an array")
}

type machineATronSSHExecution struct {
	command string
	stdin   []byte
	err     error
}

func newMachineATronCaptureSSHClient(t *testing.T, exitStatuses ...uint32) (*cryptossh.Client, <-chan machineATronSSHExecution) {
	t.Helper()
	var exitStatus uint32
	if len(exitStatuses) > 1 {
		t.Fatal("SSH fixture accepts at most one exit status")
	}
	if len(exitStatuses) == 1 {
		exitStatus = exitStatuses[0]
	}

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	assert.NilError(t, err)
	hostKey, err := cryptossh.NewSignerFromKey(privateKey)
	assert.NilError(t, err)
	serverConfig := &cryptossh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(hostKey)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	capture := make(chan machineATronSSHExecution, 1)
	go serveMachineATronSSHExecution(listener, serverConfig, capture, exitStatus)

	client, err := cryptossh.Dial("tcp", listener.Addr().String(), &cryptossh.ClientConfig{
		User:            "machine-a-tron-test",
		HostKeyCallback: cryptossh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	})
	assert.NilError(t, err)
	t.Cleanup(func() {
		_ = client.Close()
		_ = listener.Close()
	})
	return client, capture
}

func serveMachineATronSSHExecution(
	listener net.Listener,
	config *cryptossh.ServerConfig,
	capture chan<- machineATronSSHExecution,
	exitStatus uint32,
) {
	connection, err := listener.Accept()
	if err != nil {
		capture <- machineATronSSHExecution{err: fmt.Errorf("accept SSH connection: %w", err)}
		return
	}
	defer connection.Close()
	server, channels, requests, err := cryptossh.NewServerConn(connection, config)
	if err != nil {
		capture <- machineATronSSHExecution{err: fmt.Errorf("negotiate SSH connection: %w", err)}
		return
	}
	defer server.Close()
	go cryptossh.DiscardRequests(requests)

	newChannel, ok := <-channels
	if !ok {
		capture <- machineATronSSHExecution{err: fmt.Errorf("SSH client did not open a session channel")}
		return
	}
	if newChannel.ChannelType() != "session" {
		_ = newChannel.Reject(cryptossh.UnknownChannelType, "expected session channel")
		capture <- machineATronSSHExecution{err: fmt.Errorf("unexpected SSH channel %q", newChannel.ChannelType())}
		return
	}
	channel, channelRequests, err := newChannel.Accept()
	if err != nil {
		capture <- machineATronSSHExecution{err: fmt.Errorf("accept SSH session channel: %w", err)}
		return
	}
	defer channel.Close()

	for request := range channelRequests {
		if request.Type != "exec" {
			_ = request.Reply(false, nil)
			continue
		}
		var payload struct{ Command string }
		if err := cryptossh.Unmarshal(request.Payload, &payload); err != nil {
			_ = request.Reply(false, nil)
			capture <- machineATronSSHExecution{err: fmt.Errorf("decode SSH exec request: %w", err)}
			return
		}
		if err := request.Reply(true, nil); err != nil {
			capture <- machineATronSSHExecution{err: fmt.Errorf("accept SSH exec request: %w", err)}
			return
		}
		stdin, err := io.ReadAll(channel)
		capture <- machineATronSSHExecution{command: payload.Command, stdin: stdin, err: err}
		_, _ = channel.SendRequest("exit-status", false, cryptossh.Marshal(struct{ Status uint32 }{Status: exitStatus}))
		return
	}
	capture <- machineATronSSHExecution{err: fmt.Errorf("SSH session closed without an exec request")}
}

func TestDestroyPrerequisitesRequiresSourcePath(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	_, err := NewRemoteClient(nil, "").DestroyPrerequisites(DestroyPrerequisitesRequest{Confirm: true})
	assert.ErrorContains(t, err, "source_path")
}

func TestDestroyRESTDryRunSupportsMissingOptionalCRDs(t *testing.T) {
	originalMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = originalMode })

	result, err := NewRemoteClient(nil, "/tmp/kubeconfig").DestroyREST(DestroyRESTRequest{
		Confirm: true, SourcePath: "/srv/nico/infra-controller-dante-lab",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Removed, true)
	assert.Equal(t, result.NamespaceRemoved, true)
}
