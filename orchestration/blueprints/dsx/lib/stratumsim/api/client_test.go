// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(status int, data any) *http.Response {
	raw, _ := json.Marshal(map[string]any{"success": status == 200, "data": data})
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(raw))), Header: http.Header{}}
}

type simulatorFixture struct {
	dataset     *Dataset
	loaded      bool
	description string
	inventory   []simulatorStatus
	connections []Connection
	loads       int
	starts      int
	failStart   bool
	requests    int
}

func simulator(t *testing.T) (*Client, *simulatorFixture) {
	t.Helper()
	f := &simulatorFixture{dataset: parsedFixture(t), connections: []Connection{
		{Protocol: "Redfish", Address: "0.0.0.0", Port: 29001, State: "available"},
		{Protocol: "NVOS", Surface: "NVUE", Address: "0.0.0.0", Port: 29101, State: "available"},
		{Protocol: "NVOS", Surface: "SSH/SFTP", Address: "0.0.0.0", Port: 29201, State: "available"},
		{Protocol: "NVOS", Surface: "NMX-C", Address: "0.0.0.0", Port: 29301, State: "available"},
		{Protocol: "NVOS", Surface: "gNMI", Address: "0.0.0.0", Port: 29401},
	}}
	c, err := NewClient("http://simulator.invalid:8088", &http.Client{Transport: roundTripFunc(f.roundTrip)}, Options{PollInterval: time.Millisecond, ReadyTimeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func (f *simulatorFixture) roundTrip(r *http.Request) (*http.Response, error) {
	f.requests++
	switch r.URL.Path {
	case "/api/v1/health":
		return response(200, map[string]any{"status": "healthy"}), nil
	case "/api/v1/deployments/current":
		return response(200, map[string]any{"loaded": f.loaded, "datacenter": map[string]any{"description": f.description}}), nil
	case "/api/v1/simulators":
		return response(200, map[string]any{"total": len(f.inventory), "simulators": f.inventory}), nil
	case "/api/v1/config/load":
		f.loads++
		var posted struct {
			Metadata struct{ Description string } `json:"metadata"`
		}
		if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
			return nil, err
		}
		f.loaded, f.description = true, posted.Metadata.Description
		for _, e := range f.dataset.Equipment {
			f.inventory = append(f.inventory, simulatorStatus{Label: e.Label, Type: e.Type})
		}
		return response(200, map[string]any{"failed": 0}), nil
	case "/api/v1/simulators/switch-a/start":
		f.starts++
		for i := range f.inventory {
			if f.inventory[i].Label == "switch-a" {
				f.inventory[i].Running = true
			}
		}
		if f.failStart {
			f.failStart = false
			return nil, errors.New("lost response containing keep-private")
		}
		return response(200, map[string]any{}), nil
	case "/api/v1/simulators/switch-a":
		return response(200, map[string]any{"label": "switch-a", "equipment_type": "vera-rubin-nvlink-switch", "connections": f.connections}), nil
	default:
		return response(404, "keep-private"), nil
	}
}

func TestEnsureLoadedAndStartAreIdempotentWithActualListeners(t *testing.T) {
	c, f := simulator(t)
	selected, _ := SelectRacks(f.dataset, nil)
	for attempt := 0; attempt < 2; attempt++ {
		loaded, err := c.EnsureLoaded(context.Background(), f.dataset)
		if err != nil || !loaded.Loaded || loaded.Reused != (attempt == 1) {
			t.Fatalf("load result %+v: %v", loaded, err)
		}
		devices, err := c.Start(context.Background(), f.dataset, selected)
		if err != nil || len(devices) != 1 || devices[0].Label != "switch-a" || devices[0].Rack != "rack-a" {
			t.Fatalf("unexpected device result %+v: %v", devices, err)
		}
		ports := map[string]int{}
		for _, connection := range devices[0].Connections {
			ports[connection.Protocol] = connection.Port
		}
		if ports["Redfish"] != 29001 || ports["NVUE"] != 29101 || ports["SSH/SFTP"] != 29201 || ports["NMX-C"] != 29301 || ports["gNMI"] != 29401 {
			t.Fatalf("runtime ports were not preserved: %v", ports)
		}
	}
	if f.loads != 1 || f.starts != 1 {
		t.Fatalf("replayed mutations: loads=%d starts=%d", f.loads, f.starts)
	}
	// A replacement memory-mode Pod has no loaded state and is safely reloaded.
	f.loaded, f.description, f.inventory = false, "", nil
	if _, err := c.EnsureLoaded(context.Background(), f.dataset); err != nil || f.loads != 2 {
		t.Fatalf("failed to recover empty replacement Pod: %v", err)
	}
}

func TestMissingEquipmentAPIHasActionableError(t *testing.T) {
	c, f := simulator(t)
	c.http.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusNotFound, "keep-private"), nil
	})
	if _, err := c.EnsureLoaded(context.Background(), f.dataset); !errors.Is(err, ErrUnsupportedAPI) {
		t.Fatalf("expected an unsupported equipment API error, got %v", err)
	}
	if _, err := c.inventory(context.Background()); !errors.Is(err, ErrUnsupportedAPI) {
		t.Fatalf("expected an unsupported inventory API error, got %v", err)
	}
}

