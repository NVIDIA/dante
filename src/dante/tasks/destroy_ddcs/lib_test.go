// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ddcs

import (
	"fmt"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"gotest.tools/v3/assert"
)

type fakeKubectlClient struct {
	kubectl.Client
	getResources func(kubectl.GetResourcesRequest) (kubectl.GetResourcesResponse, error)
}

func (f fakeKubectlClient) GetResources(req kubectl.GetResourcesRequest) (kubectl.GetResourcesResponse, error) {
	return f.getResources(req)
}

func TestIsNotFoundError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "nil",
			err:  nil,
			want: false,
		},
		{
			name: "helm check namespace not found",
			err:  fmt.Errorf("helm::Check failed: namespaces \"ddcs\" not found"),
			want: true,
		},
		{
			name: "kubernetes notfound spelling",
			err:  fmt.Errorf("pods \"ddcs-0\" NotFound"),
			want: true,
		},
		{
			name: "unrelated error",
			err:  fmt.Errorf("permission denied"),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isNotFoundError(tt.err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestWaitForPVCRemovalTreatsMissingNamespaceAsSuccess(t *testing.T) {
	k := fakeKubectlClient{
		getResources: func(kubectl.GetResourcesRequest) (kubectl.GetResourcesResponse, error) {
			return kubectl.GetResourcesResponse{}, fmt.Errorf("namespaces \"ddcs\" not found")
		},
	}

	err := waitForPVCRemoval(k, "ddcs", 1, 0)
	assert.NilError(t, err)
}

func TestWaitForPVCRemovalReturnsUnexpectedListErrors(t *testing.T) {
	k := fakeKubectlClient{
		getResources: func(kubectl.GetResourcesRequest) (kubectl.GetResourcesResponse, error) {
			return kubectl.GetResourcesResponse{}, fmt.Errorf("permission denied")
		},
	}

	err := waitForPVCRemoval(k, "ddcs", 1, 0)
	assert.ErrorContains(t, err, "permission denied")
}

func TestWaitForPVCRemovalSucceedsWhenNoPVCsRemain(t *testing.T) {
	k := fakeKubectlClient{
		getResources: func(kubectl.GetResourcesRequest) (kubectl.GetResourcesResponse, error) {
			return kubectl.GetResourcesResponse{}, nil
		},
	}

	err := waitForPVCRemoval(k, "ddcs", 1, 0)
	assert.NilError(t, err)
}
