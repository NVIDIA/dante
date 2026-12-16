// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package kube provides bounded, credential-safe cluster operations on Dante's
// SSH target. Reconciliation decisions belong to callers, not shell scripts.
package kube

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

// Runner executes one command, with opaque stdin and separate captured stdout.
// Implementations must honor cancellation and must not print payloads or output.
type Runner interface {
	Run(context.Context, []byte, ...string) ([]byte, error)
}

type Client struct {
	DryRun     bool
	runner     Runner
	ssh        dantessh.Client
	kubeconfig string
}

func NewRemote(client dantessh.Client, kubeconfig string, dryRun bool) *Client {
	return &Client{DryRun: dryRun, runner: remoteRunner{client: client, config: kubeconfig}, ssh: client, kubeconfig: kubeconfig}
}

// NewMicroK8sRemote uses MicroK8s' bundled kubectl and Helm, preserving their
// cluster credentials without requiring a separate kubeconfig or host binaries.
func NewMicroK8sRemote(client dantessh.Client, dryRun bool) *Client {
	return &Client{DryRun: dryRun, runner: remoteRunner{client: client, microk8s: true}, ssh: client}
}

// NewWithRunner supports alternate transports and deterministic client tests.
func NewWithRunner(runner Runner, kubeconfig string, dryRun bool) *Client {
	return &Client{DryRun: dryRun, runner: runner, kubeconfig: kubeconfig}
}

func (c *Client) command(ctx context.Context, tool string, input []byte, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("%s requires an operation", tool)
	}
	// Report only the operation: arguments, rendered charts and API output may
	// contain credentials. Higher-level clients log resource names and phases.
	if c.DryRun {
		log.Info("dry-run: cluster operation", "tool", tool, "operation", args[0])
		return nil, danteexec.RecordActionEvent("cluster operation", map[string]interface{}{"tool": tool, "operation": args[0]})
	}
	if c.runner == nil {
		return nil, fmt.Errorf("cluster command runner is required")
	}
	argv := append([]string{tool}, args...)
	// Keep exec's container command untouched. Other operations retain their
	// existing argument order, including Helm's post-renderer transport.
	if c.kubeconfig != "" {
		position := len(args)
		if tool == "kubectl" {
			for i, arg := range args {
				if arg == "--" {
					position = i
					break
				}
			}
		}
		argv = append([]string{tool}, args[:position]...)
		argv = append(argv, "--kubeconfig", c.kubeconfig)
		argv = append(argv, args[position:]...)
	}
	return c.runner.Run(ctx, input, argv...)
}

func (c *Client) Kubectl(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	return c.command(ctx, "kubectl", input, args...)
}

func (c *Client) Helm(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	return c.command(ctx, "helm", input, args...)
}

