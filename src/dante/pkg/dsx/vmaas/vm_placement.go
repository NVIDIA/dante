// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"strings"
)

func vmNodeType(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "gpu"
	}
	switch value {
	case "cpu", "gpu":
		return value, nil
	default:
		return "", fmt.Errorf("vm_node_type must be cpu or gpu, got %q", value)
	}
}

// Match shard-allocation's live VM candidate predicate and the instance type's
// configured node-types. The optional name restricts the result to the worker
// actually running the VMI, so a different eligible worker cannot hide an
// incorrect placement. Query and decoding failures must never supply capacity.
const vmPlacementScript = `
vm_candidates() (
  set -o pipefail
  tk get nodes -l "nodeType=${DANTE_VM_NODE_TYPE}" -o json | python3 -c '
import json, sys
node_type, name = sys.argv[1:]
nodes = json.load(sys.stdin)["items"]
ok = [n["metadata"]["name"] for n in nodes
      if n["metadata"].get("labels", {}).get("nodeType") == node_type
      and (not name or n["metadata"]["name"] == name)
      and n["metadata"].get("labels", {}).get("kubevirt.io/schedulable") == "true"
      and not n.get("spec", {}).get("unschedulable")
      and not any(t.get("effect") == "NoExecute" for t in n.get("spec", {}).get("taints") or [])
      and any(c.get("type") == "Ready" and c.get("status") == "True" for c in n.get("status", {}).get("conditions") or [])]
print(len(ok), " ".join(ok))' "${DANTE_VM_NODE_TYPE}" "${1:-}"
)
vm_require_placement() {
  local node="${1:-}" live
  [ -n "$node" ] || { echo "POSTCONDITION FAILED: running VirtualMachineInstance has no node" >&2; return 1; }
  live="$(vm_candidates "$node")" || { echo "POSTCONDITION FAILED: cannot verify VM placement on $node" >&2; return 1; }
  [ "${live%% *}" = "1" ] || { echo "POSTCONDITION FAILED: VM node $node is not an eligible nodeType=${DANTE_VM_NODE_TYPE} worker; check the instance type's shard-allocation node-types" >&2; return 1; }
}
`
