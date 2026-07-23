// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"testing"

	"gotest.tools/v3/assert"
)

func TestParsePodsList(t *testing.T) {
	for _, c := range []struct {
		in          []byte
		outLen      int
		shouldError bool
	}{
		{
			in:     []byte("{}"),
			outLen: 0,
		},
		{
			in:     []byte(`{"items": [{}]}`),
			outLen: 1,
		},
		{
			in: []byte(`
			{"items": [{}]}`),
			outLen: 1,
		},
		{
			in: []byte(`
			{"items": [{}, {}]}`),
			outLen: 2,
		},
	} {
		pods, err := parsePodsList(c.in)
		assert.NilError(t, err)
		assert.Assert(t, len(pods) == c.outLen)
	}
}

func TestFilterPodsByPatternOnlyReturnsMatches(t *testing.T) {
	pods := []Pod{
		{Metadata: PodMetadata{Name: "api-0"}},
		{Metadata: PodMetadata{Name: "worker-0"}},
		{Metadata: PodMetadata{Name: "api-1"}},
	}

	matched, err := filterPodsByPattern(pods, "api-*")
	assert.NilError(t, err)
	assert.Equal(t, len(matched), 2)
	assert.Equal(t, matched[0].Metadata.Name, "api-0")
	assert.Equal(t, matched[1].Metadata.Name, "api-1")
}

func TestFilterPodsByPatternWildcardReturnsEachPodOnce(t *testing.T) {
	pods := []Pod{
		{Metadata: PodMetadata{Name: "api-0"}},
		{Metadata: PodMetadata{Name: "worker-0"}},
		{Metadata: PodMetadata{Name: "api-1"}},
	}

	matched, err := filterPodsByPattern(pods, "*")
	assert.NilError(t, err)
	assert.Equal(t, len(matched), len(pods))
	for i := range pods {
		assert.Equal(t, matched[i].Metadata.Name, pods[i].Metadata.Name)
	}
}

func TestFilterPodsByPatternNoMatches(t *testing.T) {
	pods := []Pod{
		{Metadata: PodMetadata{Name: "api-0"}},
		{Metadata: PodMetadata{Name: "worker-0"}},
		{Metadata: PodMetadata{Name: "api-1"}},
	}

	matched, err := filterPodsByPattern(pods, "database-*")
	assert.NilError(t, err)
	assert.Equal(t, len(matched), 0)
}

func TestFilterPodsByPatternEmptyList(t *testing.T) {
	matched, err := filterPodsByPattern([]Pod{}, "*")
	assert.NilError(t, err)
	assert.Equal(t, len(matched), 0)
}
