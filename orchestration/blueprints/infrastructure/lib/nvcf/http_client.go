// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type mockHTTPClient struct {
	mux       *http.ServeMux
	responses map[routeKey]routeResponse
}

type createFunctionHTTPResponse struct {
	Function struct {
		ID        string `json:"id"`
		VersionID string `json:"versionId"`
	} `json:"function"`
}

type functionStatusHTTPResponse struct {
	Function struct {
		Status string `json:"status"`
	} `json:"function"`
}

type routeKey struct {
	method string
	route  string
}

type routeResponse struct {
	statusCode int
	build      func() interface{}
}

func newNVCFHTTPClient(base dante_exec.HTTPClient) dante_exec.HTTPClient {
	if dante_exec.DefaultExecMode != "dry-run" {
		return base
	}

	responses := dryRunRouteResponses()
	mux := http.NewServeMux()
	registered := map[string]bool{}
	for key := range responses {
		if registered[key.route] {
			continue
		}
		route := key.route
		mux.HandleFunc(route, func(w http.ResponseWriter, req *http.Request) {
			handleMockRoute(w, req, responses)
		})
		registered[key.route] = true
	}

	return &mockHTTPClient{
		mux:       mux,
		responses: responses,
	}
}

func (c *mockHTTPClient) Do(req *http.Request) (*http.Response, error) {
	_ = dante_exec.RecordActionEvent("nvcf HTTP", map[string]interface{}{
		"method": req.Method,
		"url":    req.URL.String(),
	})

	canonicalPath := canonicalRoute(req.URL.Path)
	if canonicalPath == "" {
		return jsonResponse(req, http.StatusOK, ""), nil
	}

	clonedReq := req.Clone(req.Context())
	clonedReq.URL = cloneURL(req.URL)
	clonedReq.URL.Path = canonicalPath

	handler, pattern := c.mux.Handler(clonedReq)
	if pattern == "" {
		return jsonResponse(req, http.StatusOK, ""), nil
	}

	w := newCaptureResponseWriter()
	handler.ServeHTTP(w, clonedReq)

	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	return &http.Response{
		StatusCode: w.statusCode,
		Status:     http.StatusText(w.statusCode),
		Header:     w.header,
		Body:       io.NopCloser(bytes.NewReader(w.body.Bytes())),
		Request:    req,
	}, nil
}

