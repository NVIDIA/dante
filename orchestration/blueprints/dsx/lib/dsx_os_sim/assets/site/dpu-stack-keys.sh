#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Print the guest SSH public key of the vmctl stack of each named DPU, sorted and without duplicates. Each vmctl stack
# has its own key (vmctl #329); `vm stack identity --public` prints it (vmctl #334) and never prints key material.
#
#   dpu-stack-keys.sh <vm> <dpu> [<dpu>...]
set -Eeuo pipefail

fail() { echo "dpu-stack-keys: $*" >&2; exit 1; }

(($# >= 2)) || fail "usage: dpu-stack-keys.sh <vm> <dpu> [<dpu>...]"
vm=$1
shift
keys=""
for dpu in "$@"; do
  stack=$("$vm" inspect "$dpu" </dev/null |
    python3 -c 'import json, sys; print(json.load(sys.stdin).get("stack", ""))') || fail "cannot inspect $dpu"
  [[ -n $stack ]] || fail "$dpu is not in a vmctl stack"
  key=$("$vm" stack identity "$stack" --public </dev/null) || fail "no SSH identity for stack $stack"
  [[ -n $key ]] || fail "no SSH identity for stack $stack"
  keys+="$key"$'\n'
done
printf '%s' "$keys" | LC_ALL=C sort -u
