// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

const legacyVaultUnsealFixture = `#!/usr/bin/env bash
echo "Waiting for all 3 Vault pods to be initialized..."
for POD in vault-0 vault-1 vault-2; do
    kubectl wait pod/"${POD}" --for=condition=Initialized
done
echo "All Vault pods are initialized"
unseal_pod vault-0
# Wait for vault-0 (leader) to be elected before unsealing followers
sleep 10
unseal_pod vault-1
unseal_pod vault-2
`

// Relevant control flow from the dgx-spark-arm64 replica-aware script. The
// transformer reads this fixture; tests never execute kubectl or unseal Vault.
const replicaAwareVaultUnsealFixture = `#!/usr/bin/env bash
set -euo pipefail
NAMESPACE="vault"
VAULT_REPLICAS="$(kubectl get statefulset vault -n "${NAMESPACE}" -o jsonpath='{.spec.replicas}')"
if ! [[ "${VAULT_REPLICAS}" =~ ^[1-9][0-9]*$ ]]; then
    echo "ERROR: invalid replica count" >&2
    exit 1
fi
echo "Waiting for all ${VAULT_REPLICAS} Vault pods to be initialized..."
for ORDINAL in $(seq 0 "$((VAULT_REPLICAS - 1))"); do
    POD="vault-${ORDINAL}"
    until kubectl get pod "${POD}" -n "${NAMESPACE}" &>/dev/null; do
        sleep 5
    done
    kubectl wait pod/"${POD}" --for=condition=Initialized
done
echo "All ${VAULT_REPLICAS} Vault pods are initialized"
unseal_pod vault-0
if (( VAULT_REPLICAS > 1 )); then
    # Wait for vault-0 (leader) to be elected before unsealing followers.
    sleep 10
    for ORDINAL in $(seq 1 "$((VAULT_REPLICAS - 1))"); do
        unseal_pod "vault-${ORDINAL}"
    done
fi
`

const vaultRaftFixture = `server:
  ha:
    replicas: 1
    raft:
      config: |
        storage "raft" {
          retry_join {
            leader_api_addr = "http://vault-0:8200"
          }
          retry_join {
            leader_api_addr = "http://vault-1:8200"
          }
          retry_join {
            leader_api_addr = "http://vault-2:8200"
          }
          autopilot {
            min_quorum = 3
          }
        }
`

func TestSingleReplicaVaultConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name    string
		script  string
		wantErr bool
	}{
		{name: "legacy", script: legacyVaultUnsealFixture},
		{name: "replica-aware", script: replicaAwareVaultUnsealFixture},
		{name: "unknown", script: "#!/bin/bash\necho unknown\n", wantErr: true},
		{name: "partial legacy", script: strings.Replace(legacyVaultUnsealFixture, "unseal_pod vault-2\n", "", 1), wantErr: true},
		{name: "missing replica lookup", script: strings.Replace(replicaAwareVaultUnsealFixture, "VAULT_REPLICAS=\"$(kubectl get statefulset vault -n \"${NAMESPACE}\" -o jsonpath='{.spec.replicas}')\"", "VAULT_REPLICAS=3", 1), wantErr: true},
		{name: "fixed wait loop", script: strings.Replace(replicaAwareVaultUnsealFixture, "seq 0 \"$((VAULT_REPLICAS - 1))\"", "seq 0 2", 1), wantErr: true},
		{name: "unguarded followers", script: strings.Replace(replicaAwareVaultUnsealFixture, "VAULT_REPLICAS > 1", "VAULT_REPLICAS >= 1", 1), wantErr: true},
		{name: "fixed follower loop", script: strings.Replace(replicaAwareVaultUnsealFixture, "seq 1 \"$((VAULT_REPLICAS - 1))\"", "seq 1 2", 1), wantErr: true},
		{name: "extra static follower", script: replicaAwareVaultUnsealFixture + "unseal_pod vault-2\n", wantErr: true},
		{name: "commented lookup", script: strings.Replace(replicaAwareVaultUnsealFixture, "\nVAULT_REPLICAS=", "\n# VAULT_REPLICAS=", 1), wantErr: true},
		{name: "duplicate replica lookup", script: replicaAwareVaultUnsealFixture + "VAULT_REPLICAS=3\n", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			valuesPath := filepath.Join(root, "helm-prereqs/operators/values/vault.yaml")
			scriptPath := filepath.Join(root, "helm-prereqs/unseal_vault.sh")
			assert.NilError(t, os.MkdirAll(filepath.Dir(valuesPath), 0o755))
			assert.NilError(t, os.WriteFile(valuesPath, []byte(vaultRaftFixture), 0o644))
			assert.NilError(t, os.WriteFile(scriptPath, []byte(tc.script), 0o755))
			// Establish the mode whose preservation we check, independent of umask.
			assert.NilError(t, os.Chmod(scriptPath, 0o755))

			// Exercise the exact embedded Python used by the generated worktree
			// preparation script, without running its Git or deployment commands.
			script, err := BuildPrepareLabConfigScript(LabConfigRequest{VaultReplicas: 1}, "/src", "/out", "test")
			if err != nil {
				t.Fatal(err)
			}
			_, block, found := strings.Cut(script, "\nif vault == 1:\n")
			assert.Assert(t, found)
			block, _, found = strings.Cut(block, "\nmetallb = root /")
			assert.Assert(t, found)
			python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\nvault = 1\nif vault == 1:\n" + block
			output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
			actualScript, readErr := os.ReadFile(scriptPath)
			assert.NilError(t, readErr)
			if tc.wantErr {
				assert.Assert(t, err != nil, string(output))
				assert.Assert(t, strings.Contains(string(output), "Vault unseal"), string(output))
				assert.Equal(t, string(actualScript), tc.script)
				return
			}
			assert.NilError(t, err, string(output))
			values, err := os.ReadFile(valuesPath)
			assert.NilError(t, err)
			assert.Assert(t, !strings.Contains(string(values), "retry_join"))
			assert.Assert(t, strings.Contains(string(values), "min_quorum = 1"))
			if tc.name == "replica-aware" {
				assert.Equal(t, string(actualScript), tc.script)
			} else {
				assert.Assert(t, strings.Contains(string(actualScript), "for POD in vault-0; do"))
				assert.Assert(t, strings.Contains(string(actualScript), "unseal_pod vault-0"))
				assert.Assert(t, !strings.Contains(string(actualScript), "vault-1"))
				assert.Assert(t, !strings.Contains(string(actualScript), "vault-2"))
			}
			info, err := os.Stat(scriptPath)
			assert.NilError(t, err)
			assert.Equal(t, info.Mode().Perm(), os.FileMode(0o755))
			check := exec.Command("bash", "-n", scriptPath)
			output, err = check.CombinedOutput()
			assert.NilError(t, err, string(output))
		})
	}
}
