// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package keycloak

import (
	"os/exec"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestClientSecretShellFunctionParses(t *testing.T) {
	out, err := exec.Command("bash", "-n", "-c", ClientSecretShellFunction+"\nkeycloak_client_secret event-bus launchlayer /tmp/x").CombinedOutput()
	assert.NilError(t, err, string(out))
}

// Keycloak is the source of truth; a file is only a fallback when Keycloak
// cannot be reached, never a first choice, and a missing client is an error
// rather than a silent fallback to a possibly stale copy.
func TestClientSecretShellFunctionPrefersKeycloak(t *testing.T) {
	assert.Assert(t, strings.Index(ClientSecretShellFunction, "admin/realms/${realm}/clients") < strings.Index(ClientSecretShellFunction, `cat "$fallback"`))
	assert.Assert(t, strings.Contains(ClientSecretShellFunction, "has no client ${client_id}"))
	assert.Assert(t, strings.Contains(ClientSecretShellFunction, `printf '%s' "$secret"`))
}
