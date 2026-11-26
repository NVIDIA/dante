// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

type CreateFunctionRequest struct {
	Name                  string
	InferenceURL          string
	InferencePort         int
	ControlServerPort     int
	ContainerImage        string
	ContainerEnv          []ContainerEnv
	ContainerSecret       []ContainerSecret
	StreamingFunctionName string
	LogsTelemetryID       string
	MetricsTelemetryID    string
}

type ContainerEnv struct {
	Key   string
	Value string
}

type ContainerSecret struct {
	Name  string
	Value string
}

type CreateFunctionResponse struct {
	FunctionID string
	VersionID  string
}

type Function struct {
	ID                      string `json:"id"`
	NCAID                   string `json:"ncaId"`
	VersionID               string `json:"versionId"`
	Name                    string `json:"name"`
	Status                  string `json:"status"`
	OwnedByDifferentAccount bool   `json:"ownedByDifferentAccount"`
	APIBodyFormat           string `json:"apiBodyFormat"`
	HealthURI               string `json:"healthUri"`
	CreatedAt               string `json:"createdAt"`
	Description             string `json:"description"`
	Health                  Health `json:"health"`
	FunctionType            string `json:"functionType"`
}

type Health struct {
	Protocol           string `json:"protocol"`
	URI                string `json:"uri"`
	Port               int    `json:"port"`
	Timeout            string `json:"timeout"`
	ExpectedStatusCode int    `json:"expectedStatusCode"`
}

type DeleteFunctionRequest struct {
	FunctionID        string `json:"functionId"`
	FunctionVersionID string `json:"functionVersionId"`
}

type DeleteFunctionResponse struct{}

func (c *Client) CreateFunction(req CreateFunctionRequest) (*CreateFunctionResponse, error) {
	requestBody := map[string]interface{}{
		"name":          req.StreamingFunctionName,
		"inferenceUrl":  req.InferenceURL,
		"inferencePort": req.InferencePort,
		"health": map[string]interface{}{
			"protocol":           "HTTP",
			"uri":                "/v1/streaming/ready",
			"port":               req.ControlServerPort,
			"timeout":            "PT10S",
			"expectedStatusCode": 200,
		},
		"containerImage": req.ContainerImage,
		"apiBodyFormat":  "CUSTOM",
		"description":    req.StreamingFunctionName,
		"functionType":   "STREAMING",
	}

	if req.LogsTelemetryID != "" || req.MetricsTelemetryID != "" {
		telemetries := make(map[string]interface{})
		if req.LogsTelemetryID != "" {
			telemetries["logsTelemetryId"] = req.LogsTelemetryID
		}
		if req.MetricsTelemetryID != "" {
			telemetries["metricsTelemetryId"] = req.MetricsTelemetryID
		}
		requestBody["telemetries"] = telemetries
	}

	if len(req.ContainerEnv) > 0 {
		envVars := make([]map[string]string, len(req.ContainerEnv))
		for i, env := range req.ContainerEnv {
			envVars[i] = map[string]string{
				"key":   env.Key,
				"value": env.Value,
			}
		}
		requestBody["containerEnvironment"] = envVars
	}

	if len(req.ContainerSecret) > 0 {
		secrets := make([]map[string]string, len(req.ContainerSecret))
		for i, secret := range req.ContainerSecret {
			secrets[i] = map[string]string{
				"name":  secret.Name,
				"value": secret.Value,
			}
			log.Debug(fmt.Sprintf("Secret %s added to function %s", secret.Name, req.StreamingFunctionName))
		}
		requestBody["secrets"] = secrets
	}
	response := map[string]interface{}{}
	path, token := c.resolvePath("/functions")

	err := c.doReqWithKey(http.MethodPost, path, token, requestBody, &response)
	if err != nil {
		return nil, err
	}

	result := &CreateFunctionResponse{}

	if functionData, ok := response["function"].(map[string]interface{}); ok {
		if id, ok := functionData["id"].(string); ok {
			result.FunctionID = id
		}
		if versionID, ok := functionData["versionId"].(string); ok {
			result.VersionID = versionID
		}
	}

	return result, nil
}

type ListFunctionsRequest struct {
	Visibility []string `json:"visibility,omitempty"`
}

type ListFunctionsResponse struct {
	Functions []Function `json:"functions"`
}

func (c *Client) ListFunctions(req ListFunctionsRequest) (*ListFunctionsResponse, error) {
	path, token := c.resolvePath("/functions")
	var listFunctionsResponse ListFunctionsResponse
	var body interface{}
	if len(req.Visibility) > 0 {
		body = req
	}
	err := c.doReqWithKey(http.MethodGet, path, token, body, &listFunctionsResponse)
	if err != nil {
		return nil, err
	}
	return &listFunctionsResponse, nil
}

func (c *Client) DeleteFunction(req DeleteFunctionRequest) (*DeleteFunctionResponse, error) {
	path, token := c.resolvePath("/functions/" + req.FunctionID + "/versions/" + req.FunctionVersionID)
	err := c.doReqWithKey(http.MethodDelete, path, token, nil, nil)
	if err != nil {
		// If the function is not found, treat as success for idempotent deletes
		if errors.Is(err, ErrNotFound) {
			log.Debug(fmt.Sprintf("Function %s version %s not found (already deleted)", req.FunctionID, req.FunctionVersionID))
			return &DeleteFunctionResponse{}, nil
		}
		return nil, err
	}

	// DeleteFunctionResponse is always empty.
	return &DeleteFunctionResponse{}, nil
}

