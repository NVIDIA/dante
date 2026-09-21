// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func TestDatasetSnapshotsExactIdentities(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"unordered", `{"machines":[{"id":{"id":"b"},"state":"Ready"},{"id":{"id":"a"},"state":"HostInit"}]}`, true},
		{"missing", `{"machines":[{"id":{"id":"a"}}]}`, false},
		{"foreign", `{"machines":[{"id":{"id":"a"}},{"id":{"id":"c"}}]}`, false},
		{"duplicate", `{"machines":[{"id":{"id":"a"}},{"id":{"id":"a"}}]}`, false},
		{"empty-id", `{"machines":[{},{}]}`, false},
		{"malformed", `{`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := exactStratumSIMDatasetSnapshots(json.RawMessage(tc.body), []string{"a", "b"})
			if (err == nil) != tc.valid {
				t.Fatal(err)
			}
			if tc.valid && (!strings.Contains(string(result["a"]), "HostInit") || !strings.Contains(string(result["b"]), "Ready")) {
				t.Fatal(result)
			}
		})
	}
}

func TestDatasetSnapshotsBoundedRPCs(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	method := service.Methods().ByName(nico.ForgeFindMachinesByIDsMethod)
	var calls atomic.Int32
	server := grpc.NewServer(grpc.UnknownServiceHandler(func(_ any, stream grpc.ServerStream) error {
		request := dynamicpb.NewMessage(method.Input())
		if err := stream.RecvMsg(request); err != nil {
			return err
		}
		ids := request.Get(request.Descriptor().Fields().ByName("machine_ids")).List()
		if ids.Len() > 64 || ids.Len() == 0 {
			return fmt.Errorf("unexpected batch size %d", ids.Len())
		}
		values := []map[protoreflect.Name]any{}
		for i := ids.Len() - 1; i >= 0; i-- {
			id := nico.DynamicOptionalString(ids.Get(i).Message(), "id")
			values = append(values, map[protoreflect.Name]any{"id": map[protoreflect.Name]any{"id": id}, "state": "Ready"})
		}
		response := dynamicpb.NewMessage(method.Output())
		if err := nico.SetDynamicMessageFields(response, map[protoreflect.Name]any{"machines": values}); err != nil {
			return err
		}
		calls.Add(1)
		return stream.SendMsg(response)
	}))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer server.Stop()
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cert := &ClientCertificate{privateKeyPEM: []byte("test-only")}
	target, _ := normalizeForgeAdminTarget("", "", 0, "")
	c := Client{datasetSession: &stratumSIMDatasetSession{certificate: cert, target: target, connection: conn, service: service}}
	ids := make([]string, 1476)
	for i := range ids {
		ids[i] = fmt.Sprintf("machine-%d", i)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := c.GetStratumSIMDatasetSnapshots(ctx, cert, ids)
	if err != nil || len(result) != 1476 || calls.Load() != 24 {
		t.Fatalf("results=%d calls=%d err=%v", len(result), calls.Load(), err)
	}
	for _, bad := range [][]string{{""}, {"a", "a"}} {
		if _, err := c.GetStratumSIMDatasetSnapshots(ctx, cert, bad); err == nil {
			t.Fatal("accepted invalid IDs")
		}
	}
	if calls.Load() != 24 {
		t.Fatal("invalid input made RPCs")
	}
	c.datasetSnapshots = result
	if _, err := c.stratumSIMHostSnapshot(ctx, cert, "foreign"); err == nil {
		t.Fatal("missing snapshot fell through to RPC")
	}
	if _, err := c.GetStratumSIMDatasetSnapshots(ctx, &ClientCertificate{dryRun: true}, ids); err != nil {
		t.Fatal(err)
	}
}

func datasetLeaseTestRequest() StratumSIMHostRequest {
	return StratumSIMHostRequest{Enabled: true, ExpectedMachineID: "expected-a", SimulatorLabel: "host-a", DatasetNamespace: "stratumsim-test", DatasetSHA256: strings.Repeat("a", 64), HostNetworkName: "hosts", HostNetworkCIDR: "198.18.0.0/24", NativeEndpoint: "http://127.0.0.1:8088", Identity: StratumSIMNICoIdentity{HostMACAddress: "02:00:00:00:00:01", ChassisSerialNumber: "STRATUMSIM-A", SystemUUID: "00000000-0000-4000-8000-000000000001"}}
}

func TestDatasetLeaseBatchGuardsAndExactReadback(t *testing.T) {
	req := datasetLeaseTestRequest()
	if err := validateStratumSIMDatasetLeaseBatch([]StratumSIMHostRequest{req}); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*StratumSIMHostRequest){
		func(r *StratumSIMHostRequest) { r.DatasetNamespace = "other" },
		func(r *StratumSIMHostRequest) { r.DatasetSHA256 = "not-a-hash" },
		func(r *StratumSIMHostRequest) { r.HostNetworkCIDR = "198.19.0.0/24" },
		func(r *StratumSIMHostRequest) { r.Identity.SystemUUID = "invalid" },
		func(r *StratumSIMHostRequest) { r.Identity.HostMACAddress = req.Identity.HostMACAddress },
	} {
		other := req
		other.ExpectedMachineID = "expected-b"
		other.SimulatorLabel = "host-b"
		other.Identity.HostMACAddress = "02:00:00:00:00:02"
		other.Identity.SystemUUID = "00000000-0000-4000-8000-000000000002"
		mutate(&other)
		if err := validateStratumSIMDatasetLeaseBatch([]StratumSIMHostRequest{req, other}); err == nil {
			t.Fatal("accepted unsafe lease batch")
		}
	}
	lease := StratumSIMNativeLease{Equipment: req.SimulatorLabel, Interface: stratumSIMBootInterface, Network: req.HostNetworkName, MAC: req.Identity.HostMACAddress, Address: "198.18.0.5", State: "dhcp_bound", Source: "external_import", ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	index, err := indexStratumSIMDatasetLeases([]StratumSIMNativeLease{lease})
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := matchStratumSIMDatasetLease(index, req)
	if err != nil || !found || !reflect.DeepEqual(got, lease) {
		t.Fatalf("%v %v %v", got, found, err)
	}
	if _, err := indexStratumSIMDatasetLeases([]StratumSIMNativeLease{lease, lease}); err == nil {
		t.Fatal("duplicate lease accepted")
	}
	lease.MAC = "02:00:00:00:00:ff"
	index[req.SimulatorLabel] = lease
	if _, _, err := matchStratumSIMDatasetLease(index, req); err == nil {
		t.Fatal("foreign MAC accepted")
	}
	lease.ExpiresAt = time.Now().Add(-time.Second).UTC().Format(time.RFC3339)
	index[req.SimulatorLabel] = lease
	if _, found, err := matchStratumSIMDatasetLease(index, req); err != nil || found {
		t.Fatal("expired lease must be renewed")
	}
}

func TestDatasetScoutConnectionReuseAndClear(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	pair := server.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	identity := func() *ClientCertificate {
		return &ClientCertificate{certificatePEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}), privateKeyPEM: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), issuingCAPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]})}
	}
	admin, err := grpc.NewClient("127.0.0.1:1", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	cert := identity()
	a, b := &stratumSIMScoutSession{certificate: identity()}, &stratumSIMScoutSession{certificate: identity()}
	x, err := a.scoutConnection(admin, "test", cert, true)
	if err != nil {
		t.Fatal(err)
	}
	y, err := a.scoutConnection(admin, "test", cert, true)
	if err != nil || x != y {
		t.Fatal("host connection not reused", err)
	}
	z, err := b.scoutConnection(admin, "test", cert, true)
	if err != nil || x == z {
		t.Fatal("different hosts share connection", err)
	}
	single, err := a.scoutConnection(admin, "test", cert, false)
	if err != nil || single == x {
		t.Fatal("single-host connection reused", err)
	}
	single.Close()
	b.expiresAt = time.Now().Add(-time.Second)
	if _, err := b.scoutConnection(admin, "test", cert, true); err == nil || z.GetState() != connectivity.Shutdown {
		t.Fatal("expired Scout connection reused")
	}
	cert.stratumSIMHosts = map[string]*stratumSIMScoutSession{"a": a, "b": b}
	cert.clear()
	if x.GetState() != connectivity.Shutdown || z.GetState() != connectivity.Shutdown || a.connection != nil || b.connection != nil || len(a.certificate.privateKeyPEM) != 0 {
		t.Fatal("Scout transports or credentials survived cleanup")
	}
}

