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

func TestPublicNVCRBuildAuthScopesCredentialsAndPreservesBuilder(t *testing.T) {
	for _, status := range []int{0, 17} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			dir := t.TempDir()
			original := filepath.Join(dir, "original")
			for _, entry := range []string{"buildx", "contexts", "cli-plugins"} {
				assert.NilError(t, os.MkdirAll(filepath.Join(original, entry), 0o700))
			}
			config := `{"auths":{"nvcr.io":{"auth":"private-nvcr-secret"},"https://nvcr.io/v1/":{"auth":"old-private-secret"},"registry.example":{"auth":"other-registry-secret"}},"credsStore":"keychain","credHelpers":{"nvcr.io":"old-helper","registry.example":"other-helper"},"currentContext":"native-x86"}`
			assert.NilError(t, os.WriteFile(filepath.Join(original, "config.json"), []byte(config), 0o600))
			probe := filepath.Join(dir, "probe.py")
			assert.NilError(t, os.WriteFile(probe, []byte(`import json, os, stat, subprocess
from pathlib import Path
current = Path(os.environ["DOCKER_CONFIG"])
original = Path(os.environ["ORIGINAL_CONFIG"])
assert current != original
Path(os.environ["TEMP_CONFIG_RECORD"]).write_text(str(current))
config = json.loads((current / "config.json").read_text())
assert config["auths"] == {"registry.example": {"auth": "other-registry-secret"}}
assert config["credsStore"] == "keychain"
assert config["credHelpers"] == {"nvcr.io": "dante-anonymous", "registry.example": "other-helper"}
assert config["currentContext"] == "native-x86"
assert stat.S_IMODE(current.stat().st_mode) == 0o700
assert stat.S_IMODE((current / "config.json").stat().st_mode) == 0o600
for entry in ("buildx", "contexts", "cli-plugins"):
    assert (current / entry).is_symlink()
    assert (current / entry).resolve() == (original / entry).resolve()
# The exact helper selected instead of credsStore returns no credentials.
helper = "docker-credential-" + config["credHelpers"]["nvcr.io"]
response = json.loads(subprocess.check_output([helper, "get"], input=b"nvcr.io\n"))
assert response == {"ServerURL": "nvcr.io", "Username": "", "Secret": ""}
raise SystemExit(int(os.environ["TEST_STATUS"]))
`), 0o600))
			record := filepath.Join(dir, "temporary-config")
			cmd := exec.Command("bash", "-c", publicNVCRBuildAuth+"\ndante_nico_with_public_nvcr_auth staging.example python3 "+shellQuote(probe))
			cmd.Env = append(os.Environ(), "DOCKER_CONFIG="+original, "ORIGINAL_CONFIG="+original, "TEMP_CONFIG_RECORD="+record, fmt.Sprintf("TEST_STATUS=%d", status))
			output, err := cmd.CombinedOutput()
			if status == 0 {
				assert.NilError(t, err, string(output))
			} else {
				exit, ok := err.(*exec.ExitError)
				assert.Assert(t, ok, "%v: %s", err, output)
				assert.Equal(t, exit.ExitCode(), status)
			}
			assert.Assert(t, !strings.Contains(string(output), "secret"), "credentials must never be logged")
			contents, err := os.ReadFile(filepath.Join(original, "config.json"))
			assert.NilError(t, err)
			assert.Equal(t, string(contents), config)
			temporary, err := os.ReadFile(record)
			assert.NilError(t, err)
			_, err = os.Stat(string(temporary))
			assert.Assert(t, os.IsNotExist(err), "temporary credentials must be deleted on success and failure")
		})
	}
}

func TestPublicNVCRBuildAuthAllowsAbsentConfiguration(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "does-not-exist")
	cmd := exec.Command("bash", "-c", publicNVCRBuildAuth+`
dante_nico_with_public_nvcr_auth 127.0.0.1:5000 python3 -c 'import json, os; c=json.load(open(os.environ["DOCKER_CONFIG"]+"/config.json")); assert c == {"auths": {}, "credHelpers": {"nvcr.io": "dante-anonymous"}}'
test "$DOCKER_CONFIG" = "$ORIGINAL_CONFIG"
`)
	cmd.Env = append(os.Environ(), "DOCKER_CONFIG="+original, "ORIGINAL_CONFIG="+original)
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
	_, err = os.Stat(original)
	assert.Assert(t, os.IsNotExist(err), "original missing configuration must remain untouched")
}

func TestPublicNVCRBuildAuthPreservesAuthenticatedNVCRStaging(t *testing.T) {
	original := t.TempDir()
	cmd := exec.Command("bash", "-c", publicNVCRBuildAuth+`
dante_nico_with_public_nvcr_auth nvcr.io bash -c 'test "$DOCKER_CONFIG" = "$ORIGINAL_CONFIG"'
`)
	cmd.Env = append(os.Environ(), "DOCKER_CONFIG="+original, "ORIGINAL_CONFIG="+original)
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
}
