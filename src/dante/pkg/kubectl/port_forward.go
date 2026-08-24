// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	defaultPortForwardRestartInitialDelay = time.Second
	defaultPortForwardRestartMaxDelay     = 30 * time.Second
	defaultPortForwardStableDuration      = 30 * time.Second
)

type portForwardProcess interface {
	Wait() error
}

type portForwardStarter func(context.Context) (portForwardProcess, error)

type portForwardSupervisorConfig struct {
	restartInitialDelay time.Duration
	restartMaxDelay     time.Duration
	stableDuration      time.Duration
}

// PortForwardRequest contains the configuration for a kubectl port-forward operation
type PortForwardRequest struct {
	Resource   string `helptext:"Kubernetes resource to forward to (e.g., 'service/my-service', 'pod/my-pod')"`
	Namespace  string `helptext:"Kubernetes namespace where the resource is located"`
	LocalPort  uint16 `helptext:"Local port to forward from"`
	RemotePort uint16 `helptext:"Remote port to forward to"`
}

// PortForward establishes a port forward to a Kubernetes resource
// This is a non-blocking call that starts the port-forward and returns once established.
// If kubectl exits unexpectedly, a background supervisor restarts it with bounded
// backoff. Context cancellation terminates the active process and its supervisor.
func (c client) PortForward(ctx context.Context, req PortForwardRequest) error {
	if req.Resource == "" {
		return fmt.Errorf("resource name is required for port forward")
	}

	// Build the port mapping
	portMapping := fmt.Sprintf("%d:%d", req.LocalPort, req.RemotePort)

	// Build kubectl command arguments
	args := []string{"port-forward"}

	if req.Namespace != "" {
		args = append(args, "-n", req.Namespace)
	}

	args = append(args, req.Resource, portMapping)

	supervisorCtx, cancelSupervisor := context.WithCancel(ctx)
	start := func(startCtx context.Context) (portForwardProcess, error) {
		return c.execAsync(startCtx, args...)
	}

	cmd, err := start(supervisorCtx)
	if err != nil {
		cancelSupervisor()
		return fmt.Errorf("failed to execute kubectl port-forward: %w", err)
	}

	go func() {
		defer cancelSupervisor()
		supervisePortForward(supervisorCtx, req, cmd, start, portForwardSupervisorConfig{
			restartInitialDelay: defaultPortForwardRestartInitialDelay,
			restartMaxDelay:     defaultPortForwardRestartMaxDelay,
			stableDuration:      defaultPortForwardStableDuration,
		})
	}()

	// Wait for the port to be ready
	if err := waitForPort(supervisorCtx, req.LocalPort, 30*time.Second); err != nil {
		cancelSupervisor()
		return fmt.Errorf("port-forward did not become ready: %w", err)
	}

	return nil
}

func supervisePortForward(
	ctx context.Context,
	req PortForwardRequest,
	process portForwardProcess,
	start portForwardStarter,
	conf portForwardSupervisorConfig,
) {
	conf = normalizePortForwardSupervisorConfig(conf)
	startedAt := time.Now()
	failureStreak := 0

	for {
		err := process.Wait()
		if ctx.Err() != nil {
			log.Info("Port forward supervisor stopped", "name", req.Resource, "local", req.LocalPort, "remote", req.RemotePort)
			return
		}

		if time.Since(startedAt) >= conf.stableDuration {
			failureStreak = 0
		}
		failureStreak++
		log.Warn("Port forward exited; restarting", "name", req.Resource, "local", req.LocalPort, "remote", req.RemotePort, "error", err)

		for {
			delay := portForwardRestartDelay(failureStreak, conf)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}

			next, startErr := start(ctx)
			if startErr != nil {
				log.Warn("Port forward restart failed", "name", req.Resource, "local", req.LocalPort, "remote", req.RemotePort, "attempt", failureStreak, "error", startErr)
				failureStreak++
				continue
			}

			process = next
			startedAt = time.Now()
			log.Notice("Port forward restarted", "name", req.Resource, "local", req.LocalPort, "remote", req.RemotePort)
			break
		}
	}
}

func normalizePortForwardSupervisorConfig(conf portForwardSupervisorConfig) portForwardSupervisorConfig {
	if conf.restartInitialDelay <= 0 {
		conf.restartInitialDelay = defaultPortForwardRestartInitialDelay
	}
	if conf.restartMaxDelay <= 0 {
		conf.restartMaxDelay = defaultPortForwardRestartMaxDelay
	}
	if conf.restartMaxDelay < conf.restartInitialDelay {
		conf.restartMaxDelay = conf.restartInitialDelay
	}
	if conf.stableDuration <= 0 {
		conf.stableDuration = defaultPortForwardStableDuration
	}
	return conf
}

func portForwardRestartDelay(failureStreak int, conf portForwardSupervisorConfig) time.Duration {
	conf = normalizePortForwardSupervisorConfig(conf)
	if failureStreak < 1 {
		failureStreak = 1
	}
	delay := conf.restartInitialDelay
	for i := 1; i < failureStreak && delay < conf.restartMaxDelay; i++ {
		if delay > conf.restartMaxDelay/2 {
			return conf.restartMaxDelay
		}
		delay *= 2
	}
	if delay > conf.restartMaxDelay {
		return conf.restartMaxDelay
	}
	return delay
}

// waitForPort waits for a port to become available (accepting connections) within the timeout period
func waitForPort(ctx context.Context, port uint16, timeout time.Duration) error {
	address := fmt.Sprintf("localhost:%d", port)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}

	for {
		conn, err := dialer.DialContext(ctx, "tcp", address)
		if err == nil {
			_ = conn.Close()
			log.Info("Port is ready", "port", port)
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("timeout waiting for port %d to become ready", port)
		case <-ticker.C:
		}
	}
}
