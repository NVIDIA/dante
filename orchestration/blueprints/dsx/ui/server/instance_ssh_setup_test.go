// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"golang.org/x/crypto/ssh"
)

func TestDANTESSHSetupPreservesKeysAndReusesRecords(t *testing.T) {
	keyPath, signer := keyPair(t, t.TempDir(), "identity")
	yes := true
	p := terminalProfile{config: tasks.VisualizerSSHConnectionProfile{ID: "onboarding", Name: "Onboarding", Route: "ssh", GuestUser: "rocky", PrivateKeyFile: keyPath, TenantIDs: []string{"tenant-a"}, SiteIDs: []string{"site-a"}, AllowDevelopmentIdentity: &yes}}
	var mu sync.Mutex
	keys := []sshSetupKey{}
	groups := []sshSetupGroup{}
	writes := []string{}
	attached := []string{"existing-group"}
	failGroup := true
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/tenant/current":
			json.NewEncoder(w).Encode(map[string]string{"id": "tenant-a"})
		case "/instance/" + testTerminalInstance:
			if r.Method == "PATCH" {
				var req struct {
					Groups []string `json:"sshKeyGroupIds"`
				}
				json.NewDecoder(r.Body).Decode(&req)
				attached = req.Groups
				writes = append(writes, "patch instance")
			}
			json.NewEncoder(w).Encode(map[string]any{"id": testTerminalInstance, "tenantId": "tenant-a", "siteId": "site-a", "status": "Ready", "interfaces": []any{map[string]any{"ipAddresses": []string{"10.1.0.4"}}}, "sshKeyGroupIds": attached})
		case "/sshkey":
			if r.Method == "GET" {
				json.NewEncoder(w).Encode(keys)
				return
			}
			var req map[string]string
			json.NewDecoder(r.Body).Decode(&req)
			if strings.Contains(req["publicKey"], "PRIVATE") || req["publicKey"] != strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) {
				t.Error("API must receive only the correct public key")
			}
			keys = append(keys, sshSetupKey{ID: "new-key", Fingerprint: strings.TrimPrefix(ssh.FingerprintSHA256(signer.PublicKey()), "SHA256:")})
			writes = append(writes, "create key")
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(keys[0])
		case "/sshkeygroup":
			if r.Method == "GET" {
				json.NewEncoder(w).Encode(groups)
				return
			}
			if failGroup {
				failGroup = false
				w.WriteHeader(503)
				return
			}
			var req struct {
				Name               string `json:"name"`
				SiteIDs, SSHKeyIDs []string
			}
			json.NewDecoder(r.Body).Decode(&req)
			if len(req.SiteIDs) != 1 || req.SiteIDs[0] != "site-a" || len(req.SSHKeyIDs) != 1 || req.SSHKeyIDs[0] != "new-key" {
				t.Errorf("unexpected group request %+v", req)
			}
			var g sshSetupGroup
			g.ID = "new-group"
			g.Name = req.Name
			g.SSHKeys = keys
			json.Unmarshal([]byte(`[{"site":{"id":"site-a"},"status":"Ready"}]`), &g.SiteAssociations)
			groups = append(groups, g)
			writes = append(writes, "create group")
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(g)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	h, _ := terminalFixture(t)
	h.baseURL = api.URL + "/"
	h.client = api.Client()
	p.networks = h.networks
	h.profiles = []terminalProfile{p}
	request := func(body string, csrf string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://dante/setup", strings.NewReader(body))
		r.Header.Set("Origin", "http://dante")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Nico-Terminal-CSRF", csrf)
		w := httptest.NewRecorder()
		h.setup(w, r)
		return w
	}
	body := `{"profileId":"onboarding","siteId":"site-a","instanceId":"` + testTerminalInstance + `"}`
	if r := request(body, "wrong"); r.Code != 403 {
		t.Fatalf("missing CSRF %d", r.Code)
	}
	if r := request(strings.Replace(body, "site-a", "foreign-site", 1), h.csrf); r.Code != 403 {
		t.Fatalf("wrong site %d", r.Code)
	}
	if len(writes) != 0 {
		t.Fatal("unauthorized setup mutated NICo")
	}
	if r := request(body, h.csrf); r.Code != 502 {
		t.Fatalf("partial failure %d %s", r.Code, r.Body)
	}
	if len(attached) != 1 || len(keys) != 1 {
		t.Fatal("partial failure changed instance or lost registered key")
	}
	for range 2 {
		if r := request(body, h.csrf); r.Code != 200 {
			t.Fatalf("retry %d %s", r.Code, r.Body)
		}
	}
	if strings.Join(writes, ",") != "create key,create group,patch instance" {
		t.Fatalf("duplicate or destructive writes: %v", writes)
	}
	if strings.Join(attached, ",") != "existing-group,new-group" {
		t.Fatalf("replaced previous access: %v", attached)
	}
	r := httptest.NewRequest("GET", "http://dante/setup", nil)
	w := httptest.NewRecorder()
	h.setup(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), keyPath) || strings.Contains(w.Body.String(), "PRIVATE KEY") {
		t.Fatalf("setup metadata leaked private data: %d", w.Code)
	}
}
func TestDANTESSHRegistrationBeforeInstanceExists(t *testing.T) {
	h, _ := terminalFixture(t)
	h.requireUser = true
	// No caller token means no API work, even on the key-registration endpoint.
	r := httptest.NewRequest("GET", "http://dante/setup", nil)
	w := httptest.NewRecorder()
	h.setup(w, r)
	if w.Code != 401 {
		t.Fatalf("anonymous access %d", w.Code)
	}
	_, err := h.authorizedProfiles(context.Background())
	if err == nil {
		t.Fatal("unverified bearer user was accepted")
	}
}
