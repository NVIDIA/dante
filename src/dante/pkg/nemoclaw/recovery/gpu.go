// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package recovery

// GPUDevicesScript records the all-GPU device nodes in Docker's OCI configuration.
// The legacy NVIDIA hook alone loses its cgroup grants on systemd daemon-reload.
// Execute through the SSH client so dry-run never inspects or changes the host.
const GPUDevicesScript = `
dante_gpu_devices() {
  local device
  for device in /dev/nvidia[0-9]* /dev/nvidiactl /dev/nvidia-modeset /dev/nvidia-uvm /dev/nvidia-uvm-tools /dev/nvidia-caps/nvidia-cap*; do
    [ -c "$device" ] || continue
    run_args+=(--device "$device:$device")
  done
}
`
