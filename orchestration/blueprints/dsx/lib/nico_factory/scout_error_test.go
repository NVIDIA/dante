// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestScoutErrorEvidenceIsBoundedAndWithheldFromLogs(t *testing.T) {
	client := Client{HTTP: &http.Client{Transport: factoryAuthTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader(strings.Repeat("private-request-value", 1000)))}, nil
	})}}
	_, err := client.request(context.Background(), http.MethodPost, "http://simulator.test/config", map[string]any{})
	var response *scoutHTTPError
	if !errors.As(err, &response) || response.Status != 400 || len(response.Body) != 8192 {
		t.Fatalf("missing bounded validation evidence: %v", err)
	}
	if strings.Contains(err.Error(), "private-request-value") {
		t.Fatal("validator response leaked into a public error")
	}
}
