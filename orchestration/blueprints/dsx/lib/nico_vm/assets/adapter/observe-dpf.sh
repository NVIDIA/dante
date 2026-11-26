#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
export PATH="${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}"
working=${DANTE_DPF_WORKING_DIRECTORY:?}
runtime=$working/dpf/runtime
[[ ! -L $working/dpf && ! -L $runtime ]] || { echo 'DPF ownership paths must not be symlinks' >&2; exit 1; }
install -d -m 0700 "$working/dpf"
exec 9>"$working/dpf/lifecycle.lock"
flock -n 9 || { echo 'another DPF lifecycle operation is running' >&2; exit 1; }
[[ -f $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" ]] || { echo 'DPF runtime ownership mismatch' >&2; exit 1; }
source "$runtime/environment"
[[ ! -f $runtime/destroyed ]] || { echo 'prepare-nico-dpf must run again after destruction' >&2; exit 1; }
adapter=${DANTE_DPF_ASSET_DIRECTORY:?}/dante
example=$runtime/source/examples/nico-local-dpf
lab=$runtime/source/library/nico/lab
export DANTE_DPF_RUNTIME=$runtime
test -f "$runtime/deployed"
export NICO_LOCAL_OVS_CNI_IMAGE
NICO_LOCAL_OVS_CNI_IMAGE=$(<"$runtime/cni/cni-cluster.ref")
bash "$adapter/wait.sh" </dev/null
# Freshly provisioned or rebooted guests now have agents whose resolver
# snapshots can be reconciled before host discovery proceeds.
python3 "$adapter/pxe_artifacts.py" </dev/null
python3 "$adapter/dns.py" </dev/null
# NICo can already be booting hosts. Install their return paths before the
# longer service verification, rather than making PXE wait for those checks.
python3 "$adapter/routed-services.py" admin </dev/null
service_tag=$(python3 - "$runtime" <<'PY'
import json,sys
from pathlib import Path
runtime=Path(sys.argv[1])
config=runtime/'deployment-config.json'
if not config.exists(): config=runtime/'config.json'
values=json.loads(config.read_text())
print(values.get('service_image_tag') or values['image_tag'])
PY
)
# The imported verifier uses the old combined image tag. Scope its compatibility
# environment to the service verification; artifact identity remains unchanged.
for attempt in 1 2; do
  verification_log=$(mktemp "$runtime/verify-dpf.XXXXXX")
  set +e
  DANTE_DPF_IMAGE_TAG="$service_tag" NICO_LOCAL_DPU_AGENT_TAG="$service_tag" \
    "$example/verify-dpf.sh" </dev/null 2>&1 | tee "$verification_log"
  statuses=("${PIPESTATUS[@]}")
  set -e
  if [[ ${statuses[1]} != 0 ]]; then
    rm -f "$verification_log"
    exit "${statuses[1]}"
  fi
  if [[ ${statuses[0]} == 0 ]]; then
    rm -f "$verification_log"
    break
  fi
  # DPF may replace a Ready agent while its cached pod IP is being scraped.
  # Rediscover once, retaining the requirement for a fresh counter increase.
  if [[ $attempt == 2 ]] || ! grep -Fqx \
    'External FMDS verification failed: could not scrape the DPU agent metrics endpoint' "$verification_log"; then
    rm -f "$verification_log"
    exit "${statuses[0]}"
  fi
  rm -f "$verification_log"
  echo 'Agent metrics endpoint changed during verification; waiting for readiness and rediscovering once'
  bash "$adapter/wait.sh" </dev/null
done
touch "$runtime/provisioned"
