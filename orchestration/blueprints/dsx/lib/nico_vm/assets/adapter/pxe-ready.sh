#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# The chart's TCP liveness check does not establish that a requested artifact
# exists. NICo creates BFBs during startup, so serve their exact URL first.
set -eu
[ "$#" -eq 2 ] || { echo 'usage: pxe-ready.sh ARM_NBP_URL X86_NBP_URL' >&2; exit 2; }
arm_url=$1
x86_url=$2
timeout_seconds=${NICO_LOCAL_PXE_READY_TIMEOUT_SECONDS:-120}
case "$timeout_seconds" in ''|*[!0-9]*|0) echo 'PXE readiness timeout must be positive seconds' >&2; exit 1 ;; esac
case "${NICO_LOCAL_HOST_ARCH:?}" in aarch64|x86_64) ;; *) echo 'unsupported PXE host architecture' >&2; exit 1 ;; esac
kube() { "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" "$@"; }
metadata=${NICO_LOCAL_DPU_IMAGE_METADATA_DIR:?}
top_hash=$(cat "$metadata/top-hash")
digest=${top_hash#sha256:}
case "$digest" in ''|*[!0-9a-f]*) echo 'invalid DPU boot image digest' >&2; exit 1 ;; esac
[ "${#digest}" -eq 64 ] || { echo 'invalid DPU boot image digest length' >&2; exit 1; }
origin=${NICO_LOCAL_DPU_IMAGE_ORIGIN:-http://nico-pxe-external.nico-system.svc.cluster.local:8080/public/blobs/internal/dpu-image}
bfb_url=$origin/layers/$digest/disk.bfb

# The host may not use cluster DNS. Preserve the real HTTP Host and URL while
# connecting to the selected service's ClusterIP, as Kubernetes clients do.
service_host=nico-pxe-external.nico-system.svc.cluster.local
service_ip=$(kube get service/nico-pxe-external -n nico-system -o jsonpath='{.spec.clusterIP}')
case "$service_ip" in ''|None|*[!0-9.]*) echo 'PXE service requires an IPv4 ClusterIP' >&2; exit 1 ;; esac
connect_to=
case "$bfb_url" in
  "http://$service_host:8080/"*)
    connect_to=$service_host:8080:$service_ip:8080
    ;;
esac

probe() {
    url=$1
    route=${2:-}
    remaining=$timeout_seconds
    deadline=$(($(date +%s) + timeout_seconds))
    while :; do
        [ "$remaining" -gt 0 ] || break
        budget=$remaining
        [ "$budget" -le 5 ] || budget=5
        set -- -q --head --silent --show-error --output /dev/null --write-out '%{http_code}' \
            --noproxy '*' --connect-timeout "$budget" --max-time "$budget"
        [ -z "$route" ] || set -- "$@" --connect-to "$route"
        # Do not follow redirects or fetch entire multi-gigabyte BFBs. Static
        # serving must answer 200 for the exact file before API can reference it.
        if status=$(curl "$@" "$url" 2>/dev/null) && [ "$status" = 200 ]; then
            return 0
        fi
        [ "$(date +%s)" -lt "$deadline" ] || break
        sleep 1
        remaining=$((deadline - $(date +%s)))
    done
    echo "PXE artifact is not HTTP-ready: $url" >&2
    return 1
}

# Attachment has now created both chart and simulator volumes. Reconcile
# their shared serving path before probing files or starting NICo discovery.
python3 "${DANTE_DPF_ASSET_DIRECTORY:-$DANTE_DPF_SOURCE}/dante/pxe_artifacts.py" </dev/null
kube scale deployment/nico-pxe -n nico-system --replicas=1 >/dev/null
kube rollout status deployment/nico-pxe -n nico-system --timeout=8m
probe "$bfb_url" "$connect_to"

# The modeled ToR supplies the admin route only after VM startup. Check the
# configured PXE origin's exact Host/path through its Service before discovery;
# the later stack verification still checks guest routing and boot behavior.
# Explicit boot URLs outside that origin retain their direct connectivity check.
probe_bootloader() {
    url=$1
    route=
    admin_origin=${NICO_LOCAL_PXE_ADMIN_ORIGIN:-}
    admin_origin=${admin_origin%/}
    case "$admin_origin" in
      http://*:8080)
        case "$url" in
          "$admin_origin/"*) route=${admin_origin#http://}:$service_ip:8080 ;;
        esac
        ;;
    esac
    probe "$url" "$route"
}
probe_bootloader "$arm_url"
if [ "$NICO_LOCAL_HOST_ARCH" = x86_64 ]; then probe_bootloader "$x86_url"; fi
echo 'PXE serves the selected BFB and bootloader URLs before NICo startup'
