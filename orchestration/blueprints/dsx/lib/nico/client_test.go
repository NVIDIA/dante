// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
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
	assert.Equal(t, result.Paths.Flow, filepath.Join(root, "helm", "nico-flow", "values.yaml"))
}

func TestConfigureRejectsNonNicoCheckout(t *testing.T) {
	_, err := NewClient("").Configure(ConfigureRequest{SourcePath: t.TempDir()})
	assert.ErrorContains(t, err, "helm/Chart.yaml")
}

func TestConfigureStandaloneFlowRetainsRequiredFileChecks(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"helm/Chart.yaml", "helm-prereqs/values.yaml", "helm-prereqs/values/nico-core.yaml", "helm-prereqs/values/nico-rest.yaml", "helm/nico-flow/values.yaml", "helm-prereqs/values/nico-site-agent.yaml", "helm-prereqs/values/metallb-config.yaml"} {
		file := filepath.Join(root, name)
		assert.NilError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		assert.NilError(t, os.WriteFile(file, []byte("test: true\n"), 0o644))
	}
	// The public source's standalone chart must work with all checks enabled.
	for _, flow := range []string{"helm/nico-flow/values.yaml", filepath.Join(root, "helm/nico-flow/values.yaml")} {
		result, err := NewClient("").Configure(ConfigureRequest{SourcePath: root, FlowValuesPath: flow, RequireAll: true})
		assert.NilError(t, err)
		assert.Equal(t, result.Paths.Flow, filepath.Join(root, "helm/nico-flow/values.yaml"))
	}
	assert.NilError(t, os.Remove(filepath.Join(root, "helm/nico-flow/values.yaml")))
	legacy := filepath.Join(root, "helm/charts/nico-flow/values.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(legacy), 0o755))
	assert.NilError(t, os.WriteFile(legacy, []byte("test: true\n"), 0o644))
	_, err := NewClient("").Configure(ConfigureRequest{SourcePath: root, FlowValuesPath: "helm/nico-flow/values.yaml", RequireAll: true})
	assert.ErrorContains(t, err, "flow configuration not found")
	result, err := NewClient("").Configure(ConfigureRequest{SourcePath: root, RequireAll: true})
	assert.NilError(t, err)
	assert.Equal(t, result.Paths.Flow, legacy)
}

func TestConfigureRemoteChecksSelectedStandaloneFlow(t *testing.T) {
	client, capture := newCaptureSSHClient(t)
	result, err := NewRemoteClient(client, "").Configure(ConfigureRequest{SourcePath: "/srv/nico", FlowValuesPath: "helm/nico-flow/values.yaml", RequireAll: true})
	assert.NilError(t, err)
	assert.Equal(t, result.Paths.Flow, "/srv/nico/helm/nico-flow/values.yaml")
	execution := <-capture
	assert.NilError(t, execution.err)
	// The remote check must validate the selected path, never the absent legacy path.
	assert.Assert(t, strings.Contains(string(execution.stdin), "[ -f '/srv/nico/helm/nico-flow/values.yaml' ]"))
	assert.Assert(t, !strings.Contains(string(execution.stdin), "helm/charts/nico-flow"))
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

func TestRESTAPIAuthReloadHonorsReleaseReadinessDeadline(t *testing.T) {
	for _, timeout := range []int{0, 1800} {
		t.Run(fmt.Sprint(timeout), func(t *testing.T) {
			client, capture := newCaptureSSHClient(t)
			assert.NilError(t, NewRemoteClient(client, "").RestartRESTAPIWithTimeout(timeout))
			execution := <-capture
			assert.NilError(t, execution.err)
			deadline := timeout
			if deadline == 0 {
				deadline = 600
			}
			assert.Assert(t, strings.Contains(string(execution.stdin), fmt.Sprintf("--timeout=%ds", deadline)))
			assert.Assert(t, strings.Contains(string(execution.stdin), "rollout status deployment/nico-rest-api"))
		})
	}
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

func TestPrepareSiteAgentUsesAuthenticatedProvider(t *testing.T) {
	const providerID = "ce02e45f-f2bf-4939-a5b5-4fac6cb3f538"
	client, capture := newCaptureSSHClient(t)
	_, err := NewRemoteClient(client, "").PrepareSiteAgent(SiteAgentPreparationRequest{
		SiteUUID: "d8807f03-a241-4db1-a5fc-0fe3b4b7ce3f", SiteName: "lab", Organization: "test-org", ProviderID: providerID,
	})
	assert.NilError(t, err)
	execution := <-capture
	assert.NilError(t, execution.err)
	script := string(execution.stdin)
	assert.Assert(t, strings.Contains(script, "SELECT id FROM infrastructure_provider WHERE org='test-org' AND deleted IS NULL AND id='"+providerID+"'"))
	assert.Assert(t, !strings.Contains(script, "INSERT INTO infrastructure_provider"))
	assert.Assert(t, !strings.Contains(script, "name='default'"))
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

type capturedSSHExecution struct {
	command string
	stdin   []byte
	err     error
}

func newCaptureSSHClient(t *testing.T, exitStatuses ...uint32) (*cryptossh.Client, <-chan capturedSSHExecution) {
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
	capture := make(chan capturedSSHExecution, 1)
	go serveCapturedSSHExecution(listener, serverConfig, capture, exitStatus)

	client, err := cryptossh.Dial("tcp", listener.Addr().String(), &cryptossh.ClientConfig{
		User:            "nico-client-test",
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

func serveCapturedSSHExecution(
	listener net.Listener,
	config *cryptossh.ServerConfig,
	capture chan<- capturedSSHExecution,
	exitStatus uint32,
) {
	connection, err := listener.Accept()
	if err != nil {
		capture <- capturedSSHExecution{err: fmt.Errorf("accept SSH connection: %w", err)}
		return
	}
	defer connection.Close()
	server, channels, requests, err := cryptossh.NewServerConn(connection, config)
	if err != nil {
		capture <- capturedSSHExecution{err: fmt.Errorf("negotiate SSH connection: %w", err)}
		return
	}
	defer server.Close()
	go cryptossh.DiscardRequests(requests)

	newChannel, ok := <-channels
	if !ok {
		capture <- capturedSSHExecution{err: fmt.Errorf("SSH client did not open a session channel")}
		return
	}
	if newChannel.ChannelType() != "session" {
		_ = newChannel.Reject(cryptossh.UnknownChannelType, "expected session channel")
		capture <- capturedSSHExecution{err: fmt.Errorf("unexpected SSH channel %q", newChannel.ChannelType())}
		return
	}
	channel, channelRequests, err := newChannel.Accept()
	if err != nil {
		capture <- capturedSSHExecution{err: fmt.Errorf("accept SSH session channel: %w", err)}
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
			capture <- capturedSSHExecution{err: fmt.Errorf("decode SSH exec request: %w", err)}
			return
		}
		if err := request.Reply(true, nil); err != nil {
			capture <- capturedSSHExecution{err: fmt.Errorf("accept SSH exec request: %w", err)}
			return
		}
		stdin, err := io.ReadAll(channel)
		capture <- capturedSSHExecution{command: payload.Command, stdin: stdin, err: err}
		_, _ = channel.SendRequest("exit-status", false, cryptossh.Marshal(struct{ Status uint32 }{Status: exitStatus}))
		return
	}
	capture <- capturedSSHExecution{err: fmt.Errorf("SSH session closed without an exec request")}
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
