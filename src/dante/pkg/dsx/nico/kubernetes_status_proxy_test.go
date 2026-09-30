// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"os/exec"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestKubernetesStatusProxyDryRun(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = "" })
	proxy := NewRemoteClient(nil, "").KubernetesStatusProxy(KubernetesStatusProxyRequest{})
	assert.NilError(t, proxy.StartProxy())
	assert.NilError(t, proxy.StopProxy())
}

func TestKubernetesStatusProxyRejectsInvalidPort(t *testing.T) {
	proxy := NewRemoteClient(nil, "").KubernetesStatusProxy(KubernetesStatusProxyRequest{Port: 70000})
	assert.ErrorContains(t, proxy.StartProxy(), "port")
	assert.ErrorContains(t, proxy.StopProxy(), "port")
}

func TestKubernetesStatusProxyScriptsUseOwnedPortSpecificState(t *testing.T) {
	startScript := kubernetesStatusProxyStartScript(18002)
	stopScript := kubernetesStatusProxyStopScript(18002)

	for _, script := range []string{startScript, stopScript} {
		assert.Assert(t, strings.Contains(script, "nico-kubernetes-status-proxy-${port}.state"))
		assert.Assert(t, strings.Contains(script, "process_start"))
		assert.Assert(t, strings.Contains(script, "process_uid"))
		assert.Assert(t, strings.Contains(script, "DANTE_NICO_PROXY_ID=${owned_nonce}"))
		assert.Assert(t, strings.Contains(script, `*"kubectl"*"proxy"*"--port=${port}"*`))
	}
	assert.Assert(t, strings.Contains(startScript, "port=18002"))
	assert.Assert(t, strings.Contains(startScript, `if [ "${stopped_owned_proxy}" = true ]`))
	assert.Assert(t, strings.Contains(startScript, "occupied by an unowned process"))
	assert.Assert(t, !strings.Contains(startScript, "for proc_dir in /proc/[0-9]*"))
}

func TestKubernetesStatusProxyScriptsHaveValidBashSyntax(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable on this controller")
	}
	for name, script := range map[string]string{
		"start": kubernetesStatusProxyStartScript(18002),
		"stop":  kubernetesStatusProxyStopScript(18002),
	} {
		cmd := exec.Command(bash, "-n")
		cmd.Stdin = strings.NewReader(script)
		output, err := cmd.CombinedOutput()
		assert.NilError(t, err, "%s script: %s", name, output)
	}
}

func TestKubernetesStatusProxyReadinessWaitsForOwnedWrapper(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable on this controller")
	}
	script := kubernetesStatusProxyStartScript(18002)
	start := strings.Index(script, "ready=false\n")
	end := strings.Index(script[start:], "trap - EXIT HUP INT TERM") + start
	readiness := script[start:end]
	for _, test := range []struct {
		name        string
		owned       string
		alive       string
		health      string
		wantSuccess bool
	}{
		{"wrapper-transition", `checks=$((checks + 1)); [ "$checks" -gt 1 ]`, "return 0", `calls=$((calls + 1)); [ "$calls" -gt 1 ]`, true},
		{"unowned-healthy-listener", "return 1", "return 0", "return 0", false},
		{"owned-unhealthy-listener", "return 0", "return 0", "return 1", false},
		{"exited-process", "return 1", "return 1", "return 0", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			// Stub every process/network operation: this tests the wait policy
			// without signaling processes or starting a real proxy.
			setup := "set -eu\nport=18002\nproxy_pid=123\nproxy_start=456\nnonce=test\nlog_file=/dev/null\nchecks=0\ncalls=0\n" +
				"process_is_owned() { " + test.owned + "; }\n" +
				"kill() { " + test.alive + "; }\n" +
				"curl() { " + test.health + "; }\n" +
				"sleep() { :; }\n"
			cmd := exec.Command(bash, "-c", setup+readiness)
			output, err := cmd.CombinedOutput()
			if test.wantSuccess {
				assert.NilError(t, err, "%s", output)
			} else {
				assert.ErrorContains(t, err, "exit status")
				assert.Assert(t, strings.Contains(string(output), "did not become ready"))
			}
		})
	}
}
