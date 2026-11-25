// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

type roundTripFn func(req *http.Request) (*http.Response, error)

func (f roundTripFn) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestHTTPClientDryRunMutatingReturnsSyntheticResponse(t *testing.T) {
	withExecMode(t, "dry-run", "")
	c := NewHTTPClient(roundTripFn(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("base client should not be called in dry-run mutating mode")
		return nil, nil
	}))

	req, err := http.NewRequest(http.MethodPost, "https://example.com/api", strings.NewReader(`{"a":1}`))
	assert.NilError(t, err)
	resp, err := c.Do(req)
	assert.NilError(t, err)
	assert.Equal(t, resp.StatusCode, http.StatusOK)
}

func TestHTTPClientDryRunMutatingWritesActionLog(t *testing.T) {
	td, err := os.MkdirTemp("", "dante-http-client-*")
	assert.NilError(t, err)
	defer os.RemoveAll(td)

	recordFile := filepath.Join(td, "dante-actions.jsonl")
	withExecMode(t, "dry-run", recordFile)
	c := NewHTTPClient(roundTripFn(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("base client should not be called in dry-run mutating mode")
		return nil, nil
	}))

	req, err := http.NewRequest(http.MethodDelete, "https://example.com/api/item/1", nil)
	assert.NilError(t, err)
	resp, err := c.Do(req)
	assert.NilError(t, err)
	assert.Equal(t, resp.StatusCode, http.StatusNoContent)

	out, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(out), `"action":"DELETE https://example.com/api/item/1"`))
}

func TestHTTPClientStandardPassesThrough(t *testing.T) {
	withExecMode(t, "standard", "")
	c := NewHTTPClient(roundTripFn(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusCreated,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	}))

	req, err := http.NewRequest(http.MethodPost, "https://example.com/api", strings.NewReader(`{"a":1}`))
	assert.NilError(t, err)
	resp, err := c.Do(req)
	assert.NilError(t, err)
	assert.Equal(t, resp.StatusCode, http.StatusCreated)
}
