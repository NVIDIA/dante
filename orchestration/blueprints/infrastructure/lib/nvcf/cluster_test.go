// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"errors"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestCreateCluster(t *testing.T) {
	cname := "dante-test-cluster"
	_ = getClusterID(cname, t)
}

func getClusterID(cname string, t *testing.T) (clusterID string) {
	// Set NGC mode for cluster operations
	nvcfConfigNGC := nvcfConfig
	nvcfConfigNGC.Mode = "ngc"
	c := NewClient(nvcfConfigNGC, ngcConfig, tasks.WorkflowResults{})

	orgInfo, err := c.GetOrgInfo(GetOrgInfoRequest{})
	assert.NilError(t, err)
	assert.Assert(t, len(orgInfo.NCAId) > 0)

	out, err := c.CreateCluster(CreateClusterRequest{
		ClusterName:   cname,
		Region:        "us-west-2",
		CloudProvider: "AWS",
		NCAId:         orgInfo.NCAId,
	})
	if errors.Is(err, ErrClusterExists) {
		out, err := c.GetCluster(GetClusterRequest{
			ClusterName: cname,
		})
		assert.NilError(t, err)
		assert.Assert(t, len(out.ClusterID) > 0)
		clusterID = out.ClusterID
	} else {
		assert.NilError(t, err)
		assert.Assert(t, len(out.ClusterID) > 0)
		clusterID = out.ClusterID
	}
	return clusterID
}

func TestCreateClusterServiceKey(t *testing.T) {
	cname := "dante-service-id-cluster"
	clusterID := getClusterID(cname, t)

	// Set NGC mode for cluster operations
	nvcfConfigNGC := nvcfConfig
	nvcfConfigNGC.Mode = "ngc"
	c := NewClient(nvcfConfigNGC, ngcConfig, tasks.WorkflowResults{})
	key, err := c.RotateClusterServiceKey(RotateClusterServiceKeyRequest{
		ClusterName: cname,
		ClusterID:   clusterID,
	})
	assert.NilError(t, err)
	assert.Assert(t, len(key.APIKey) > 0)
}

func TestGetCluster(t *testing.T) {
	cname := "dante-test-cluster"
	clusterID := getClusterID(cname, t)

	// Set NGC mode for cluster operations
	nvcfConfigNGC := nvcfConfig
	nvcfConfigNGC.Mode = "ngc"
	c := NewClient(nvcfConfigNGC, ngcConfig, tasks.WorkflowResults{})
	cluster, err := c.GetCluster(GetClusterRequest{
		ClusterName: cname,
	})
	assert.NilError(t, err)
	assert.Equal(t, cluster.ClusterID, clusterID)
	assert.Equal(t, cluster.Status, "READY")
}
