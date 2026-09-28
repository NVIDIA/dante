// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestartApprovalWait(t *testing.T) {
	for _, tc := range []struct {
		name, mode                 string
		timeout, attempts, elapsed int
		wantSuccess                bool
	}{
		{"approved", "approved", 300, 2, 5, true},
		{"timeout", "pending", 10, 3, 10, false},
		{"partial-interval", "pending", 7, 3, 7, false},
		{"disabled", "pending", 0, 1, 0, false},
		{"unrelated-error", "unrelated", 300, 1, 0, false},
		{"different-pairing-error", "pairing", 300, 1, 0, false},
		{"pending-then-unrelated", "changed", 300, 2, 5, false},
		{"too-large", "pending", 301, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range []string{"clock", "attempts"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("0"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			script := RestartScript + `
date() { cat "$FIXTURE_DIR/clock"; }
sleep() { echo "$(( $(cat "$FIXTURE_DIR/clock") + $1 ))" > "$FIXTURE_DIR/clock"; }
native_restart() {
  n=$(( $(cat "$FIXTURE_DIR/attempts") + 1 ))
  echo "$n" > "$FIXTURE_DIR/attempts"
  if [ "$MODE" = approved ] && [ "$n" -ge 2 ]; then echo '{"restarted":true}'; return 0; fi
  if [ "$MODE" = unrelated ] || { [ "$MODE" = changed ] && [ "$n" -ge 2 ]; }; then echo 'connection refused' >&2; return 7; fi
  if [ "$MODE" = pairing ]; then echo 'pairing required' >&2; return 7; fi
  echo '{"error":"scope upgrade pending approval","requestId":"review-this-request"}' >&2
  return 7
}
gateway_restart_with_approval_wait "$WAIT" native_restart
`
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "FIXTURE_DIR="+dir, "MODE="+tc.mode, fmt.Sprintf("WAIT=%d", tc.timeout))
			output, err := cmd.CombinedOutput()
			if (err == nil) != tc.wantSuccess {
				t.Fatalf("success=%v, output=%s", err == nil, output)
			}
			for name, want := range map[string]int{"attempts": tc.attempts, "clock": tc.elapsed} {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				if strings.TrimSpace(string(got)) != fmt.Sprint(want) {
					t.Fatalf("%s=%s, want %d; %s", name, got, want, output)
				}
			}
			if tc.mode == "pending" && tc.attempts > 0 && !strings.Contains(string(output), "review-this-request") {
				t.Fatal("request ID missing from actionable output")
			}
		})
	}
}

func TestRestartWaitCannotApproveOrBypassAuthentication(t *testing.T) {
	for _, forbidden := range []string{"devices approve", "--latest", "dangerouslyDisableDeviceAuth", "allowInsecureAuth"} {
		if strings.Contains(RestartScript, forbidden) {
			t.Fatalf("unexpected authorization mutation %q", forbidden)
		}
	}
}
