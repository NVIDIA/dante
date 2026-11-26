// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package add_nvcf_container_registries

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nvcf"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/add_nvcf_container_registries/types"
)

const (
	TaskName    = "add-nvcf-container-registries"
	Description = "Adds container registries to NVCF if not already present"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.AddNvcfContainerRegistries,
		workflowConf: conf,
	}
	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: AddNvcfContainerRegistries skipped")
		return r, nil
	}

	nvcfClient := nvcf.NewClient(t.workflowConf.NVCF, t.workflowConf.NGC, r)

	// List existing container registries
	log.Info("Listing existing NVCF container registries...")
	existingRegistries, err := nvcfClient.ListContainerRegistries()
	if err != nil {
		return r, fmt.Errorf("failed to list container registries: %w", err)
	}

	// Log existing registries at info level
	if len(existingRegistries.Registries) == 0 {
		log.Info("No existing container registries found")
	} else {
		log.Info(fmt.Sprintf("Found %d existing container registries:", len(existingRegistries.Registries)))
		for _, reg := range existingRegistries.Registries {
			log.Info(fmt.Sprintf("  - %s (%s)", reg.Name, reg.URL))
		}
	}

	// Build a set of existing name+URL combos for quick lookup
	type registryKey struct{ name, url string }
	existingRegistryKeys := make(map[registryKey]bool)
	for _, reg := range existingRegistries.Registries {
		existingRegistryKeys[registryKey{reg.Name, reg.URL}] = true
	}

	result := &types.Result{}

	// Add registries that are not already present
	for _, reg := range t.conf.ContainerRegistries {
		if existingRegistryKeys[registryKey{reg.Name, reg.URL}] {
			log.Info(fmt.Sprintf("Container registry %q (%s) already exists, skipping", reg.Name, reg.URL))
			result.ExistingRegistries = append(result.ExistingRegistries, reg.URL)
			continue
		}

		log.Info(fmt.Sprintf("Adding container registry %q (%s)...", reg.Name, reg.URL))
		err := nvcfClient.AddContainerRegistry(nvcf.AddContainerRegistryRequest{
			Name:     reg.Name,
			URL:      reg.URL,
			Username: reg.Username,
			Password: reg.Password,
		})
		if err != nil {
			return r, fmt.Errorf("failed to add container registry %q: %w", reg.Name, err)
		}
		log.Notice(fmt.Sprintf("OK: Added container registry %q (%s)", reg.Name, reg.URL))
		result.AddedRegistries = append(result.AddedRegistries, reg.URL)
	}

	log.Notice(fmt.Sprintf("OK: %d registries added, %d already existed",
		len(result.AddedRegistries), len(result.ExistingRegistries)))

	r.AddNvcfContainerRegistries = result
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
