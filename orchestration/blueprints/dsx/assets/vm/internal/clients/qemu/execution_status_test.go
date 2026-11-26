// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"testing"
)

func TestQMPMonitorReportsExecutionStatus(t *testing.T) {
	for _, tc := range []struct {
		status    string
		want      RuntimeState
		wantError bool
	}{
		{status: "running", want: RuntimeRunning},
		{status: "paused", want: RuntimePaused},
		{status: "prelaunch", want: RuntimePaused},
		{status: "io-error", wantError: true},
		{status: "shutdown", wantError: true},
		{status: "", wantError: true},
	} {
		t.Run(tc.status, func(t *testing.T) {

			clientConn, serverConn := net.Pipe()
			monitor := qmpMonitor{dial: func(context.Context, string, string) (net.Conn, error) { return clientConn, nil }}
			done := make(chan error, 1)
			go func() {
				var runErr error
				defer func() { done <- errors.Join(runErr, serverConn.Close()) }()
				writer := json.NewEncoder(serverConn)
				reader := json.NewDecoder(bufio.NewReader(serverConn))
				if err := writer.Encode(map[string]any{"QMP": map[string]any{}}); err != nil {
					runErr = err
					return
				}
				for _, want := range []string{"qmp_capabilities", "query-status"} {
					var request map[string]any
					if err := reader.Decode(&request); err != nil {
						runErr = err
						return
					}
					if request["execute"] != want {
						runErr = fmt.Errorf("command = %q, want %q", request["execute"], want)
						return
					}
					response := map[string]any{}
					if want == "query-status" {
						response["status"] = tc.status
					}
					if err := writer.Encode(map[string]any{"return": response}); err != nil {
						runErr = err
						return
					}
				}
			}()
			state, err := monitor.Status(t.Context(), "ignored")
			if (err != nil) != tc.wantError || state != tc.want {
				t.Errorf("Status() = %q, %v; want %q, error=%v", state, err, tc.want, tc.wantError)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
