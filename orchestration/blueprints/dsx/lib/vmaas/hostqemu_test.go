// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func hostQEMUTestExecution(t *testing.T, mode string) (string, string) {
	t.Helper()
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile = previousMode, previousRecord
	})
	directory := t.TempDir()
	invocations := filepath.Join(directory, "invocations")
	// This shell records execution and supplies probe output. It never runs
	// any of the real installation commands, even when testing standard mode.
	bash := "#!/bin/sh\nprintf 'called\\n' >> \"${0%/*}/invocations\"\n/bin/cat \"${0%/*}/response\"\n"
	assert.NilError(t, os.WriteFile(filepath.Join(directory, "bash"), []byte(bash), 0o700))
	assert.NilError(t, os.WriteFile(filepath.Join(directory, "response"), nil, 0o600))
	t.Setenv("PATH", directory)
	dante_exec.DefaultExecMode = mode
	dante_exec.DefaultRecordFile = filepath.Join(directory, "actions.jsonl")
	return invocations, dante_exec.DefaultRecordFile
}

func TestInstallHostQEMUDryRunRecordsPlanWithoutExecuting(t *testing.T) {
	for _, version := range []string{HostQEMUVersion, "10.1.5"} {
		t.Run(version, func(t *testing.T) {
			invocations, actions := hostQEMUTestExecution(t, "dry-run")
			result, err := InstallHostQEMU(nico.NewClient(""), HostQEMURequest{Version: version, SHA256: strings.Repeat("a", 64)})
			assert.NilError(t, err)
			assert.Equal(t, result.Version, version)
			assert.Equal(t, result.Path, "/opt/qemu-"+version+"/bin/qemu-system-aarch64")
			assert.Equal(t, result.Firmware, HostFirmwarePath)
			assert.Assert(t, strings.HasSuffix(result.DropIn, "/"+HostQEMUDropInName))
			assert.Assert(t, !result.DaemonRestarted && !result.Skipped)
			_, err = os.Stat(invocations)
			assert.Assert(t, os.IsNotExist(err), "dry-run executed a host command")
			data, err := os.ReadFile(actions)
			assert.NilError(t, err)
			events := strings.Split(strings.TrimSpace(string(data)), "\n")
			assert.Equal(t, len(events), 4, "build, probe, drop-in and firmware operations must remain reviewable")
			for _, line := range events {
				var event dante_exec.RecordEvent
				assert.NilError(t, json.Unmarshal([]byte(line), &event))
				assert.Equal(t, event.Kind, "exec")
			}
		})
	}
}

func TestInstallHostQEMUStandardRequiresActualProbeMarkers(t *testing.T) {
	for _, test := range []struct {
		name, version, wantError string
	}{
		{name: "matching", version: HostQEMUVersion},
		{name: "mismatched", version: "8.2.2", wantError: "does not match"},
		{name: "missing", wantError: "does not match"},
	} {
		t.Run(test.name, func(t *testing.T) {
			invocations, _ := hostQEMUTestExecution(t, "standard")
			response := ""
			if test.version != "" {
				response = "DANTE_QEMU_PATH=/opt/qemu-" + HostQEMUVersion + "/bin/qemu-system-aarch64\n" +
					"DANTE_QEMU_INSTALLED_VERSION=" + test.version + "\n" +
					"DANTE_QEMU_DROPIN_PATH=/home/ubuntu/.config/systemd/user/vm-daemon.service.d/" + HostQEMUDropInName + "\n" +
					"DANTE_FIRMWARE_PATH=" + HostFirmwarePath + "\n"
			}
			assert.NilError(t, os.WriteFile(filepath.Join(filepath.Dir(invocations), "response"), []byte(response), 0o600))
			result, err := InstallHostQEMU(nico.NewClient(""), HostQEMURequest{})
			if test.wantError != "" {
				assert.ErrorContains(t, err, test.wantError)
			} else {
				assert.NilError(t, err)
				assert.Equal(t, result.Version, HostQEMUVersion)
			}
			calls, readErr := os.ReadFile(invocations)
			assert.NilError(t, readErr)
			assert.Equal(t, strings.Count(string(calls), "called\n"), 4)
		})
	}
}

func TestInstallHostQEMUDryRunStillRejectsUnpinnedVersion(t *testing.T) {
	invocations, actions := hostQEMUTestExecution(t, "dry-run")
	_, err := InstallHostQEMU(nico.NewClient(""), HostQEMURequest{Version: "10.1.5"})
	assert.ErrorContains(t, err, "SHA-256 is required")
	for _, path := range []string{invocations, actions} {
		_, err := os.Stat(path)
		assert.Assert(t, os.IsNotExist(err))
	}
}