type DeploymentSpecification struct {
	InstanceType          string   `json:"instanceType"`
	GPU                   string   `json:"gpu"`
	MinInstances          int      `json:"minInstances,omitempty"`
	MaxInstances          int      `json:"maxInstances,omitempty"`
	MaxRequestConcurrency int      `json:"maxRequestConcurrency,omitempty"`
	Regions               []string `json:"regions,omitempty"`
	Clusters              []string `json:"clusters,omitempty"`
	Attributes            []string `json:"attributes,omitempty"`
}

type DeployFunctionRequest struct {
	FunctionID string
	VersionID  string
	Specs      []DeploymentSpecification
}

func (c *Client) DeployFunction(req DeployFunctionRequest) error {
	// Create the correct JSON structure
	deploymentRequest := struct {
		DeploymentSpecifications []DeploymentSpecification `json:"deploymentSpecifications"`
	}{
		DeploymentSpecifications: req.Specs,
	}

	path, token := c.resolvePath("/deployments/functions/" + req.FunctionID + "/versions/" + req.VersionID)
	err := c.doReqWithKey(http.MethodPost, path, token, deploymentRequest, nil)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}

	return nil
}

func (c *Client) WaitForFunctionDeployment(functionID, versionID string) error {
	maxAttempts := 50
	retrySeconds := 30
	retryInterval := time.Duration(retrySeconds) * time.Second

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		log.Debug(fmt.Sprintf("Waiting for function deployment to complete, attempt %d of %d", attempt, maxAttempts))
		path, token := c.resolvePath("/functions/" + functionID + "/versions/" + versionID)
		var statusResponse struct {
			Function struct {
				Status string `json:"status"`
			} `json:"function"`
		}
		err := c.doReqWithKey(http.MethodGet, path, token, nil, &statusResponse)
		if err != nil {
			return fmt.Errorf("failed to send request: %w", err)
		}

		switch statusResponse.Function.Status {
		case "ACTIVE":
			return nil
		case "ERROR":
			return fmt.Errorf("function deployment failed")
		case "DEPLOYING":
			if attempt == maxAttempts {
				return fmt.Errorf("function deployment timed out after %d attempts", maxAttempts)
			}
			log.Debug(fmt.Sprintf("Sleeping for %d seconds before next attempt", retrySeconds))
			time.Sleep(retryInterval)
		default:
			return fmt.Errorf("unexpected deployment status: %s", statusResponse.Function.Status)
		}
	}

	return fmt.Errorf("function deployment timed out after %d attempts", maxAttempts)
}

type ClusterGroup struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	NCAID            string    `json:"ncaId"`
	AuthorizedNCAIDs []string  `json:"authorizedNcaIds"`
	GPUs             []GPU     `json:"gpus"`
	Clusters         []Cluster `json:"clusters"`
}

type GPU struct {
	Name          string         `json:"name"`
	InstanceTypes []InstanceType `json:"instanceTypes"`
}

type InstanceType struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Default     bool   `json:"default"`
}

type Cluster struct {
	K8sVersion string `json:"k8sVersion"`
	ID         string `json:"id"`
	Name       string `json:"name"`
}

type ClusterGroupsResponse struct {
	ClusterGroups []ClusterGroup `json:"clusterGroups"`
}

func (c *Client) GetClusterGroups() (*ClusterGroupsResponse, error) {
	if !c.UseNGC {
		return nil, fmt.Errorf("cluster groups not supported in direct NVCF APIs")
	}

	path := c.getNGCPath("/v2", "/nvcf/clusterGroups")
	path = "https://api.ngc.nvidia.com" + path

	var response ClusterGroupsResponse
	err := c.get(path, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	return &response, nil
}

func (c *Client) ValidateDeploymentSpecification(spec DeploymentSpecification, clusterGroups *ClusterGroupsResponse) error {
	// Find GPU and instance type
	gpuFound, instanceTypeFound := c.findGPUAndInstanceType(spec, clusterGroups)

	if !gpuFound {
		return fmt.Errorf("GPU type '%s' not found in any cluster group", spec.GPU)
	}

	if !instanceTypeFound {
		return fmt.Errorf("instance type '%s' not found for GPU type '%s'", spec.InstanceType, spec.GPU)
	}

	// Validate clusters if specified
	if len(spec.Clusters) > 0 {
		clusterFound := c.findCluster(spec.Clusters, clusterGroups)
		if !clusterFound {
			return fmt.Errorf("one or more specified clusters not found in any cluster group")
		}
	}

	return nil
}

func (c *Client) findGPUAndInstanceType(spec DeploymentSpecification, clusterGroups *ClusterGroupsResponse) (bool, bool) {
	for _, group := range clusterGroups.ClusterGroups {
		for _, gpu := range group.GPUs {
			if gpu.Name != spec.GPU {
				continue
			}

			for _, instanceType := range gpu.InstanceTypes {
				if instanceType.Name == spec.InstanceType {
					return true, true
				}
			}
			return true, false
		}
	}
	return false, false
}

func (c *Client) findCluster(specClusters []string, clusterGroups *ClusterGroupsResponse) bool {
	for _, group := range clusterGroups.ClusterGroups {
		for _, cluster := range group.Clusters {
			for _, specCluster := range specClusters {
				if cluster.Name == specCluster {
					return true
				}
			}
		}
	}
	return false
}
