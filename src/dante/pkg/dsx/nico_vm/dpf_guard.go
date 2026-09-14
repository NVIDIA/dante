// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

func requireNoActiveDPFScript(workingDirectory string) string {
	return `runtime=` + shellQuote(workingDirectory+"/dpf/runtime") + `
if [ -f "$runtime/.dante-owned" ] && [ ! -f "$runtime/destroyed" ]; then
  echo 'an active DPF workspace exists; run destroy-nico-vms with dpf.enabled before using the non-DPF lifecycle or uninstalling the runtime' >&2
  exit 1
fi
`
}
