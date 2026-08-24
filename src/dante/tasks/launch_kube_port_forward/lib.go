// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launch_kube_port_forward

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch_kube_port_forward/types"
)

const (
	TaskName    = "launch-kube-port-forward"
	Description = "Launches kubectl port-forward connections"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		workflowConf: conf,
		conf:         conf.Tasks.LaunchKubePortForward,
		clients:      conf.Clients(),
	}
	return t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: LaunchKubePortForward skipped")
		return r, nil
	}

	if len(t.conf.PortForwards) == 0 {
		log.Notice("No port forwards configured, skipping")
		return r, nil
	}

	// Get kubeconfig path
	kubeconfigPath := t.workflowConf.GetKubeConfig(r)
	log.Info("Using kubeconfig", "path", kubeconfigPath)

	// Create kubectl client
	k, err := kubectl.NewClient(kubectl.WithConfigPath(kubeconfigPath))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// Create context for port forwards (will live for the lifetime of the process)
	ctx := context.Background()

	activeForwards := make(map[string]uint16)

	// Launch each port forward in its own goroutine
	for name, pf := range t.conf.PortForwards {
		activeForwards[name] = pf.LocalPort

		if isPortInUse(pf.LocalPort) {
			log.Warn("Port is already in use, assuming port-forward is already running", "name", name, "port", pf.LocalPort)
			continue
		}

		err := t.runPortForward(ctx, k, name, pf)
		if err != nil {
			return r, fmt.Errorf("failed to run port forward %s: %w", name, err)
		}
	}

	// Additional wait time if configured (now optional since port readiness is checked)
	if t.conf.WaitDuration > 0 {
		log.Info("Waiting additional time for port forwards to stabilize", "duration", t.conf.WaitDuration)
		time.Sleep(t.conf.WaitDuration)
	}

	log.Notice("Port forwards launched", "count", len(activeForwards), "forwards", activeForwards)

	r.LaunchKubePortForward = &types.Result{
		ActiveForwards: activeForwards,
	}
	return r, nil
}

// runPortForward executes a single kubectl port-forward command using the kubectl client
func (t Task) runPortForward(ctx context.Context, k kubectl.Client, name string, pf types.PortForward) error {
	if pf.Target == "" {
		return fmt.Errorf("service name is required for port forward %s", name)
	}

	log.Notice("Starting port forward", "name", name, "local", pf.LocalPort, "remote", pf.ServicePort, "target", pf.Target, "namespace", pf.Namespace)

	// Create port forward request
	req := kubectl.PortForwardRequest{
		Resource:   pf.Target,
		Namespace:  pf.Namespace,
		LocalPort:  pf.LocalPort,
		RemotePort: pf.ServicePort,
	}

	// Start the port forward (non-blocking and supervised for the DANTE process lifetime).
	err := k.PortForward(ctx, req)
	if err != nil {
		return err
	}

	log.Info("Port forward established", "name", name)
	return nil
}

func isPortInUse(port uint16) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", port))
	if err != nil {
		return true
	}
	ln.Close()
	return false
}
