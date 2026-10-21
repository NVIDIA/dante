// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package kubectl provides a client for interacting with Kubernetes clusters using kubectl.
// It wraps kubectl command execution and provides typed methods for common operations.
package kubectl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

type Client interface {
	Exec(flags ...string) (stdout, stderr []byte, err error)
	ExecWithStdin(stdin io.Reader, flags ...string) (stdOut, stdErr []byte, err error)
	ApplyByManifest(req ApplyByManifestRequest) error
	DeleteByManifest(req DeleteByManifestRequest) error
	LabelNode(req LabelNodeRequest) error
	CreateNamespace(req CreateNamespaceRequest) error
	DeleteNamespace(req DeleteNamespaceRequest) error
	CreateSecret(req CreateSecretRequest) error
	DeleteSecret(req DeleteSecretRequest) error
	GetNodes() (GetNodesResponse, error)
	GetNodesWithLabels(req GetNodesWithLabelsRequest) (GetNodesResponse, error)
	GetResources(req GetResourcesRequest) (GetResourcesResponse, error)
	DeleteResource(req DeleteResourceRequest) error
	GetContainerLogs(namespace, podName, containerName string) ([]byte, error)
	DeletePVCsInNamespace(req DeletePVCsInNamespaceRequest) error
	GetIngress(name, namespace string) (IngressEntry, error)
	GetIngressAll(namespace string) ([]IngressEntry, error)
	ListPods(namespace string) ([]Pod, error)
	ListPodsByLabel(namespace, labelSelector string) ([]Pod, error)
	ListPodsByPattern(namespace, pattern string) ([]Pod, error)
	GetNamespaceEvents(namespace string) ([]byte, error)
	GetPodSpec(namespace, podName string) ([]byte, error)
	GetPodContainers(namespace, podName string) ([]Container, error)
	GetPodStatus(namespace, podName string) (string, error)
	PortForward(ctx context.Context, req PortForwardRequest) error
}

type KubeOption func(c *client)

func WithConfigPath(path string) KubeOption {
	return func(c *client) {
		log.Debug(fmt.Sprintf("kubectl::setting configpath to %s", path))
		c.configPath = path
	}
}

func NewClient(options ...KubeOption) (Client, error) {
	client := &client{}
	for _, o := range options {
		o(client)
	}

	if exec.DefaultExecMode == "dry-run" {
		return &mockClient{client: *client}, nil
	}

	// Validate kubeconfig only for the real client.
	if client.configPath != "" {
		if _, err := os.Stat(client.configPath); os.IsNotExist(err) {
			return nil, fmt.Errorf("kubeconfig path does not exist: %s", client.configPath)
		}
	}

	return client, nil
}

type client struct {
	configPath     string
	clusterContext string
}

type mockClient struct {
	client
}

func (c client) Exec(flags ...string) (stdout, stderr []byte, err error) {
	return c.ExecWithStdin(nil, flags...)
}

func (c client) ExecWithStdin(stdin io.Reader, flags ...string) (stdOut, stdErr []byte, err error) {
	// TODO acwrenn
	// This is not good but need to make var interpolation work for tonight.
	if c.clusterContext != "" {
		flags = append(flags, fmt.Sprintf("--context=%s", c.clusterContext))
	}
	cmd := exec.Command("bash", "-c", strings.Join(append([]string{"kubectl"}, flags...), " "))
	cmd.Env = append(cmd.Env, os.Environ()...)
	if c.configPath != "" {
		cmd.Env = append(cmd.Env, fmt.Sprintf("KUBECONFIG=%s", c.configPath))
	}
	if stdin != nil {
		cmd.Stdin = stdin
	}

	stdout := bytes.NewBuffer(make([]byte, 0))
	stderr := bytes.NewBuffer(make([]byte, 0))
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// execAsync executes a kubectl command asynchronously with the provided context.
// It returns the started command and an error if the command fails to start.
// The caller is responsible for waiting on the command to complete.
func (c client) execAsync(ctx context.Context, flags ...string) (*exec.Cmd, error) {
	if c.clusterContext != "" {
		flags = append(flags, fmt.Sprintf("--context=%s", c.clusterContext))
	}
	cmdStr := strings.Join(append([]string{"kubectl"}, flags...), " ")
	cmd := exec.CommandContext(ctx, "bash", "-c", cmdStr)
	cmd.Env = append(cmd.Env, os.Environ()...)
	if c.configPath != "" {
		cmd.Env = append(cmd.Env, fmt.Sprintf("KUBECONFIG=%s", c.configPath))
	}

	// Set stdout and stderr to log streams
	cmd.Stdout = log.StdoutStream()
	cmd.Stderr = log.StderrStream()

	// Start the command asynchronously
	err := cmd.Start()
	if err != nil {
		return nil, fmt.Errorf("failed to start kubectl command: %w", err)
	}

	return cmd, nil
}

type ApplyByManifestRequest struct {
	ManifestPath string
	Namespace    string
	// ServerSide avoids the last-applied annotation size limit for CRDs.
	ServerSide bool
}

func (c client) ApplyByManifest(req ApplyByManifestRequest) error {
	// Create namespace if it doesn't exist
	if req.Namespace != "" {
		if err := c.CreateNamespace(CreateNamespaceRequest{
			Namespace: req.Namespace,
		}); err != nil {
			log.Warn("kubectl namespace create failed", "stderr", err.Error())
			return err
		}
	}

	flags := []string{"apply", "-f", req.ManifestPath}
	if req.ServerSide {
		flags = append(flags, "--server-side")
	}
	if req.Namespace != "" {
		flags = append(flags, "-n", req.Namespace)
	}
	_, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn("kubectl apply failed", "stderr", string(se))
		return err
	}
	return nil
}

