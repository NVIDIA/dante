#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
KUBECTL_BIN=${KUBECTL_BIN:-/snap/microk8s/current/kubectl}
KUBECONFIG=${KUBECONFIG:-$HOME/.kube/config}
STATIC_PXE_URL=${NICO_LOCAL_STATIC_PXE_URL:-http://192.168.49.202:8080}
SNAPSHOT_DIR=${NICO_VM_SNAPSHOT_DIR:-${VM_STATE_DIR:-$HOME/.local/state/dante-nico-vm}/dante-phases/nico-attachment-snapshot}

case "$SNAPSHOT_DIR" in
  /*/nico-attachment-snapshot) ;;
  *) echo "refusing unsafe NICo attachment snapshot directory: $SNAPSHOT_DIR" >&2; exit 1 ;;
esac

kube() {
  # MicroK8s 1.35 can accept watch-list requests without returning initial events.
  KUBE_FEATURE_WatchListClient=false "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" "$@"
}

restore_resource() {
  resource=$1
  filename=$2
  if [ -f "$SNAPSHOT_DIR/$filename.absent" ]; then
    kube delete "$resource" -n nico-system --ignore-not-found >/dev/null
    return
  fi
  original="$SNAPSHOT_DIR/$filename.json"
  [ -f "$original" ] || {
    echo "NICo attachment snapshot is incomplete: $original" >&2
    return 1
  }
  if kube get "$resource" -n nico-system >/dev/null 2>&1; then
    kube get "$resource" -n nico-system -o json |
      jq --slurpfile saved "$original" '
        $saved[0] as $original |
        .metadata.labels = $original.metadata.labels |
        .metadata.annotations = $original.metadata.annotations |
        if ($original | has("data")) then .data = $original.data else . end |
        if ($original | has("binaryData")) then .binaryData = $original.binaryData else . end |
        if ($original | has("spec")) then .spec = $original.spec else . end |
        del(.status, .metadata.managedFields)
      ' | kube replace -f - >/dev/null
  else
    jq 'del(.status, .metadata.resourceVersion, .metadata.uid, .metadata.creationTimestamp, .metadata.generation, .metadata.managedFields)' \
      "$original" | kube create -f - >/dev/null
  fi
}

if [ -f "$SNAPSHOT_DIR/.complete" ]; then
  restore_failed=0
  restore_resource configmap/nico-local-dhcp-relay dhcp-relay-config
  restore_resource configmap/nico-api-site-config-files api-site-config
  restore_resource configmap/nico-pxe-env-config pxe-env-config
  restore_resource configmap/nico-dhcp-config dhcp-config
  restore_resource deployment/nico-local-dhcp-relay dhcp-relay-deployment
  restore_resource deployment/nico-pxe pxe-deployment
  restore_resource deployment/nico-dhcp dhcp-deployment
  restore_resource deployment/nico-bmc-proxy bmc-proxy-deployment
  restore_resource deployment/nico-api api-deployment
  for deployment in nico-pxe nico-dhcp nico-bmc-proxy nico-api; do
    if kube get deployment/"$deployment" -n nico-system >/dev/null 2>&1; then
      if ! kube rollout status deployment/"$deployment" -n nico-system --timeout=8m; then
        echo "warning: restored deployment did not become healthy: $deployment" >&2
        restore_failed=1
      fi
    fi
  done
  restore_resource network-attachment-definition.k8s.cni.cncf.io/vm-bmc-admin vm-bmc-admin-network
  restore_resource network-attachment-definition.k8s.cni.cncf.io/vm-fabric vm-fabric-network
  rm -rf -- "$SNAPSHOT_DIR"
  echo "restored the NICo state captured before Multus attachment"
  exit "$restore_failed"
fi

kube delete deployment/nico-local-dhcp-relay configmap/nico-local-dhcp-relay \
  -n nico-system --ignore-not-found >/dev/null

kube patch deployment nico-pxe -n nico-system --type strategic -p '
  {"spec":{"template":{"spec":{
    "initContainers":[{"name":"nico-local-pxe-artifacts","$patch":"delete"}],
    "containers":[{"name":"nico-pxe","volumeMounts":[{"name":"nico-local-boot-artifacts","$patch":"delete"}]}],
    "volumes":[{"name":"nico-local-boot-artifacts","$patch":"delete"}]
  }}}}
' >/dev/null 2>&1 || true

kube get configmap nico-pxe-env-config -n nico-system -o json |
  jq --arg url "$STATIC_PXE_URL" '
    if .data.CARBIDE_STATIC_PXE_URL == $url then
      del(.data.CARBIDE_STATIC_PXE_URL)
    else . end
  ' | kube apply -f - >/dev/null

kube get configmap nico-dhcp-config -n nico-system -o json |
  jq '.data["kea_config.json"] |= (fromjson | .Dhcp4["interfaces-config"].interfaces = ["eth0"] | tojson)' |
  kube apply -f - >/dev/null

for deployment in nico-pxe nico-dhcp nico-bmc-proxy nico-api; do
  kube patch deployment "$deployment" -n nico-system --type json -p '
    [{"op":"remove","path":"/spec/template/metadata/annotations/k8s.v1.cni.cncf.io~1networks"}]
  ' >/dev/null 2>&1 || true
done
kube patch deployment nico-pxe -n nico-system --type merge \
  -p '{"spec":{"strategy":{"type":"RollingUpdate","rollingUpdate":{"maxSurge":"25%","maxUnavailable":"25%"}}}}' >/dev/null
kube patch deployment nico-dhcp -n nico-system --type merge \
  -p '{"spec":{"strategy":{"type":"RollingUpdate","rollingUpdate":{"maxSurge":"25%","maxUnavailable":"25%"}}}}' >/dev/null
kube patch deployment nico-api -n nico-system --type merge \
  -p '{"spec":{"strategy":{"type":"RollingUpdate","rollingUpdate":{"maxSurge":"25%","maxUnavailable":"25%"}}}}' >/dev/null
kube patch deployment nico-bmc-proxy -n nico-system --type merge \
  -p '{"spec":{"replicas":2,"strategy":{"type":"RollingUpdate","rollingUpdate":{"maxSurge":1,"maxUnavailable":0}}}}' >/dev/null

for deployment in nico-pxe nico-dhcp nico-bmc-proxy nico-api; do
  kube rollout status deployment/"$deployment" -n nico-system --timeout=8m
done
kube delete -f "$example_dir/k8s/networks.yaml" --ignore-not-found
echo "removed NICo Multus attachments and the local PXE artifact injection"
