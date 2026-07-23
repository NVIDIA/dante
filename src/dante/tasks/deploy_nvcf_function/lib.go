// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_function

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nvcf"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nvcf_function/types"
)

const (
	TaskName    = "deploy-nvcf-function"
	Description = "Deploys NVCF function to clusters"
	maxRetries  = 10
	retryDelay  = 5 * time.Second
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployNvcfFunction,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t *Task) GetName() string {
	return TaskName
}

func (t *Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DeployNvcfFunction skipped")
		return results, nil
	}

	functionID := t.conf.FunctionID

	// Check create-nvcf-function results
	if functionID == "" && results.CreateNvcfFunction != nil {
		functionID = results.CreateNvcfFunction.NVCFFunctionID
		log.Debug(fmt.Sprintf("Using function ID from create-nvcf-function results: %s", functionID))
	}

	if functionID == "" {
		return results, fmt.Errorf("function ID not provided and not found in create-nvcf-function results")
	}

	versionID := t.conf.VersionID

	// Check create-nvcf-function results
	if versionID == "" && results.CreateNvcfFunction != nil && results.CreateNvcfFunction.NVCFVersionID != "" {
		versionID = results.CreateNvcfFunction.NVCFVersionID
		log.Debug(fmt.Sprintf("Using version ID from create-nvcf-function results: %s", versionID))
	}

	if versionID == "" {
		return results, fmt.Errorf("version ID not provided and not found in create-nvcf-function results")
	}

	// Create NVCF client
	nvcfClient := nvcf.NewClient(t.workflowConf.NVCF, t.workflowConf.NGC, results)

	// Convert deployment specification to NVCF format
	specs := make([]nvcf.DeploymentSpecification, 1)
	spec := t.conf.DeploymentSpecification
	minIn, err := strconv.Atoi(spec.MinInstances)
	if err != nil {
		return results, fmt.Errorf("failed to convert min instances to int: %w", err)
	}
	maxIn, err := strconv.Atoi(spec.MaxInstances)
	if err != nil {
		return results, fmt.Errorf("failed to convert max instances to int: %w", err)
	}

	specs[0] = nvcf.DeploymentSpecification{
		GPU:                   spec.GPU,
		InstanceType:          spec.InstanceType,
		MinInstances:          minIn,
		MaxInstances:          maxIn,
		MaxRequestConcurrency: spec.MaxRequestConcurrency,
		Regions:               spec.Regions,
		Clusters:              spec.Clusters,
		Attributes:            spec.Attributes,
	}

	_, err = nvcfClient.GetDeployment(nvcf.GetDeploymentRequest{
		FunctionID: functionID,
		VersionID:  versionID,
	})
	if errors.Is(err, nvcf.ErrNotFound) {
		// This means we need to deploy the function, continue with the task
	} else if err != nil {
		return results, fmt.Errorf("failed to check if function is deployed: %w", err)
	} else {
		goto WaitDeploy
	}

	if t.conf.SkipDeploymentSpecValidation {
		goto Deploy
	}

	for attempt := 1; attempt <= maxRetries; attempt++ {
		// Get cluster groups
		clusterGroups, err := nvcfClient.GetClusterGroups()
		if err != nil {
			if attempt < maxRetries {
				log.Notice(fmt.Sprintf("Failed to get cluster groups (attempt %d/%d): %s - retrying in %s...", attempt, maxRetries, err, retryDelay))
				time.Sleep(retryDelay)
				continue
			}
			return results, fmt.Errorf("failed to get cluster groups after %d attempts: %w", maxRetries, err)
		}

		// Validate all specs
		var validationErr error
		for _, spec := range specs {
			if err := nvcfClient.ValidateDeploymentSpecification(spec, clusterGroups); err != nil {
				validationErr = err
				break
			}
		}

		if validationErr == nil {
			// All validations passed, we can proceed
			break
		}

		if attempt < maxRetries {
			log.Notice(fmt.Sprintf("Failed to validate deployment specifications (attempt %d/%d), retrying in %s...", attempt, maxRetries, retryDelay))
			time.Sleep(retryDelay)
			continue
		}
		return results, fmt.Errorf("invalid deployment specification after %d attempts: %w", maxRetries, validationErr)
	}

Deploy:
	log.Notice(fmt.Sprintf("Deploying function %s version %s", functionID, versionID))
	if err := nvcfClient.DeployFunction(nvcf.DeployFunctionRequest{
		FunctionID: functionID,
		VersionID:  versionID,
		Specs:      specs,
	}); err != nil {
		log.Notice("Failed: failed to deploy function")
		return results, fmt.Errorf("failed to deploy function: %w", err)
	}

WaitDeploy:

	ctx := stats.StartTrace("nvcf_deploying_function",
		stats.WithTraceUnit("s"),
		stats.WithTraceBuckets([]float64{
			10,   // 10 seconds
			30,   // 30 seconds
			60,   // 1 minute
			240,  // 4 minutes
			300,  // 5 minutes
			600,  // 10 minutes
			1200, // 20 minutes
			1800,
		}))

	if err := nvcfClient.WaitForFunctionDeployment(functionID, versionID); err != nil {
		log.Notice("Failed: failed while waiting for function deployment")
		return results, fmt.Errorf("failed while waiting for function deployment: %w", err)
	}
	stats.StopTrace(ctx)

	return results, nil
}
