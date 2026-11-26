// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestScoutSubmissionUsesWorkflowDeadlineWithoutChangingReadClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer server.Close()
	transport := &http.Transport{ResponseHeaderTimeout: 5 * time.Millisecond}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Millisecond}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	result, err := (Client{HTTP: client}).loadScoutConfig(ctx, server.URL, map[string]any{})
	if err != nil || result["success"] != true {
		t.Fatalf("fleet submission interrupted: %v", err)
	}
	if client.Timeout != 5*time.Millisecond || transport.ResponseHeaderTimeout != 5*time.Millisecond {
		t.Fatal("ordinary read client was changed")
	}
}

func TestScoutSubmissionStillHonorsWorkflowCancellation(t *testing.T) {
	reached := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(reached)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() { <-reached; cancel() }()
	if _, err := (Client{HTTP: server.Client()}).loadScoutConfig(ctx, server.URL, nil); err == nil {
		t.Fatal("canceled submission succeeded")
	}
	if _, err := (Client{HTTP: server.Client()}).loadScoutConfig(context.Background(), server.URL, nil); err == nil {
		t.Fatal("unbounded submission accepted")
	}
}
