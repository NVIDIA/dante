// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dantai

import (
	"context"
	"embed"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func localMCPRequest(method, body string) *http.Request {
	req := httptest.NewRequest(method, "http://localhost/api/mcp", strings.NewReader(body))
	req.Header.Set("Accept", "application/json, text/event-stream")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	localAddr := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8888}
	return req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, localAddr))
}

func mcpTestMux() *http.ServeMux {
	mux := http.NewServeMux()
	RegisterMCPHandlers(mux, MCPHandlersRequest{})
	return mux
}

func TestMCPRejectsDNSRebindingHost(t *testing.T) {
	req := localMCPRequest(http.MethodGet, "")
	req.Host = "attacker.example"
	recorder := httptest.NewRecorder()

	mcpTestMux().ServeHTTP(recorder, req)

	require.Equal(t, http.StatusForbidden, recorder.Code)
	require.Contains(t, recorder.Body.String(), "invalid Host header")
}

func TestMCPRejectsCrossOriginBrowserRequest(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"security-test","version":"1.0"}}}`
	req := localMCPRequest(http.MethodPost, body)
	req.Header.Set("Origin", "https://attacker.example")
	recorder := httptest.NewRecorder()

	mcpTestMux().ServeHTTP(recorder, req)

	require.Equal(t, http.StatusForbidden, recorder.Code)
}

func TestMCPProtocolFieldsAreCaseSensitive(t *testing.T) {
	validBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"security-test","version":"1.0"}}}`
	validRecorder := httptest.NewRecorder()
	mcpTestMux().ServeHTTP(validRecorder, localMCPRequest(http.MethodPost, validBody))
	require.Equal(t, http.StatusOK, validRecorder.Code)

	mixedCaseBody := `{"JSONRPC":"2.0","ID":1,"METHOD":"initialize","PARAMS":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"security-test","version":"1.0"}}}`
	mixedCaseRecorder := httptest.NewRecorder()
	mcpTestMux().ServeHTTP(mixedCaseRecorder, localMCPRequest(http.MethodPost, mixedCaseBody))

	require.Equal(t, http.StatusBadRequest, mixedCaseRecorder.Code)
}

func TestValidateEmbeddedDocumentName(t *testing.T) {
	tests := []struct {
		name    string
		wantErr bool
	}{
		{name: "valid-hyphenated-name"},
		{name: "../foo", wantErr: true},
		{name: "foo/bar", wantErr: true},
		{name: "/foo", wantErr: true},
		{name: `foo\bar`, wantErr: true},
		{name: "", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateEmbeddedDocumentName(test.name)
			if test.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestEmbeddedDocumentLookupsRejectInvalidNames(t *testing.T) {
	invalidNames := []string{"../foo", "foo/bar", "/foo", `foo\bar`, ""}

	for _, name := range invalidNames {
		t.Run(name, func(t *testing.T) {
			_, taskErr := getTaskDefinition(name, embed.FS{}, true)
			require.ErrorContains(t, taskErr, "invalid embedded document name")

			_, exampleErr := getExample(name, embed.FS{})
			require.ErrorContains(t, exampleErr, "invalid embedded document name")
		})
	}
}
