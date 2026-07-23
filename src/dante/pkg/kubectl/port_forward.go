// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

// PortForwardRequest contains the configuration for a kubectl port-forward operation
type PortForwardRequest struct {
	Resource   string `helptext:"Kubernetes resource to forward to (e.g., 'service/my-service', 'pod/my-pod')"`
	Namespace  string `helptext:"Kubernetes namespace where the resource is located"`
	LocalPort  uint16 `helptext:"Local port to forward from"`
	RemotePort uint16 `helptext:"Remote port to forward to"`
}

// PortForward establishes a port forward to a Kubernetes resource
// This is a non-blocking call that starts the port-forward and returns once established.
// The context cancellation will terminate the port-forward process.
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

	cmd, err := c.execAsync(ctx, args...)
	if err != nil {
		return fmt.Errorf("failed to execute kubectl port-forward: %w", err)
	}

	// Start a goroutine to wait for the command to complete or context to cancel
	go func(cmd *exec.Cmd, req PortForwardRequest) {
		err := cmd.Wait()
		if err != nil {
			log.Error("Port forward failed", "name", req.Resource, "local", req.LocalPort, "remote", req.RemotePort, "error", err)
		} else {
			log.Info("Port forward completed", "name", req.Resource, "local", req.LocalPort, "remote", req.RemotePort)
		}
	}(cmd, req)

	// Wait for the port to be ready
	if err := waitForPort(req.LocalPort, 30*time.Second); err != nil {
		return fmt.Errorf("port-forward did not become ready: %w", err)
	}

	return nil
}

// waitForPort waits for a port to become available (accepting connections) within the timeout period
func waitForPort(port uint16, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	address := fmt.Sprintf("localhost:%d", port)

	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", address, 500*time.Millisecond)
		if err == nil {
			conn.Close()
			log.Info("Port is ready", "port", port)
			return nil
		}

		time.Sleep(500 * time.Millisecond)
	}

	return fmt.Errorf("timeout waiting for port %d to become ready", port)
}
