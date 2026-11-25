// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package assets stages reviewed RMS charts and private simulator registry auth.
package assets

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	types "github.com/nvidia/dante/src/dante/pkg/dsx/assets/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

const ownerKey = "dante.nvidia.com/component"
const ownerValue = "rms-stratumsim-assets"
const managedKey = "app.kubernetes.io/managed-by"

type Cluster interface {
	Get(context.Context, string, string, string) (map[string]any, error)
	Apply(context.Context, map[string]any) error
	EnsureNamespace(context.Context, string) error
}

type Stager interface {
	Stage(context.Context, string, []byte) error
}

type Request struct {
	WorkspaceDir, ChartArchive, ChartPath, RegistryConfigFile, ImagePullSecret string
	Namespaces                                                                 []string
	TimeoutSeconds                                                             int
}

type Client struct {
	Kube   Cluster
	Stager Stager
	DryRun bool
}

func NewClient(cluster Cluster, client dantessh.Client, dryRun bool) *Client {
	return &Client{Kube: cluster, Stager: sshStager{client: client}, DryRun: dryRun}
}

func (c *Client) Prepare(ctx context.Context, req Request) (types.Result, error) {
	var err error
	if req, err = normalize(req); err != nil {
		return types.Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return types.Result{}, err
	}
	archive, err := readWorkspaceFile(req.WorkspaceDir, req.ChartArchive, MaxChartBytes)
	if err != nil {
		return types.Result{}, fmt.Errorf("chart_archive: %w", err)
	}
	if err := ValidateChartArchive(archive); err != nil {
		return types.Result{}, err
	}
	var config []byte
	if req.RegistryConfigFile != "" {
		input, err := readWorkspaceFile(req.WorkspaceDir, req.RegistryConfigFile, MaxRegistryConfigBytes)
		if err != nil {
			return types.Result{}, fmt.Errorf("registry_config_file: %w", err)
		}
		config, err = registryConfig(input)
		if err != nil {
			return types.Result{}, err
		}
	}
	result := types.Result{ChartPath: req.ChartPath, ChartSHA256: fmt.Sprintf("%x", sha256.Sum256(archive)), Planned: c.DryRun}
	if len(config) > 0 {
		for _, namespace := range req.Namespaces {
			result.Secrets = append(result.Secrets, types.Secret{Namespace: namespace, Name: req.ImagePullSecret, Action: "planned"})
		}
	}
	if c.DryRun {
		if err := ctx.Err(); err != nil {
			return types.Result{}, err
		}
		return result, danteexec.RecordActionEvent("prepare RMS chart and simulator image-pull Secrets", result)
	}
	if c.Stager == nil || len(config) > 0 && c.Kube == nil {
		return types.Result{}, errors.New("asset staging and registry reconciliation clients are required")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(req.TimeoutSeconds)*time.Second)
	defer cancel()
	existing := map[string]map[string]any{}
	log.Info("Checking simulator registry Secret ownership", "namespaces", len(result.Secrets))
	// Inspect every destination before staging or changing any namespace.
	for _, secret := range result.Secrets {
		object, err := c.Kube.Get(ctx, secret.Namespace, "secret", secret.Name)
		if err != nil {
			return types.Result{}, errors.New("cannot inspect image-pull Secret ownership")
		}
		if object != nil && (field(object, "metadata", "labels", managedKey) != "DANTE" || field(object, "metadata", "labels", ownerKey) != ownerValue) {
			return types.Result{}, fmt.Errorf("refusing to adopt image-pull Secret %s/%s", secret.Namespace, secret.Name)
		}
		existing[secret.Namespace] = object
	}
	log.Info("Staging RMS Helm chart", "path", req.ChartPath, "sha256", result.ChartSHA256)
	if err := c.Stager.Stage(ctx, req.ChartPath, archive); err != nil {
		return types.Result{}, fmt.Errorf("stage RMS chart: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(config)
	for i, secret := range result.Secrets {
		log.Info("Reconciling simulator registry Secret", "namespace", secret.Namespace, "name", secret.Name)
		object := existing[secret.Namespace]
		if object != nil && field(object, "type") == "kubernetes.io/dockerconfigjson" && field(object, "data", ".dockerconfigjson") == encoded {
			result.Secrets[i].Action = "reused"
			continue
		}
		if err := c.Kube.EnsureNamespace(ctx, secret.Namespace); err != nil {
			return types.Result{}, errors.New("cannot prepare image-pull Secret namespace")
		}
		object = map[string]any{
			"apiVersion": "v1", "kind": "Secret",
			"metadata": map[string]any{"name": secret.Name, "namespace": secret.Namespace, "labels": map[string]any{managedKey: "DANTE", ownerKey: ownerValue}},
			"type":     "kubernetes.io/dockerconfigjson", "data": map[string]any{".dockerconfigjson": encoded},
		}
		if err := c.Kube.Apply(ctx, object); err != nil {
			return types.Result{}, errors.New("cannot reconcile image-pull Secret; credentials and server output withheld")
		}
		result.Secrets[i].Action = "created"
		if existing[secret.Namespace] != nil {
			result.Secrets[i].Action = "updated"
		}
	}
	return result, nil
}

func field(object map[string]any, keys ...string) any {
	var value any = object
	for _, key := range keys {
		mapping, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = mapping[key]
	}
	return value
}