func TestPrePaginationInventory(t *testing.T) {
	c, _ := simulator(t)
	c.http.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, map[string]any{"simulators": []simulatorStatus{{Label: "a", Type: "rack"}}}), nil
	})
	items, err := c.inventory(context.Background())
	if err != nil || len(items) != 1 || items[0].Label != "a" {
		t.Fatalf("old complete inventory is invalid: %v, %v", items, err)
	}
}

func TestDatasetMismatchDoesNotLoadOrStart(t *testing.T) {
	for _, mode := range []string{"foreign marker", "foreign inventory", "wrong type"} {
		t.Run(mode, func(t *testing.T) {
			c, f := simulator(t)
			switch mode {
			case "foreign marker":
				f.loaded, f.description = true, "unrelated"
			case "foreign inventory":
				f.inventory = []simulatorStatus{{Label: "existing", Type: "rack"}}
			case "wrong type":
				if _, err := c.EnsureLoaded(context.Background(), f.dataset); err != nil {
					t.Fatal(err)
				}
				f.loads = 0
				f.inventory[1].Type = "different"
			}
			if _, err := c.EnsureLoaded(context.Background(), f.dataset); !errors.Is(err, ErrDatasetMismatch) {
				t.Fatalf("expected mismatch, got %v", err)
			}
			selected, _ := SelectRacks(f.dataset, nil)
			if _, err := c.Start(context.Background(), f.dataset, selected); !errors.Is(err, ErrDatasetMismatch) {
				t.Fatalf("expected start refusal, got %v", err)
			}
			if f.loads != 0 || f.starts != 0 {
				t.Fatal("mutated an unrelated dataset")
			}
		})
	}
}

func TestAmbiguousStartResponseIsObservedBeforeRetry(t *testing.T) {
	c, f := simulator(t)
	if _, err := c.EnsureLoaded(context.Background(), f.dataset); err != nil {
		t.Fatal(err)
	}
	selected, _ := SelectRacks(f.dataset, nil)
	f.failStart = true
	if _, err := c.Start(context.Background(), f.dataset, selected); err == nil || strings.Contains(err.Error(), "keep-private") {
		t.Fatalf("expected sanitized uncertain result, got %v", err)
	}
	if _, err := c.Start(context.Background(), f.dataset, selected); err != nil || f.starts != 1 {
		t.Fatalf("retry replayed start: count=%d error=%v", f.starts, err)
	}
}

func TestDiscoverRejectsUnpublishableAndMissingListeners(t *testing.T) {
	for _, mode := range []string{"loopback", "invalid port", "duplicate", "missing", "stopped"} {
		t.Run(mode, func(t *testing.T) {
			c, f := simulator(t)
			if _, err := c.EnsureLoaded(context.Background(), f.dataset); err != nil {
				t.Fatal(err)
			}
			selected, _ := SelectRacks(f.dataset, nil)
			switch mode {
			case "loopback":
				f.connections[0].Address = "127.0.0.1"
			case "invalid port":
				f.connections[0].Port = 65536
			case "duplicate":
				f.connections = append(f.connections, f.connections[0])
			case "missing":
				f.connections = f.connections[1:]
			case "stopped":
				f.connections[0].State = "stopped"
			}
			if _, err := c.Start(context.Background(), f.dataset, selected); err == nil {
				t.Fatal("accepted unusable endpoint evidence")
			}
			if f.starts != 1 {
				t.Fatal("replayed start while waiting for listener readiness")
			}
		})
	}
}

func TestInvalidSelectionIsRejectedBeforeAnyRequests(t *testing.T) {
	c, f := simulator(t)
	selected, _ := SelectRacks(f.dataset, nil)
	selected[1].Type = "different"
	for _, invalid := range [][]Equipment{selected, {{}}, nil} {
		if _, err := c.Start(context.Background(), f.dataset, invalid); err == nil {
			t.Fatal("accepted invalid selection")
		}
	}
	if f.requests != 0 {
		t.Fatal("performed I/O before validating all selection inputs")
	}
}