func TestDatasetDHCPBatchFailureDoesNotReplay(t *testing.T) {
	for _, failure := range []string{"acquire", "import", "rejected", "missing"} {
		t.Run(failure, func(t *testing.T) {
			var acquisitions, imports int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"leases": []any{}}})
					return
				}
				imports++
				if failure == "import" {
					http.Error(w, "uncertain import", http.StatusServiceUnavailable)
					return
				}
				n := 1
				rejected := 0
				if failure == "rejected" {
					n = 0
					rejected = 1
				}
				json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]int{"imported": n, "rejected": rejected}})
			}))
			defer server.Close()
			req := datasetLeaseTestRequest()
			req.NativeEndpoint = server.URL
			_, err := (Client{remote: true}).ensureStratumSIMDatasetHostLeases(context.Background(), []StratumSIMHostRequest{req}, func([]StratumSIMHostRequest) ([]map[string]any, error) {
				acquisitions++
				if failure == "acquire" {
					return nil, fmt.Errorf("failed ACK validation")
				}
				return []map[string]any{{"mac": req.Identity.HostMACAddress}}, nil
			})
			if err == nil || acquisitions != 1 || imports > 1 {
				t.Fatalf("acquire=%d import=%d error=%v", acquisitions, imports, err)
			}
			if failure == "acquire" && imports != 0 {
				t.Fatal("failed ACK imported")
			}
		})
	}
}

