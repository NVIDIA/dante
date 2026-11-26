// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestDeployOpenAPIDryRunUsesSafeDefaults(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })

	result, err := NewRemoteClient(nil, "").DeployOpenAPI(OpenAPIRequest{SourcePath: "/srv/nico"})
	assert.NilError(t, err)
	assert.Equal(t, result.ContainerName, "dante-nico-openapi")
	assert.Equal(t, result.Endpoint, "http://127.0.0.1:8091")
	assert.Equal(t, result.SpecPath, "/srv/nico/rest-api/openapi/spec.yaml")
}

func TestDeployOpenAPIRejectsUnsafeContainerName(t *testing.T) {
	_, err := NewRemoteClient(nil, "").DeployOpenAPI(OpenAPIRequest{
		SourcePath: "/srv/nico", ContainerName: "not/allowed",
	})
	assert.ErrorContains(t, err, "container name")
}

func TestDeployOpenAPIRejectsPublicHostOtherThanAllInterfaces(t *testing.T) {
	_, err := NewRemoteClient(nil, "").DeployOpenAPI(OpenAPIRequest{
		SourcePath: "/srv/nico", BindHost: "192.0.2.10",
	})
	assert.ErrorContains(t, err, "bind host")
}

func TestDestroyOpenAPIDryRunIsIdempotent(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })

	removed, err := NewRemoteClient(nil, "").DestroyOpenAPI("dante-nico-openapi")
	assert.NilError(t, err)
	assert.Assert(t, removed)
}

func TestOpenAPIAssetsPathIsStableAndSafe(t *testing.T) {
	first := openAPIAssetsPath("dante-nico-openapi")
	assert.Equal(t, first, openAPIAssetsPath("dante-nico-openapi"))
	assert.Assert(t, strings.HasPrefix(first, "/tmp/dante-nico-openapi-assets-"))
	assert.Equal(t, len(first), len("/tmp/dante-nico-openapi-assets-")+16)
	assert.Assert(t, first != openAPIAssetsPath("dante-nico-openapi-spark2"))
}

func TestEncodeOpenAPIAssetRoundTripsBelowShellEnvironmentLimit(t *testing.T) {
	value := strings.Repeat(`{"operationId":"get-site","body":{"name":"DANTE Demo Site"}}`, 5000)
	encoded, err := encodeOpenAPIAsset(value)
	assert.NilError(t, err)
	assert.Assert(t, len(encoded) < 128*1024)

	compressed, err := base64.StdEncoding.DecodeString(encoded)
	assert.NilError(t, err)
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	assert.NilError(t, err)
	decoded, err := io.ReadAll(reader)
	assert.NilError(t, err)
	assert.NilError(t, reader.Close())
	assert.Equal(t, string(decoded), value)
}
