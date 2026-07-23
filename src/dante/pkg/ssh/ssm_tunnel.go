// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	defaultSSMPortForwardStartupTimeout = 60 * time.Second
	ssmForwardKeepAliveInterval         = 30 * time.Second
	ssmForwardRestartBaseDelay          = 2 * time.Second
	ssmForwardRestartMaxDelay           = 30 * time.Second
)

// SSMPortForwardRequest describes an AWS Systems Manager Session Manager
// port-forward session. Dante uses this as an SSH transport primitive for
// private EC2 instances instead of teaching every task about AWS-specific
// connection setup.
type SSMPortForwardRequest struct {
	Target  string
	Region  string
	Profile string
	Env     map[string]string
	// LocalHost is constrained to 127.0.0.1 because AWS session-manager-plugin
	// does not expose a custom local bind address for this document.
	LocalHost      string
	LocalPort      int
	RemotePort     int
	StartupTimeout time.Duration
}

// SSMPortForward keeps the underlying AWS CLI session alive. Call Close when a
// caller owns a short-lived tunnel; workflow tasks can intentionally keep the
// handle registered for the Dante process lifetime.
type SSMPortForward struct {
	Target     string
	Region     string
	LocalHost  string
	LocalPort  int
	RemotePort int

	ctx           context.Context
	cancel        context.CancelFunc
	commandMu     sync.Mutex
	commandCancel context.CancelFunc
	waitCh        chan error
	closeOnce     sync.Once
	closed        bool
	dryRun        bool
}

var (
	activeSSMForwardsMu sync.Mutex
	activeSSMForwards   []*SSMPortForward
)

// StartSSMPortForward opens a local TCP listener through AWS SSM by launching
// `aws ssm start-session`. The AWS CLI remains the compatibility layer because
// Session Manager port forwarding depends on the AWS session-manager-plugin.
func StartSSMPortForward(ctx context.Context, req SSMPortForwardRequest) (*SSMPortForward, error) {
	req = normalizeSSMPortForwardRequest(req)
	if err := validateSSMPortForwardRequest(req); err != nil {
		return nil, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		log.Info("dry-run: would start AWS SSM port forward", "target", req.Target, "region", req.Region, "local", net.JoinHostPort(req.LocalHost, strconv.Itoa(req.LocalPort)), "remote_port", req.RemotePort)
		if err := dante_exec.RecordActionEvent("aws ssm StartPortForwardingSession", map[string]any{
			"target":      req.Target,
			"region":      req.Region,
			"profile":     req.Profile,
			"local_host":  req.LocalHost,
			"local_port":  req.LocalPort,
			"remote_port": req.RemotePort,
		}); err != nil {
			return nil, err
		}
		forward := &SSMPortForward{
			Target:     req.Target,
			Region:     req.Region,
			LocalHost:  req.LocalHost,
			LocalPort:  req.LocalPort,
			RemotePort: req.RemotePort,
			dryRun:     true,
		}
		registerSSMForward(forward)
		return forward, nil
	}

	if _, err := exec.LookPath("aws"); err != nil {
		return nil, fmt.Errorf("aws CLI is required for SSM port forwarding: %w", err)
	}
	if _, err := exec.LookPath("session-manager-plugin"); err != nil {
		return nil, fmt.Errorf("AWS session-manager-plugin is required for SSM port forwarding: %w", err)
	}
	if err := ensureLocalPortAvailable(req.LocalHost, req.LocalPort); err != nil {
		return nil, err
	}

	parentCtx, cancel := context.WithCancel(ctx)
	commandCancel, waitCh, output, err := startSSMPortForwardCommand(parentCtx, req)
	if err != nil {
		cancel()
		return nil, err
	}

	forward := &SSMPortForward{
		Target:        req.Target,
		Region:        req.Region,
		LocalHost:     req.LocalHost,
		LocalPort:     req.LocalPort,
		RemotePort:    req.RemotePort,
		ctx:           parentCtx,
		cancel:        cancel,
		commandCancel: commandCancel,
		waitCh:        waitCh,
	}

	if err := waitForSSMForwardReady(req.LocalHost, req.LocalPort, req.RemotePort, waitCh, output, req.StartupTimeout); err != nil {
		_ = forward.Close()
		if output.Len() > 0 {
			log.DebugText("AWS SSM port forward stdout/stderr", output.String())
		}
		return nil, err
	}

	registerSSMForward(forward)
	log.Notice("AWS SSM port forward started", "target", req.Target, "region", req.Region, "local", net.JoinHostPort(req.LocalHost, strconv.Itoa(req.LocalPort)), "remote_port", req.RemotePort)
	go forward.monitor(req)
	go forward.keepAlive()
	return forward, nil
}

