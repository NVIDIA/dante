// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_classes

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_storage_classes/types"
	"gopkg.in/yaml.v3"
)

const (
	// DefaultAWSStorageClassName is the default storage class name for AWS
	DefaultAWSStorageClassName = "gp3"
)

func (t Task) runAWS(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// Use configured name or default
	storageClassName := t.conf.Name
	if storageClassName == "" {
		storageClassName = DefaultAWSStorageClassName
	}

	// Wait for AWS EBS CSI driver to be installed and ready
	if err := t.waitForEBSCSIDriver(k); err != nil {
		return r, err
	}

	// Check if storage class already exists
	_, _, err = k.Exec("get", "storageclass", storageClassName)
	if err == nil {
		log.Notice("OK: StorageClass already exists", "name", storageClassName)
		r.DeployStorageClasses = &types.Result{
			DefaultStorageClass: storageClassName,
		}
		return r, nil
	}

	// Build default storage class spec
	storageClass := map[string]any{
		"apiVersion": "storage.k8s.io/v1",
		"kind":       "StorageClass",
		"metadata": map[string]any{
			"name": storageClassName,
		},
		"provisioner":       "ebs.csi.aws.com",
		"volumeBindingMode": "WaitForFirstConsumer",
		"parameters": map[string]any{
			"type":      "gp3",
			"encrypted": "true",
		},
	}

	// Merge user overrides (user values win)
	if len(t.conf.Values) > 0 {
		storageClass = tasks.DeepMerge(storageClass, t.conf.Values)
		log.Info("Applied storage class value overrides", "overrides", t.conf.Values)
	}

	// Marshal to YAML
	manifestBytes, err := yaml.Marshal(storageClass)
	if err != nil {
		return r, fmt.Errorf("failed to marshal storage class manifest: %w", err)
	}
	manifest := string(manifestBytes)

	_, se, err := k.ExecWithStdin(strings.NewReader(manifest), "apply", "-f", "-")
	if err != nil {
		return r, fmt.Errorf("failed to create StorageClass %s: %w\nstderr: %s", storageClassName, err, se)
	}
	log.Notice("OK: Created StorageClass", "name", storageClassName)

	r.DeployStorageClasses = &types.Result{
		DefaultStorageClass: storageClassName,
	}
	return r, nil
}

// waitForEBSCSIDriver waits for the AWS EBS CSI driver to be installed and ready.
func (t Task) waitForEBSCSIDriver(k kubectl.Client) error {
	// Check if the driver components exist (deployment and daemonset)
	_, _, err := k.Exec("get", "deployment", "ebs-csi-controller", "-n", "kube-system")
	if err != nil {
		return fmt.Errorf("EBS CSI controller not found in kube-system; cannot create StorageClass")
	}
	_, _, err = k.Exec("get", "daemonset", "ebs-csi-node", "-n", "kube-system")
	if err != nil {
		return fmt.Errorf("EBS CSI node daemonset not found in kube-system; cannot create StorageClass")
	}

	// Wait for both to be ready
	rolloutTimeout := fmt.Sprintf("%ds", t.conf.AWS.EBSCSIRolloutTimeoutSeconds)

	// Controller deployment rollout
	_, se, err := k.Exec("rollout", "status", "deployment/ebs-csi-controller", "-n", "kube-system", "--timeout", rolloutTimeout)
	if err != nil {
		return fmt.Errorf("EBS CSI controller not ready within timeout: %w\nstderr: %s", err, se)
	}

	// Node daemonset readiness via rollout status
	_, se, err = k.Exec("rollout", "status", "daemonset/ebs-csi-node", "-n", "kube-system", "--timeout", rolloutTimeout)
	if err != nil {
		return fmt.Errorf("EBS CSI node daemonset not ready within timeout: %w\nstderr: %s", err, se)
	}

	log.Notice("EBS CSI driver is installed and ready")
	return nil
}
