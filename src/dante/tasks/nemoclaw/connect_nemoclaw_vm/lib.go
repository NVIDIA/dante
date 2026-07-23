// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package connect_nemoclaw_vm

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/connect_nemoclaw_vm/types"
)

const (
	TaskName                    = "connect-nemoclaw-vm"
	Description                 = "Opens Dante-owned SSH local forwards to an SSH-reachable NemoClaw host and keeps them alive for browser and task access"
	defaultConnectTimeout       = 5 * time.Minute
	defaultConnectRetryInterval = 5 * time.Second
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.ConnectNemoclawVm,
		workflowConf: conf,
	}
	t.applySSHDefaults()
	t.applyForwardDefaults()
	t.validateOptions()
	return t, nil
}

func (t *Task) applySSHDefaults() {
	if strings.TrimSpace(t.conf.Hostname) == "" {
		t.conf.Hostname = t.workflowConf.SSH.IPAddress
	}
	if strings.TrimSpace(t.conf.User) == "" {
		t.conf.User = t.workflowConf.SSH.User
	}
}

func (t *Task) applyForwardDefaults() {
	for i := range t.conf.Forwards {
		if localHost, localPort, ok := parseForwardEndpoint(t.conf.Forwards[i].Local); ok {
			t.conf.Forwards[i].LocalHost = localHost
			t.conf.Forwards[i].LocalPort = localPort
		}
		if remoteHost, remotePort, ok := parseForwardEndpoint(t.conf.Forwards[i].Remote); ok {
			t.conf.Forwards[i].RemoteHost = remoteHost
			t.conf.Forwards[i].RemotePort = remotePort
		}
		if strings.TrimSpace(t.conf.Forwards[i].LocalHost) == "" {
			t.conf.Forwards[i].LocalHost = "127.0.0.1"
		}
		if strings.TrimSpace(t.conf.Forwards[i].RemoteHost) == "" {
			t.conf.Forwards[i].RemoteHost = "127.0.0.1"
		}
	}
}

func (t Task) validateOptions() {
	hostnameProvidedByWorkflow := t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName)
	if strings.TrimSpace(t.conf.Hostname) == "" && !hostnameProvidedByWorkflow {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if strings.TrimSpace(t.conf.User) == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if len(t.conf.Forwards) == 0 {
		log.Suggestion("at least one SSH forward is required", &t.workflowConf, &t.workflowConf.Tasks.ConnectNemoclawVm.Forwards, defaultForwardSuggestions())
	}
	for _, forward := range t.conf.Forwards {
		if strings.TrimSpace(forward.Local) != "" {
			if _, _, ok := parseForwardEndpoint(forward.Local); !ok {
				log.Suggestion("forward local must be in host:port form", &t.workflowConf, &t.workflowConf.Tasks.ConnectNemoclawVm.Forwards, []types.ForwardConfig{forward})
			}
		}
		if strings.TrimSpace(forward.Remote) != "" {
			if _, _, ok := parseForwardEndpoint(forward.Remote); !ok {
				log.Suggestion("forward remote must be in host:port form", &t.workflowConf, &t.workflowConf.Tasks.ConnectNemoclawVm.Forwards, []types.ForwardConfig{forward})
			}
		}
		if forward.LocalPort <= 0 || forward.LocalPort > 65535 {
			log.Suggestion("forward local_port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.ConnectNemoclawVm.Forwards, []types.ForwardConfig{forward})
		}
		if forward.RemotePort <= 0 || forward.RemotePort > 65535 {
			log.Suggestion("forward remote_port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.ConnectNemoclawVm.Forwards, []types.ForwardConfig{forward})
		}
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: ConnectNemoClawVM skipped")
		return r, nil
	}
	hostname, err := t.resolveHostname(r)
	if err != nil {
		return r, err
	}
	t.conf.Hostname = hostname

	result := &types.Result{
		Hostname: t.conf.Hostname,
		User:     t.conf.User,
		Forwards: make([]types.ForwardResult, 0, len(t.conf.Forwards)),
	}
	activeForwards := make([]*dante_ssh.LocalForward, 0, len(t.conf.Forwards))
	for _, forward := range t.conf.Forwards {
		forward := forward
		sshResult, err := t.connectWithRetry(forward.Name)
		if err != nil {
			for _, activeForward := range activeForwards {
				_ = activeForward.Close()
			}
			return r, fmt.Errorf("failed to connect to NemoClaw host over SSH for forward %q: %w", forward.Name, err)
		}
		clientFactory := func() (dante_ssh.Client, error) {
			reconnected, reconnectErr := t.connectWithRetry(forward.Name)
			if reconnectErr != nil {
				return nil, reconnectErr
			}
			return reconnected.Client, nil
		}

		log.Notice("Starting SSH local forward", "name", forward.Name, "local", fmt.Sprintf("%s:%d", forward.LocalHost, forward.LocalPort), "remote", fmt.Sprintf("%s:%d", forward.RemoteHost, forward.RemotePort))
		localForward, err := dante_ssh.StartLocalForward(sshResult.Client, dante_ssh.LocalForwardRequest{
			LocalHost:     forward.LocalHost,
			LocalPort:     forward.LocalPort,
			RemoteHost:    forward.RemoteHost,
			RemotePort:    forward.RemotePort,
			ClientFactory: clientFactory,
		})
		if err != nil {
			for _, activeForward := range activeForwards {
				_ = activeForward.Close()
			}
			_ = sshResult.Client.Close()
			return r, fmt.Errorf("failed to start SSH local forward %q: %w", forward.Name, err)
		}
		activeForwards = append(activeForwards, localForward)
		result.Forwards = append(result.Forwards, types.ForwardResult{
			Name:       forward.Name,
			LocalHost:  forward.LocalHost,
			LocalPort:  forward.LocalPort,
			RemoteHost: forward.RemoteHost,
			RemotePort: forward.RemotePort,
		})
	}

	r.ConnectNemoclawVm = result
	return r, nil
}

func (t Task) connectWithRetry(forwardName string) (dante_ssh.ConnectWithFallbackResult, error) {
	timeout := t.connectTimeout()
	deadline := time.Now().Add(timeout)
	retryInterval := t.retryInterval()
	lastErr := error(nil)
	attempt := 1
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			if lastErr == nil {
				lastErr = fmt.Errorf("deadline reached before SSH connection attempt")
			}
			break
		}
		sshResult, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
			Base:         t.workflowConf.SSH,
			IPAddress:    t.conf.Hostname,
			User:         t.conf.User,
			WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
		})
		if err == nil {
			if sshResult.KeyPath != "" {
				log.Debug("Connect NemoClaw VM SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User, "forward", forwardName)
			} else {
				log.Debug("Connect NemoClaw VM SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User, "forward", forwardName)
			}
			return sshResult, nil
		}
		lastErr = err
		remaining = time.Until(deadline)
		if remaining <= 0 {
			break
		}
		log.Info("Waiting for SSH access for local forward", "host", t.conf.Hostname, "user", t.conf.User, "forward", forwardName, "attempt", attempt, "error", err)
		time.Sleep(minDuration(retryInterval, remaining))
		attempt++
	}
	return dante_ssh.ConnectWithFallbackResult{}, fmt.Errorf("failed to connect within %s: %w", timeout, lastErr)
}

