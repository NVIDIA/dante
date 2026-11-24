// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvke

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// report reads only the record on the target: it works after the site (and
// its guest) is gone, and says absent once destroy removed the record.
func TestReportPhaseReadsOnlyTheRecordAndSaysAbsentWithoutOne(t *testing.T) {
	h := newScriptHost(t)
	env := map[string]string{"KUBECONFIG_PATH": filepath.Join(h.nvkeDir, "dsx-sim-csc.kubeconfig"), "CA_PATH": filepath.Join(h.nvkeDir, "dsx-sim-csc-ca.crt")}
	// The guest is gone: any vm or docker call fails the phase.
	for _, tool := range []string{"vm", "docker"} {
		h.write(filepath.Join(h.bin, tool), "#!/usr/bin/env bash\necho \"$0 called\" >&2\nexit 1\n")
		if err := os.Chmod(filepath.Join(h.bin, tool), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out, err := h.run("report", env)
	if err != nil || !strings.Contains(out, `NVKE_REPORT_RESULT {"state": "absent"}`) {
		t.Fatalf("no record: %v\n%s", err, out)
	}
	if err := os.MkdirAll(h.nvkeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	h.write(filepath.Join(h.nvkeDir, "dsx-sim-csc.dante-state.json"), `{"bootstrap": true}`)
	if out, err := h.run("report", env); err == nil || !strings.Contains(out, "is missing") {
		t.Fatalf("record without kubeconfig: %v\n%s", err, out)
	}
	h.write(env["KUBECONFIG_PATH"], "x")
	h.write(env["CA_PATH"], "x")
	out, err = h.run("report", env)
	if err != nil || !strings.Contains(out, `"state": "present"`) || !strings.Contains(out, env["KUBECONFIG_PATH"]) || strings.Contains(out, "called") {
		t.Fatalf("record: %v\n%s", err, out)
	}
}
