// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_container_registries

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nvcf"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nvcf_container_registries/types"
)

const (
	TaskName    = "destroy-nvcf-container-registries"
	Description = "Removes NVCF container registries if present"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DestroyNvcfContainerRegistries,
		workflowConf: conf,
	}
	return t, nil
}

func logRegistries(label string, registries *nvcf.ListContainerRegistriesResponse) {
	if len(registries.Registries) == 0 {
		log.Info(fmt.Sprintf("%s: no container registries found", label))
		return
	}

	log.Info(fmt.Sprintf("%s: found %d container registries", label, len(registries.Registries)))
	for _, reg := range registries.Registries {
		log.Info(fmt.Sprintf("  - %s (%s) id=%s", reg.Name, reg.URL, reg.ID))
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DestroyNvcfContainerRegistries skipped")
		return r, nil
	}

	nvcfClient := nvcf.NewClient(t.workflowConf.NVCF, t.workflowConf.NGC, r)
	result := &types.Result{}

	log.Info("Listing existing NVCF container registries before removal...")
	before, err := nvcfClient.ListContainerRegistries()
	if err != nil {
		return r, fmt.Errorf("failed to list container registries before removal: %w", err)
	}
	logRegistries("Before cleanup", before)

	for _, requested := range t.conf.ContainerRegistries {
		existing, err := nvcf.FindContainerRegistry(before.Registries, nvcf.FindContainerRegistryRequest{Name: requested.Name, URL: requested.URL})
		if err != nil {
			return r, fmt.Errorf("failed to normalize requested registry %q (%s): %w", requested.Name, requested.URL, err)
		}

		if existing == nil {
			log.Info(fmt.Sprintf("Container registry %q (%s) already absent", requested.Name, requested.URL))
			result.MissingRegistries = append(result.MissingRegistries, requested.URL)
			continue
		}

		log.Info(fmt.Sprintf("Removing container registry %q (%s) id=%s", existing.Name, existing.URL, existing.ID))
		if err := nvcfClient.DeleteContainerRegistry(existing.ID); err != nil {
			return r, fmt.Errorf("failed to remove registry %q (%s): %w", requested.Name, requested.URL, err)
		}
		log.Notice(fmt.Sprintf("OK: Removed container registry %q (%s)", existing.Name, existing.URL))
		result.RemovedRegistries = append(result.RemovedRegistries, existing.URL)
	}

	log.Info("Listing existing NVCF container registries after removal...")
	after, err := nvcfClient.ListContainerRegistries()
	if err != nil {
		return r, fmt.Errorf("failed to list container registries after removal: %w", err)
	}
	logRegistries("After cleanup", after)

	for _, requested := range t.conf.ContainerRegistries {
		existing, err := nvcf.FindContainerRegistry(after.Registries, nvcf.FindContainerRegistryRequest{Name: requested.Name, URL: requested.URL})
		if err != nil {
			return r, fmt.Errorf("failed to verify requested registry %q (%s): %w", requested.Name, requested.URL, err)
		}
		if existing != nil {
			return r, fmt.Errorf("registry %q (%s) is still present after cleanup", requested.Name, requested.URL)
		}
	}

	log.Notice(fmt.Sprintf("OK: %d registries removed, %d already absent",
		len(result.RemovedRegistries), len(result.MissingRegistries)))

	r.DestroyNvcfContainerRegistries = result
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
