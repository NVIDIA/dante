// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package web_host

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestApplicationMountBoundaries(t *testing.T) {
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) })
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	s, err := NewServer(Config{Fallback: fallback, Mounts: []Mount{{Path: "/course/", Handler: app}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path   string
		status int
	}{{"/", 202}, {"/course", 204}, {"/course/asset.js", 204}, {"/course-other", 202}} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status {
			t.Errorf("%s: %d", tc.path, w.Code)
		}
	}
	for _, reserved := range []string{"/course", "/course/", "/course/api/", "/"} {
		if _, err := NewServer(Config{Fallback: fallback, Mounts: []Mount{{Path: "/course/", Handler: app}}, ReservedPaths: []string{reserved}}); err == nil {
			t.Errorf("accepted overlap %s", reserved)
		}
	}
	if _, err := NewServer(Config{Fallback: fallback, Mounts: []Mount{{Path: "/course/", Handler: app}, {Path: "/course/sub/", Handler: app}}}); err == nil {
		t.Fatal("accepted overlapping apps")
	}
}