func jsonResponse(req *http.Request, statusCode int, body string) *http.Response {
	return &http.Response{
		StatusCode: statusCode,
		Status:     http.StatusText(statusCode),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func dryRunRouteResponses() map[routeKey]routeResponse {
	return map[routeKey]routeResponse{
		{method: http.MethodGet, route: "/registry-credentials"}: {
			statusCode: http.StatusOK,
			build: func() interface{} {
				resp := listRegistryCredentialsResponse{}
				_ = dante_exec.RandomizeStruct(&resp)
				return resp
			},
		},
		{method: http.MethodPost, route: "/registry-credentials"}: {
			statusCode: http.StatusCreated,
			build:      func() interface{} { return map[string]interface{}{} },
		},
		{method: http.MethodDelete, route: "/registry-credentials/:id"}: {
			statusCode: http.StatusNoContent,
			build:      nil,
		},
		{method: http.MethodPost, route: "/functions"}: {
			statusCode: http.StatusCreated,
			build: func() interface{} {
				resp := createFunctionHTTPResponse{}
				_ = dante_exec.RandomizeStruct(&resp)
				return resp
			},
		},
		{method: http.MethodGet, route: "/deployments/functions/:functionID/versions/:versionID"}: {
			statusCode: http.StatusOK,
			build: func() interface{} {
				resp := GetDeploymentResponse{}
				_ = dante_exec.RandomizeStruct(&resp)
				resp.Deployment.FunctionStatus = "ACTIVE"
				return resp
			},
		},
		{method: http.MethodPost, route: "/deployments/functions/:functionID/versions/:versionID"}: {
			statusCode: http.StatusCreated,
			build:      func() interface{} { return map[string]interface{}{} },
		},
		{method: http.MethodGet, route: "/functions/:functionID/versions/:versionID"}: {
			statusCode: http.StatusOK,
			build: func() interface{} {
				resp := functionStatusHTTPResponse{}
				_ = dante_exec.RandomizeStruct(&resp)
				resp.Function.Status = "ACTIVE"
				return resp
			},
		},
		{method: http.MethodDelete, route: "/functions/:functionID/versions/:versionID"}: {
			statusCode: http.StatusNoContent,
			build:      nil,
		},
		{method: http.MethodGet, route: "/functions"}: {
			statusCode: http.StatusOK,
			build: func() interface{} {
				resp := ListFunctionsResponse{}
				_ = dante_exec.RandomizeStruct(&resp)
				return resp
			},
		},
		{method: http.MethodGet, route: "/clusterGroups"}: {
			statusCode: http.StatusOK,
			build: func() interface{} {
				resp := ClusterGroupsResponse{}
				_ = dante_exec.RandomizeStruct(&resp)
				if len(resp.ClusterGroups) == 0 {
					resp.ClusterGroups = []ClusterGroup{{}}
				}
				if len(resp.ClusterGroups[0].GPUs) == 0 {
					resp.ClusterGroups[0].GPUs = []GPU{{}}
				}
				if len(resp.ClusterGroups[0].GPUs[0].InstanceTypes) == 0 {
					resp.ClusterGroups[0].GPUs[0].InstanceTypes = []InstanceType{{}}
				}
				if len(resp.ClusterGroups[0].Clusters) == 0 {
					resp.ClusterGroups[0].Clusters = []Cluster{{}}
				}
				resp.ClusterGroups[0].GPUs[0].Name = "L40S"
				resp.ClusterGroups[0].GPUs[0].InstanceTypes[0].Name = "AWS.GPU.L40S_1x"
				resp.ClusterGroups[0].Clusters[0].Name = "example-nvcf-cluster"
				return resp
			},
		},
		{method: http.MethodGet, route: "/sis/clusters"}: {
			statusCode: http.StatusOK,
			build: func() interface{} {
				resp := []clusterResponse{{}}
				_ = dante_exec.RandomizeStruct(&resp[0])
				resp[0].Status = "READY"
				resp[0].GPUUsage = map[string]ClusterUsageReport{
					"L40S": {
						Capacity:  8,
						Allocated: 0,
						Available: 8,
					},
				}
				return resp
			},
		},
	}
}

func canonicalRoute(path string) string {
	switch {
	case strings.HasSuffix(path, "/registry-credentials"):
		return "/registry-credentials"
	case strings.Contains(path, "/registry-credentials/"):
		return "/registry-credentials/:id"
	case strings.HasSuffix(path, "/functions"):
		return "/functions"
	case strings.Contains(path, "/deployments/functions/") && strings.Contains(path, "/versions/"):
		return "/deployments/functions/:functionID/versions/:versionID"
	case strings.Contains(path, "/functions/") && strings.Contains(path, "/versions/"):
		return "/functions/:functionID/versions/:versionID"
	case strings.Contains(path, "/clusterGroups"):
		return "/clusterGroups"
	case strings.HasSuffix(path, "/sis/clusters"):
		return "/sis/clusters"
	default:
		return ""
	}
}

func handleMockRoute(w http.ResponseWriter, req *http.Request, responses map[routeKey]routeResponse) {
	key := routeKey{
		method: req.Method,
		route:  req.URL.Path,
	}
	spec, ok := responses[key]
	if !ok {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(""))
		return
	}

	body := []byte("")
	if spec.build != nil {
		payload := spec.build()
		if payload != nil {
			b, err := json.Marshal(payload)
			if err == nil {
				body = b
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.statusCode)
	_, _ = w.Write(body)
}

type captureResponseWriter struct {
	header     http.Header
	body       bytes.Buffer
	statusCode int
}

func newCaptureResponseWriter() *captureResponseWriter {
	return &captureResponseWriter{
		header: make(http.Header),
	}
}

func (w *captureResponseWriter) Header() http.Header {
	return w.header
}

func (w *captureResponseWriter) Write(b []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	return w.body.Write(b)
}

func (w *captureResponseWriter) WriteHeader(statusCode int) {
	w.statusCode = statusCode
}

func cloneURL(u *url.URL) *url.URL {
	if u == nil {
		return &url.URL{}
	}
	clone := *u
	return &clone
}
