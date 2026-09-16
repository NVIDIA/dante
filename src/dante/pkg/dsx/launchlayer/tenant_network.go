// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// Lab-wide tenant-network conventions shared by values/baremetal-instance-
// controller.yaml (the controller's Multus attachment + return route),
// values/vpc-shard.yaml (site-prefix) and the nico-local router/PXE wiring
// below. The .202/.254 addresses are the nico-local lab's fixed PXE VIP and
// router address (pkg/dsx/nico_vm/assets/nico-local/k8s); .203 is the next
// free one and is reserved here for the LaunchLayer controller.
const (
	// LLControllerBMCAdminIP is the baremetal-instance-controller's address
	// on the vm-bmc-admin segment.
	LLControllerBMCAdminIP = "192.168.49.203"
	// NICoLocalRouterBMCAdminIP is the nico-local router's bmcadmin address,
	// the next hop from the admin segment into tenant VRFs.
	NICoLocalRouterBMCAdminIP = "192.168.49.254"
	// TenantSitePrefix is the site prefix vpc-shard carves tenant subnets
	// from (values/vpc-shard.yaml serviceConfig...site-prefix); shared with
	// the nico-local router's egress rules through pkg/dsx/nico.
	TenantSitePrefix = nico.TenantSitePrefix
)

// ConfigureNICoLocalTenantNetwork wires the nico-local lab network so the
// baremetal-instance-controller and tenant instances can reach each other
// (port of docs/examples/dsx/launchlayer-spark/apply-network.sh):
//
//  1. The nico-local router advertises the controller's bmcadmin address
//     into the services VRF (BGP, so DPU VRFs learn a route back to it) and
//     routes it out bmcadmin in the VRF's table -- ConfigMap for durability
//     across router restarts, plus the same change applied live so no
//     restart is needed now.
//  2. nico-pxe gets a return route to the tenant site prefix via the router
//     (tenants fetch cloud-init/phone-home through it).
//
// The controller's own side (Multus attachment + route) is Helm values in
// baremetal-instance-controller.yaml. Idempotent: every step is a
// replace/if-absent edit, and nico-pxe is only rolled when its spec changed.
// Ends by asserting the router really advertises the prefix.
func ConfigureNICoLocalTenantNetwork(client nico.Client) error {
	return client.RunScript(configureNICoLocalTenantNetworkScript(), nil)
}

func configureNICoLocalTenantNetworkScript() string {
	r := strings.NewReplacer(
		"__LL_CONTROLLER_IP__", LLControllerBMCAdminIP,
		"__ROUTER_IP__", NICoLocalRouterBMCAdminIP,
		"__TENANT_PREFIX__", TenantSitePrefix,
	)
	return r.Replace(configureNICoLocalTenantNetworkScriptTemplate)
}

const configureNICoLocalTenantNetworkScriptTemplate = `
set -euo pipefail
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"

LL_IP=__LL_CONTROLLER_IP__
ROUTER_IP=__ROUTER_IP__
TENANT_PREFIX=__TENANT_PREFIX__
PXE_ROUTE="ip route replace $TENANT_PREFIX via $ROUTER_IP dev bmcadmin mtu 1450"

echo "router: advertising $LL_IP/32 in the services VRF"
microk8s kubectl -n nico-system get configmap nico-local-router -o json > /tmp/nico-local-router.json
python3 - /tmp/nico-local-router.json "$LL_IP" <<'PYEOF'
import json, sys
path, ll_ip = sys.argv[1], sys.argv[2]
cm = json.load(open(path))
frr, start = cm["data"]["frr.conf"], cm["data"]["start.sh"]
anchor_frr = "  network 192.168.49.202/32\n"
anchor_start = "ip route replace table 10050100 192.168.49.202/32 dev bmcadmin\n"
if anchor_frr not in frr or anchor_start not in start:
    sys.exit("nico-local-router ConfigMap does not have the expected PXE VIP anchors; refusing to guess")
changed = False
if f"network {ll_ip}/32" not in frr:
    frr = frr.replace(anchor_frr, anchor_frr + f"  network {ll_ip}/32\n", 1); changed = True
if f"{ll_ip}/32 dev bmcadmin" not in start:
    start = start.replace(anchor_start, anchor_start + f"ip route replace table 10050100 {ll_ip}/32 dev bmcadmin\n", 1); changed = True
if changed:
    json.dump({"data": {"frr.conf": frr, "start.sh": start}}, open(path + ".patch", "w"))
    print("router ConfigMap needs the advertisement")
else:
    print("router ConfigMap already advertises the controller")
PYEOF
if [ -f /tmp/nico-local-router.json.patch ]; then
  microk8s kubectl -n nico-system patch configmap nico-local-router --type=merge --patch-file /tmp/nico-local-router.json.patch
  rm -f /tmp/nico-local-router.json.patch
fi
rm -f /tmp/nico-local-router.json
microk8s kubectl -n nico-system exec deployment/nico-local-router -- ip route replace table 10050100 "$LL_IP/32" dev bmcadmin
microk8s kubectl -n nico-system exec deployment/nico-local-router -- vtysh \
  -c 'configure terminal' -c 'router bgp 4266030000 vrf services' -c 'address-family ipv4 unicast' -c "network $LL_IP/32"

echo "nico-pxe: return route to $TENANT_PREFIX via the router"
microk8s kubectl -n nico-system get deployment nico-pxe -o json > /tmp/nico-pxe.json
python3 - /tmp/nico-pxe.json "$PXE_ROUTE" <<'PYEOF'
import json, sys
path, route = sys.argv[1], sys.argv[2]
dep = json.load(open(path))
inits = dep["spec"]["template"]["spec"].get("initContainers", [])
idx = [i for i, c in enumerate(inits) if c["name"] == "nico-local-tenant-routes"]
if len(idx) != 1:
    sys.exit("nico-pxe has no single nico-local-tenant-routes init container; refusing to guess")
cmd = inits[idx[0]]["command"]
if route.split(" via ")[0] in cmd[2]:
    print("nico-pxe already routes the tenant prefix")
    sys.exit(0)
patch = [{"op": "replace", "path": f"/spec/template/spec/initContainers/{idx[0]}/command/2", "value": cmd[2] + "; " + route}]
json.dump(patch, open(path + ".patch", "w"))
print("nico-pxe needs the tenant route")
PYEOF
if [ -f /tmp/nico-pxe.json.patch ]; then
  microk8s kubectl -n nico-system patch deployment nico-pxe --type=json --patch-file /tmp/nico-pxe.json.patch
  rm -f /tmp/nico-pxe.json.patch
  microk8s kubectl -n nico-system rollout status deployment/nico-pxe --timeout=180s
fi
rm -f /tmp/nico-pxe.json

echo "verifying postconditions"
if ! microk8s kubectl -n nico-system exec deployment/nico-local-router -- vtysh -c "show bgp vrf services ipv4 unicast" | grep -qF "$LL_IP/32"; then
  echo "POSTCONDITION FAILED: router does not advertise $LL_IP/32 in the services VRF" >&2
  exit 1
fi
if ! microk8s kubectl -n nico-system get deployment nico-pxe -o json | grep -qF "$TENANT_PREFIX via $ROUTER_IP"; then
  echo "POSTCONDITION FAILED: nico-pxe has no return route to $TENANT_PREFIX" >&2
  exit 1
fi
echo "nico-local tenant network configured: router advertises $LL_IP/32, nico-pxe routes $TENANT_PREFIX via $ROUTER_IP"
`
