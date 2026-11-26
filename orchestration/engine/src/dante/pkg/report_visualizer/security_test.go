// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRetryRejectsUnsafeRequestsBeforeCallback(t *testing.T) {
	called := 0
	s, err := NewServer(Config{AllowedRetryTasks: []string{"sleep"}, RunTasksCallback: func([]string) { called++ }})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, body, origin string
		status               int
	}{
		{"GET", `{"tasks":["sleep"]}`, "", 405},
		{"POST", `{"tasks":["sleep"]}`, "https://attacker.example", 403},
		{"POST", `{"tasks":["unconfigured-task"]}`, "", 400},
		{"POST", `{"tasks":[]}`, "", 400},
		{"POST", `{"tasks":["sleep","sleep"]}`, "", 400},
		{"POST", `{"tasks":["sleep"]} {}`, "", 400},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:8888/api/tasks/retry", strings.NewReader(tc.body))
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s origin %q: got %d want %d", tc.method, tc.origin, w.Code, tc.status)
		}
	}
	if called != 0 {
		t.Fatal("unsafe request reached callback")
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8888/api/tasks/retry", strings.NewReader(`{"tasks":["sleep"]}`))
	r.Header.Set("Origin", "http://127.0.0.1:8888")
	w := httptest.NewRecorder()
	s.server.Handler.ServeHTTP(w, r)
	if w.Code != 200 || called != 1 {
		t.Fatal("legitimate retry rejected")
	}
}
