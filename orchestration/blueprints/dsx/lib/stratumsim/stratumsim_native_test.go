// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func nativeTestRequest() StratumSIMNativeNetworkRequest {
	return StratumSIMNativeNetworkRequest{SystemUUID: "00000000-0000-4000-8000-000000000001", Endpoint: "http://127.0.0.1:18089", Namespace: "stratumsim", Service: "stratumsim", Label: "nico-dgx-h100", CIDR: "198.18.0.0/24", Gateway: "198.18.0.1", TransitCIDR: "169.254.254.252/30", BMCIPAddress: "192.168.50.250", BMCMACAddress: "AA:BB:CC:DD:EE:01", RedfishPort: 10000}
}

func TestNativeReadRetriesTransportEOFButNeverReplaysMutation(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if requests == 1 {
					conn, _, err := w.(http.Hijacker).Hijack()
					assert.NilError(t, err)
					conn.Close()
					return
				}
				fmt.Fprint(w, `{"success":true,"data":{}}`)
			}))
			defer server.Close()
			err := stratumSIMNativeJSON(context.Background(), server.URL, method, "/api/v1/health", nil, nil)
			if method == http.MethodGet {
				assert.NilError(t, err)
				assert.Equal(t, requests, 2)
			} else {
				assert.Assert(t, err != nil)
				assert.Equal(t, requests, 1)
			}
		})
	}
}

func TestNativeDatasetLeaseCannotBorrowAnotherHostOrNetwork(t *testing.T) {
	lease := StratumSIMNativeLease{Equipment: "tray-a", Interface: stratumSIMBootInterface, Network: "dataset-hosts", MAC: "02:00:00:01:00:01", Address: "198.18.1.5", State: "dhcp_bound", Source: "external_dhcp", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.Method, http.MethodGet)
		assert.Equal(t, r.URL.Path, "/api/v1/management-networks/dataset-hosts/leases")
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"leases": []StratumSIMNativeLease{lease}}})
	}))
	defer server.Close()
	_, err := NewClient("").EnsureStratumSIMNativeHostLease(context.Background(), server.URL, lease.Equipment, "198.18.1.0/24", lease.Network, lease.MAC)
	assert.NilError(t, err)
	for _, invalid := range []StratumSIMNativeLease{
		{Equipment: "tray-b", Interface: lease.Interface, Network: lease.Network, MAC: lease.MAC},
		{Equipment: lease.Equipment, Interface: lease.Interface, Network: "foreign", MAC: lease.MAC},
		{Equipment: lease.Equipment, Interface: lease.Interface, Network: lease.Network, MAC: StratumSIMHostMACAddress},
	} {
		invalid.Address, invalid.State, invalid.Source, invalid.ExpiresAt = lease.Address, lease.State, lease.Source, lease.ExpiresAt
		assert.Assert(t, validateStratumSIMNativeHostLease(invalid, lease.Equipment, "198.18.1.0/24", lease.Network, lease.MAC) != nil)
	}
}

func TestNativeRelayRecoveryErrorIsSpecific(t *testing.T) {
	for _, reason := range []string{"Address already in use (os error 98)", "DHCP response timeout"} {
		t.Run(reason, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data := map[string]any{"leases": []any{}}
				if r.Method == http.MethodPost {
					data = map[string]any{"accepted": false, "reason": reason}
				}
				json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
			}))
			defer server.Close()
			_, err := (Client{}).EnsureStratumSIMNativeLease(context.Background(), server.URL, "nico-dgx-h100", "198.18.0.0/24")
			assert.Assert(t, err != nil)
			assert.Equal(t, errors.Is(err, ErrStratumSIMNativeRelayBound), reason == "Address already in use (os error 98)")
		})
	}
}

func TestNativeLeaseRenewsExpiredButRejectsInvalidEvidence(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		t.Run(fmt.Sprint(invalid), func(t *testing.T) {
			lease := StratumSIMNativeLease{Equipment: "nico-dgx-h100", Interface: stratumSIMBootInterface, Network: stratumSIMNativeNetwork, MAC: StratumSIMHostMACAddress, Address: "198.18.0.5", State: "dhcp_bound", Source: "external_dhcp", ExpiresAt: time.Now().Add(-time.Hour).Format(time.RFC3339)}
			if invalid {
				lease.MAC = "02:00:00:00:20:99"
			}
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data := map[string]any{"leases": []StratumSIMNativeLease{lease}}
				if r.Method == http.MethodPost {
					posts++
					lease.ExpiresAt = time.Now().Add(time.Hour).Format(time.RFC3339)
					data = map[string]any{"accepted": true, "lease": lease}
				}
				json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
			}))
			defer server.Close()
			_, err := (Client{}).EnsureStratumSIMNativeLease(context.Background(), server.URL, lease.Equipment, "198.18.0.0/24")
			if invalid {
				assert.Assert(t, err != nil)
				assert.Equal(t, posts, 0)
			} else {
				assert.NilError(t, err)
				assert.Equal(t, posts, 1)
			}
		})
	}
}