type DeleteByManifestRequest struct {
	ManifestPath string
	Namespace    string
}

func (c client) DeleteByManifest(req DeleteByManifestRequest) error {
	flags := []string{"delete", "-f", req.ManifestPath}
	if req.Namespace != "" {
		flags = append(flags, "-n", req.Namespace)
	}
	_, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn("kubectl delete failed", "stderr", string(se))
		return err
	}
	return nil
}

type LabelNodeRequest struct {
	Node  string
	Label string
}

func (c client) LabelNode(req LabelNodeRequest) error {
	flags := []string{"label", "nodes", req.Node, req.Label}
	_, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn("kubectl label node failed", "stderr", string(se))
		return err
	}
	return nil
}

type CreateNamespaceRequest struct {
	Namespace   string
	Labels      map[string]string
	Annotations map[string]string
}

func (c client) CreateNamespace(req CreateNamespaceRequest) error {
	so, se, err := c.Exec("create", "namespace", req.Namespace, "--dry-run=client", "-o", "json")
	if err != nil {
		log.Warn("kubectl namespace dry run failed", "stderr", string(se))
		return err
	}
	_, se, err = c.ExecWithStdin(bytes.NewBuffer(so), "apply", "-f", "-")
	if err != nil {
		log.Warn("kubectl namespace create failed failed", "stderr", string(se))
		return err
	}
	for _, key := range sortedMapKeys(req.Labels) {
		_, se, err = c.Exec("label", "namespace", req.Namespace, key+"="+req.Labels[key], "--overwrite")
		if err != nil {
			log.Warn("kubectl namespace label failed", "stderr", string(se))
			return err
		}
	}
	for _, key := range sortedMapKeys(req.Annotations) {
		_, se, err = c.Exec("annotate", "namespace", req.Namespace, key+"="+req.Annotations[key], "--overwrite")
		if err != nil {
			log.Warn("kubectl namespace annotation failed", "stderr", string(se))
			return err
		}
	}
	return nil
}

func sortedMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

type DeleteNamespaceRequest struct {
	Namespace string
}

func (c client) DeleteNamespace(req DeleteNamespaceRequest) error {
	// Use non-blocking delete to avoid hangs on stuck terminating namespaces
	// --ignore-not-found avoids failing if namespace is already gone
	// --wait=false returns immediately without waiting for all resources to terminate
	// --timeout provides an upper bound for kubectl client-side operations
	_, se, err := c.Exec("delete", "namespace", req.Namespace, "--ignore-not-found=true", "--wait=false", "--timeout=120s")
	if err != nil {
		log.Warn("kubectl namespace delete failed", "stderr", string(se))
		return err
	}
	return nil
}

type CreateSecretRequest struct {
	Name       string
	Namespace  string
	SecretType string
	Args       map[string]string
	Files      map[string]string
}

func (c client) CreateSecret(req CreateSecretRequest) error {
	argStrs := []string{}
	// For generic secrets, use --from-literal=key=value
	// For docker-registry secrets, use --key=value (e.g., --docker-server=...)
	argKeys := make([]string, 0, len(req.Args))
	for key := range req.Args {
		argKeys = append(argKeys, key)
	}
	sort.Strings(argKeys)
	if req.SecretType == "generic" {
		for _, key := range argKeys {
			value := req.Args[key]
			argStrs = append(argStrs, "--from-literal", fmt.Sprintf("'%s=%s'", key, value))
		}
	} else {
		for _, key := range argKeys {
			value := req.Args[key]
			argStrs = append(argStrs, fmt.Sprintf("--%s='%s'", key, value))
		}
	}
	fileKeys := make([]string, 0, len(req.Files))
	for key := range req.Files {
		fileKeys = append(fileKeys, key)
	}
	sort.Strings(fileKeys)
	for _, key := range fileKeys {
		value := req.Files[key]
		argStrs = append(argStrs, "--from-file", fmt.Sprintf("'%s=%s'", key, value))
	}

	flags := []string{"create", "secret", req.SecretType, req.Name, "--dry-run=client", "-o", "json"}
	flags = append(flags, argStrs...)
	if req.Namespace != "" {
		flags = append(flags, "-n", req.Namespace)
	}

	so, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn("kubectl secret create dry run failed", "stderr", string(se))
		return err
	}
	_, se, err = c.ExecWithStdin(bytes.NewBuffer(so), "apply", "-f", "-")
	if err != nil {
		log.Warn("kubectl secret create failed failed", "stderr", string(se))
		return err
	}
	return nil
}