// Get distinguishes an absent resource from authentication, network and RBAC
// failures. Callers must never interpret an arbitrary command failure as absence.
func (c *Client) Get(ctx context.Context, namespace, kind, name string) (map[string]any, error) {
	args := []string{"get", kind, name, "--ignore-not-found", "-o", "json"}
	if namespace != "" {
		args = append(args, "--namespace", namespace)
	}
	data, err := c.Kubectl(ctx, nil, args...)
	if err != nil {
		return nil, fmt.Errorf("get %s/%s in %s: %w", kind, name, namespace, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, fmt.Errorf("decode %s/%s: invalid Kubernetes JSON", kind, name)
	}
	return object, nil
}

func (c *Client) Apply(ctx context.Context, object map[string]any) error {
	payload, err := json.Marshal(object)
	if err != nil {
		return fmt.Errorf("encode Kubernetes object: %w", err)
	}
	_, err = c.Kubectl(ctx, payload, "apply", "--server-side", "--field-manager=dante-lab", "-f", "-")
	if err != nil {
		meta, _ := object["metadata"].(map[string]any)
		return fmt.Errorf("apply %v/%v in %v: %w", object["kind"], meta["name"], meta["namespace"], err)
	}
	return nil
}

func (c *Client) Delete(ctx context.Context, namespace, kind, name string) error {
	args := []string{"delete", kind, name, "--ignore-not-found", "--wait=true"}
	if namespace != "" {
		args = append(args, "--namespace", namespace)
	}
	_, err := c.Kubectl(ctx, nil, args...)
	if err != nil {
		return fmt.Errorf("delete %s/%s in %s: %w", kind, name, namespace, err)
	}
	return nil
}

// EnsureNamespace never adopts or relabels an existing namespace. Teardown of
// individual components must leave namespaces and other tenants intact.
func (c *Client) EnsureNamespace(ctx context.Context, namespace string) error {
	object, err := c.Get(ctx, "", "namespace", namespace)
	if err != nil || object != nil {
		return err
	}
	return c.Apply(ctx, map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": namespace}})
}

func (c *Client) WaitDeployment(ctx context.Context, namespace, name string) error {
	deadline, ok := ctx.Deadline()
	wait := 5 * time.Minute
	if ok {
		wait = time.Until(deadline)
	}
	if wait <= 0 {
		return context.DeadlineExceeded
	}
	_, err := c.Kubectl(ctx, nil, "rollout", "status", "deployment/"+name, "--namespace", namespace, "--timeout", wait.String())
	if err != nil {
		return fmt.Errorf("wait for deployment %s/%s: %w", namespace, name, err)
	}
	return nil
}

// Diagnostics returns a small, safe status summary. It deliberately excludes
// application logs, environment, manifests and event messages that can contain
// tokens, credentials or full simulator datasets.
func (c *Client) Diagnostics(ctx context.Context, namespace, selector string) string {
	data, err := c.Kubectl(ctx, nil, "get", "pods", "--namespace", namespace, "--selector", selector, "-o", "json")
	if err != nil {
		return "pod status unavailable: " + err.Error()
	}
	var list struct {
		Items []struct {
			Metadata struct{ Name string }
			Status   struct {
				Phase             string
				ContainerStatuses []struct {
					Name  string
					State struct {
						Waiting    *struct{ Reason string }
						Terminated *struct {
							Reason   string
							ExitCode int
						}
					}
				}
			}
		}
	}
	if json.Unmarshal(data, &list) != nil {
		return "pod status unavailable: invalid Kubernetes JSON"
	}
	var result []string
	for _, pod := range list.Items {
		status := pod.Metadata.Name + ": " + pod.Status.Phase
		for _, container := range pod.Status.ContainerStatuses {
			if container.State.Waiting != nil {
				status += "; " + container.Name + "=" + container.State.Waiting.Reason
			}
			if container.State.Terminated != nil {
				status += fmt.Sprintf("; %s=%s (exit %d)", container.Name, container.State.Terminated.Reason, container.State.Terminated.ExitCode)
			}
		}
		result = append(result, status)
		if len(result) >= 20 {
			break
		}
	}
	if len(result) == 0 {
		return "no matching pods"
	}
	return strings.Join(result, "; ")
}

// DialContext reaches cluster addresses from the SSH host, without exposing the
// cluster API or simulator ports on the controller or a public interface.
func (c *Client) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if c.DryRun {
		return nil, fmt.Errorf("network dialing is unavailable in dry-run")
	}
	if c.ssh == nil {
		return nil, fmt.Errorf("SSH client is required for cluster dialing")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		conn net.Conn
		err  error
	}
	ready := make(chan result)
	go func() {
		conn, err := c.ssh.Dial(network, address)
		select {
		case ready <- result{conn, err}:
		case <-ctx.Done():
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	select {
	case value := <-ready:
		return value.conn, value.err
	case <-ctx.Done():
		// Interrupt a stalled channel open while keeping the logical SSH client
		// usable for retries and diagnostics on a replacement transport.
		dantessh.InvalidateTransport(c.ssh)
		return nil, ctx.Err()
	}
}

func (c *Client) HTTPClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		DialContext: c.DialContext, TLSHandshakeTimeout: 10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second, IdleConnTimeout: 30 * time.Second,
		MaxIdleConnsPerHost: 2,
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