func (t Task) connectTimeout() time.Duration {
	if t.conf.ConnectTimeoutSeconds <= 0 {
		return defaultConnectTimeout
	}
	return time.Duration(t.conf.ConnectTimeoutSeconds) * time.Second
}

func (t Task) retryInterval() time.Duration {
	if t.conf.RetryIntervalSeconds <= 0 {
		return defaultConnectRetryInterval
	}
	return time.Duration(t.conf.RetryIntervalSeconds) * time.Second
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) resolveHostname(r tasks.WorkflowResults) (string, error) {
	if strings.TrimSpace(t.conf.Hostname) != "" {
		return t.conf.Hostname, nil
	}
	if r.ProvisionNemoclawVm != nil {
		if strings.TrimSpace(r.ProvisionNemoclawVm.Hostname) != "" {
			return r.ProvisionNemoclawVm.Hostname, nil
		}
		if strings.TrimSpace(r.ProvisionNemoclawVm.PublicIP) != "" {
			return r.ProvisionNemoclawVm.PublicIP, nil
		}
	}
	return "", fmt.Errorf("hostname is required; set tasks.connect-nemoclaw-vm.hostname or ssh.ip_address, or run provision-nemoclaw-vm before connect-nemoclaw-vm")
}

func (t Task) workflowRunsTaskBefore(taskName, currentTaskName string) bool {
	workflowName := strings.TrimSpace(t.workflowConf.WorkflowName)
	if workflowName == "" {
		return false
	}
	for _, invocation := range t.workflowConf.Workflows[workflowName] {
		if invocation.Name == currentTaskName {
			return false
		}
		if invocation.Name == taskName {
			return true
		}
	}
	return false
}

func defaultForwardSuggestions() []types.ForwardConfig {
	return []types.ForwardConfig{
		{
			Name:   "agent-dashboard",
			Local:  "127.0.0.1:18789",
			Remote: "127.0.0.1:18789",
		},
		{
			Name:   "nemohermes-dashboard",
			Local:  "127.0.0.1:19121",
			Remote: "127.0.0.1:9119",
		},
		{
			Name: "ollama-api",
			// Use a distinct local port so operator-side forwards do not
			// collide with a locally running Ollama daemon on 11434.
			Local:  "127.0.0.1:11134",
			Remote: "127.0.0.1:11434",
		},
		{
			Name: "openai-runtime-api",
			// vLLM and NIM share remote port 8000 in standard NemoClaw
			// workflows; expose it on a Dante-side port that is less likely to
			// conflict with local development servers.
			Local:  "127.0.0.1:18000",
			Remote: "127.0.0.1:8000",
		},
	}
}

func parseForwardEndpoint(endpoint string) (string, int, bool) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return "", 0, false
	}
	host, portText, err := net.SplitHostPort(endpoint)
	if err != nil {
		return "", 0, false
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, false
	}
	if strings.TrimSpace(host) == "" {
		host = "127.0.0.1"
	}
	return host, port, true
}

func boolValue(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
