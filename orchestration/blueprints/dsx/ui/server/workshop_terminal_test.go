// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkshopExecScopedTicket(t *testing.T) {
	target := WorkshopContainer{Host: "lab-a", Chassis: "chassis-1", Role: "dpu-bmc", Project: "rack", Instance: "bmc-1", UUID: "fe25a6c9-235b-4a7c-87cc-f24ec1cb3101"}
	calls := 0
	h := workshopExecHandler{csrf: "csrf", resolve: func(_ context.Context, deployment, component string) (WorkshopContainer, error) {
		calls++
		if deployment != "a" || component != "chassis-1/dpu-bmc" {
			return WorkshopContainer{}, fmt.Errorf("unavailable")
		}
		return target, nil
	}}
	mux := http.NewServeMux()
	if err := h.register(mux); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, host, origin, csrf, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+host+workshopExecPath+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Workshop-Terminal-CSRF", csrf)
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Sec-WebSocket-Protocol", workshopExecProtocol+", "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	const local = "127.0.0.1:19623"
	const origin = "http://" + local
	const body = `{"deployment":"a","component":"chassis-1/dpu-bmc"}`
	if w := request("GET", "terminal", local, "", "", "", ""); w.Code != 200 || w.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatalf("unexpected terminal response %d, Referrer-Policy %q", w.Code, w.Header().Get("Referrer-Policy"))
	}
	for _, tc := range []struct {
		host, origin, csrf, body string
		want                     int
	}{
		{local, "http://foreign.test", "csrf", body, 403},
		{local, "null", "csrf", body, 403},
		{"foreign.test", "http://foreign.test", "csrf", body, 403},
		{local, origin, "", body, 403},
		{local, origin, "csrf", `{"deployment":"a","component":"other","instance":"foo"}`, 400},
		{local, origin, "csrf", body + "{}", 400},
	} {
		if w := request("POST", "sessions", tc.host, tc.origin, tc.csrf, tc.body, ""); w.Code != tc.want {
			t.Errorf("status %d want %d", w.Code, tc.want)
		}
	}
	if calls != 0 {
		t.Fatal("resolved before authorizing the request")
	}
	if w := request("POST", "sessions", local, origin, "csrf", strings.Replace(body, `"a"`, `"b"`, 1), ""); w.Code != 409 {
		t.Fatal(w.Code)
	}
	w := request("POST", "sessions", local, origin, "csrf", body, "")
	var receipt struct{ Ticket, WebsocketPath, Instance string }
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || len(receipt.Ticket) != 64 || receipt.Instance != target.Instance {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	// Replacement at the same project/name invalidates the original ticket,
	// even if the new instance has acquired the same role.
	target.UUID = "bbe6f1f6-89ef-4070-9a36-40dee6050384"
	if w = request("GET", "connect", local, origin, "", "", receipt.Ticket); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = request("GET", "connect", local, origin, "", "", receipt.Ticket); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestWorkshopExecCommand(t *testing.T) {
	target := WorkshopContainer{Project: "rack-1", Instance: "bmc-1", UUID: "fe25a6c9-235b-4a7c-87cc-f24ec1cb3101"}
	command, err := workshopExecCommand(target)
	if err != nil || !strings.Contains(command, "--project rack-1 config get bmc-1 volatile.uuid") || !strings.Contains(command, "--project rack-1 exec bmc-1 --user 0 --group 0") {
		t.Fatalf("unexpected command %q, %v", command, err)
	}
	for _, name := range []string{"", "--help", "name;id", "$(id)", "a/b", "a b", "a\nb"} {
		target.Instance = name
		if _, err := workshopExecCommand(target); err == nil {
			t.Errorf("accepted name %q", name)
		}
	}
}
