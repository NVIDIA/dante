// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tofu

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	tofutypes "github.com/nvidia/dante/src/dante/pkg/tofu/types"
	"gotest.tools/v3/assert"
)

func TestBackendStratFile(t *testing.T) {
	test := setupTestModule(t, getDefaultTerraformConfig())
	defer test.cleanupTestModule()

	testFile := filepath.Join(test.tempDir, uuid.NewString()+".tfstate")

	test.client.conf.Backend.Strategy = "file"
	test.client.conf.Backend.File.Path = testFile
	err := test.client.Init(
		InitRequest{
			Module: test.module,
		},
	)
	assert.NilError(t, err, "Init should not fail")

	err = test.client.Apply(
		ApplyRequest{
			Module: test.module,
			Args:   map[string]any{},
		},
	)
	assert.NilError(t, err, "Apply should not fail")

	_, err = os.Stat(testFile)
	assert.NilError(t, err, "Stat should not fail, file should exist")
}

func TestBackendStratHTTPWithAuth(t *testing.T) {
	username := uuid.NewString()
	password := uuid.NewString()

	requestReceived := false
	var authHeader string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestReceived = true
		authHeader = r.Header.Get("Authorization")

		if authHeader == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
		if authHeader != expectedAuth {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	test := setupTestModule(t, getDefaultTerraformConfig())
	defer test.cleanupTestModule()

	test.client.conf.Backend.Strategy = "http"
	test.client.conf.Backend.HTTP.Address = server.URL
	test.client.conf.Backend.HTTP.Username = username
	test.client.conf.Backend.HTTP.Password = password

	err := test.client.Init(
		InitRequest{
			Module: test.module,
		},
	)
	assert.NilError(t, err, "Init should not fail")

	err = test.client.Apply(
		ApplyRequest{
			Module: test.module,
			Args:   map[string]any{},
		},
	)
	assert.NilError(t, err, "Apply should not fail")

	// Verify the server received the request with proper auth
	assert.Assert(t, requestReceived, "HTTP server should have received a request")
	assert.Assert(t, authHeader != "", "Authorization header should be present")
	assert.Assert(t, strings.HasPrefix(authHeader, "Basic "), "Authorization header should be Basic auth")
}

func TestBackendStratHTTPWithoutAuth(t *testing.T) {
	requestReceived := false
	var authHeader string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestReceived = true
		authHeader = r.Header.Get("Authorization")

		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	test := setupTestModule(t, getDefaultTerraformConfig())
	defer test.cleanupTestModule()

	test.client.conf.Backend.Strategy = "http"
	test.client.conf.Backend.HTTP.Address = server.URL

	err := test.client.Init(
		InitRequest{
			Module: test.module,
		},
	)
	assert.NilError(t, err, "Init should not fail")

	err = test.client.Apply(
		ApplyRequest{
			Module: test.module,
			Args:   map[string]any{},
		},
	)
	assert.NilError(t, err, "Apply should not fail")

	// Verify the server received the request without auth header
	assert.Assert(t, requestReceived, "HTTP server should have received a request")
	assert.Assert(t, authHeader == "", "Authorization header should not be present")
}

func TestGetStateFilePath(t *testing.T) {
	t.Run("FileBackendStrategy", func(t *testing.T) {
		c := client{
			conf: Config{
				Backend: tofutypes.BackendConfig{
					Strategy: "file",
					File: tofutypes.FileStratConfig{
						Path: "/path/to/terraform.tfstate",
					},
				},
				StateFile: "/legacy/path.tfstate", // Should be ignored
			},
		}
		path := c.getStateFilePath()
		assert.Equal(t, path, "/path/to/terraform.tfstate")
	})

	t.Run("HTTPBackendStrategy", func(t *testing.T) {
		c := client{
			conf: Config{
				Backend: tofutypes.BackendConfig{
					Strategy: "http",
					HTTP: tofutypes.HTTPStratConfig{
						Address: "https://state-server.example.com",
					},
				},
				StateFile: "/legacy/path.tfstate", // Should be ignored
			},
		}
		path := c.getStateFilePath()
		assert.Equal(t, path, "") // HTTP backend has no local state file
	})

	t.Run("S3BackendStrategy", func(t *testing.T) {
		c := client{
			conf: Config{
				Backend: tofutypes.BackendConfig{
					Strategy: "s3",
					S3: tofutypes.S3StratConfig{
						Bucket: "dante-ci-tofu-state",
						Key:    "workspaces/byoc/terraform.tfstate",
						Region: "us-west-2",
					},
				},
				StateFile: "/legacy/path.tfstate", // Should be ignored
			},
		}
		path := c.getStateFilePath()
		assert.Equal(t, path, "") // S3 backend has no local state file
	})

	t.Run("EmptyBackendStrategy", func(t *testing.T) {
		c := client{
			conf: Config{
				Backend: tofutypes.BackendConfig{
					Strategy: "", // Empty means fall back to legacy StateFile
				},
				StateFile: "/legacy/path.tfstate",
			},
		}
		path := c.getStateFilePath()
		assert.Equal(t, path, "/legacy/path.tfstate")
	})

	t.Run("UnknownBackendStrategy", func(t *testing.T) {
		c := client{
			conf: Config{
				Backend: tofutypes.BackendConfig{
					Strategy: "unknown",
				},
				StateFile: "/fallback/path.tfstate",
			},
		}
		path := c.getStateFilePath()
		assert.Equal(t, path, "/fallback/path.tfstate") // Unknown falls back to legacy
	})
}

func TestS3BackendFlags(t *testing.T) {
	test := setupTestModule(t, getDefaultTerraformConfig())
	defer test.cleanupTestModule()

	test.client.conf.Backend.Strategy = "s3"
	test.client.conf.Backend.S3.Bucket = "dante-ci-tofu-state"
	test.client.conf.Backend.S3.Key = "workspaces/test/terraform.tfstate"
	test.client.conf.Backend.S3.Region = "us-west-2"

	flags, err := test.client.addBackendFlags(test.module, []string{"init", "-input=false", "-reconfigure"})
	assert.NilError(t, err)
	assert.Assert(t, strings.Join(flags, " ") != "")

	backendFile, err := os.ReadFile(test.client.getBackendFilename(test.module))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(backendFile), `backend "s3"`))

	joinedFlags := strings.Join(flags, " ")
	assert.Assert(t, strings.Contains(joinedFlags, "-backend-config=bucket=dante-ci-tofu-state"))
	assert.Assert(t, strings.Contains(joinedFlags, "-backend-config=key=workspaces/test/terraform.tfstate"))
	assert.Assert(t, strings.Contains(joinedFlags, "-backend-config=region=us-west-2"))
}
