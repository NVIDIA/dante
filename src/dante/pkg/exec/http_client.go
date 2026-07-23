// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

type ModeHTTPClient struct {
	base HTTPClient
}

func NewHTTPClient(base HTTPClient) *ModeHTTPClient {
	if base == nil {
		base = http.DefaultClient
	}
	return &ModeHTTPClient{
		base: base,
	}
}

func isMutatingHTTPMethod(method string) bool {
	switch strings.ToUpper(method) {
	case "POST", "PUT", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

func readAndRestoreRequestBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}

func syntheticHTTPResponse(req *http.Request) *http.Response {
	status := http.StatusOK
	body := "{}"
	if strings.EqualFold(req.Method, http.MethodDelete) {
		status = http.StatusNoContent
		body = ""
	}
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func (c *ModeHTTPClient) Do(req *http.Request) (*http.Response, error) {
	if !isMutatingHTTPMethod(req.Method) {
		return c.base.Do(req)
	}

	body, err := readAndRestoreRequestBody(req)
	if err != nil {
		return nil, fmt.Errorf("failed to read request body: %w", err)
	}

	switch DefaultExecMode {
	case "dry-run":
		log.Debug("DRY RUN HTTP request", "method", req.Method, "url", req.URL.String())
		if err := writeRecordEvent("http", fmt.Sprintf("%s %s", strings.ToUpper(req.Method), req.URL.String()), string(body)); err != nil {
			return nil, err
		}
		return syntheticHTTPResponse(req), nil
	default:
		return c.base.Do(req)
	}
}
