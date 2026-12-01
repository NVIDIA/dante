// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProxyPreservesAuthAndPowerState(t *testing.T) {
	state := "On"
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic selected-device" {
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"error":"unauthorized"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"ResetType":"ForceOff"}` {
				t.Error("action body changed")
			}
			state = "Off"
			w.WriteHeader(204)
			return
		}
		_, _ = fmt.Fprintf(w, `{"SerialNumber":"upstream-too-long-serial-number-for-NICo","Manufacturer":"NVIDIA","PowerState":%q}`, state)
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "https://"))
	p, _ := strconv.Atoi(port)
	proxy := httptest.NewServer(Handler(Endpoint{Host: host, Port: p}, Identity{Kind: "gb200-power-shelf-33kw", Serial: "COURSE-SHELF-01", MAC: "02:00:00:00:00:01"}))
	defer proxy.Close()
	request := func(method, path, body string, auth bool) (int, []byte) {
		r, _ := http.NewRequest(method, proxy.URL+path, strings.NewReader(body))
		if auth {
			r.Header.Set("Authorization", "Basic selected-device")
		}
		resp, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	root := "/redfish/v1/Chassis/PowerShelf_0"
	code, body := request("GET", root, "", false)
	if code != 401 || string(body) != `{"error":"unauthorized"}` {
		t.Fatalf("authentication error hidden: %d %s", code, body)
	}
	code, body = request("GET", root, "", true)
	if code != 200 || !strings.Contains(string(body), "COURSE-SHELF-01") || !strings.Contains(string(body), "LITE-ON TECHNOLOGY CORP.") {
		t.Fatalf("identity projection failed: %d %s", code, body)
	}
	code, _ = request("POST", root+"/Actions/Chassis.Reset", `{"ResetType":"ForceOff"}`, true)
	if code != 204 {
		t.Fatal(code)
	}
	_, body = request("GET", root, "", true)
	var doc map[string]any
	_ = json.Unmarshal(body, &doc)
	if doc["PowerState"] != "Off" {
		t.Fatalf("proxy masked upstream power state: %s", body)
	}
	_, body = request("GET", "/redfish/v1/Chassis/unrelated", "", true)
	if strings.Contains(string(body), "COURSE-SHELF-01") {
		t.Fatal("unrelated identity rewritten")
	}
}

func TestDPUClockLinksAndNICProjection(t *testing.T) {
	id := Identity{Kind: "bluefield-dpu", Serial: "DPU-01", MAC: "02:00:00:00:00:01"}
	now := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	doc := map[string]any{"Links": map[string]any{"Unrelated": "preserve"}, "Health": "Critical"}
	if !project("/redfish/v1/Managers/bmc", doc, id, now) || doc["DateTime"] != now.Format(time.RFC3339) || doc["Health"] != "Critical" {
		t.Fatal(doc)
	}
	if doc["Links"].(map[string]any)["Unrelated"] != "preserve" {
		t.Fatal("manager links lost")
	}
	doc = map[string]any{"MACAddress": "02:11:11:11:11:11"}
	if project("/redfish/v1/Systems/Bluefield/EthernetInterfaces/eth0", doc, id, now) {
		t.Fatal("host NIC incorrectly rewritten")
	}
	if !project("/redfish/v1/Managers/bmc/EthernetInterfaces/eth0", doc, id, now) || doc["MACAddress"] != id.MAC {
		t.Fatal(doc)
	}
}

func TestServiceRootPlatformIdentity(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"Vendor":"NVIDIA","Product":"GB200NVL 72","Systems":{"@odata.id":"/redfish/v1/Systems"}}`)
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "https://"))
	p, _ := strconv.Atoi(port)
	for _, tc := range []struct{ kind, vendor, product string }{
		{"bluefield-dpu", "Nvidia", "BlueField-3 DPU"},
		{"gb200-nvl-switch-tray", "NVIDIA", "P3809"},
		{"gb200-compute-tray", "NVIDIA", "GB200NVL 72"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			proxy := httptest.NewServer(Handler(Endpoint{Host: host, Port: p}, Identity{Kind: tc.kind}))
			defer proxy.Close()
			for _, path := range []string{"/redfish/v1", "/redfish/v1/"} {
				resp, err := http.Get(proxy.URL + path)
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]any
				err = json.NewDecoder(resp.Body).Decode(&doc)
				resp.Body.Close()
				if err != nil || resp.StatusCode != http.StatusOK || doc["Vendor"] != tc.vendor || doc["Product"] != tc.product || doc["Systems"].(map[string]any)["@odata.id"] != "/redfish/v1/Systems" {
					t.Fatalf("platform identity or links changed incorrectly: status=%d doc=%v err=%v", resp.StatusCode, doc, err)
				}
			}
		})
	}
}

