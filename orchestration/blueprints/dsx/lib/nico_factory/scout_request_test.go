// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type scoutTransport func(*http.Request) (*http.Response, error)

func (f scoutTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestScoutUsesNativeForgeAgentContractAndNeverReplaysUncertainEnrollment(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		t.Run(map[bool]string{false: "registered", true: "uncertain"}[uncertain], func(t *testing.T) {
			r, _, _ := prepared(t)
			cluster := newCluster()
			seedScoutRuntime(cluster, r)
			loads := 0
			transport := scoutTransport(func(req *http.Request) (*http.Response, error) {
				body := `{"success":true}`
				switch req.URL.Path {
				case "/api/v1/forge-agent/status":
					body = `{"success":true,"data":{"sessions":[]}}`
					if loads > 0 {
						stage := "succeeded"
						if uncertain {
							stage = "unknown"
						}
						body = `{"success":true,"data":{"sessions":[{"equipment":"host-1","role":"scout","session_stage":"` + stage + `","credential_state":"valid","machine_id":"machine-1","deployment_generation":2,"action_state":"idle"}]}}`
					}
				case "/api/v1/datacenter/inventory":
					body = fmt.Sprintf(`{"data":{"loaded":true,"inventory":{"deployment_generation":%d}}}`, 1+loads)
				case "/api/v1/settings":
				case "/api/v1/config/load":
					loads++
					var config map[string]any
					if err := json.NewDecoder(req.Body).Decode(&config); err != nil {
						t.Fatal(err)
					}
					equipment := obj(array(config["equipment"])[0])
					if equipment["forge_discovery"] != nil || obj(equipment["forge_agent"])["role"] != "scout" || obj(equipment["dmi"])["product_serial"] != "serial-1" || len(array(config["forge_services"])) != 1 {
						t.Fatal("retired or incomplete Scout configuration")
					}
				default:
					t.Fatalf("unexpected Scout API %s", req.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
			})
			client := Client{Kube: cluster, HTTP: &http.Client{Transport: transport}}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			p := plan{Fingerprint: "test-fingerprint", Devices: []device{{Label: "host-1", Serial: "serial-1", HostMAC: "02:00:00:00:00:01", HostIP: "198.19.0.2"}}}
			count, err := client.scout(ctx, r, p)
			if uncertain && err == nil {
				t.Fatal("uncertain registration accepted")
			}
			if !uncertain && (err != nil || count != 1) {
				t.Fatalf("registration failed: %d %v", count, err)
			}
			_, _ = client.scout(ctx, r, p)
			if loads != 1 {
				t.Fatalf("configuration replayed %d times", loads)
			}
		})
	}
}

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

func TestScoutRegistersThreeDistinctHostDPUPairs(t *testing.T) {
	r, _, _ := prepared(t)
	r.TimeoutSeconds = 7200
	enabled := true
	r.InstanceServicesEnabled = &enabled
	p := plan{Fingerprint: "three-pairs"}
	sourceEquipment := []any{map[string]any{"label": "rack-1", "type": "gb200-nvl72-rack"}}
	interfaces := []any{}
	ids := map[string]string{}
	for n := 1; n <= 3; n++ {
		host, dpu := fmt.Sprintf("host-%d", n), fmt.Sprintf("dpu-%d", n)
		hostIP, dpuIP := fmt.Sprintf("10.224.0.%d", n+2), fmt.Sprintf("198.20.0.%d", n)
		hostID := fmt.Sprintf("11111111-2222-4333-8444-%012d", n)
		dpuID := fmt.Sprintf("22222222-3333-4444-8555-%012d", n)
		ids[host], ids[dpu] = hostID, dpuID
		sourceEquipment = append(sourceEquipment, map[string]any{"label": host, "type": "gb200-compute-tray", "container": "rack-1", "attachments": []any{map[string]any{"kind": "pcie_card", "slot": "1", "equipment": dpu}}}, map[string]any{"label": dpu, "type": "bluefield-dpu", "container": "rack-1"})
		if n == 1 {
			obj(sourceEquipment[len(sourceEquipment)-1])["dmi"] = map[string]any{"product_name": "BlueField-3 SmartNIC Main Card"}
		}
		interfaces = append(interfaces, map[string]any{"id": map[string]any{"value": hostID}, "address": []any{hostIP}}, map[string]any{"id": map[string]any{"value": dpuID}, "address": []any{dpuIP}})
		p.Devices = append(p.Devices, device{Label: host, Serial: host, HostIP: hostIP, HostMAC: syntheticMAC("host", host)}, device{Label: dpu, Parent: host, Serial: dpu, HostIP: dpuIP, HostMAC: syntheticMAC("host", dpu)})
	}

	sourceData, _ := json.Marshal(map[string]any{"name": "native-physical-pairs", "equipment": sourceEquipment})
	if err := os.WriteFile(filepath.Join(r.Workspace, r.DatasetFile), sourceData, 0600); err != nil {
		t.Fatal(err)
	}
	loads := 0
	sessions := []any{}
	models := map[string]bool{"dpu-1": false, "dpu-2": false, "dpu-3": false}
	starts := 0
	transport := scoutTransport(func(req *http.Request) (*http.Response, error) {
		body := map[string]any{"success": true}
		switch req.URL.Path {
		case "/api/v1/forge-agent/status":
			body["data"] = map[string]any{"sessions": sessions}
		case "/api/v1/datacenter/inventory":
			body["data"] = map[string]any{"loaded": true, "inventory": map[string]any{"deployment_generation": 1 + loads}}
		case "/api/v1/settings":
			var settings map[string]any
			if err := json.NewDecoder(req.Body).Decode(&settings); err != nil {
				t.Fatal(err)
			}
			if settings["http_api_request_timeout_secs"] != float64(3600) {
				t.Fatal("Scout server timeout exceeds the supported one-hour ceiling", settings)
			}
		case "/api/v1/simulators":
			items := []any{}
			for label, running := range models {
				items = append(items, map[string]any{"label": label, "equipment_type": "bluefield-dpu", "running": running})
			}
			body["data"] = map[string]any{"simulators": items}
		case "/api/v1/config/load":
			loads++
			var config map[string]any
			if err := json.NewDecoder(req.Body).Decode(&config); err != nil {
				t.Fatal(err)
			}
			networks := map[string]netip.Prefix{}
			for _, raw := range array(config["management_networks"]) {
				n := obj(raw)
				prefix, err := netip.ParsePrefix(str(n["cidr"]))
				if err != nil {
					t.Fatal(err)
				}
				networks[str(n["label"])] = prefix
			}
			for _, raw := range array(config["equipment"]) {
				for _, rawNIC := range array(obj(raw)["management_interfaces"]) {
					nic := obj(rawNIC)
					assignment := obj(nic["assignment"])
					if assignment["type"] != "static" {
						continue
					}
					ip, err := netip.ParseAddr(str(assignment["address"]))
					if err != nil || !networks[str(nic["network"])].Contains(ip) {
						t.Fatalf("native agent source outside its management network: %v", nic)
					}
				}
			}
			for _, raw := range array(config["equipment"]) {
				e := obj(raw)
				label := str(e["label"])
				agent := obj(e["forge_agent"])
				if len(agent) == 0 {
					if e["type"] != "gb200-nvl72-rack" {
						t.Fatal("incorrect native rack container", e)
					}
					continue
				}
				if e["container"] != "rack-1" {
					t.Fatal("native agent lost its rack container", e)
				}
				if strings.HasPrefix(label, "dpu-") {
					host := strings.Replace(label, "dpu-", "host-", 1)
					if agent["role"] != "dpu" || agent["host_interface_id"] != ids[host] || agent["machine_interface_id"] != ids[label] || agent["source_interface"] == agent["admin_interface"] {
						t.Fatalf("incorrect DPU binding: %v", agent)
					}

					if e["type"] != "bluefield-dpu" || agent["factory_mac_interface"] != nil || obj(array(e["management_interfaces"])[0])["kind"] != "boot" {
						t.Fatal("lost physical DPU factory-MAC derivation", e)
					}

					dmi := obj(e["dmi"])
					wantProduct := "BlueField DPU"
					if label == "dpu-1" {
						wantProduct = "BlueField-3 SmartNIC Main Card"
					}
					if dmi["product_name"] != wantProduct {
						t.Fatalf("DPU generation differs from authored fixture: got %v, want %s", dmi["product_name"], wantProduct)
					}
					if dmi["board_serial"] != "Unspecified Base Board Serial Number" || dmi["chassis_serial"] != "Unspecified Chassis Board Serial Number" {
						t.Fatal("DPU serial tuple differs from NICo BMC-first identity", dmi)
					}
					if !strings.HasSuffix(str(agent["instance_services_address"]), ":7777") {
						t.Fatal("missing native DPU instance services")
					}

				} else if e["type"] != "gb200-compute-tray" || len(array(e["attachments"])) != 1 {
					t.Fatal("lost host physical attachment", e)
				} else if agent["role"] != "scout" {
					t.Fatal("incorrect host role")
				}
				sessions = append(sessions, map[string]any{"equipment": label, "role": agent["role"], "session_stage": "succeeded", "credential_state": "valid", "machine_id": label, "deployment_generation": 2, "action_state": "idle"})
			}
			if len(sessions) != 6 {
				t.Fatalf("expected six agents, got %d", len(sessions))
			}
		default:
			path := strings.TrimPrefix(req.URL.Path, "/api/v1/simulators/")
			label := strings.TrimSuffix(path, "/start")
			if _, selected := models[label]; !selected {
				t.Fatalf("unexpected API %s", req.URL.Path)
			}
			if strings.HasSuffix(path, "/start") {
				if req.Method != http.MethodPost || loads != 1 || len(sessions) != 6 || models[label] {
					t.Fatal("model start preceded admission or replayed an existing model")
				}
				models[label] = true
				starts++
			} else {
				body["data"] = map[string]any{"label": label, "equipment_type": "bluefield-dpu", "running": models[label], "connections": []any{map[string]any{"protocol": "Redfish", "address": "127.0.0.1", "port": 10000 + int(label[len(label)-1]-'0'), "state": "listening"}}}
			}
		}
		data, _ := json.Marshal(body)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: http.Header{}}, nil
	})
	cluster := newCluster()
	seedScoutRuntime(cluster, r)
	c := Client{Kube: cluster, HTTP: &http.Client{Transport: transport}, RPC: func(_ context.Context, method string, _ map[string]any) (map[string]any, error) {
		if method != "FindInterfaces" {
			t.Fatalf("unexpected RPC %s", method)
		}
		return map[string]any{"interfaces": interfaces}, nil
	}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if count, err := c.scout(ctx, r, p); err != nil || count != 6 || loads != 1 {
		t.Fatalf("pair registration: count=%d loads=%d error=%v", count, loads, err)
	}
	if count, err := c.scout(ctx, r, p); err != nil || count != 6 || loads != 1 || starts != 3 {
		t.Fatalf("pair recovery replayed enrollment or models: count=%d loads=%d starts=%d error=%v", count, loads, starts, err)
	}
	for label := range models {
		models[label] = false
	}
	if count, err := c.scout(ctx, r, p); err != nil || count != 6 || loads != 1 || starts != 6 {
		t.Fatalf("saved-config restart must resume existing sessions and restart only stopped models: count=%d loads=%d starts=%d error=%v", count, loads, starts, err)
	}
}
