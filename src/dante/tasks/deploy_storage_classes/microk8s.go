// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_classes

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_storage_classes/types"
)

const (
	// Microk8sHostpathStorageClassName is the default storage class for MicroK8s
	Microk8sHostpathStorageClassName = "microk8s-hostpath"
)

func (t Task) runMicrok8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	// MicroK8s comes with microk8s-hostpath storage class by default
	// Just use it as the default storage class
	log.Notice("OK: Using default MicroK8s storage class", "storageClass", Microk8sHostpathStorageClassName)

	storageClass := t.conf.Name
	if storageClass == "" {
		storageClass = Microk8sHostpathStorageClassName
	}

	r.DeployStorageClasses = &types.Result{
		DefaultStorageClass: storageClass,
	}
	return r, nil
}