func TestPublishedPortsRequireUniqueMappings(t *testing.T) {
	c := Config{PublishOn: "10.1.2.3", Routes: map[string]Endpoint{"198.18.0.1": {Host: "hardware", Port: 17000}},
		SSH: map[string]Endpoint{"198.18.0.2": {Host: "hardware", Port: 25001}}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.SSH["198.18.0.2"] = Endpoint{Host: "hardware", Port: 17000}
	if err := c.Validate(); err == nil {
		t.Fatal("accepted colliding public listener")
	}
	c.PublishOn = ""
	if err := c.Validate(); err != nil {
		t.Fatal("legacy pod-local listeners may reuse upstream ports", err)
	}
}

func TestConfigRejectsMissingOrForeignIdentities(t *testing.T) {
	c := Config{Routes: map[string]Endpoint{"198.18.0.1": {Host: "owned-runtime.example", Port: 17000}}, Identities: map[string]Identity{"198.18.0.1": {Kind: "bluefield-dpu", Serial: "DPU-01", MAC: "02:00:00:00:00:01"}}}
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	id := c.Identities["198.18.0.1"]
	delete(c.Identities, "198.18.0.1")
	c.Identities["198.18.0.2"] = id
	if c.Validate() == nil {
		t.Fatal("foreign identity admitted")
	}
	c.Routes["198.18.0.1"] = Endpoint{Host: "https://arbitrary/target", Port: 443}
	if c.Validate() == nil {
		t.Fatal("URL admitted as fixed upstream host")
	}
}

func TestDPUHostPFProjectionAuthenticatesUpstream(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Basic device-auth" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"unauthorized"}`)
			return
		}
		if r.URL.Path == dpuOEMPath {
			if r.Header.Get("Test-Native-OEM") != "true" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, `{"HostRshim":"Enabled","Actions":{"#HostRshim.Set":{"target":"/action"}}}`)
			return
		}
		if r.URL.Path != "/redfish/v1/Systems/Bluefield" {
			t.Errorf("unexpected upstream path %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"Oem":{"OtherVendor":{"preserve":true}},"PowerState":"Off"}`)
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "https://"))
	p, _ := strconv.Atoi(port)
	id := Identity{Kind: "bluefield-dpu", Serial: "DPU-01", MAC: "02:00:00:00:00:01", HostPFMAC: "02:00:00:00:00:02"}
	proxy := httptest.NewServer(Handler(Endpoint{Host: host, Port: p}, id))
	defer proxy.Close()
	for _, auth := range []bool{false, true} {
		for _, path := range []string{"/redfish/v1/Systems/Bluefield", dpuOEMPath} {
			req, _ := http.NewRequest(http.MethodGet, proxy.URL+path, nil)
			if auth {
				req.Header.Set("Authorization", "Basic device-auth")
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			err = json.NewDecoder(resp.Body).Decode(&doc)
			resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if !auth {
				if resp.StatusCode != http.StatusUnauthorized || doc["error"] != "unauthorized" {
					t.Fatal("upstream auth failure changed", doc)
				}
				continue
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatal(resp.StatusCode)
			}
			if path == dpuOEMPath {
				if doc["BaseMAC"] != id.HostPFMAC || doc["Mode"] != nil {
					t.Fatal("PF identity or unobserved mode changed", doc)
				}
			} else {
				if doc["PowerState"] != "Off" || doc["Oem"].(map[string]any)["OtherVendor"] == nil {
					t.Fatal("upstream state changed", doc)
				}
			}
		}
	}
	req, _ := http.NewRequest(http.MethodGet, proxy.URL+dpuOEMPath, nil)
	req.Header.Set("Authorization", "Basic device-auth")
	req.Header.Set("Test-Native-OEM", "true")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var oem map[string]any
	if err = json.NewDecoder(response.Body).Decode(&oem); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || oem["HostRshim"] != "Enabled" || oem["Actions"] == nil || oem["BaseMAC"] != id.HostPFMAC {
		t.Fatalf("lost native DPF controls or modeled PF identity: %v", oem)
	}

}

