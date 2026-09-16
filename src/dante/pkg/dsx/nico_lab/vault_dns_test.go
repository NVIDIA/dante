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

func TestPrepareLabConfigNormalizesDynamicVaultDNS(t *testing.T) {
	const relative = "helm-prereqs/values/nico-prereqs-dynamic.yaml.gotmpl"
	const absolute = "https://vault.vault.svc.cluster.local.:8200"
	// Keep the live-cluster token expression as literal template text. These
	// tests only rewrite files; they do not render Helm templates or query Vault.
	const suffix = `
  token: "{{ exec "sh" (list "-c" "kubectl get secret vaultroottoken -n vault -o jsonpath={.data.token} | base64 -d") }}"
imagePullSecrets:
  ngcNicoPull: "{{ env "REGISTRY_PULL_SECRET" }}"
`
	script, err := buildPrepareLabConfigScript(LabConfigRequest{}, "/src", "/out", "test")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(script, "absolute_dns_replacements = {")
	assert.Assert(t, start >= 0)
	loopOffset := strings.Index(script[start:], "for relative, replacements in absolute_dns_replacements.items():")
	assert.Assert(t, loopOffset >= 0)
	const endMarker = "    path.write_text(content)\n"
	endOffset := strings.Index(script[start+loopOffset:], endMarker)
	assert.Assert(t, endOffset >= 0)
	definitions := script[start : start+loopOffset]
	rewriteLoop := script[start+loopOffset : start+loopOffset+endOffset+len(endMarker)]

	for _, tc := range []struct {
		name    string
		address string
		wantErr bool
	}{
		{name: "short DNS", address: "https://vault.vault:8200"},
		{name: "full DNS", address: "https://vault.vault.svc.cluster.local:8200"},
		{name: "already absolute", address: absolute},
		{name: "unknown host", address: "https://other-vault.example:8200", wantErr: true},
		{name: "wrong scheme", address: "http://vault.vault:8200", wantErr: true},
		{name: "wrong port", address: "https://vault.vault:8201", wantErr: true},
		{name: "missing address", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			original := "vault:\n  address: \"" + tc.address + "\"" + suffix
			if tc.address == "" {
				original = "vault:" + suffix
			}
			python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" + definitions + `
for relative, replacements in absolute_dns_replacements.items():
    path = root / relative
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text('\n'.join(replacements))
(root / 'helm-prereqs/values/nico-prereqs-dynamic.yaml.gotmpl').write_text(sys.argv[2])
` + rewriteLoop
			output, err := exec.Command("python3", "-c", python, root, original).CombinedOutput()
			actual, readErr := os.ReadFile(filepath.Join(root, relative))
			assert.NilError(t, readErr)
			if tc.wantErr {
				assert.Assert(t, err != nil, string(output))
				assert.Assert(t, strings.Contains(string(output), "NICo lab DNS value"), string(output))
				assert.Equal(t, string(actual), original)
				return
			}
			assert.NilError(t, err, string(output))
			assert.Equal(t, string(actual), "vault:\n  address: \""+absolute+"\""+suffix)
			python = "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" + definitions + rewriteLoop
			output, err = exec.Command("python3", "-c", python, root).CombinedOutput()
			assert.NilError(t, err, string(output))
			second, err := os.ReadFile(filepath.Join(root, relative))
			assert.NilError(t, err)
			assert.Equal(t, string(second), string(actual))
		})
	}
}
