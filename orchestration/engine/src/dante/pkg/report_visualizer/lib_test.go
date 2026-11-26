// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestReportVisualizer(t *testing.T) {
	s, err := NewServer(Config{})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	resp, err := http.Get(fmt.Sprintf("http://%s/task-report.json", testHost))
	assert.NilError(t, err)

	body, err := io.ReadAll(resp.Body)
	assert.NilError(t, err)

	assert.Equal(t, resp.StatusCode, http.StatusOK)
	assert.Assert(t, !strings.Contains("bonus-kui-task", string(body)))
}

func TestStaticHandlerResolvePath(t *testing.T) {
	handler := &staticHandler{rootDir: "docs"}

	assert.Equal(t, handler.resolvePath("/"), filepath.Clean("build/docs/index.html"))
	assert.Equal(t, handler.resolvePath("/Tasks/deploy-nvca-operator/"), filepath.Clean("build/docs/Tasks/deploy-nvca-operator/index.html"))
	assert.Equal(t, handler.resolvePath("/Tasks/deploy-nvca-operator/index.html"), filepath.Clean("build/docs/Tasks/deploy-nvca-operator/index.html"))
}
