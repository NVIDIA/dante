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
adapter=$runtime/source/dante
example=$runtime/source/examples/nico-local-dpf
lab=$runtime/source/library/nico/lab
export DANTE_DPF_RUNTIME=$runtime
test -f "$runtime/deployed"
export NICO_LOCAL_OVS_CNI_IMAGE
NICO_LOCAL_OVS_CNI_IMAGE=$(<"$runtime/cni/cni-cluster.ref")
bash "$adapter/wait.sh" </dev/null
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
DANTE_DPF_IMAGE_TAG="$service_tag" NICO_LOCAL_DPU_AGENT_TAG="$service_tag" \
  "$example/verify-dpf.sh" </dev/null
python3 "$adapter/routed-services.py" admin </dev/null
"$example/verify.sh" </dev/null
touch "$runtime/provisioned"
