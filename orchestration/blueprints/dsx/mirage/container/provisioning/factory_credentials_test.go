// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"io"
	"net/http"
	"strings"
	"testing"
)

type factoryAuthTransport func(*http.Request) (*http.Response, error)

func (f factoryAuthTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestFactoryCredentialReplayPreservesRotatedDevicesAndChecksAllEndpointsFirst(t *testing.T) {
	for _, mode := range []string{"verified", "network-failure", "redirect", "disabled", "progressing", "direct"} {
		t.Run(mode, func(t *testing.T) {
			enabled := mode != "disabled"
			r := Request{ReconcileFactoryCredentials: &enabled, FactoryBMCUsername: "factory-user", FactoryBMCPassword: "factory-password"}
			p := plan{Devices: []device{{Label: "one", MAC: "02:00:00:00:00:01", IP: "198.18.0.1", Port: 443}, {Label: "two", MAC: "02:00:00:00:00:02", IP: "198.18.0.2", Port: 443}}, Simulator: stratumsim.Result{Devices: []stratumsim.Device{{Label: "one", BMC: &stratumsim.Endpoint{Address: "10.0.0.1"}}, {Label: "two", BMC: &stratumsim.Endpoint{Address: "10.0.0.2"}}}}}
			if mode == "direct" {
				r.RedfishProviders = map[string]string{"host-bmc": "rust", "dpu-bmc": "rust"}
				p.Devices[0].Kind = "gb200-compute-tray"
				p.Devices[1].Kind = "bluefield-dpu"
			}
			reads, writes, clears := 0, 0, 0
			c := Client{HTTP: &http.Client{Transport: factoryAuthTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/redfish/v1/Chassis" {
					t.Fatal("public ServiceRoot cannot prove authentication")
				}
				user, password, ok := req.BasicAuth()
				if !ok {
					return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
				}
				reads++
				if !ok || user != "factory-user" || password != "factory-password" {
					t.Fatal("wrong factory authentication")
				}
				status := http.StatusOK
				if reads == 2 {
					if mode == "network-failure" {
						return nil, fmt.Errorf("unavailable")
					}
					if mode == "redirect" {
						status = http.StatusFound
					} else {
						status = http.StatusUnauthorized
					}
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
			})}, ReconcileBMCCredentials: func(_ context.Context, credentials []nico.BMCRootCredential) error {
				if reads != 2 {
					t.Fatal("wrote before finishing authentication checks")
				}
				if len(credentials) != 1 || credentials[0].MACAddress != p.Devices[0].MAC {
					t.Fatal("changed a rotated device")
				}
				writes++
				return nil
			}, RPC: func(_ context.Context, method string, payload map[string]any) (map[string]any, error) {
				if method == "GetSiteExplorationReport" {
					state := `{"state":"failed"}`
					if mode == "progressing" {
						state = `{"state":"initialbmcreset"}`
					}
					return map[string]any{"endpoints": []any{map[string]any{"address": p.Devices[0].IP, "preingestionState": state}, map[string]any{"address": p.Devices[1].IP, "preingestionState": state}}}, nil
				}
				if method != "ClearSiteExplorationError" || payload["ipAddress"] != p.Devices[0].IP {
					t.Fatal("cleared an unrelated endpoint")
				}
				clears++
				return map[string]any{}, nil
			}}
			err := c.reconcileFactoryCredentials(context.Background(), r, p)
			if (err == nil) != (mode == "verified" || mode == "disabled" || mode == "progressing" || mode == "direct") {
				t.Fatalf("unexpected verification outcome %v", err)
			}
			want := 0
			if mode == "verified" {
				want = 1
			}
			wantClears := want
			if mode == "progressing" {
				wantClears = 0
			}
			if writes != want || clears != wantClears {
				t.Fatalf("unexpected changes %d %d", writes, clears)
			}
			if (mode == "disabled" || mode == "progressing" || mode == "direct") && reads != 0 {
				t.Fatal("reconciliation contacted a progressing or disabled endpoint")
			}
		})
	}
}
