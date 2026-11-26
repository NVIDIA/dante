// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	"fmt"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"path"
)

// ConfigureExistingRuntime authorizes an installed executable without installing
// dependencies, rebuilding native QEMU, replacing binaries, or restarting VMs.
func (c Client) ConfigureExistingRuntime(req InstallRequest) (InstallResult, error) {
	result := InstallResult{}
	if err := ValidateWorkingDirectory(req.WorkingDirectory); err != nil {
		return result, err
	}
	if req.RuntimeUserID < 0 {
		return result, fmt.Errorf("runtime user ID must not be negative")
	}
	binary := path.Join(req.WorkingDirectory, "bin/vm")
	result.WorkingDirectory = req.WorkingDirectory
	result.VMBinaryPath = binary
	result.VMBinarySource = "existing"
	if danteexec.DefaultExecMode == "dry-run" {
		return result, danteexec.RecordActionEvent("configure existing VM host policy", map[string]any{"vm_binary": binary, "install_dependencies": false, "build_native_devices": false})
	}
	script := fmt.Sprintf(`set -euo pipefail
vm_binary=%s
runtime_uid=%d
[[ $runtime_uid != 0 ]] || runtime_uid=$(id -u)
[[ $runtime_uid != 0 && $runtime_uid == $(id -u) ]] || { echo 'existing runtime must belong to the SSH user' >&2; exit 1; }
test -x "$vm_binary"
systemctl --user is-active --quiet vm-daemon.service
sudo -n "$vm_binary" host setup --apply --development --skip-deps --user-id "$runtime_uid"
# AppArmor executable attachments apply on exec, not retroactively to the
# running daemon. Its process-only unit preserves detached VM processes.
[[ $(systemctl --user show vm-daemon.service --property=KillMode --value) == process ]] || { echo 'existing VM daemon must use KillMode=process before policy reload' >&2; exit 1; }
if ! systemctl --user restart vm-daemon.service; then
  echo 'Waiting for the VM daemon restart handoff' >&2
fi
# A group-access launcher may exit before its daemon releases the lock.
# Let systemd's configured restart policy finish that bounded handoff.
for attempt in {1..30}; do
  if systemctl --user is-active --quiet vm-daemon.service; then break; fi
  sleep 1
done
systemctl --user is-active --quiet vm-daemon.service
"$vm_binary" --state-dir %s ps -q >/dev/null
"$vm_binary" --state-dir %s doctor
`, shellQuote(binary), req.RuntimeUserID, shellQuote(path.Join(req.WorkingDirectory, "state")), shellQuote(path.Join(req.WorkingDirectory, "state")))
	output, err := c.run(script)
	if err != nil {
		return result, err
	}
	result.DoctorOutput = output
	result.RuntimeUserID = req.RuntimeUserID
	result.Ready = true
	return result, nil
}
