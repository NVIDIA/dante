// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func TestLongRunningSessionRefreshesOnceAcrossConcurrentOperations(t *testing.T) {
	var authentication, mutations atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			authentication.Add(1)
			writeLifecycleJSON(t, w, 200, map[string]string{"access_token": "fresh"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer fresh" {
			http.Error(w, "wrong identity", http.StatusUnauthorized)
			return
		}
		mutations.Add(1)
		writeLifecycleJSON(t, w, 201, map[string]string{"id": "resource"})
	}))
	defer server.Close()
	session := &MachineFlowSession{client: NewLifecycleHTTPClient(server.Client(), false), req: LifecycleRequest{BaseURL: server.URL, TokenURL: server.URL + "/token", Organization: "test"}, token: "expired", tokenRefresh: time.Now().Add(-time.Minute)}
	var workers sync.WaitGroup
	for range 20 {
		workers.Go(func() {
			var out map[string]string
			_, err := session.DoJSON(context.Background(), "create", http.MethodPost, "/instance", "/instance", map[string]string{"name": "fixture"}, []int{201}, &out)
			if err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if authentication.Load() != 1 || mutations.Load() != 20 {
		t.Fatalf("auth=%d writes=%d", authentication.Load(), mutations.Load())
	}
}

func TestConcurrentUnauthorizedReadsRenewSessionOnce(t *testing.T) {
	const workers = 20
	var authentication, observations, rejected atomic.Int32
	allRejected := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			authentication.Add(1)
			writeLifecycleJSON(t, w, http.StatusOK, map[string]string{"access_token": "fresh"})
			return
		}
		if r.Header.Get("Authorization") == "Bearer expired" {
			if rejected.Add(1) == workers {
				close(allRejected)
			}
			select {
			case <-allRejected:
			case <-ctx.Done():
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fresh" {
			http.Error(w, "wrong identity", http.StatusUnauthorized)
			return
		}
		observations.Add(1)
		writeLifecycleJSON(t, w, http.StatusOK, map[string]string{"id": "resource"})
	}))
	defer server.Close()
	session := &MachineFlowSession{client: NewLifecycleHTTPClient(server.Client(), false), req: LifecycleRequest{BaseURL: server.URL, TokenURL: server.URL + "/token", Organization: "test"}, token: "expired"}
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			_, err := session.DoJSON(ctx, "observe", http.MethodGet, "/instance", "/instance", nil, []int{http.StatusOK}, nil)
			if err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if authentication.Load() != 1 || observations.Load() != workers || rejected.Load() != workers {
		t.Fatalf("auth=%d reads=%d rejected=%d", authentication.Load(), observations.Load(), rejected.Load())
	}
}

func TestScopedAdminTransportRejectsRevokedOrDifferentIdentity(t *testing.T) {
	cert := &ClientCertificate{privateKeyPEM: []byte("test")}
	original := NewClient("")
	scoped, err := original.WithAdminConnection(cert, ForgeAdminRequest{}, &captureGRPCConnection{}, testForgeServiceDescriptor(t))
	if err != nil {
		t.Fatal(err)
	}
	if original.adminSession != nil {
		t.Fatal("binding changed the original client")
	}
	calls := 0
	operation := func(context.Context, grpc.ClientConnInterface, protoreflect.ServiceDescriptor) error {
		calls++
		return nil
	}
	if err := scoped.WithForgeAdmin(context.Background(), cert, ForgeAdminRequest{}, operation); err != nil {
		t.Fatal(err)
	}
	for _, identity := range []*ClientCertificate{nil, {privateKeyPEM: []byte("different")}} {
		if err := scoped.WithForgeAdmin(context.Background(), identity, ForgeAdminRequest{}, operation); err == nil {
			t.Fatal("accepted foreign or missing identity")
		}
	}
	cert.clear()
	if err := scoped.WithForgeAdmin(context.Background(), cert, ForgeAdminRequest{}, operation); err == nil {
		t.Fatal("accepted revoked identity")
	}
	if calls != 1 {
		t.Fatalf("unexpected operations: %d", calls)
	}
}

func TestSessionMetadataOmitsCredentials(t *testing.T) {
	s := &MachineFlowSession{req: LifecycleRequest{Organization: "org", ClientSecret: "secret", ClientID: "id", BaseURL: "http://example.invalid", TokenURL: "http://example.invalid/token", OpenAPISource: "spec"}}
	metadata := s.RequestMetadata()
	if metadata.ClientSecret != "" || metadata.ClientID != "" || metadata.BaseURL != "" || metadata.TokenURL != "" || metadata.Organization != "org" {
		t.Fatal("invalid metadata boundary")
	}
}

func TestExtensionAPIsAreDryRunAware(t *testing.T) {
	called := false
	err := NewClient("").WithForgeAdmin(context.Background(), &ClientCertificate{dryRun: true}, ForgeAdminRequest{}, func(context.Context, grpc.ClientConnInterface, protoreflect.ServiceDescriptor) error {
		called = true
		return nil
	})
	if err != nil || called {
		t.Fatalf("dry-run invoked transport: called=%v err=%v", called, err)
	}
	_, err = (&MachineFlowSession{dryRun: true}).DoJSON(context.Background(), "create", http.MethodPost, "/instance", "/instance", nil, []int{201}, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = NewClient("").WithForgeAdmin(context.Background(), &ClientCertificate{dryRun: true}, ForgeAdminRequest{ServicePort: -1}, func(context.Context, grpc.ClientConnInterface, protoreflect.ServiceDescriptor) error { return nil })
	if err == nil {
		t.Fatal("dry-run accepted invalid transport configuration")
	}
}