func TestStratumSIMRestoresOnlyEmptyProfile(t *testing.T) {
	for _, kind := range []string{"empty", "existing", "foreign", "leases"} {
		t.Run(kind, func(t *testing.T) {
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/simulators":
					data := `{"simulators":[],"total_simulators":0}`
					if kind == "existing" {
						data = `{"simulators":[{"label":"nico-dgx-h100"}],"total_simulators":1}`
					} else if kind == "foreign" {
						data = `{"simulators":[{"label":"foreign"}],"total_simulators":1}`
					}
					fmt.Fprintf(w, `{"success":true,"data":%s}`, data)
				case "/api/v1/management-networks":
					if kind == "leases" {
						fmt.Fprint(w, `{"success":true,"data":{"networks":[{"label":"dante-bmc"}]}}`)
					} else {
						fmt.Fprint(w, `{"success":true,"data":{"networks":[]}}`)
					}
				case "/api/v1/config/load", "/api/v1/deployments/current/start":
					assert.Equal(t, r.Method, http.MethodPost)
					posts++
					fmt.Fprint(w, `{"success":true,"data":{}}`)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			err := NewClient("").EnsureStratumSIMRedfishProfile(server.URL, "nico-dgx-h100", 10000)
			if kind == "foreign" || kind == "leases" {
				assert.Assert(t, err != nil)
			} else {
				assert.NilError(t, err)
			}
			want := 0
			if kind == "empty" {
				want = 2
			}
			assert.Equal(t, posts, want)
		})
	}
}

func TestStratumSIMNativeProfileSuppliesObservedPXEUUID(t *testing.T) {
	req := nativeTestRequest()
	profile := stratumSIMNativeProfile(req, "10.1.0.10", "10.1.0.11")
	equipment := profile["equipment"].([]any)[0].(map[string]any)
	interfaces := equipment["management_interfaces"].([]any)
	boot := interfaces[1].(map[string]any)["pxe"].(map[string]any)
	assert.Equal(t, boot["uuid"], any(req.SystemUUID))
	req.SystemUUID = ""
	assert.ErrorContains(t, validateStratumSIMNativeNetwork(req), "observed system UUID")
}

func TestStratumSIMNativeReadRecoversPodForwardHandoff(t *testing.T) {
	reads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.Method, http.MethodGet)
		reads++
		if reads == 1 {
			http.Error(w, "upstream restarting", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `{"success":true,"data":{"networks":[]}}`)
	}))
	t.Cleanup(server.Close)
	var data map[string]any
	err := stratumSIMNativeRead(context.Background(), server.URL, "/api/v1/management-networks", &data)
	assert.NilError(t, err)
	assert.Equal(t, reads, 2)
}

func TestNativeNetworkScope(t *testing.T) {
	req := nativeTestRequest()
	assert.NilError(t, validateStratumSIMNativeNetwork(req))
	for _, change := range []func(*StratumSIMNativeNetworkRequest){
		func(r *StratumSIMNativeNetworkRequest) { r.CIDR = "0.0.0.0/0" },
		func(r *StratumSIMNativeNetworkRequest) { r.Gateway = "198.18.0.2" },
		func(r *StratumSIMNativeNetworkRequest) { r.TransitCIDR = "198.18.0.0/30" },
		func(r *StratumSIMNativeNetworkRequest) { r.TransitCIDR = "198.19.255.252/30" },
		func(r *StratumSIMNativeNetworkRequest) { r.BMCIPAddress = "198.18.0.6" },
		func(r *StratumSIMNativeNetworkRequest) { r.Namespace = "../foreign" },
	} {
		altered := req
		change(&altered)
		assert.Assert(t, validateStratumSIMNativeNetwork(altered) != nil)
	}
	existing := json.RawMessage(`[{"name":"dante-host-inband","config":{"subdomain_id":{"value":"1d3f4af1-b07d-4073-b121-2d93e6fec876"},"segment_type":"HOST_INBAND","prefixes":[{"prefix":"198.18.0.0/24","gateway":"198.18.0.1"}]}}]`)
	found, err := stratumSIMNetworkExists(existing, req)
	assert.NilError(t, err)
	assert.Assert(t, found)
	_, err = stratumSIMNetworkExists(json.RawMessage(`[{"name":"foreign","config":{"segment_type":"ADMIN","prefixes":[{"prefix":"198.18.0.0/24","gateway":"198.18.0.1"}]}}]`), req)
	assert.ErrorContains(t, err, "overlaps")
}

