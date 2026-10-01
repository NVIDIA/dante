// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package recovery

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestGPUDeviceGrantsIncludeOnlyExistingCharacterDevices(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, os.Symlink("/dev/null", filepath.Join(dir, "nvidia0")))
	assert.NilError(t, os.Symlink("/dev/null", filepath.Join(dir, "nvidiactl")))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "nvidia1"), nil, 0600))
	script := strings.ReplaceAll(GPUDevicesScript, "/dev/", dir+"/")
	output, err := exec.Command("bash", "-c", "set -eu\n"+script+"\nrun_args=()\ndante_gpu_devices\nprintf '%s\\n' \"${run_args[@]}\"").CombinedOutput()
	assert.NilError(t, err, string(output))
	assert.Equal(t, string(output), "--device\n"+dir+"/nvidia0:"+dir+"/nvidia0\n--device\n"+dir+"/nvidiactl:"+dir+"/nvidiactl\n")
}
