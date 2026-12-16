// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestRMSManagerStateUpdate(t *testing.T) {
	c := &controller{current: fresh(), changed: make(chan struct{}), revisions: map[string]configuration{}, filename: filepath.Join(t.TempDir(), "applied.json")}
	for _, app := range []string{manager, telemetry} {
		path := "/nvue_v1/cluster/apps/" + app + "/manager"
		payload := object{"@update": object{"parameters": object{"state": "enabled"}}}
		if _, handled, err := c.management(httptest.NewRequest("POST", path, nil), payload); err != nil || !handled {
			t.Fatalf("RMS manager enable: handled=%v, err=%v", handled, err)
		}
		response, handled, err := c.management(httptest.NewRequest("GET", path, nil), nil)
		if err != nil || !handled || response["state"] != "enabled" {
			t.Fatalf("manager did not report enabled: %v, %v", response, err)
		}
		response, handled, err = c.management(httptest.NewRequest("GET", "/nvue_v1/cluster/apps/"+app, nil), nil)
		state, _ := response["manager"].(map[string]any)
		if err != nil || !handled || response["status"] != "ok" || state["state"] != "enabled" {
			t.Fatalf("RMS app status does not reflect the enabled manager: %v, %v", response, err)
		}
		for _, action := range []struct{ command, state string }{{"@stop", "disabled"}, {"@start", "enabled"}} {
			if _, handled, err := c.management(httptest.NewRequest("POST", "/nvue_v1/cluster/apps/"+app, nil), object{action.command: object{}}); err != nil || !handled {
				t.Fatalf("app action %s failed: %v", action.command, err)
			}
			response, _, err := c.management(httptest.NewRequest("GET", path, nil), nil)
			if err != nil || response["state"] != action.state {
				t.Fatalf("app action %s did not update state: %v", action.command, response)
			}
		}
		payload = object{"@update": object{"parameters": object{"state": "invalid"}}}
		if _, _, err := c.management(httptest.NewRequest("POST", path, nil), payload); err == nil {
			t.Fatal("invalid manager state accepted")
		}
	}
}