func TestNativeForgeNetworkRequiresDomain(t *testing.T) {
	req := nativeTestRequest()
	domain := `{"id":{"value":"1d3f4af1-b07d-4073-b121-2d93e6fec876"}}`
	creation, err := stratumSIMForgeNetworkCreation(json.RawMessage("["+domain+"]"), req)
	assert.NilError(t, err)
	assert.Equal(t, creation["subdomain_id"].(map[string]any)["value"], "1d3f4af1-b07d-4073-b121-2d93e6fec876")
	for _, data := range []string{`[]`, `[{}]`, "[" + domain + "," + domain + "]", `null`} {
		_, err := stratumSIMForgeNetworkCreation(json.RawMessage(data), req)
		assert.Assert(t, err != nil)
	}
	_, err = stratumSIMNetworkExists(json.RawMessage(`[{"name":"dante-host-inband","config":{"segment_type":"HOST_INBAND","prefixes":[{"prefix":"198.18.0.0/24","gateway":"198.18.0.1"}]}}]`), req)
	assert.ErrorContains(t, err, "no valid NICo domain link")
}

func TestNativeDomainComesFromExactBMCNetwork(t *testing.T) {
	bmc := `{"config":{"subdomain_id":{"value":"1d3f4af1-b07d-4073-b121-2d93e6fec876"},"prefixes":[{"prefix":"192.168.50.0/24"}]}}`
	other := `{"config":{"subdomain_id":{"value":"00000000-0000-4000-8000-000000000002"},"prefixes":[{"prefix":"192.168.49.0/24"}]}}`
	id, err := stratumSIMBMCNetworkDomain(json.RawMessage("["+other+","+bmc+"]"), "192.168.50.250")
	assert.NilError(t, err)
	assert.Equal(t, id, "1d3f4af1-b07d-4073-b121-2d93e6fec876")
	for _, data := range []string{"[]", "[" + other + "]", "[" + bmc + "," + bmc + "]", `[{"config":{"prefixes":[{"prefix":"192.168.50.0/24"}]}}]`} {
		_, err := stratumSIMBMCNetworkDomain(json.RawMessage(data), "192.168.50.250")
		assert.Assert(t, err != nil)
	}
}

func TestNativeLeaseRequiresLiveExternalEvidence(t *testing.T) {
	lease := StratumSIMNativeLease{Equipment: "nico-dgx-h100", Interface: stratumSIMBootInterface, Network: stratumSIMNativeNetwork, MAC: StratumSIMHostMACAddress, Address: "198.18.0.5", State: "dhcp_bound", Source: "external_dhcp", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)}
	assert.NilError(t, validateStratumSIMNativeLease(lease, lease.Equipment, "198.18.0.0/24"))
	for _, change := range []func(*StratumSIMNativeLease){
		func(l *StratumSIMNativeLease) { l.Source = "imported" },
		func(l *StratumSIMNativeLease) { l.Source = "internal_dhcp" },
		func(l *StratumSIMNativeLease) { l.State = "dhcp_pending" },
		func(l *StratumSIMNativeLease) { l.Address = "192.168.49.6" },
		func(l *StratumSIMNativeLease) { l.MAC = "02:00:00:00:20:02" },
		func(l *StratumSIMNativeLease) { l.ExpiresAt = time.Now().Add(-time.Hour).Format(time.RFC3339) },
	} {
		altered := lease
		change(&altered)
		assert.Assert(t, validateStratumSIMNativeLease(altered, lease.Equipment, "198.18.0.0/24") != nil)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		assert.Equal(t, r.Method, "GET")
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"leases": []StratumSIMNativeLease{lease}}})
	}))
	defer server.Close()
	for i := 0; i < 2; i++ {
		observed, err := NewClient("").EnsureStratumSIMNativeLease(context.Background(), server.URL, lease.Equipment, "198.18.0.0/24")
		assert.NilError(t, err)
		assert.Equal(t, observed.Address, lease.Address)
	}
	assert.Equal(t, calls, 2)
}

func TestNativePXEAcceptedIsNotSuccess(t *testing.T) {
	for _, state := range []string{"boot_fetch_failed", "boot_fetch_validated"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"success":true,"data":{"accepted":true,"boot":{"state":%q}}}`, state)
		}))
		err := NewClient("").ValidateStratumSIMNativePXE(context.Background(), server.URL, "nico-dgx-h100")
		server.Close()
		if state == "boot_fetch_failed" {
			assert.ErrorContains(t, err, "did not validate")
			var rejection *stratumSIMNativePXERejection
			assert.Assert(t, errors.As(err, &rejection))
		} else {
			assert.NilError(t, err)
		}
	}
	assert.ErrorContains(t, stratumSIMNativeJSON(context.Background(), "http://foreign.example", "GET", "/", nil, nil), "private loopback")
}