func TestDPUOOBCollectionUsesUpstreamAuthentication(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/redfish/v1/Systems/Bluefield" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "unauthorized", 401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"Id":"Bluefield"}`))
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "https://"))
	n, _ := strconv.Atoi(port)
	h := Handler(Endpoint{Host: host, Port: n}, Identity{Kind: "bluefield-dpu", OOBMAC: "02:00:00:00:01:02"})
	for _, path := range []string{dpuEthernet, dpuOOB} {
		for _, auth := range []bool{false, true} {
			req := httptest.NewRequest("GET", path, nil)
			if auth {
				req.Header.Set("Authorization", "Bearer fixture")
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if !auth {
				if rec.Code != 401 {
					t.Fatalf("unauthenticated %s: %d", path, rec.Code)
				}
				continue
			}
			var doc map[string]any
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &doc) != nil || doc["@odata.id"] != path {
				t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
			}
			if path == dpuOOB && doc["MACAddress"] != "02:00:00:00:01:02" {
				t.Fatal(doc)
			}
		}
	}
}

func TestBF3FirmwareBaselineOnlyFillsEmptyModeledInventory(t *testing.T) {
	id := Identity{Kind: "bluefield-dpu", ProductName: "BlueField-3 SmartNIC Main Card"}
	for _, n := range []int{0, 1} {
		members := make([]any, n)
		doc := map[string]any{"Members": members}
		if got := project(firmwareCollection, doc, id, time.Now()); got != (n == 0) {
			t.Fatal("unexpected firmware replacement", doc)
		}
	}
	m, ok := bf3FirmwareMember(firmwareCollection+"/DPU_NIC", id)
	if !ok || m["Version"] != "32.43.1008" {
		t.Fatal(m)
	}
	if _, ok = bf3FirmwareMember(firmwareCollection+"/DPU_NIC", Identity{}); ok {
		t.Fatal("other models received BF3 inventory")
	}
	id.dpfProvisioning = true
	id.HostPFMAC = "02:00:00:00:00:02"
	for _, mode := range []string{"", "NicMode"} {
		doc := map[string]any{}
		if mode != "" {
			doc["Mode"] = mode
		}
		project(dpuOEMPath, doc, id, time.Now())
		if mode == "" && doc["Mode"] != "DpuMode" || mode != "" && doc["Mode"] != mode {
			t.Fatalf("unexpected DPF operating mode for %q: %v", mode, doc)
		}
	}
	if m, ok := bf3FirmwareMember(firmwareCollection+"/BMC_Firmware", id); !ok || m["Version"] != "BF-25.10-24" {
		t.Fatal("unexpected DPF BMC baseline", m)
	}
}

