// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"fmt"
	"net/http"
	"time"
)

type GetDeploymentRequest struct {
	FunctionID string
	VersionID  string
}

type GetDeploymentResponse struct {
	Deployment Deployment `json:"deployment"`
}

type Deployment struct {
	FunctionID               string                    `json:"functionId"`
	FunctionVersionID        string                    `json:"functionVersionId"`
	DeploymentId             string                    `json:"deploymentId"`
	FunctionName             string                    `json:"functionName"`
	FunctionStatus           string                    `json:"functionStatus"`
	NCAID                    string                    `json:"ncdId"`
	DeploymentSpecifications []DeploymentSpecification `json:"deploymentSpecifications"`
	CreatedAt                time.Time                 `json:"createdAt"`
	LastUpdatedAt            time.Time                 `json:"lastUpdatedAt"`
}

func (c *Client) GetDeployment(req GetDeploymentRequest) (*GetDeploymentResponse, error) {
	path, token := c.resolvePath(fmt.Sprintf("/deployments/functions/%s/versions/%s", req.FunctionID, req.VersionID))
	var resp GetDeploymentResponse
	err := c.doReqWithKey(http.MethodGet, path, token, nil, &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}
