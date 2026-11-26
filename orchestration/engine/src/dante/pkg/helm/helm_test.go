// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package helm

import (
	"testing"

	"gotest.tools/v3/assert"
)

func TestParseRepoNameFromURL(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		expected string
	}{
		{
			name:     "NGC nvcf-byoc repo",
			url:      "https://helm.ngc.nvidia.com/nvidia/nvcf-byoc",
			expected: "nvcf-byoc",
		},
		{
			name:     "NGC omniverse repo",
			url:      "https://helm.ngc.nvidia.com/nvidia/omniverse",
			expected: "omniverse",
		},
		{
			name:     "AWS EKS charts",
			url:      "https://aws.github.io/eks-charts",
			expected: "eks-charts",
		},
		{
			name:     "metallb repo",
			url:      "https://metallb.github.io/metallb",
			expected: "metallb",
		},
		{
			name:     "ingress-nginx repo",
			url:      "https://kubernetes.github.io/ingress-nginx",
			expected: "ingress-nginx",
		},
		{
			name:     "URL with trailing slash",
			url:      "https://helm.ngc.nvidia.com/nvidia/nvcf-byoc/",
			expected: "nvcf-byoc",
		},
		{
			name:     "OCI URL",
			url:      "oci://nvcr.io/nvidia/nvcf-byoc",
			expected: "nvcf-byoc",
		},
		{
			name:     "empty string",
			url:      "",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ParseRepoNameFromURL(tt.url)
			assert.Equal(t, tt.expected, result, "ParseRepoNameFromURL(%q) = %q, want %q", tt.url, result, tt.expected)
		})
	}
}
