// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type rotationVault struct {
	Kubernetes
	version  int
	current  string
	conflict bool
}

func (v *rotationVault) Get(context.Context, string, string, string) (map[string]any, error) {
	return map[string]any{"data": map[string]any{"token": "dGVzdA=="}}, nil
}
func (v *rotationVault) Kubectl(_ context.Context, input []byte, args ...string) ([]byte, error) {
	if args[len(args)-1] == "-" {
		if v.conflict || args[len(args)-3] != fmt.Sprintf("-cas=%d", v.version) {
			return nil, fmt.Errorf("conflict")
		}
		var p map[string]passwordRecord
		if err := json.Unmarshal(input[len("test\n"):], &p); err != nil {
			return nil, err
		}
		v.current = p["UsernamePassword"].Password
		v.version++
		return nil, nil
	}
	pw := v.current
	if strings.HasSuffix(args[len(args)-1], "/site/root") {
		pw = "site"
	}
	return json.Marshal(map[string]any{"data": map[string]any{"data": map[string]passwordRecord{"UsernamePassword": {"root", pw}}, "metadata": map[string]int{"version": v.version}}})
}

func TestAlignDPURotation(t *testing.T) {
	for _, tc := range []struct {
		mode, current, live string
		changed, wantErr    bool
	}{
		{"rotated", "initial", "site", true, false}, {"factory", "initial", "initial", false, false},
		{"foreign", "other", "site", false, false}, {"unknown password", "initial", "other", false, true},
		{"public", "initial", "site", false, true}, {"conflict", "initial", "site", false, true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			vault := &rotationVault{current: tc.current, version: 3, conflict: tc.mode == "conflict"}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				user, pw, _ := r.BasicAuth()
				if r.URL.Path != "/redfish/v1/Managers/" {
					t.Error("unexpected target")
				}
				if tc.mode != "public" && (user != "root" || pw != tc.live) {
					w.WriteHeader(http.StatusUnauthorized)
				}
			}))
			defer srv.Close()
			client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if address != "10.1.2.3:8443" {
					return nil, fmt.Errorf("unexpected target")
				}
				return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
			}}}
			store := DPUCredentialStore{Client: Client{Kube: vault}, HTTP: client, FactoryUsername: "root", FactoryPassword: "initial"}
			err := store.Align(context.Background(), "02:00:00:00:00:01", "10.1.2.3", 8443)
			if (err != nil) != tc.wantErr || (vault.version != 3) != tc.changed || tc.changed && vault.current != "site" {
				t.Fatalf("unexpected reconciliation result version %d, error %v", vault.version, err)
			}
		})
	}
}
