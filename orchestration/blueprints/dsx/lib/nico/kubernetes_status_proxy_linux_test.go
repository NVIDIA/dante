//go:build linux

// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestStopProxyRemovesMalformedStateWithoutSignaling(t *testing.T) {
	process := startProxyHelper(t, 18003, "0123456789abcdef0123456789abcdef")
	stateFile := proxyStateFile(t.TempDir(), 18003)
	assert.NilError(t, os.MkdirAll(filepath.Dir(stateFile), 0o700))
	assert.NilError(t, os.WriteFile(stateFile, []byte(fmt.Sprintf("%d malformed\n", process.Process.Pid)), 0o600))

	runProxyScript(t, filepath.Dir(filepath.Dir(stateFile)), kubernetesStatusProxyStopScript(18003))
	assert.Assert(t, processIsRunning(process.Process.Pid))
	_, err := os.Stat(stateFile)
	assert.Assert(t, os.IsNotExist(err))
}

func TestStopProxyRejectsStartTimeMismatch(t *testing.T) {
	nonce := "0123456789abcdef0123456789abcdef"
	process := startProxyHelper(t, 18004, nonce)
	stateFile := proxyStateFile(t.TempDir(), 18004)
	assert.NilError(t, os.MkdirAll(filepath.Dir(stateFile), 0o700))
	startTime := processStartTime(t, process.Process.Pid)
	assert.NilError(t, os.WriteFile(stateFile, []byte(fmt.Sprintf("%d %d %s\n", process.Process.Pid, startTime+1, nonce)), 0o600))

	runProxyScript(t, filepath.Dir(filepath.Dir(stateFile)), kubernetesStatusProxyStopScript(18004))
	assert.Assert(t, processIsRunning(process.Process.Pid))
	_, err := os.Stat(stateFile)
	assert.Assert(t, os.IsNotExist(err))
}

func TestStopProxyRejectsNonceMismatch(t *testing.T) {
	process := startProxyHelper(t, 18005, "0123456789abcdef0123456789abcdef")
	stateFile := proxyStateFile(t.TempDir(), 18005)
	assert.NilError(t, os.MkdirAll(filepath.Dir(stateFile), 0o700))
	startTime := processStartTime(t, process.Process.Pid)
	assert.NilError(t, os.WriteFile(stateFile, []byte(fmt.Sprintf("%d %d fedcba9876543210fedcba9876543210\n", process.Process.Pid, startTime)), 0o600))

	runProxyScript(t, filepath.Dir(filepath.Dir(stateFile)), kubernetesStatusProxyStopScript(18005))
	assert.Assert(t, processIsRunning(process.Process.Pid))
	_, err := os.Stat(stateFile)
	assert.Assert(t, os.IsNotExist(err))
}

func TestStopProxyTerminatesMatchingOwnedProcess(t *testing.T) {
	nonce := "0123456789abcdef0123456789abcdef"
	process := startProxyHelper(t, 18006, nonce)
	stateFile := proxyStateFile(t.TempDir(), 18006)
	assert.NilError(t, os.MkdirAll(filepath.Dir(stateFile), 0o700))
	startTime := processStartTime(t, process.Process.Pid)
	assert.NilError(t, os.WriteFile(stateFile, []byte(fmt.Sprintf("%d %d %s\n", process.Process.Pid, startTime, nonce)), 0o600))

	runProxyScript(t, filepath.Dir(filepath.Dir(stateFile)), kubernetesStatusProxyStopScript(18006))
	_, _ = process.Process.Wait()
	assert.Assert(t, !processIsRunning(process.Process.Pid))
	_, err := os.Stat(stateFile)
	assert.Assert(t, os.IsNotExist(err))
}

func TestStartProxyLeavesUnownedPortProcessRunning(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	port := listener.Addr().(*net.TCPAddr).Port
	runtimeRoot := t.TempDir()

	cmd := exec.Command("bash", "-c", "set -euo pipefail\n"+kubernetesStatusProxyStartScript(port))
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+runtimeRoot)
	output, err := cmd.CombinedOutput()
	assert.ErrorContains(t, err, "exit status")
	assert.Assert(t, strings.Contains(string(output), "occupied by an unowned process"), string(output))
	connection, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	assert.NilError(t, err)
	_ = connection.Close()
}

func TestKubernetesStatusProxyLiveStartStop(t *testing.T) {
	if os.Getenv("DANTE_TEST_LIVE_KUBERNETES_PROXY") != "1" {
		t.Skip("set DANTE_TEST_LIVE_KUBERNETES_PROXY=1 on a dedicated MicroK8s host")
	}
	port := 28091
	if configuredPort := os.Getenv("DANTE_TEST_PROXY_PORT"); configuredPort != "" {
		parsedPort, err := strconv.Atoi(configuredPort)
		assert.NilError(t, err)
		port = parsedPort
	}
	runtimeRoot := t.TempDir()
	t.Cleanup(func() {
		_ = runProxyScriptError(runtimeRoot, kubernetesStatusProxyStopScript(port))
	})

	runProxyScript(t, runtimeRoot, kubernetesStatusProxyStartScript(port))
	stateFile := proxyStateFile(runtimeRoot, port)
	_, err := os.Stat(stateFile)
	assert.NilError(t, err)
	response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/version", port))
	assert.NilError(t, err)
	_ = response.Body.Close()
	assert.Equal(t, response.StatusCode, http.StatusOK)

	runProxyScript(t, runtimeRoot, kubernetesStatusProxyStopScript(port))
	_, err = os.Stat(stateFile)
	assert.Assert(t, os.IsNotExist(err))
	connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 250*time.Millisecond)
	if err == nil {
		_ = connection.Close()
	}
	assert.Assert(t, err != nil, "proxy port remained reachable after StopProxy")
}

func TestKubernetesStatusProxyHelperProcess(t *testing.T) {
	if os.Getenv("DANTE_TEST_PROXY_HELPER") != "1" {
		return
	}
	for {
		time.Sleep(time.Second)
	}
}

func startProxyHelper(t *testing.T, port int, nonce string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestKubernetesStatusProxyHelperProcess", "--", "kubectl", "proxy", fmt.Sprintf("--port=%d", port))
	cmd.Env = append(os.Environ(), "DANTE_TEST_PROXY_HELPER=1", "DANTE_NICO_PROXY_ID="+nonce)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	assert.NilError(t, cmd.Start())
	t.Cleanup(func() {
		if processIsRunning(cmd.Process.Pid) {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		_, _ = cmd.Process.Wait()
	})
	return cmd
}

func processStartTime(t *testing.T, pid int) int64 {
	t.Helper()
	content, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	assert.NilError(t, err)
	closing := strings.LastIndex(string(content), ") ")
	assert.Assert(t, closing >= 0)
	fields := strings.Fields(string(content)[closing+2:])
	assert.Assert(t, len(fields) >= 20)
	startTime, err := strconv.ParseInt(fields[19], 10, 64)
	assert.NilError(t, err)
	return startTime
}

func proxyStateFile(runtimeRoot string, port int) string {
	return filepath.Join(runtimeRoot, "dante", fmt.Sprintf("nico-kubernetes-status-proxy-%d.state", port))
}

func runProxyScript(t *testing.T, runtimeRoot, script string) {
	t.Helper()
	assert.NilError(t, runProxyScriptError(runtimeRoot, script))
}

func runProxyScriptError(runtimeRoot, script string) error {
	cmd := exec.Command("bash", "-c", "set -euo pipefail\n"+script)
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+runtimeRoot)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("run proxy script: %w: %s", err, output)
	}
	return nil
}

func processIsRunning(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