func TestBF3FirmwareReadsThroughOwnedCollection(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "unauthorized", 401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == firmwareCollection {
			w.Write([]byte(`{"Members":[],"Members@odata.count":0}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "https://"))
	n, _ := strconv.Atoi(port)
	proxy := Handler(Endpoint{Host: host, Port: n}, Identity{Kind: "bluefield-dpu", ProductName: "BlueField-3 SmartNIC Main Card"})
	for _, path := range []string{firmwareCollection, firmwareCollection + "/BMC_Firmware"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer fixture")
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, req)
		var doc map[string]any
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &doc) != nil {
			t.Fatal(rec.Code, rec.Body.String())
		}
		if path == firmwareCollection && len(doc["Members"].([]any)) != 4 {
			t.Fatal(doc)
		}
		if path != firmwareCollection && doc["Version"] != "BF-24.10-10" {
			t.Fatal(doc)
		}
	}
}

func TestBF3CardResolvesOwnedChassisAfterAuthenticatedRead(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "unauthorized", 401)
			return
		}
		if r.URL.Path != "/redfish/v1/Chassis/BlueField_0" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"Id":"BlueField_0","Model":"BlueField","Status":{"Health":"Warning"}}`)
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "https://"))
	n, _ := strconv.Atoi(port)
	proxy := Handler(Endpoint{Host: host, Port: n}, Identity{Kind: "bluefield-dpu", ProductName: "BlueField-3 SmartNIC Main Card", Serial: "fixture-dpu-card"})
	req := httptest.NewRequest("GET", bf3Card, nil)
	resp := httptest.NewRecorder()
	proxy.ServeHTTP(resp, req)
	if resp.Code != 401 {
		t.Fatal(resp.Code)
	}
	req.Header.Set("Authorization", "Bearer fixture")
	resp = httptest.NewRecorder()
	proxy.ServeHTTP(resp, req)
	var doc map[string]any
	if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &doc) != nil || doc["Id"] != "Card1" || doc["Model"] != "BlueField-3 SmartNIC Main Card" || doc["SerialNumber"] != "fixture-dpu-card" || doc["Status"].(map[string]any)["Health"] != "Warning" {
		t.Fatal(resp.Code, resp.Body.String())
	}
}

func TestHostSystemExpansionUsesOnlyAuthenticatedLocalMembers(t *testing.T) {
	uri := "/redfish/v1/Systems/HGX_Baseboard_0"
	reads := 0
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.RawQuery != "":
			http.Error(w, "query unsupported", 501)
		case r.URL.Path == "/redfish/v1/Systems":
			fmt.Fprintf(w, `{"Members":[{"@odata.id":%q}]}`, uri)
		case r.URL.Path == uri:
			reads++
			if r.Header.Get("Authorization") != "Bearer fixture" {
				http.Error(w, "unauthorized", 401)
				return
			}
			fmt.Fprint(w, `{"Id":"HGX_Baseboard_0","Manufacturer":"NVIDIA"}`)
		default:
			t.Fatal("unexpected read", r.URL.Path)
		}
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "https://"))
	n, _ := strconv.Atoi(port)
	handler := Handler(Endpoint{Host: host, Port: n}, Identity{Kind: "gb200-compute-tray", Serial: "fixture"})
	req := httptest.NewRequest("GET", "/redfish/v1/Systems?$expand=.($levels=1)", nil)
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != 401 {
		t.Fatal(resp.Code)
	}
	req.Header.Set("Authorization", "Bearer fixture")
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != 200 || !strings.Contains(resp.Body.String(), `"Manufacturer":"NVIDIA"`) || reads != 2 {
		t.Fatal(resp.Code, resp.Body.String(), reads)
	}
	uri = "/redfish/v1/Accounts/admin"
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != 502 || reads != 2 {
		t.Fatal("unsafe member was followed")
	}
}

func TestDPFHostRshimRelaysValidatedAction(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" || r.URL.Path != hostRshimSet {
			t.Fatal("unexpected upstream request", r.Header.Get("Content-Type"), r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"HostRshim":"Disabled"}` {
			http.Error(w, "invalid", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "https://"))
	n, _ := strconv.Atoi(port)
	proxy := Handler(Endpoint{Host: host, Port: n}, Identity{Kind: "bluefield-dpu", ProductName: "BlueField-3 SmartNIC Main Card", dpfProvisioning: true})
	for _, body := range []string{`{"HostRshim":"Disabled"}`, "invalid"} {
		req := httptest.NewRequest(http.MethodPost, hostRshimSet, strings.NewReader(body))
		req.Header.Set("Content-Type", "text/plain; charset=utf-8")
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, req)
		if body == "invalid" && w.Code != 400 || body != "invalid" && (w.Code != 200 || w.Body.String() != "{}") {
			t.Fatalf("unexpected RShim response %d %q", w.Code, w.Body.String())
		}
	}
}
