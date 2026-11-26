// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLabHealthTransport(t *testing.T) {
	for _, tc := range []struct {
		url                 string
		tls, probe, invalid bool
	}{
		{"", true, false, false},
		{"https://rms:8801", true, false, false},
		{"https://rms:8801", false, false, false},
		{"http://rms:8801", true, false, true},
		{"http://rms:8801", false, true, false},
	} {
		script, err := BuildPrepareLabConfigScript(LabConfigRequest{RMSAPIURL: tc.url, RMSEnforceTLS: tc.tls}, "/source", "/lab", "lab")
		if (err != nil) != tc.invalid || strings.Contains(script, "rack_manager.RackManager/GetVersion") != tc.probe {
			t.Fatalf("unexpected health check for %+v: %v", tc, err)
		}
	}
}

func TestPlaintextRMSHealthProbe(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "helm-prereqs", "health-check.sh")
	if err := os.Mkdir(filepath.Dir(script), 0700); err != nil {
		t.Fatal(err)
	}
	const fixture = `set -uo pipefail
NICO_NS=nico-system
kc(){ cat >/dev/null; printf 'HTTP/2 200\r\ngrpc-status: %s\r\n' "$GRPC_STATUS"; return "$TRANSPORT_EXIT"; }
pass(){ echo passed; }
fail(){ exit 1; }
_check_secret_exists(){ test "$2" = rms.nico.nico-pg-cluster.credentials; }
RMS_NS="${RMS_NS:-rack-manager}"
  for _S in rms-api-server-certificate rms.nico.nico-pg-cluster.credentials; do
    _check_secret_exists "${RMS_NS}" "${_S}"
  done
`
	if err := os.WriteFile(script, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	patch := plaintextRMSHealthCompatibility("http://rms:8801")
	out, err := exec.Command("python3", "-c", "from pathlib import Path\nimport sys\nroot=Path(sys.argv[1])\n"+patch+patch, root).CombinedOutput()
	if err != nil {
		t.Fatalf("apply probe twice: %s: %v", out, err)
	}
	for _, tc := range []struct {
		status, transportExit string
		valid                 bool
	}{
		{"0", "0", true},
		{"14", "0", false},
		{"", "0", false},
		{"0", "7", false},
	} {
		cmd := exec.Command("bash", script)
		cmd.Env = append(os.Environ(), "GRPC_STATUS="+tc.status, "TRANSPORT_EXIT="+tc.transportExit)
		out, err := cmd.CombinedOutput()
		if (err == nil) != tc.valid {
			t.Fatalf("probe result for %+v: %s: %v", tc, out, err)
		}
	}
}
