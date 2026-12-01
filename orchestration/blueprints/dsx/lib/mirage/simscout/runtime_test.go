// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRPC struct {
	call func(context.Context, string, map[string]any) (map[string]any, error)
}

func (f fakeRPC) Call(c context.Context, n string, p map[string]any) (map[string]any, error) {
	return f.call(c, n, p)
}
func (f fakeRPC) Close() error { return nil }
func credential(t *testing.T) ([]byte, []byte) {
	t.Helper()
	public, private, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "simulation-test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(7 * 24 * time.Hour)}
	der, e := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if e != nil {
		t.Fatal(e)
	}
	key, e := x509.MarshalPKCS8PrivateKey(private)
	if e != nil {
		t.Fatal(e)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})
}
func config(n int) Config {
	yes := true
	c := Config{Simulation: &yes, Endpoint: "https://core.example:1079", CAFile: "/trust/core-ca.pem", ProbeImage: "registry.example/scout@sha256:" + strings.Repeat("a", 64), HardwareURL: "http://hardware.example:8088", HardwareGeneration: 1, HardwareRevision: "sha256:" + strings.Repeat("b", 64), CatalogTag: "dante-simulation"}
	for i := 0; i < n; i++ {
		h := Host{Label: fmt.Sprintf("rack-%d-host-%d", i/25, i), SourceIP: fmt.Sprintf("198.19.%d.%d", i/250, i%250+1), MAC: fmt.Sprintf("02:00:00:%02x:%02x:01", i/256, i%256), Serial: fmt.Sprint("SIM-", i), InterfaceID: fmt.Sprint("interface-", i)}
		h.Discovery = map[string]any{"create_machine": false, "discovery_reporter": "MACHINE_DISCOVERY_REPORTER_SCOUT", "machine_interface_id": map[string]any{"value": h.InterfaceID}, "info": map[string]any{"dmi_data": map[string]any{"product_serial": h.Serial}, "network_interfaces": []any{map[string]any{"mac_address": h.MAC}}}}
		c.Hosts = append(c.Hosts, h)
	}
	return c
}
func setup(t *testing.T, n int) (*Runtime, Config) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	s, e := OpenStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	r, e := New(s, 8)
	if e != nil {
		t.Fatal(e)
	}
	c := config(n)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		data := map[string]any{}
		switch {
		case q.URL.Path == "/api/v1/datacenter/inventory":
			data = map[string]any{"loaded": true, "inventory": map[string]any{"deployment_generation": c.HardwareGeneration, "static_revision": c.HardwareRevision}}
		case strings.HasSuffix(q.URL.Path, "/lifecycle"):
			data["operations"] = []any{}
		default:
			parts := strings.Split(q.URL.Path, "/")
			data = map[string]any{"label": parts[len(parts)-1], "running": true}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}))
	t.Cleanup(server.Close)
	c.HardwareURL = server.URL
	if e = r.Admit(c); e != nil {
		t.Fatal(e)
	}
	return r, c
}
func TestAdmissionRejectsDuplicateOrMismatchedIdentities(t *testing.T) {
	for _, edit := range []func(*Config){func(c *Config) { c.Hosts[1].SourceIP = c.Hosts[0].SourceIP }, func(c *Config) { c.Hosts[1].Serial = c.Hosts[0].Serial }, func(c *Config) { c.Hosts[1].MAC = c.Hosts[0].MAC }, func(c *Config) { c.Hosts[1].Discovery["create_machine"] = true }, func(c *Config) { c.Hosts[1].Discovery["machine_interface_id"] = map[string]any{"value": "other"} }, func(c *Config) { c.ProbeImage = "registry.example/scout:latest" }} {
		c := config(2)
		edit(&c)
		if c.Validate() == nil {
			t.Fatal("invalid admission accepted")
		}
	}
}
func TestJournalLockAndPrivatePermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s, e := OpenStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if other, e := OpenStore(dir); e == nil {
		other.Close()
		t.Fatal("competing state owner admitted")
	}
	if e = s.write("test.json", map[string]any{"private": "test"}); e != nil {
		t.Fatal(e)
	}
	i, _ := os.Stat(filepath.Join(dir, "test.json"))
	if i.Mode().Perm() != 0600 {
		t.Fatal(i.Mode())
	}
}
func TestLostDiscoveryReplyNeverReplaysAfterRestart(t *testing.T) {
	r, c := setup(t, 1)
	calls := 0
	r.dial = func(context.Context, Config, Host, Record) (RPC, error) {
		return fakeRPC{func(context.Context, string, map[string]any) (map[string]any, error) {
			calls++
			return nil, errors.New("lost reply")
		}}, nil
	}
	w := r.workers[0]
	if r.step(context.Background(), w) == nil {
		t.Fatal("lost reply accepted")
	}
	saved, e := r.store.load(c.Hosts[0])
	if e != nil || saved.Stage != "unknown" {
		t.Fatalf("not fenced: %#v %v", saved, e)
	}
	w.record = saved
	if r.step(context.Background(), w) == nil || calls != 1 {
		t.Fatalf("registration replayed %d times", calls)
	}
}
func TestCompletedMutationNotReplayedAfterReload(t *testing.T) {
	r, c := setup(t, 1)
	calls := 0
	w := r.workers[0]
	w.record.Stage = "succeeded"
	w.rpc = fakeRPC{func(context.Context, string, map[string]any) (map[string]any, error) {
		calls++
		return map[string]any{}, nil
	}}
	for range 2 {
		if _, e := r.mutation(context.Background(), w, "PersistValidationResult", "run-1:test-1", map[string]any{}); e != nil {
			t.Fatal(e)
		}
		v, e := r.store.load(c.Hosts[0])
		if e != nil {
			t.Fatal(e)
		}
		w.record = v
	}
	if calls != 1 {
		t.Fatal("mutation replayed", calls)
	}
}
func TestUnsupportedValidationNeverReportsSuccess(t *testing.T) {
	r, _ := setup(t, 1)
	w := r.workers[0]
	mutations := 0
	w.rpc = fakeRPC{func(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
		if name != "GetMachineValidationTests" {
			mutations++
			return map[string]any{}, nil
		}
		return map[string]any{"tests": []any{map[string]any{"custom_tags": []any{"dante-simulation"}, "command": "arbitrary physical test", "test_id": "test-1"}}}, nil
	}}
	e := r.validate(context.Background(), w, map[string]any{"is_enabled": true, "validation_id": map[string]any{"value": "run-1"}})
	if e == nil || mutations != 0 {
		t.Fatalf("unsupported validation acknowledged: %v %d", e, mutations)
	}
}
func TestFleetHasBoundedConcurrencyAcrossHundredsOfHosts(t *testing.T) {
	r, _ := setup(t, 256)
	cert, key := credential(t)
	var active, max, registered atomic.Int32
	var mu sync.Mutex
	seen := map[string]bool{}
	r.dial = func(_ context.Context, _ Config, h Host, _ Record) (RPC, error) {
		return fakeRPC{func(ctx context.Context, name string, _ map[string]any) (map[string]any, error) {
			if name != "DiscoverMachine" {
				return map[string]any{"noop": map[string]any{}}, nil
			}
			a := active.Add(1)
			defer active.Add(-1)
			for {
				m := max.Load()
				if a <= m || max.CompareAndSwap(m, a) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			mu.Lock()
			if seen[h.Label] {
				t.Error("duplicate registration")
			}
			seen[h.Label] = true
			mu.Unlock()
			registered.Add(1)
			return map[string]any{"machine_id": map[string]any{"id": "machine-" + h.Label}, "machine_certificate": map[string]any{"public_key": base64.StdEncoding.EncodeToString(cert), "private_key": base64.StdEncoding.EncodeToString(key)}}, nil
		}}, nil
	}
	r.interval = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	for registered.Load() < 256 {
		select {
		case <-ctx.Done():
			t.Fatal("fleet deadline", registered.Load())
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	<-done
	if max.Load() > 8 || max.Load() < 2 {
		t.Fatal("worker bound", max.Load())
	}
	if registered.Load() != 256 {
		t.Fatal(registered.Load())
	}
}

func TestOnlyNewestCompletedRestartIsAcknowledged(t *testing.T) {
	r, c := setup(t, 1)
	w := r.workers[0]
	cert, key := credential(t)
	w.record.Stage = "succeeded"
	w.record.Certificate = cert
	w.record.Key = key
	w.record.MachineID = "machine-1"
	boots := 0
	w.rpc = fakeRPC{func(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
		if name == "RebootCompleted" {
			boots++
		}
		return map[string]any{"noop": map[string]any{}}, nil
	}}
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, q *http.Request) {
		var data any
		switch {
		case q.URL.Path == "/api/v1/datacenter/inventory":
			data = map[string]any{"loaded": true, "inventory": map[string]any{"deployment_generation": c.HardwareGeneration, "static_revision": c.HardwareRevision}}
		case strings.HasSuffix(q.URL.Path, "/lifecycle"):
			data = map[string]any{"operations": []any{map[string]any{"id": "new-boot", "equipment_label": w.host.Label, "deployment_generation": float64(1), "action": "restart", "state": "completed"}, map[string]any{"id": "old-boot", "equipment_label": w.host.Label, "deployment_generation": float64(1), "action": "restart", "state": "completed"}}}
		default:
			data = map[string]any{"label": w.host.Label, "running": true}
		}
		_ = json.NewEncoder(out).Encode(map[string]any{"success": true, "data": data})
	}))
	defer server.Close()
	r.config.HardwareURL = server.URL
	for range 3 {
		if e := r.step(context.Background(), w); e != nil {
			t.Fatal(e)
		}
	}
	if boots != 1 || w.record.LastBoot != "new-boot" {
		t.Fatal("replayed old boot", boots, w.record.LastBoot)
	}
}
func TestStatusDoesNotWaitForSlowRPCOrExposeCredentials(t *testing.T) {
	r, c := setup(t, 1)
	w := r.workers[0]
	cert, key := credential(t)
	w.record.Stage = "succeeded"
	w.record.Certificate = cert
	w.record.Key = key
	w.record.MachineID = "machine-1"
	w.publish()
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	w.rpc = fakeRPC{func(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
		if name == "ForgeAgentControl" {
			close(entered)
			<-release
		}
		return map[string]any{"noop": map[string]any{}}, nil
	}}
	go func() { _ = r.step(context.Background(), w); close(done) }()
	<-entered
	before := time.Now()
	response := httptest.NewRecorder()
	r.Handler(c.Endpoint, c.HardwareURL, c.ProbeImage).ServeHTTP(response, httptest.NewRequest("GET", "/status", nil))
	elapsed := time.Since(before)
	close(release)
	<-done
	if elapsed > time.Second || response.Code != 200 {
		t.Fatal("status blocked behind RPC", elapsed)
	}
	if strings.Contains(response.Body.String(), base64.StdEncoding.EncodeToString(key)) || strings.Contains(response.Body.String(), "PRIVATE KEY") {
		t.Fatal("private credential exposed")
	}
}
func TestSimulationValidationPersistsRealProbeOutcomeAndDoesNotReplay(t *testing.T) {
	r, c := setup(t, 1)
	w := r.workers[0]
	w.record.MachineID = "machine-1"
	w.record.Stage = "succeeded"
	calls := map[string]int{}
	test := map[string]any{"test_id": "simulation-probe", "name": "Synthetic device health", "version": "V1", "verified": true, "contexts": []any{"Discovery"}, "custom_tags": []any{c.CatalogTag}, "plugin": map[string]any{"type": "container", "image": c.ProbeImage, "entrypoint": []any{"/usr/local/bin/dsx-scout", "probe", "device-running"}}}
	w.rpc = fakeRPC{func(_ context.Context, name string, p map[string]any) (map[string]any, error) {
		calls[name]++
		if name == "GetMachineValidationTests" {
			return map[string]any{"tests": []any{test}}, nil
		}
		if name == "PersistValidationResult" {
			result := obj(p["result"])
			if len(str(result["description"])) > 64 || result["exit_code"] != 0 || !strings.Contains(str(result["description"]), "simulation") {
				t.Error("invalid modeled probe result", result)
			}
		}
		return map[string]any{}, nil
	}}
	action := map[string]any{"is_enabled": true, "context": "Discovery", "validation_id": map[string]any{"value": "run-1"}}
	for range 2 {
		if e := r.validate(context.Background(), w, action); e != nil {
			t.Fatal(e)
		}
		v, e := r.store.load(c.Hosts[0])
		if e != nil {
			t.Fatal(e)
		}
		w.record = v
	}
	for _, name := range []string{"UpdateMachineValidationRun", "PersistValidationResult", "MachineValidationCompleted"} {
		if calls[name] != 1 {
			t.Fatal("validation mutation replayed", name, calls[name])
		}
	}
}

