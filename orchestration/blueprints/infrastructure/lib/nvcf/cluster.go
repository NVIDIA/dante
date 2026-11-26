// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/creasty/defaults"
)

const (
	NVCFTimeFormat = "2006-01-02T15:04:05Z"
)

type CreateClusterRequest struct {
	ClusterName   string
	Region        string
	CloudProvider string
	NCAId         string

	ClusterGroupName string `default:""`
	NVCAVersion      string `default:"2.46.10"`
}

type CreateClusterResponse struct {
	ClusterID string
}

type createClusterResponse struct {
	ClusterID string `json:"clusterId"`
}

func (c *Client) CreateCluster(req CreateClusterRequest) (*CreateClusterResponse, error) {
	err := defaults.Set(&req)
	if err != nil {
		return nil, err
	}
	if req.ClusterGroupName == "" {
		req.ClusterGroupName = req.ClusterName
	}

	requestBody := map[string]interface{}{
		"authorizedNCAIds": []string{},
		"capabilities":     []string{"DynamicGPUDiscovery"},
		"cloudProvider":    req.CloudProvider,
		"clusterGroupName": req.ClusterGroupName,
		"clusterName":      req.ClusterName,
		"clusterKeyId":     nil,
		"ncaId":            req.NCAId,
		"nvcaVersion":      req.NVCAVersion,
		"region":           req.Region,
	}

	response := createClusterResponse{}
	err = c.post(fmt.Sprintf("/v2/orgs/%s/sis/clusters", c.Org), requestBody, &response)
	if err != nil {
		if strings.Contains(err.Error(), fmt.Sprintf("Cluster with clusterName %s already exists", req.ClusterName)) {
			return nil, ErrClusterExists
		}
		return nil, err
	}

	result := &CreateClusterResponse{
		ClusterID: response.ClusterID,
	}
	return result, nil
}

type ListClustersRequest struct{}

type ListClustersResponse struct {
	Clusters []ClusterInfo
}

type ClusterInfo struct {
	Name      string
	ClusterID string
	Status    string
	GPUUsage  map[string]ClusterUsageReport
}

type listClustersResponse = []clusterResponse

type clusterResponse struct {
	Name      string                        `json:"clusterName"`
	ClusterID string                        `json:"clusterId"`
	Status    string                        `json:"status"`
	GPUUsage  map[string]ClusterUsageReport `json:"gpuUsage"`
}

type ClusterUsageReport struct {
	Capacity  int `json:"capacity"`
	Allocated int `json:"allocated"`
	Available int `json:"available"`
}

func (c *Client) ListClusters(req ListClustersRequest) (*ListClustersResponse, error) {
	response := make(listClustersResponse, 0)
	err := c.get(fmt.Sprintf("/v2/orgs/%s/sis/clusters", c.Org), &response)
	if err != nil {
		return nil, err
	}

	result := &ListClustersResponse{
		Clusters: make([]ClusterInfo, len(response)),
	}
	for i, r := range response {
		result.Clusters[i] = ClusterInfo(r)
	}
	return result, nil
}

type GetClusterRequest struct {
	ClusterName string
}

type GetClusterResponse = ClusterInfo

func (c *Client) GetCluster(req GetClusterRequest) (*GetClusterResponse, error) {
	cs, err := c.ListClusters(ListClustersRequest{})
	if err != nil {
		return nil, err
	}
	for _, cl := range cs.Clusters {
		if cl.Name == req.ClusterName {
			return &cl, nil
		}
	}
	return nil, ErrClusterNotFound
}

type RotateClusterServiceKeyRequest struct {
	ClusterName string
	ClusterID   string
	SID         string
}

type RotateClusterServiceKeyResponse struct {
	APIKey string
}

type rotateClusterServiceKeyResponse struct {
	APIKey value `json:"apiKey"`
}

type value struct {
	Value string `json:"value"`
}

func (c *Client) RotateClusterServiceKey(req RotateClusterServiceKeyRequest) (*RotateClusterServiceKeyResponse, error) {
	body := map[string]any{
		"expiryDate": time.Now().UTC().Add(30 * 24 * time.Hour).Format(NVCFTimeFormat),
		"name":       req.ClusterName,
		"policies": []map[string]any{
			{
				"product":   "nvcf-cluster-management",
				"resources": []map[string]any{{"id": req.ClusterID, "type": "cluster"}},
				"scopes":    []string{"nvca-cluster"},
			},
			{
				"product":   "nv-cloud-functions",
				"resources": []map[string]any{{"id": req.ClusterID, "type": "cluster"}},
				"scopes":    []string{"nvcf:getCluster"},
			},
			{"product": "artifact-catalog",
				"resources": []map[string]string{{
					"id":   "nvidia/nvcf-byoc/*",
					"type": "*",
				}},
			},
			{"product": "helm-reval", "scopes": []string{"helmreval:validate", "helmreval:render"}},
		},
		"type": "CLUSTER_SERVICE_KEY",
	}
	path := fmt.Sprintf("/v3/orgs/%s/keys/type/CLUSTER_SERVICE_KEY", c.Org)
	out := rotateClusterServiceKeyResponse{}
	err := c.doReqWithCookies(http.MethodPost, path, body, &out, map[string][]string{
		"SID": []string{req.SID},
	})
	if err != nil {
		return nil, err
	}
	return &RotateClusterServiceKeyResponse{
		APIKey: out.APIKey.Value,
	}, nil
}
