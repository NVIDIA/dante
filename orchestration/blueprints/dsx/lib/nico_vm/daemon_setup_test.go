// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVMDaemonSetupRetriesActivationFailure(t *testing.T) {
	activationError := "vm: vm daemon user service could not be activated\n  stage: start the current user daemon executable"
	for _, tc := range []struct {
		name         string
		failures     int
		failure      string
		omitLinger   bool
		wantAttempts int
		wantExit     int
	}{
		{name: "ready immediately", wantAttempts: 1},
		{name: "exiting daemon releases lock", failures: 1, failure: activationError, wantAttempts: 2},
		{name: "ready on last attempt", failures: 2, failure: activationError, wantAttempts: 3},
		{name: "activation never recovers", failures: 10, failure: activationError, wantAttempts: 3, wantExit: 23},
		{name: "unrelated setup failure", failures: 1, failure: "vm: refusing an unmanaged service unit", wantAttempts: 1, wantExit: 23},
		{name: "different activation stage", failures: 1, failure: "vm: vm daemon user service could not be activated\n  stage: install the unit", wantAttempts: 1, wantExit: 23},
		{name: "successful setup still requires lingering", omitLinger: true, wantAttempts: 1, wantExit: 1},
		{name: "retry success still requires lingering", failures: 1, failure: activationError, omitLinger: true, wantAttempts: 2, wantExit: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			calls := filepath.Join(root, "calls")
			sleeps := filepath.Join(root, "sleeps")
			vmBinary := filepath.Join(root, "vm")
			linger := "User lingering: enabled ($(id -un))"
			if tc.omitLinger {
				linger = "User lingering: disabled"
			}
			fakeVM := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
[ "$*" = setup ] || exit 99
calls=%s
attempt=0
[ ! -f "${calls}" ] || attempt="$(cat "${calls}")"
attempt=$((attempt + 1))
printf '%%s\n' "${attempt}" > "${calls}"
if [ "${attempt}" -le %d ]; then
  printf '%%s\n' %s >&2
  exit 23
fi
echo "%s"
`, shellQuote(calls), tc.failures, shellQuote(tc.failure), linger)
			if err := os.WriteFile(vmBinary, []byte(fakeVM), 0o755); err != nil {
				t.Fatal(err)
			}
			script := "set -euo pipefail\nvm_binary=" + shellQuote(vmBinary) + "\n" +
				"sleep() { printf '%s\\n' \"$*\" >> " + shellQuote(sleeps) + "; }\n" + setupVMDaemonRemoteScript
			output, err := exec.Command("bash", "-c", script).CombinedOutput()
			exitCode := 0
			if err != nil {
				failure, ok := err.(*exec.ExitError)
				if !ok {
					t.Fatalf("execute setup: %v", err)
				}
				exitCode = failure.ExitCode()
			}
			if exitCode != tc.wantExit {
				t.Fatalf("exit = %d, want %d: %s", exitCode, tc.wantExit, output)
			}
			recorded, err := os.ReadFile(calls)
			if err != nil || strings.TrimSpace(string(recorded)) != fmt.Sprint(tc.wantAttempts) {
				t.Fatalf("attempts = %q, want %d: %v\n%s", recorded, tc.wantAttempts, err, output)
			}
			recordedSleeps, err := os.ReadFile(sleeps)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if string(recordedSleeps) != strings.Repeat("2\n", tc.wantAttempts-1) {
				t.Fatalf("retry delays = %q, want %d two-second delays", recordedSleeps, tc.wantAttempts-1)
			}
			if tc.failures > 0 && !strings.Contains(string(output), tc.failure) {
				t.Fatalf("setup failure diagnostics were lost: %s", output)
			}
		})
	}
}