type DeleteSecretRequest struct {
	Name      string
	Namespace string
}

func (c client) DeleteSecret(req DeleteSecretRequest) error {
	flags := []string{"delete", "secret", req.Name}
	if req.Namespace != "" {
		flags = append(flags, "-n", req.Namespace)
	}
	_, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn("kubectl namespace delete failed", "stderr", string(se))
		return err
	}
	return nil
}

type GetNodesResponse struct {
	Items []Node `json:"items"`
}

func (c client) getResources(name, namespace string, out interface{}) error {
	flags := []string{"get", name, "-o", "json"}
	if namespace != "" {
		flags = append(flags, "-n", namespace)
	}
	so, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn("kubectl get nodes failed", "stderr", string(se))
		return err
	}

	err = json.Unmarshal(so, out)
	if err != nil {
		return fmt.Errorf("failed to parse get %s response: %w", name, err)
	}
	return nil
}

func (c client) getResourcesWithSelector(name, namespace, labelSelector string, out interface{}) error {
	flags := []string{"get", name, "-o", "json"}
	if namespace != "" {
		flags = append(flags, "-n", namespace)
	}
	if labelSelector != "" {
		flags = append(flags, "-l", labelSelector)
	}
	so, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn("kubectl get resources with selector failed", "stderr", string(se))
		return err
	}

	err = json.Unmarshal(so, out)
	if err != nil {
		return fmt.Errorf("failed to parse get %s response: %w", name, err)
	}
	return nil
}

func (c client) GetNodes() (GetNodesResponse, error) {
	o := GetNodesResponse{}
	err := c.getResources("nodes", "", &o)
	return o, err
}

type GetNodesWithLabelsRequest struct {
	LabelSelector string // e.g., "NodeGroup=gpu" or "NodeGroup=gpu,zone=us-west-1"
}

func (c client) GetNodesWithLabels(req GetNodesWithLabelsRequest) (GetNodesResponse, error) {
	o := GetNodesResponse{}
	err := c.getResourcesWithSelector("nodes", "", req.LabelSelector, &o)
	return o, err
}

type GetResourcesRequest struct {
	Name      string
	Namespace string
}

type GetResourcesResponse struct {
	Items []GenericResource `json:"items"`
}

func (c client) GetResources(req GetResourcesRequest) (GetResourcesResponse, error) {
	o := GetResourcesResponse{}
	err := c.getResources(req.Name, req.Namespace, &o)
	return o, err
}

func (c client) deleteResource(recName, name, namespace string) error {
	flags := []string{"delete", recName, name}
	if namespace != "" {
		flags = append(flags, "-n", namespace)
	}
	_, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn(fmt.Sprintf("kubectl delete %s/%s failed:\n%s", recName, name, string(se)))
		return err
	}

	return nil
}

type DeleteResourceRequest struct {
	ResourceName string
	Name         string
	Namespace    string
}

func (c client) DeleteResource(req DeleteResourceRequest) error {
	err := c.deleteResource(req.ResourceName, req.Name, req.Namespace)
	return err
}

func (c client) GetContainerLogs(namespace, podName, containerName string) ([]byte, error) {
	args := []string{
		"logs",
		podName,
		"-n", namespace,
	}
	if containerName != "" {
		args = append(args, "-c", containerName)
	}

	stdout, stderr, err := c.Exec(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get container logs: %w\nstderr: %s", err, stderr)
	}

	return stdout, nil
}

type DeletePVCsInNamespaceRequest struct {
	Namespace string
}

// DeletePVCsInNamespace deletes all PersistentVolumeClaims in the specified namespace.
func (c client) DeletePVCsInNamespace(req DeletePVCsInNamespaceRequest) error {
	flags := []string{"delete", "pvc", "--all"}
	if req.Namespace != "" {
		flags = append(flags, "-n", req.Namespace)
	}
	// Use --ignore-not-found to avoid erroring if none exist
	flags = append(flags, "--ignore-not-found=true")
	_, se, err := c.Exec(flags...)
	if err != nil {
		log.Warn("kubectl delete pvc failed", "stderr", string(se))
		return err
	}
	return nil
}