func TestDPUUsesDistinctMachineCredentialsAndOneRuntime(t *testing.T) {
	c := config(32)
	for i := range c.Hosts {
		h := &c.Hosts[i]
		h.DPU = &DPUIdentity{MachineID: fmt.Sprintf("fm100ds%d", i), ParentIP: "10.0.0.12", ParentMAC: "02:00:00:00:10:01", ParentInterface: "parent-pf"}
		h.Discovery["discovery_reporter"] = "MACHINE_DISCOVERY_REPORTER_DPU_AGENT"
		info := obj(h.Discovery["info"])
		info["machine_arch"] = "AARCH64"
		info["dpu_info"] = map[string]any{"factory_mac_address": h.DPU.ParentMAC}
	}
	store, err := OpenStore(filepath.Join(t.TempDir(), "dpu"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	runtime, err := New(store, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err = runtime.Admit(c); err != nil {
		t.Fatal(err)
	}
	if len(runtime.workers) != 32 || runtime.limit != 4 {
		t.Fatal("unexpected fleet concurrency")
	}
	for _, w := range runtime.workers {
		if w.status.Load().Role != "dpu" || w.record.Identity != digest(w.host) {
			t.Fatal("shared or incorrect DPU identity")
		}
	}
}

func TestDPUCompletesRequestedDiscoveryAndReportsOnlyItsAdminPF(t *testing.T) {
	r, _ := setup(t, 1)
	w := r.workers[0]
	w.host.DPU = &DPUIdentity{MachineID: "fm100ds1", ParentIP: "10.0.0.9", ParentMAC: "02:00:00:00:00:19", ParentInterface: "pf-uuid"}
	w.record.MachineID = w.host.DPU.MachineID
	w.record.Certificate, w.record.Key = credential(t)
	w.record.Stage = "succeeded"
	discovered, reports := 0, 0
	address := w.host.DPU.ParentIP
	w.rpc = fakeRPC{func(ctx context.Context, method string, p map[string]any) (map[string]any, error) {
		switch method {
		case "ForgeAgentControl":
			return map[string]any{"discovery": map[string]any{}}, nil
		case "DiscoveryCompleted":
			discovered++
			return nil, nil
		case "GetManagedHostNetworkConfig":
			return map[string]any{"use_admin_network": true, "host_interface_id": "pf-uuid", "managed_host_config_version": "V1", "admin_interface": map[string]any{"ip": address, "interface_prefix": "10.0.0.0/24"}}, nil
		case "RecordDpuNetworkStatus":
			reports++
			if p["network_config_version"] != "V1" || obj(p["dpu_machine_id"])["id"] != w.record.MachineID {
				t.Fatal(p)
			}
			return nil, nil
		default:
			t.Fatalf("unexpected DPU call %s", method)
			return nil, nil
		}
	}}
	if err := r.step(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	address = "10.0.0.10"
	if err := r.step(context.Background(), w); err == nil {
		t.Fatal("acknowledged another host's network")
	}
	if discovered != 1 || reports != 1 {
		t.Fatalf("discovery %d reports %d", discovered, reports)
	}
}

func TestEnrolledBF3RefreshKeepsIdentityAndRotatedCertificate(t *testing.T) {
	r, _ := setup(t, 1)
	w := r.workers[0]
	w.host.DPU = &DPUIdentity{MachineID: "fm100dstest"}
	info := obj(w.host.Discovery["info"])
	obj(info["dmi_data"])["product_name"] = "BlueField-3 SmartNIC Main Card"
	info["dpu_info"] = map[string]any{"factory_mac_address": "02:00:00:00:00:19"}
	identity := digest(w.host)
	w.record = Record{Stage: "succeeded", MachineID: w.host.DPU.MachineID, Identity: identity}
	w.record.Certificate, w.record.Key = credential(t)
	cert, key := credential(t)
	w.rpc = fakeRPC{func(_ context.Context, name string, p map[string]any) (map[string]any, error) {
		if name == "ForgeAgentControl" {
			return map[string]any{"noop": map[string]any{}}, nil
		}
		if name != "DiscoverMachine" || obj(obj(p["info"])["dpu_info"])["firmware_version"] != "32.43.1008" || obj(obj(p["info"])["dpu_info"])["part_description"] != "BlueField-3 SmartNIC Main Card" || p["create_machine"] != false {
			t.Fatal("unexpected refresh request", name)
		}
		return map[string]any{"machine_id": map[string]any{"id": w.record.MachineID}, "machine_interface_id": map[string]any{"value": w.host.InterfaceID}, "machine_certificate": map[string]any{"public_key": base64.StdEncoding.EncodeToString(cert), "private_key": base64.StdEncoding.EncodeToString(key)}}, nil
	}}
	if err := r.step(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	saved, err := r.store.load(w.host)
	if err != nil || saved.Stage != "succeeded" || saved.DiscoveryRevision == "" || digest(w.host) != identity || string(saved.Certificate) != string(cert) || string(saved.Key) != string(key) {
		t.Fatal("hardware refresh did not retain the enrolled identity and new credential", err)
	}
}