type ssmCommandOutput struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (o *ssmCommandOutput) Len() int {
	if o == nil {
		return 0
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buffer.Len()
}

func (o *ssmCommandOutput) String() string {
	if o == nil {
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buffer.String()
}

func (o *ssmCommandOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buffer.Write(p)
}

func startSSMPortForwardCommand(ctx context.Context, req SSMPortForwardRequest) (context.CancelFunc, chan error, *ssmCommandOutput, error) {
	commandCtx, cancel := context.WithCancel(ctx)
	args := []string{
		"ssm",
		"start-session",
		"--target", req.Target,
		"--document-name", "AWS-StartPortForwardingSession",
		"--parameters", fmt.Sprintf(`{"portNumber":["%d"],"localPortNumber":["%d"]}`, req.RemotePort, req.LocalPort),
	}
	if strings.TrimSpace(req.Region) != "" {
		args = append(args, "--region", req.Region)
	}
	if strings.TrimSpace(req.Profile) != "" {
		args = append(args, "--profile", req.Profile)
	}

	output := &ssmCommandOutput{}
	cmd := exec.CommandContext(commandCtx, "aws", args...)
	if len(req.Env) > 0 {
		cmd.Env = append(os.Environ(), envSlice(req.Env)...)
	}
	cmd.Stdout = newRemoteOutputRecorder(&output.mu, &output.buffer, os.Stdout, "AWS SSM port forward stdout")
	cmd.Stderr = newRemoteOutputRecorder(&output.mu, &output.buffer, os.Stderr, "AWS SSM port forward stderr")
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, nil, nil, fmt.Errorf("failed to start AWS SSM port forward: %w", err)
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()
	return cancel, waitCh, output, nil
}

func envSlice(values map[string]string) []string {
	out := make([]string, 0, len(values))
	for key, value := range values {
		out = append(out, key+"="+value)
	}
	return out
}

func normalizeSSMPortForwardRequest(req SSMPortForwardRequest) SSMPortForwardRequest {
	req.LocalHost = strings.TrimSpace(req.LocalHost)
	if req.LocalHost == "" || strings.EqualFold(req.LocalHost, "localhost") {
		req.LocalHost = "127.0.0.1"
	}
	if req.RemotePort <= 0 {
		req.RemotePort = 22
	}
	if req.StartupTimeout <= 0 {
		req.StartupTimeout = defaultSSMPortForwardStartupTimeout
	}
	if req.LocalPort == 0 {
		if dante_exec.DefaultExecMode == "dry-run" {
			req.LocalPort = 2222
		} else if port, err := chooseFreeLoopbackPort(req.LocalHost); err == nil {
			req.LocalPort = port
		}
	}
	return req
}

func validateSSMPortForwardRequest(req SSMPortForwardRequest) error {
	if strings.TrimSpace(req.Target) == "" {
		return fmt.Errorf("ssm target is required for AWS SSM port forwarding")
	}
	if req.LocalHost != "127.0.0.1" {
		return fmt.Errorf("ssm local host must be 127.0.0.1 because AWS session-manager-plugin does not support custom bind addresses")
	}
	if req.LocalPort <= 0 || req.LocalPort > 65535 {
		return fmt.Errorf("ssm local port must be between 1 and 65535")
	}
	if req.RemotePort <= 0 || req.RemotePort > 65535 {
		return fmt.Errorf("ssm remote port must be between 1 and 65535")
	}
	return nil
}

func chooseFreeLoopbackPort(localHost string) (int, error) {
	listener, err := net.Listen("tcp", net.JoinHostPort(localHost, "0"))
	if err != nil {
		return 0, fmt.Errorf("failed to select free local port for SSM tunnel: %w", err)
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("failed to inspect selected local port for SSM tunnel")
	}
	return addr.Port, nil
}

func ensureLocalPortAvailable(localHost string, localPort int) error {
	address := net.JoinHostPort(localHost, strconv.Itoa(localPort))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("ssm local port %s is not available: %w", address, err)
	}
	return listener.Close()
}

func waitForSSMForwardReady(localHost string, localPort int, remotePort int, waitCh <-chan error, output *ssmCommandOutput, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	address := net.JoinHostPort(localHost, strconv.Itoa(localPort))
	lastProbeErr := error(nil)
	for {
		hasMarker := hasSSMForwardReadyMarker(output.String())
		if hasMarker {
			if err := probeSSMForwardService(address, remotePort); err == nil {
				return nil
			} else {
				lastProbeErr = err
			}
		} else {
			if conn, err := probeSSMForwardSocket(address); err == nil {
				_ = conn.Close()
			}
		}
		select {
		case waitErr := <-waitCh:
			if waitErr == nil {
				return fmt.Errorf("AWS SSM port forward exited before %s became reachable", address)
			}
			return fmt.Errorf("AWS SSM port forward exited before %s became reachable: %w", address, waitErr)
		default:
		}
		if time.Now().After(deadline) {
			if !hasMarker {
				return fmt.Errorf("timed out waiting for AWS SSM port forward %s to report readiness after %s", address, timeout)
			}
			return fmt.Errorf("timed out waiting for AWS SSM port forward %s to become reachable after %s: %w", address, timeout, lastProbeErr)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func hasSSMForwardReadyMarker(output string) bool {
	normalized := strings.ToLower(output)
	return strings.Contains(normalized, "waiting for connections") ||
		(strings.Contains(normalized, "port ") && strings.Contains(normalized, "opened for session")) ||
		strings.Contains(normalized, "connection accepted for session")
}

func probeSSMForwardService(address string, remotePort int) error {
	conn, err := probeSSMForwardSocket(address)
	if err != nil {
		return err
	}
	defer conn.Close()

	if remotePort != 22 {
		return nil
	}
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	banner := make([]byte, 4)
	n, err := conn.Read(banner)
	if err != nil {
		return fmt.Errorf("SSH readiness probe failed: %w", err)
	}
	if n < len(banner) || string(banner) != "SSH-" {
		return fmt.Errorf("SSH readiness probe received non-SSH banner")
	}
	return nil
}

func probeSSMForwardSocket(address string) (net.Conn, error) {
	return net.DialTimeout("tcp", address, 500*time.Millisecond)
}

func (f *SSMPortForward) monitor(req SSMPortForwardRequest) {
	attempt := 0
	for {
		f.commandMu.Lock()
		waitCh := f.waitCh
		f.commandMu.Unlock()

		select {
		case <-f.ctx.Done():
			return
		case err := <-waitCh:
			if f.isClosed() {
				return
			}
			attempt++
			log.Warn("AWS SSM port forward exited; starting restart loop", "target", f.Target, "local", net.JoinHostPort(f.LocalHost, strconv.Itoa(f.LocalPort)), "error", err)
			for !f.isClosed() {
				if restarted := f.restart(req, attempt); restarted {
					attempt = 0
					break
				}
				attempt++
			}
		}
	}
}

func (f *SSMPortForward) restart(req SSMPortForwardRequest, attempt int) bool {
	delay := ssmRestartDelay(attempt)
	select {
	case <-f.ctx.Done():
		return false
	case <-time.After(delay):
	}
	if f.isClosed() {
		return false
	}
	if err := ensureLocalPortAvailable(req.LocalHost, req.LocalPort); err != nil {
		log.Warn("AWS SSM port forward local port is not available for restart", "target", f.Target, "local", net.JoinHostPort(req.LocalHost, strconv.Itoa(req.LocalPort)), "attempt", attempt, "error", err)
		return false
	}

	commandCancel, waitCh, output, err := startSSMPortForwardCommand(f.ctx, req)
	if err != nil {
		log.Warn("Failed to restart AWS SSM port forward", "target", f.Target, "attempt", attempt, "error", err)
		return false
	}
	if err := waitForSSMForwardReady(req.LocalHost, req.LocalPort, req.RemotePort, waitCh, output, minDuration(15*time.Second, req.StartupTimeout)); err != nil {
		commandCancel()
		if output.Len() > 0 {
			log.DebugText("AWS SSM port forward restart stdout/stderr", output.String())
		}
		log.Warn("Restarted AWS SSM port forward did not become ready", "target", f.Target, "attempt", attempt, "error", err)
		return false
	}

	f.commandMu.Lock()
	if f.closed {
		f.commandMu.Unlock()
		commandCancel()
		return false
	}
	f.commandCancel = commandCancel
	f.waitCh = waitCh
	f.commandMu.Unlock()
	log.Notice("AWS SSM port forward restarted", "target", f.Target, "local", net.JoinHostPort(f.LocalHost, strconv.Itoa(f.LocalPort)), "remote_port", f.RemotePort)
	return true
}

func (f *SSMPortForward) keepAlive() {
	ticker := time.NewTicker(ssmForwardKeepAliveInterval)
	defer ticker.Stop()
	address := net.JoinHostPort(f.LocalHost, strconv.Itoa(f.LocalPort))
	for {
		select {
		case <-f.ctx.Done():
			return
		case <-ticker.C:
			conn, err := net.DialTimeout("tcp", address, 2*time.Second)
			if err != nil {
				if !f.isClosed() {
					log.Warn("AWS SSM port forward keepalive failed; restarting session", "target", f.Target, "local", address, "error", err)
					f.cancelCurrentCommand()
				}
				continue
			}
			_ = conn.Close()
		}
	}
}

func (f *SSMPortForward) cancelCurrentCommand() {
	f.commandMu.Lock()
	commandCancel := f.commandCancel
	f.commandMu.Unlock()
	if commandCancel != nil {
		commandCancel()
	}
}

func (f *SSMPortForward) isClosed() bool {
	f.commandMu.Lock()
	defer f.commandMu.Unlock()
	return f.closed
}

func ssmRestartDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := ssmForwardRestartBaseDelay
	for i := 1; i < attempt && delay < ssmForwardRestartMaxDelay; i++ {
		delay *= 2
	}
	if delay > ssmForwardRestartMaxDelay {
		return ssmForwardRestartMaxDelay
	}
	return delay
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func registerSSMForward(forward *SSMPortForward) {
	if forward == nil {
		return
	}
	activeSSMForwardsMu.Lock()
	defer activeSSMForwardsMu.Unlock()
	activeSSMForwards = append(activeSSMForwards, forward)
}

// Close stops the AWS SSM session process. Dry-run forwards have no process.
func (f *SSMPortForward) Close() error {
	if f == nil || f.dryRun {
		return nil
	}
	var err error
	f.closeOnce.Do(func() {
		f.commandMu.Lock()
		f.closed = true
		commandCancel := f.commandCancel
		waitCh := f.waitCh
		f.commandMu.Unlock()

		if commandCancel != nil {
			commandCancel()
		}
		if f.cancel != nil {
			f.cancel()
		}
		if waitCh == nil {
			return
		}
		select {
		case waitErr := <-waitCh:
			if waitErr != nil && !strings.Contains(waitErr.Error(), "signal: killed") && !strings.Contains(waitErr.Error(), "context canceled") {
				err = waitErr
			}
		case <-time.After(5 * time.Second):
			err = fmt.Errorf("timed out waiting for AWS SSM port forward to stop")
		}
	})
	return err
}
