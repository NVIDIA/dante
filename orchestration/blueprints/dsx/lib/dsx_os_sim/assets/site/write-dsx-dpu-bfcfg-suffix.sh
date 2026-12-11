#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Write the virtual-board bf.cfg suffix (dpf-bfcfg/make-bfcfg-suffix.py) to state/dpu-bmc-proxy-bfcfg-suffix.sh, and the
# SSH public keys it authorizes to state/dpu-stack-keys.pub. The suffix names the ports of every DPF DPU by MAC and
# authorizes the key of every vmctl stack with a DPF DPU, so one suffix serves all of them, on a stock BMC or not.
#
# The keys are those of the registered stacks (`vm stack identity`), so this works only once the site's role stacks
# have been started. The same stack manifest, keys and assets give the same bytes: the deploy runs this once for the
# stock units' RShim devices (dsx-site.sh, default_stock_dpu_bfcfg) and again for the DPU BMC proxy
# (configure-dsx-dpu-bmc-proxy.sh), and both get one text.
set -Eeuo pipefail

readonly root=${DSX_SITE_ROOT:?DSX_SITE_ROOT is required}
readonly assets=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
readonly suffix="$root/state/dpu-bmc-proxy-bfcfg-suffix.sh"
readonly stack_keys="$root/state/dpu-stack-keys.pub"
# The DPF-managed DPUs, one per DPF unit (stock-dpu-bmc-units.sh names the units).
readonly dpus=(dh-dpu dh2-dpu dhs-dpu dh3-dpu)

fail() { echo "write-dsx-dpu-bfcfg-suffix: $*" >&2; exit 1; }

# Each vmctl stack has its own guest SSH key (vmctl #329). The installed DPU OS authorizes the key of every stack with
# a DPF DPU, so vm shell and the proxy reach each DPU with its own stack's key.
bash "$assets/dpu-stack-keys.sh" "$vm" "${dpus[@]}" >"$stack_keys.pending" || fail "could not read the DPU stacks' SSH keys"
mv -f -- "$stack_keys.pending" "$stack_keys"
[[ -s $stack_keys ]] || fail "could not read the DPU stacks' SSH public keys"
python3 "$assets/dpf-bfcfg/make-bfcfg-suffix.py" "$root/source/dante-nico-vm/nico-local/dsx-site.yaml" \
  "$stack_keys" "$suffix"