func TestDryRunNeverContactsAPIOrClaimsObservedDevices(t *testing.T) {
	d := parsedFixture(t)
	c, err := NewClient("http://simulator.invalid", &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("dry run contacted API")
		return nil, nil
	})}, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	selected, _ := SelectRacks(d, nil)
	result, err := c.EnsureLoaded(context.Background(), d)
	if err != nil || !result.Planned || result.Loaded {
		t.Fatalf("dry run claimed a loaded dataset: %+v %v", result, err)
	}
	devices, err := c.Start(context.Background(), d, selected)
	if err != nil || len(devices) != 0 {
		t.Fatal("dry run claimed actual runtime listeners")
	}
	if err := c.WaitHealthy(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestAPIValidationAndErrorsExcludeResponseSecrets(t *testing.T) {
	for _, base := range []string{"file:///tmp/a", "http://u:keep-private@host", "http://host?key=keep-private", "http://host/path", "http://host#fragment", "http://host:99999"} {
		if _, err := NewClient(base, nil, Options{}); err == nil || strings.Contains(err.Error(), "keep-private") {
			t.Fatalf("invalid endpoint was accepted or leaked: %v", err)
		}
	}
	for _, body := range []string{`{"success":false,"error":"keep-private"}`, `{"success":true,"data":"keep-private"}`, `{"success":true,"data":{}} junk keep-private`} {
		c, _ := NewClient("http://simulator.invalid", &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}, Options{})
		if _, err := c.EnsureLoaded(context.Background(), parsedFixture(t)); err == nil || strings.Contains(err.Error(), "keep-private") {
			t.Fatalf("response error was missing or leaked body: %v", err)
		}
	}
}

func TestRequestCancellationAndHealthRetry(t *testing.T) {
	attempts := 0
	c, _ := NewClient("http://simulator.invalid", &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		attempts++
		if attempts == 1 {
			return response(503, nil), nil
		}
		return response(200, nil), nil
	})}, Options{PollInterval: time.Millisecond, ReadyTimeout: time.Second})
	if err := c.WaitHealthy(context.Background()); err != nil || attempts != 2 {
		t.Fatalf("health retry failed: count=%d, error=%v", attempts, err)
	}
	c, _ = NewClient("http://simulator.invalid", &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}, Options{RequestTimeout: time.Millisecond})
	if err := c.Health(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("request ignored its timeout: %v", err)
	}
}

func TestHealthAcceptsIndependentSchemaButRejectsExplicitFailure(t *testing.T) {
	for _, body := range []string{`{"status":"healthy"}`, "ok", `{"success":false}`} {
		c, _ := NewClient("http://simulator.invalid", &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}, Options{})
		err := c.Health(context.Background())
		if (err != nil) != (body == `{"success":false}`) {
			t.Fatalf("health schema handled incorrectly: %v", err)
		}
	}
}

func TestBuilderExportsInitialRevisionAndReconcilesLostCreate(t *testing.T) {
	const id = "23ced9d7-58c3-4101-a427-97512af8ccf8"
	const seed = "equipment: []\n"
	const name = "devlab-nvl72"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(seed)))
	creates := 0
	client, err := NewClient("http://builder.invalid", &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == draftsPath:
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["name"] != name || payload["yaml"] != seed {
				t.Fatalf("wrong initial design: %v", err)
			}
			creates++
			return nil, errors.New("lost create response")
		case r.URL.Path == draftsPath:
			var drafts []map[string]string
			if creates > 0 {
				drafts = append(drafts, map[string]string{"id": id, "name": name})
			}
			return response(200, map[string]any{"drafts": drafts, "total": len(drafts)}), nil
		case r.URL.Path == draftsPath+"/"+id+"/revisions/1":
			return response(200, map[string]any{"draft_id": id, "revision": 1, "yaml": "equipment: []\r\n", "content_sha256": digest}), nil
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			return nil, nil
		}
	})}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := client.InitialBuilderRevision(context.Background(), name, []byte(seed))
		if err != nil || got.YAML != "equipment: []\r\n" || creates != 1 {
			t.Fatalf("export or reuse failed: %v, creates %d", err, creates)
		}
	}
	digest = strings.Repeat("0", 64)
	if _, err := client.InitialBuilderRevision(context.Background(), name, []byte(seed)); err == nil {
		t.Fatal("accepted mismatched export digest")
	}
}
