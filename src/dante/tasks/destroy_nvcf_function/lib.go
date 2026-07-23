// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_function

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nvcf"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nvcf_function/types"
)

const (
	TaskName    = "destroy-nvcf-function"
	Description = "Destroys NVCF function from service"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DestroyNvcfFunction,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t *Task) GetName() string {
	return TaskName
}

func (t *Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DestroyNvcfFunction skipped")
		return r, nil
	}

	nvcfClient := nvcf.NewClient(t.workflowConf.NVCF, t.workflowConf.NGC, r)

	// Determine function ID and version ID
	functionID := t.conf.FunctionID
	versionID := t.conf.VersionID
	functionName := t.conf.FunctionName

	// Check create-nvcf-function results
	if functionID == "" && r.CreateNvcfFunction != nil {
		functionID = r.CreateNvcfFunction.NVCFFunctionID
		log.Debug(fmt.Sprintf("Using function ID from create-nvcf-function results: %s", functionID))
	}

	if versionID == "" && r.CreateNvcfFunction != nil && r.CreateNvcfFunction.NVCFVersionID != "" {
		versionID = r.CreateNvcfFunction.NVCFVersionID
		log.Debug(fmt.Sprintf("Using version ID from create-nvcf-function results: %s", versionID))
	}

	// If we have both function ID and version ID and NOT destroying all, delete directly
	if !t.conf.DestroyAll && functionID != "" && versionID != "" {
		log.Notice(fmt.Sprintf("Deleting NVCF function %s version %s", functionID, versionID))
		deleteFunctionRequest := nvcf.DeleteFunctionRequest{
			FunctionID:        functionID,
			FunctionVersionID: versionID,
		}
		_, err := nvcfClient.DeleteFunction(deleteFunctionRequest)
		if err != nil {
			return r, fmt.Errorf("failed to delete function %s, version %s: %w", functionID, versionID, err)
		}
		log.Notice(fmt.Sprintf("OK: Deleted function %s, version %s", functionID, versionID))
		log.Notice("Total functions deleted: 1")
		return r, nil
	}

	// Validation before listing
	if !t.conf.DestroyAll && functionName == "" {
		return r, fmt.Errorf("function ID/version ID or function name not provided and not found in task results")
	}

	// List functions for DestroyAll or Search-by-Name
	if t.conf.DestroyAll {
		log.Notice("Destroying ALL NVCF functions")
	} else {
		log.Notice(fmt.Sprintf("Searching for NVCF function by name: %s", functionName))
	}

	listFunctionsRequest := nvcf.ListFunctionsRequest{}
	listFunctionsResponse, err := nvcfClient.ListFunctions(listFunctionsRequest)
	if err != nil {
		return r, fmt.Errorf("failed NVCF ListFunctions: %w", err)
	}

	deletedCount := 0
	for _, function := range listFunctionsResponse.Functions {
		shouldDelete := false
		if t.conf.DestroyAll {
			shouldDelete = true
		} else if function.Name == functionName {
			shouldDelete = true
		}

		if shouldDelete {
			deleteFunctionRequest := nvcf.DeleteFunctionRequest{
				FunctionID:        function.ID,
				FunctionVersionID: function.VersionID,
			}
			log.Debug(fmt.Sprintf("Deleting function %s (ID: %s, Version: %s)", function.Name, function.ID, function.VersionID))
			_, err := nvcfClient.DeleteFunction(deleteFunctionRequest)
			if err != nil {
				return r, fmt.Errorf("failed to delete function %s (ID: %s, Version: %s): %w", function.Name, function.ID, function.VersionID, err)
			}
			log.Notice(fmt.Sprintf("OK: Deleted function %s (ID: %s, Version: %s)", function.Name, function.ID, function.VersionID))
			deletedCount++

			// If searching by name, we stop after the first match
			if !t.conf.DestroyAll {
				break
			}
		}
	}

	log.Notice(fmt.Sprintf("Total functions deleted: %d", deletedCount))

	// Handle case where name wasn't found
	if !t.conf.DestroyAll && deletedCount == 0 {
		log.Notice(fmt.Sprintf("OK: Function %s does not exist (already deleted or never created)", functionName))
	}

	return r, nil
}
