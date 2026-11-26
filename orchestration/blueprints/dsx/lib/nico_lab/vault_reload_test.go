// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

// The vulnerable startup iteration from the pinned NICo certificate sidecar.
const vaultReloadFixture = `server:
  extraContainers:
    - name: vault-cert-reload
      command:
        - /bin/sh
        - -c
        - |
          last_ca_updated=0
          ca_updated=1
          if [ "$ca_updated" -gt "$last_ca_updated" ]; then
              if [ ! -z "$(pidof vault)" ]; then
                kill -s HUP $(pidof vault)
                echo "SIGHUP sent to Vault — reloading TLS certificates."
                last_ca_updated=$ca_updated
              fi
          fi
`

func TestVaultCertificateReloadTargetsOnlyServer(t *testing.T) {
	root := t.TempDir()
	valuesPath := filepath.Join(root, "helm-prereqs/operators/values/vault.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(valuesPath), 0o755))
	assert.NilError(t, os.WriteFile(valuesPath, []byte(vaultReloadFixture), 0o644))
	python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" + vaultCertificateReloadCompatibilityPython
	for range 2 {
		output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
		assert.NilError(t, err, string(output))
	}
	values, err := os.ReadFile(valuesPath)
	assert.NilError(t, err)
	_, shell, found := strings.Cut(string(values), "        - |\n")
	assert.Assert(t, found)
	shell = strings.ReplaceAll(shell, "          ", "")
	output, err := exec.Command("sh", "-n", "-c", shell).CombinedOutput()
	assert.NilError(t, err, string(output))

	for _, tc := range []struct {
		name string
		pids string
		want string
	}{
		{name: "init before server", pids: "222 111", want: "-s HUP 111\n"},
		{name: "server before init", pids: "111 222", want: "-s HUP 111\n"},
		{name: "CLI alone", pids: "222"},
		{name: "no process"},
		{name: "exited process", pids: "333 111", want: "-s HUP 111\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proc := t.TempDir()
			for pid, args := range map[string]string{
				"111": "/bin/vault\x00server\x00-config=/vault/config\x00",
				"222": "vault\x00operator\x00init\x00-format=json\x00",
			} {
				assert.NilError(t, os.MkdirAll(filepath.Join(proc, pid), 0o755))
				assert.NilError(t, os.WriteFile(filepath.Join(proc, pid, "cmdline"), []byte(args), 0o600))
			}
			log := filepath.Join(proc, "signals")
			assert.NilError(t, os.WriteFile(log, nil, 0o600))
			// Mock only process discovery and signal delivery. Parse actual NUL-
			// separated command lines with the production shell code.
			prefix := fmt.Sprintf("pidof() { printf '%%s' '%s'; }\nkill() { printf '%%s\\n' \"$*\" >> '%s'; }\n", tc.pids, log)
			output, err := exec.Command("sh", "-c", prefix+strings.ReplaceAll(shell, "/proc/", proc+"/")).CombinedOutput()
			assert.NilError(t, err, string(output))
			signals, err := os.ReadFile(log)
			assert.NilError(t, err)
			assert.Equal(t, string(signals), tc.want)
		})
	}
}

func TestVaultCertificateReloadRejectsUnknownSignalScript(t *testing.T) {
	root := t.TempDir()
	valuesPath := filepath.Join(root, "helm-prereqs/operators/values/vault.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(valuesPath), 0o755))
	fixture := strings.ReplaceAll(vaultReloadFixture, "kill -s HUP $(pidof vault)", "killall -HUP vault")
	assert.NilError(t, os.WriteFile(valuesPath, []byte(fixture), 0o644))
	python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" + vaultCertificateReloadCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.Assert(t, err != nil, string(output))
	assert.Assert(t, strings.Contains(string(output), "signal targeting was not recognized"), string(output))
	actual, err := os.ReadFile(valuesPath)
	assert.NilError(t, err)
	assert.Equal(t, string(actual), fixture)
}