func TestDatasetDHCPBatchRoundTripAndResume(t *testing.T) {
	var reads, imports, acquisitions int
	leases := []StratumSIMNativeLease{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			reads++
			json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"leases": leases}})
			return
		}
		imports++
		var payload struct {
			Leases []struct {
				Equipment string `json:"equipment"`
				Interface string `json:"interface"`
				MAC       string `json:"mac"`
				Address   string `json:"address"`
			} `json:"leases"`
			Allow bool `json:"allow_unknown_interfaces"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			http.Error(w, "invalid", 400)
			return
		}
		if payload.Allow || len(payload.Leases) > 64 {
			t.Error("unsafe import payload")
		}
		for _, l := range payload.Leases {
			leases = append(leases, StratumSIMNativeLease{Equipment: l.Equipment, Interface: l.Interface, MAC: l.MAC, Address: l.Address, Network: "hosts", State: "dhcp_bound", Source: "external_import", ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]int{"imported": len(payload.Leases), "rejected": 0}})
	}))
	defer server.Close()
	requests := make([]StratumSIMHostRequest, 130)
	for i := range requests {
		r := datasetLeaseTestRequest()
		r.NativeEndpoint = server.URL
		r.ExpectedMachineID = fmt.Sprintf("expected-%d", i)
		r.SimulatorLabel = fmt.Sprintf("host-%d", i)
		r.Identity.HostMACAddress = fmt.Sprintf("02:00:00:00:00:%02x", i+1)
		r.Identity.SystemUUID = fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1)
		requests[i] = r
	}
	acquire := func(batch []StratumSIMHostRequest) ([]map[string]any, error) {
		acquisitions++
		if len(batch) > 64 {
			t.Fatal("unbounded DHCP invocation")
		}
		out := []map[string]any{}
		for _, r := range batch {
			var index int
			fmt.Sscanf(r.SimulatorLabel, "host-%d", &index)
			out = append(out, map[string]any{"equipment": r.SimulatorLabel, "interface": stratumSIMBootInterface, "mac": r.Identity.HostMACAddress, "address": fmt.Sprintf("198.18.0.%d", index+5), "lease_seconds": 3595})
		}
		return out, nil
	}
	c := Client{remote: true}
	result, err := c.ensureStratumSIMDatasetHostLeases(context.Background(), requests, acquire)
	if err != nil || len(result) != 130 || reads != 4 || imports != 3 || acquisitions != 3 {
		t.Fatalf("result=%d reads=%d imports=%d acquisitions=%d error=%v", len(result), reads, imports, acquisitions, err)
	}
	result, err = c.ensureStratumSIMDatasetHostLeases(context.Background(), requests, acquire)
	if err != nil || len(result) != 130 || reads != 5 || imports != 3 || acquisitions != 3 {
		t.Fatalf("resume repeated acquisition: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.ensureStratumSIMDatasetHostLeases(ctx, requests, acquire); err == nil {
		t.Fatal("ignored cancellation")
	}
	if reads != 5 || imports != 3 {
		t.Fatal("cancelled batch performed IO")
	}
}

func TestDatasetHardwareRefreshPreservesIdentityAndRefreshesListeners(t *testing.T) {
	var fullProbes, leafReads, listenerReads atomic.Int32
	var changed, failListener, missingSerial atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") == "" {
			listenerReads.Add(1)
			if failListener.Load() {
				json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"connections": []any{}}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"connections": []map[string]any{{"protocol": "Redfish", "state": "available", "address": "10.0.0.9", "port": 12345}}}})
			return
		}
		mac := "02:00:00:00:00:01"
		if changed.Load() {
			mac = "02:00:00:00:00:02"
		}
		var body any
		switch r.URL.Query().Get("path") {
		case "/redfish/v1/Systems":
			fullProbes.Add(1)
			body = map[string]any{"Members": []map[string]string{{"@odata.id": "/redfish/v1/Systems/1"}}}
		case "/redfish/v1/Systems/1":
			// Native shelf Systems omit UUID. Preserve that optional absence
			// without treating a missing previously observed serial as equal.
			system := map[string]string{"Model": "switch", "SerialNumber": "serial-a"}
			if missingSerial.Load() {
				delete(system, "SerialNumber")
			}
			body = system
		case "/redfish/v1/Managers":
			body = map[string]any{"Members": []map[string]string{{"@odata.id": "/redfish/v1/Managers/1"}}}
		case "/redfish/v1/Managers/1/EthernetInterfaces":
			body = map[string]any{"Members": []map[string]string{{"@odata.id": "/redfish/v1/Managers/1/EthernetInterfaces/1"}}}
		case "/redfish/v1/Managers/1/EthernetInterfaces/1":
			leafReads.Add(1)
			body = map[string]string{"MACAddress": mac}
		default:
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(body)
	}))
	defer server.Close()
	selected := []StratumSIMDatasetEquipment{{Label: "switch-a", Type: "nvlink-switch", Enabled: true, Protocols: []dataset.Protocol{{Type: "Redfish"}}}, {Label: "host-a", Type: "vera-rubin-compute-tray", Enabled: true, Protocols: []dataset.Protocol{{Type: "Redfish"}}}}
	c := NewClient("")
	before, err := c.ObserveStratumSIMDatasetHardware(context.Background(), server.URL, selected)
	if err != nil || len(before) != 2 {
		t.Fatal(err)
	}
	for i := range before {
		before[i].RedfishPort = 1
	}
	fullProbes.Store(0)
	leafReads.Store(0)
	listenerReads.Store(0)
	after, err := c.RefreshStratumSIMDatasetHardware(context.Background(), server.URL, selected, before)
	if err != nil || len(after) != 2 {
		t.Fatal(err)
	}
	if fullProbes.Load() != 1 || leafReads.Load() != 2 || listenerReads.Load() != 2 {
		t.Fatalf("full=%d leaf=%d runtime=%d", fullProbes.Load(), leafReads.Load(), listenerReads.Load())
	}
	for i := range after {
		if after[i].RedfishPort != 12345 || after[i].RedfishAddress != "10.0.0.9" || after[i].Label != before[i].Label || !reflect.DeepEqual(after[i].BMCMACs, before[i].BMCMACs) {
			t.Fatal("stale listener or moved identity")
		}
	}
	if before[0].RedfishPort != 1 {
		t.Fatal("mutated original evidence")
	}
	missingSerial.Store(true)
	fullProbes.Store(0)
	after, err = c.RefreshStratumSIMDatasetHardware(context.Background(), server.URL, selected, before)
	if err != nil || fullProbes.Load() != 2 || after[0].Systems[0].Serial != "" {
		t.Fatal("disappearing serial did not force full probe", err)
	}
	missingSerial.Store(false)
	changed.Store(true)
	fullProbes.Store(0)
	after, err = c.RefreshStratumSIMDatasetHardware(context.Background(), server.URL, selected, before)
	if err != nil || fullProbes.Load() != 2 || after[0].BMCMACs[0] != "02:00:00:00:00:02" {
		t.Fatal("changed identity did not force full probe", err)
	}
	// Evidence reconstructed from a checkpoint must always receive full probes.
	encoded, _ := json.Marshal(before)
	var restored []StratumSIMDatasetHardware
	json.Unmarshal(encoded, &restored)
	fullProbes.Store(0)
	if _, err = c.RefreshStratumSIMDatasetHardware(context.Background(), server.URL, selected, restored); err != nil || fullProbes.Load() != 2 {
		t.Fatal("checkpoint evidence reused", err)
	}
	failListener.Store(true)
	if _, err = c.RefreshStratumSIMDatasetHardware(context.Background(), server.URL, selected, before); err == nil {
		t.Fatal("missing runtime listener accepted")
	}
}
