// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestChassisPowerFollowsAcceptedDeviceResets(t *testing.T) {
	status := http.StatusUnauthorized
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var x struct{ ResetType string }
		if json.NewDecoder(r.Body).Decode(&x) != nil || x.ResetType == "" {
			t.Error("upstream lost reset request")
		}
		w.WriteHeader(status)
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	port, _ := strconv.Atoi(u.Port())
	p := chassisPower{dir: t.TempDir(), ip: "198.18.0.4", serial: "host-a", system: "HGX_Baseboard_0"}
	h := p.wrap(Handler(Endpoint{Host: u.Hostname(), Port: port}, Identity{Kind: "gb200-compute-tray"}))
	path := filepath.Join(p.dir, "chassis-power-"+p.ip+".json")
	reset := func(uri, action string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", uri, strings.NewReader(`{"ResetType":"`+action+`"}`)))
		if w.Code != status {
			t.Fatalf("response %d want %d", w.Code, status)
		}
	}
	system := "/redfish/v1/Systems/HGX_Baseboard_0/Actions/ComputerSystem.Reset"
	reset(system, "ForceRestart")
	status = http.StatusNoContent
	reset("/redfish/v1/Managers/BMC/Actions/Manager.Reset", "ForceRestart")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unauthorized or manager reset affected OS")
	}
	read := func() powerReceipt {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var r powerReceipt
		if err = json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	reset(system, "ForceOff")
	off := read()
	reset(system, "On")
	on := read()
	if on.Serial != p.serial || on.Action != "On" || on.At <= off.At || on.LastDown != off.At {
		t.Fatalf("lost power cycle: %+v %+v", off, on)
	}
}
