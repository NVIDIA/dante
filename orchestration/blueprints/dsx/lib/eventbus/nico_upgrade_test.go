// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
)

func TestNICoUpgradePreservesStrategiesAndEnvironment(t *testing.T) {
	script := filepath.Join(t.TempDir(), "upgrade.sh")
	assert.NilError(t, os.WriteFile(script, []byte(nicoWireUpgradeScript), 0o600))
	cmd := exec.Command("python3", "assets/test_nico_upgrade.py", "-v")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "DANTE_TEST_WIRE_SCRIPT="+script)
	out, err := cmd.CombinedOutput()
	assert.NilError(t, err, "%s", out)
}
