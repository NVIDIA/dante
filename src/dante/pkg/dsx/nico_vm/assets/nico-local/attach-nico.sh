#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
KUBECTL_BIN=${KUBECTL_BIN:-/snap/microk8s/current/kubectl}
KUBECONFIG=${KUBECONFIG:-$HOME/.kube/config}
PXE_ARTIFACT_IMAGE=${NICO_LOCAL_PXE_ARTIFACT_IMAGE:-127.0.0.1:5000/nico/nico-local-pxe-artifacts:nico-local}
SOCKS_IMAGE=${NICO_LOCAL_SOCKS_IMAGE:-127.0.0.1:5000/nico/nico-local-socks:nico-local}
X86_PXE_BOOT_URL=${NICO_LOCAL_X86_PXE_BOOT_URL:-http://192.168.49.202:8080/public/blobs/internal/x86_64/ipxe.efi}
ARM_PXE_BOOT_URL=${NICO_LOCAL_ARM_PXE_BOOT_URL:-http://192.168.49.202:8080/public/blobs/internal/aarch64/ipxe.efi}
STATIC_PXE_URL=${NICO_LOCAL_STATIC_PXE_URL:-http://192.168.49.202:8080}
# Tenant instance prefix (LaunchLayer vpc-shard site-prefix); the router NATs
# and routes back exactly this. Single source: pkg/dsx/nico TenantSitePrefix.
TENANT_SITE_PREFIX=${NICO_LOCAL_TENANT_SITE_PREFIX:-7.243.100.0/25}
SNAPSHOT_DIR=${NICO_VM_SNAPSHOT_DIR:-${VM_STATE_DIR:-$HOME/.local/state/dante-nico-vm}/dante-phases/nico-attachment-snapshot}
MACHINE_COUNT=${NICO_LOCAL_MACHINE_COUNT:-$(cat "${VM_STATE_DIR:-$HOME/.local/state/dante-nico-vm}/dante-phases/machine-count" 2>/dev/null || printf '3')}
FORCE_INJECT=${NICO_LOCAL_FORCE_INJECT:-$(cat "${VM_STATE_DIR:-$HOME/.local/state/dante-nico-vm}/dante-phases/force-inject-count" 2>/dev/null || printf '0')}
VAULT_NAMESPACE=${NICO_LOCAL_VAULT_NAMESPACE:-vault}
VAULT_POD=${NICO_LOCAL_VAULT_POD:-vault-0}
VAULT_SNAPSHOT_DIR=$SNAPSHOT_DIR/vault
HOST_BMC_VENDOR=${NICO_LOCAL_HOST_BMC_VENDOR:-dell}
HOST_FACTORY_BMC_PASSWORD=${NICO_LOCAL_HOST_FACTORY_BMC_PASSWORD:-factory_password}
DPU_FACTORY_BMC_PASSWORD=${NICO_LOCAL_DPU_FACTORY_BMC_PASSWORD:-0penBmc}
SITE_BMC_PASSWORD=${NICO_LOCAL_SITE_BMC_PASSWORD:-NicoSiteRoot1}
HOST_UEFI_PASSWORD=${NICO_LOCAL_HOST_UEFI_PASSWORD:-bluefield}
DPU_UEFI_PASSWORD=${NICO_LOCAL_DPU_UEFI_PASSWORD:-bluefield}

case "$SNAPSHOT_DIR" in
  /*/nico-attachment-snapshot) ;;
  *) echo "refusing unsafe NICo attachment snapshot directory: $SNAPSHOT_DIR" >&2; exit 1 ;;
esac

kube() {
  # MicroK8s 1.35 can accept watch-list requests without returning initial events.
  KUBE_FEATURE_WatchListClient=false "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" "$@"
}

ready_pod() {
  deployment=$1
  if ! pod=$(kube get pods -n nico-system -l "app.kubernetes.io/name=$deployment" -o json |
    jq -r '
      [.items[] |
        select(.status.phase == "Running") |
        select(any(.status.conditions[]?; .type == "Ready" and .status == "True"))
      ] | sort_by(.metadata.creationTimestamp) | last | .metadata.name // empty
    '); then
    echo "failed to inspect pods for deployment $deployment" >&2
    return 1
  fi
  if [ -z "$pod" ]; then
    echo "required deployment $deployment has no Ready pod after rollout" >&2
    return 1
  fi
  printf '%s\n' "$pod"
}

kube get crd network-attachment-definitions.k8s.cni.cncf.io >/dev/null 2>&1 || {
  echo "Multus is not enabled; run 'sudo microk8s enable multus' and retry" >&2
  exit 1
}
ip link show nico-vm-admin >/dev/null 2>&1 || {
  echo "host bridge nico-vm-admin is missing; run ./export-networks.sh first" >&2
  exit 1
}
ip link show nico-vm-fabric >/dev/null 2>&1 || {
  echo "host bridge nico-vm-fabric is missing; run ./export-networks.sh first" >&2
  exit 1
}

# NICo materializes configured NetworkSegments only during initial database
# bootstrap. Rewriting these prefixes after Core has started changes the file
# but cannot make DHCP aware of the VM relay links. Require the generated lab
# configuration to declare the VM topology before Core's first deployment.
site_config=$(kube get configmap nico-api-site-config-files -n nico-system \
  -o jsonpath='{.data.nico-api-site-config\.toml}')
printf '%s\n' "$site_config" | awk '
  /^\[networks\.admin\][[:space:]]*$/ { in_admin=1; next }
  /^\[/ { in_admin=0 }
  in_admin && /^type[[:space:]]*=[[:space:]]*"admin"[[:space:]]*(#.*)?$/ { type_ok=1 }
  in_admin && /^prefix[[:space:]]*=[[:space:]]*"192\.168\.49\.0\/24"[[:space:]]*(#.*)?$/ { prefix_ok=1 }
  in_admin && /^gateway[[:space:]]*=[[:space:]]*"192\.168\.49\.1"[[:space:]]*(#.*)?$/ { gateway_ok=1 }
  END { exit !(type_ok && prefix_ok && gateway_ok) }
' || {
  echo "NICo Core must be initially deployed with networks.admin=192.168.49.0/24; set prepare-nico-lab-config.lab_admin_cidr before retrying" >&2
  exit 1
}
printf '%s\n' "$site_config" | grep -Eq '^prefix[[:space:]]*=[[:space:]]*"192\.168\.50\.0/24"([[:space:]]*#.*)?$' || {
  echo "NICo Core must be initially deployed with a 192.168.50.0/24 underlay; set prepare-nico-lab-config.lab_oob_cidr before retrying" >&2
  exit 1
}

snapshot_resource() {
  resource=$1
  filename=$2
  error_file="$SNAPSHOT_DIR/$filename.error"
  if kube get "$resource" -n nico-system -o json >"$SNAPSHOT_DIR/$filename.json" 2>"$error_file"; then
    rm -f "$error_file" "$SNAPSHOT_DIR/$filename.absent"
  elif grep -q 'NotFound' "$error_file"; then
    rm -f "$error_file" "$SNAPSHOT_DIR/$filename.json"
    : >"$SNAPSHOT_DIR/$filename.absent"
  else
    cat "$error_file" >&2
    rm -f "$error_file" "$SNAPSHOT_DIR/$filename.json"
    return 1
  fi
}

vault_token() {
  token_data=$(kube get secret nico-vault-token -n nico-system -o jsonpath='{.data.token}')
  [ -n "$token_data" ] || {
    echo "nico-vault-token is empty" >&2
    return 1
  }
  printf '%s' "$token_data" | base64 -d
}

vault_exec() {
  token=$(vault_token)
  {
    printf '%s\n' "$token"
  } | kube exec -i -n "$VAULT_NAMESPACE" "$VAULT_POD" -c vault -- sh -eu -c '
    IFS= read -r VAULT_TOKEN
    VAULT_ADDR=https://127.0.0.1:8200
    VAULT_SKIP_VERIFY=true
    export VAULT_TOKEN VAULT_ADDR VAULT_SKIP_VERIFY
    exec "$@"
  ' sh "$@"
}

snapshot_vault_path() {
  vault_path=$1
  filename=$2
  snapshot=$VAULT_SNAPSHOT_DIR/$filename.json
  error_file=$VAULT_SNAPSHOT_DIR/$filename.error
  if vault_exec vault kv get -format=json "secrets/$vault_path" >"$snapshot" 2>"$error_file"; then
    rm -f "$error_file" "$VAULT_SNAPSHOT_DIR/$filename.absent"
  elif grep -Eqi 'No value found|not found' "$error_file"; then
    rm -f "$error_file" "$snapshot"
    : >"$VAULT_SNAPSHOT_DIR/$filename.absent"
  else
    cat "$error_file" >&2
    rm -f "$error_file" "$snapshot"
    return 1
  fi
}

put_vault_username_password() {
  vault_path=$1
  username=$2
  password=$3
  token=$(vault_token)
  {
    printf '%s\n' "$token"
    jq -nc --arg username "$username" --arg password "$password" \
      '{UsernamePassword:{username:$username,password:$password}}'
  } | kube exec -i -n "$VAULT_NAMESPACE" "$VAULT_POD" -c vault -- sh -eu -c '
    IFS= read -r VAULT_TOKEN
    VAULT_ADDR=https://127.0.0.1:8200
    VAULT_SKIP_VERIFY=true
    export VAULT_TOKEN VAULT_ADDR VAULT_SKIP_VERIFY
    vault kv put "$1" - >/dev/null
  ' sh "secrets/$vault_path"
}

if [ ! -f "$SNAPSHOT_DIR/.complete" ]; then
  rm -rf -- "$SNAPSHOT_DIR"
  install -d -m 0700 "$SNAPSHOT_DIR"
  umask 077
  snapshot_resource configmap/nico-api-site-config-files api-site-config
  snapshot_resource configmap/nico-pxe-env-config pxe-env-config
  snapshot_resource configmap/nico-dhcp-config dhcp-config
  snapshot_resource deployment/nico-pxe pxe-deployment
  snapshot_resource deployment/nico-dhcp dhcp-deployment
  snapshot_resource deployment/nico-bmc-proxy bmc-proxy-deployment
  snapshot_resource deployment/nico-api api-deployment
  snapshot_resource network-attachment-definition.k8s.cni.cncf.io/vm-bmc-admin vm-bmc-admin-network
  snapshot_resource network-attachment-definition.k8s.cni.cncf.io/vm-fabric vm-fabric-network
  snapshot_resource configmap/nico-local-dhcp-relay dhcp-relay-config
  snapshot_resource deployment/nico-local-dhcp-relay dhcp-relay-deployment
  touch "$SNAPSHOT_DIR/.complete"
fi

# This component was added after the original attachment snapshot format.
# Capture it separately so reattaching an existing lab is still reversible.
if [ ! -f "$SNAPSHOT_DIR/socks-deployment.json" ] && [ ! -f "$SNAPSHOT_DIR/socks-deployment.absent" ]; then
  snapshot_resource deployment/nico-local-socks socks-deployment
fi

# Site Explorer refuses to process DHCP discoveries until all five development
# credential classes are populated. Preserve their exact pre-attachment state,
# along with the per-MAC DPU credentials that NICo uses to track authentication
# failures, then reconcile the fixed nico-local lab values. The subsequent
# exercise-nico-machine-flow task reconciles the per-MAC values for the hosts
# assigned to full lifecycle onboarding through Forge's API. The Vault token
# and credential values travel only over kubectl exec stdin and are never
# emitted by this script.
if [ ! -f "$VAULT_SNAPSHOT_DIR/.complete" ]; then
  rm -rf -- "$VAULT_SNAPSHOT_DIR"
  install -d -m 0700 "$VAULT_SNAPSHOT_DIR"
  umask 077
  snapshot_vault_path "machines/all_hosts/factory_default/bmc-metadata-items/$HOST_BMC_VENDOR" factory-host-bmc
  snapshot_vault_path "machines/all_dpus/factory_default/bmc-metadata-items/root" factory-dpu-bmc
  snapshot_vault_path "machines/bmc/site/root" site-bmc
  snapshot_vault_path "machines/all_hosts/site_default/uefi-metadata-items/auth" site-host-uefi
  snapshot_vault_path "machines/all_dpus/site_default/uefi-metadata-items/auth" site-dpu-uefi
  number=1
  while [ "$number" -le "$MACHINE_COUNT" ]; do
    mac_address=$(printf '02:00:00:%02x:00:01' "$number")
    snapshot_vault_path "machines/bmc/$mac_address/root" "dpu-bmc-$number-root"
    number=$((number + 1))
  done
  touch "$VAULT_SNAPSHOT_DIR/.complete"
fi

put_vault_username_password "machines/all_hosts/factory_default/bmc-metadata-items/$HOST_BMC_VENDOR" root "$HOST_FACTORY_BMC_PASSWORD"
put_vault_username_password "machines/all_dpus/factory_default/bmc-metadata-items/root" root "$DPU_FACTORY_BMC_PASSWORD"
put_vault_username_password "machines/bmc/site/root" root "$SITE_BMC_PASSWORD"
put_vault_username_password "machines/all_hosts/site_default/uefi-metadata-items/auth" admin "$HOST_UEFI_PASSWORD"
put_vault_username_password "machines/all_dpus/site_default/uefi-metadata-items/auth" admin "$DPU_UEFI_PASSWORD"

# These are top-level TOML keys. Insert them immediately before the first table
# in both compatibility copies rather than appending them inside a table. The
# VM admin segment and BMC underlay are test-only NICo VM topology. The VM
# host boot MAC must be learned on the same networks.admin object that Site
# Explorer assigns from Redfish; a second 192.168.49.0/24 underlay creates a
# segment-identity mismatch and blocks Machine creation. The complete ConfigMap
# was snapshotted above, so detach restores the user's original site.
kube get configmap nico-api-site-config-files -n nico-system -o json |
  jq --arg x86_pxe_boot_url "$X86_PXE_BOOT_URL" --arg arm_pxe_boot_url "$ARM_PXE_BOOT_URL" '
    def set_top_level($name; $value):
      if test("(?m)^" + $name + "[[:space:]]*=") then
        gsub("(?m)^" + $name + "[[:space:]]*=.*$"; $name + " = \"" + $value + "\"")
      else
        sub("(?m)^\\["; $name + " = \"" + $value + "\"\n\n[")
      end;
    def set_top_level_bool($name; $value):
      if test("(?m)^" + $name + "[[:space:]]*=") then
        gsub("(?m)^" + $name + "[[:space:]]*=.*$"; $name + " = " + ($value | tostring))
      else
        sub("(?m)^\\["; $name + " = " + ($value | tostring) + "\n\n[")
      end;
    def reconcile_admin_network:
      ("[networks.admin]\n" +
       "type = \"admin\"\n" +
       "prefix = \"192.168.49.0/24\"\n" +
       "gateway = \"192.168.49.1\"\n" +
       "mtu = 1500\n" +
       "reserve_first = 5\n") as $admin |
      (if test("(?m)^\\[networks\\.admin\\][[:space:]]*(#.*)?$") then
        sub("(?ms)^\\[networks\\.admin\\][^\\[]*"; $admin + "\n")
      else
        rtrimstr("\n") + "\n\n" + $admin
      end) |
      gsub("(?ms)^\\[networks\\.nico-local-admin-underlay\\][^\\[]*"; "");
    def ensure_bmc_underlay:
      if test("(?m)^prefix[[:space:]]*=[[:space:]]*\"192\\.168\\.50\\.0/24\"[[:space:]]*(#.*)?$") then .
      elif test("(?m)^\\[networks\\.nico-local-bmc-underlay\\][[:space:]]*(#.*)?$") then
        error("NICo site config already defines networks.nico-local-bmc-underlay with a different prefix")
      else
        rtrimstr("\n") +
        "\n\n[networks.nico-local-bmc-underlay]\n" +
        "type = \"underlay\"\n" +
        "prefix = \"192.168.50.0/24\"\n" +
        "gateway = \"192.168.50.1\"\n" +
        "mtu = 1500\n" +
        "reserve_first = 5\n"
      end;
    def set_site_explorer_port:
      if test("(?m)^\\[site_explorer\\][[:space:]]*(#.*)?$") then
        if test("(?ms)^\\[site_explorer\\][^\\[]*^override_target_port[[:space:]]*=") then
          gsub("(?m)^override_target_port[[:space:]]*=.*$"; "override_target_port = 8443")
        else
          sub("(?m)^(?<header>\\[site_explorer\\][^\\n]*)$"; .header + "\noverride_target_port = 8443")
        end
      else
        rtrimstr("\n") + "\n\n[site_explorer]\noverride_target_port = 8443\n"
      end;
    def disable_site_explorer_machine_creation:
      sub("(?ms)^(?<section>\\[site_explorer\\][^\\[]*)";
        (.section |
          if test("(?m)^create_machines[[:space:]]*=") then
            gsub("(?m)^create_machines[[:space:]]*=.*$"; "create_machines = false")
          else
            sub("(?m)^(?<header>\\[site_explorer\\][^\\n]*)$"; .header + "\ncreate_machines = false")
          end));
    .data |= with_entries(
      if (.key | endswith("site-config.toml")) then
        .value |= (
          set_top_level_bool("allow_insecure_discovery"; true) |
          set_top_level("x86_pxe_boot_url_override"; $x86_pxe_boot_url) |
          set_top_level("arm_pxe_boot_url_override"; $arm_pxe_boot_url) |
          set_top_level("initial_dpu_agent_upgrade_policy"; "off") |
          set_top_level_bool("tpm_required"; false) |
          reconcile_admin_network |
          ensure_bmc_underlay |
          set_site_explorer_port |
          disable_site_explorer_machine_creation
        )
      else . end
    )
  ' | kube apply -f - >/dev/null

# Server-side apply does not depend on the client-side last-applied annotation.
# That annotation can legitimately contain server metadata when a pre-existing
# definition was restored from the NICo snapshot, which makes a later
# client-side apply try to clear resourceVersion and fail validation.
kube apply --server-side --field-manager=dante-nico-vm -f "$example_dir/k8s/networks.yaml"
kube apply -f "$example_dir/k8s/bmc-time.yaml"
sed -e "s|DANTE_TENANT_SITE_PREFIX|$TENANT_SITE_PREFIX|g" "$example_dir/k8s/router.yaml" | kube apply -f -
sed -e "s|DANTE_SOCKS_IMAGE|$SOCKS_IMAGE|g" "$example_dir/k8s/socks.yaml" | kube apply -f -

dhcp_image=$(kube get deployment nico-dhcp -n nico-system -o jsonpath='{.spec.template.spec.containers[0].image}')
pxe_image=$(kube get deployment nico-pxe -n nico-system -o jsonpath='{.spec.template.spec.containers[?(@.name=="nico-pxe")].image}')
pxe_patch=$(jq -c --arg image "$PXE_ARTIFACT_IMAGE" --arg pxe_image "$pxe_image" \
  '.spec.template.spec.initContainers[0].image = $image |
   (.spec.template.spec.containers[] | select(.name == "nico-local-tftp") | .image) = $image |
   (.spec.template.spec.containers[] | select(.name == "nico-local-pxe-port-80") | .image) = $pxe_image' \
  "$example_dir/k8s/pxe-patch.json")
kube patch deployment nico-pxe -n nico-system --type strategic -p "$pxe_patch" >/dev/null

kube get configmap nico-pxe-env-config -n nico-system -o json |
  jq --arg url "$STATIC_PXE_URL" '.data.CARBIDE_STATIC_PXE_URL = $url | .data.CARBIDE_PXE_URL = $url' |
  kube apply -f - >/dev/null

sed -e "s|NICO_DHCP_IMAGE|$dhcp_image|" \
  -e "s|DANTE_MACHINE_COUNT_VALUE|$MACHINE_COUNT|" \
  -e "s|DANTE_FORCE_INJECT_VALUE|$FORCE_INJECT|" \
  "$example_dir/k8s/dhcp-relay.yaml" | kube apply -f -

update_attachment() {
  deployment=$1
  attachment=$2
  patch=$(jq -nc --arg attachment "$attachment" '{spec:{strategy:{type:"Recreate",rollingUpdate:null},template:{metadata:{annotations:{"k8s.v1.cni.cncf.io/networks":$attachment}}}}}')
  kube patch deployment "$deployment" -n nico-system --type merge -p "$patch" >/dev/null
}

admin_dhcp='[{"name":"vm-bmc-admin","interface":"bmcadmin","ips":["192.168.49.200/24","192.168.50.200/24"]}]'
admin_proxy='[{"name":"vm-bmc-admin","interface":"bmcadmin","ips":["192.168.49.210/24","192.168.50.210/24"]}]'
admin_pxe='[{"name":"vm-bmc-admin","interface":"bmcadmin","ips":["192.168.49.202/24"]}]'
api_networks='[{"name":"vm-fabric","interface":"fabric","ips":["10.120.0.176/24"]},{"name":"vm-bmc-admin","interface":"bmcadmin","ips":["192.168.49.176/24","192.168.50.176/24"]}]'

kube get configmap nico-dhcp-config -n nico-system -o json |
  jq '.data["kea_config.json"] |= (fromjson |
    .Dhcp4["interfaces-config"].interfaces = ["eth0", "bmcadmin"] |
    (.Dhcp4["hooks-libraries"][] | select(.parameters != null) | .parameters) |=
      (."nico-provisioning-server-ipv4" = "192.168.49.202" |
       ."carbide-provisioning-server-ipv4" = "192.168.49.202") |
    tojson)' |
  kube apply -f - >/dev/null
kube scale deployment/nico-bmc-proxy -n nico-system --replicas=1 >/dev/null
update_attachment nico-dhcp "$admin_dhcp"
update_attachment nico-bmc-proxy "$admin_proxy"
update_attachment nico-pxe "$admin_pxe"
update_attachment nico-api "$api_networks"
# The upstream nico-api deployment has no readiness probe, so Kubernetes can
# complete its rollout before the gRPC listener accepts connections. NICo REST
# sends mutating machine-flow requests to this port and correctly does not
# retry them. The deployment snapshot above lets detach restore the original
# probe configuration exactly.
nico_api_readiness_patch=$(jq -nc '
  {spec:{template:{spec:{containers:[{
    name:"nico-api",
    readinessProbe:{
      tcpSocket:{port:"grpc"},
      initialDelaySeconds:0,
      periodSeconds:2,
      timeoutSeconds:1,
      successThreshold:1,
      failureThreshold:30
    }
  }]}}}}
')
kube patch deployment nico-api -n nico-system --type strategic -p "$nico_api_readiness_patch" >/dev/null
kube rollout restart deployment/nico-pxe -n nico-system >/dev/null
kube rollout restart deployment/nico-api -n nico-system >/dev/null
kube rollout restart deployment/nico-local-dhcp-relay -n nico-system >/dev/null
# The router must restart alongside the other Multus-attached deployments:
# unexport-networks.sh deletes the nico-vm-fabric/nico-vm-admin bridges, and a
# pod that outlives that deletion keeps host-side veths with no bridge master
# after the export is recreated -- an applied-but-unchanged Deployment never
# recreates its pod. Confirmed live: a four-day-old router pod had both veths
# orphaned, so no DPU could reach the 10.120.0.1 VTEP (EVPN dead, zero BGP
# neighbors) and host PXE fetches never arrived at nico-pxe.
kube rollout restart deployment/nico-local-router -n nico-system >/dev/null

for deployment in nico-pxe nico-dhcp nico-bmc-proxy nico-api nico-local-dhcp-relay nico-local-router nico-local-socks; do
  kube rollout status deployment/"$deployment" -n nico-system --timeout=8m
done

router_pod=$(ready_pod nico-local-router)
kube get pod "$router_pod" -n nico-system -o jsonpath='{.metadata.annotations.k8s\.v1\.cni\.cncf\.io/network-status}' |
  jq -e '[.[] | select(.interface == "fabric" or .interface == "bmcadmin")] | length == 2' >/dev/null || {
  echo "nico-local-router is missing its fabric/bmcadmin Multus attachments" >&2
  exit 1
}

for deployment in nico-pxe nico-dhcp nico-bmc-proxy nico-api; do
  pod=$(ready_pod "$deployment")
  kube get pod "$pod" -n nico-system -o jsonpath='{.metadata.annotations.k8s\.v1\.cni\.cncf\.io/network-status}' | jq -e 'length >= 2' >/dev/null
done

relay_pod=$(ready_pod nico-local-dhcp-relay)
kube get pod "$relay_pod" -n nico-system -o jsonpath='{.metadata.annotations.k8s\.v1\.cni\.cncf\.io/network-status}' |
  jq -e '
    any(.[]; .interface == "bmcadmin" and
      any(.ips[]?; . == "192.168.49.1") and
      any(.ips[]?; . == "192.168.50.1"))
  ' >/dev/null

echo "NICo is attached to bmc-admin and fabric; the fake-DPU PXE artifacts are live"
