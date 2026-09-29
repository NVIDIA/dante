// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedCLIApprovalPolicy(t *testing.T) {
	cmd := exec.Command("python3", "-m", "unittest", "-v", "managed_cli_test.py")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("managed CLI policy: %v\n%s", err, output)
	}
}

func TestManagedRestartPolicyDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, policy, mode string
		approved, success  bool
	}{
		{"managed", "managed-local-cli", "pending", true, true},
		{"repeated-same-request", "managed-local-cli", "repeated", true, true},
		{"manual", "manual", "pending", false, false},
		{"default", "", "pending", false, false},
		{"unknown", "all-devices", "pending", false, false},
		{"already-authorized", "managed-local-cli", "success", false, true},
		{"unrelated-error", "managed-local-cli", "unrelated", false, false},
		{"missing-request", "managed-local-cli", "missing", false, false},
		{"ambiguous-request", "managed-local-cli", "ambiguous", false, false},
		{"rejected-helper", "managed-local-cli", "reject", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command("bash", "-c", RestartScript+ManagedRestartScript+`
native() {
  if [ "$1" = python3 ]; then
    [ "$MODE" != reject ] || return 1
    [ "$4" = 64760aa0-6cfb-4e89-a9fc-44facfa969ac ] || return 99
    touch "$FIXTURE_DIR/approved"
    return 0
  fi
  if [ "$MODE" = success ] || [ -f "$FIXTURE_DIR/approved" ]; then echo '{"restarted":true}'; return 0; fi
  if [ "$MODE" = unrelated ]; then echo 'connection refused'; return 7; fi
  if [ "$MODE" = missing ]; then echo 'scope upgrade pending approval'; return 7; fi
  echo '[openclaw] Reason: scope upgrade pending approval (requestId: 64760aa0-6cfb-4e89-a9fc-44facfa969ac)'
  if [ "$MODE" = repeated ]; then
    echo 'gateway connect failed: GatewayClientRequestError: scope upgrade pending approval (requestId: 64760aa0-6cfb-4e89-a9fc-44facfa969ac)'
    echo '{"message":"scope upgrade pending approval (requestId: 64760aa0-6cfb-4e89-a9fc-44facfa969ac)"}'
  fi
  if [ "$MODE" = ambiguous ]; then echo 'scope upgrade pending approval (requestId: 11111111-1111-1111-1111-111111111111)'; fi
  return 7
}
gateway_restart_with_cli_policy "$POLICY" 0 native
`)
			cmd.Env = append(os.Environ(), "FIXTURE_DIR="+dir, "POLICY="+tc.policy, "MODE="+tc.mode)
			output, err := cmd.CombinedOutput()
			if (err == nil) != tc.success {
				t.Fatalf("success=%v, expected %v: %s", err == nil, tc.success, output)
			}
			_, err = os.Stat(filepath.Join(dir, "approved"))
			if (err == nil) != tc.approved {
				t.Fatalf("approved=%v, expected %v: %s", err == nil, tc.approved, output)
			}
		})
	}
}

func TestCLIAdminPolicySupported(t *testing.T) {
	for _, value := range []string{"", "manual", "managed-local-cli"} {
		if !CLIAdminPolicySupported(value) {
			t.Fatal(value)
		}
	}
	for _, value := range []string{"auto", "all", " managed-local-cli", "managed-local-cli "} {
		if CLIAdminPolicySupported(value) {
			t.Fatal(value)
		}
	}
	for _, forbidden := range []string{"--latest", "dangerouslyDisableDeviceAuth", "allowInsecureAuth"} {
		if strings.Contains(ManagedRestartScript, forbidden) {
			t.Fatalf("unexpected authorization bypass %q", forbidden)
		}
	}
}
