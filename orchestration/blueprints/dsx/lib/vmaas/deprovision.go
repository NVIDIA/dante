// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// DeprovisionRequest controls DeprovisionTenantWorkers.
type DeprovisionRequest struct {
	// InstanceTypes selects the cluster-node instances to delete (default:
	// every non-terminated instance of the two worker types).
	InstanceTypes []string
	OrgID         string
	CSCNamespace  string
	DHNamespace   string
	// TimeoutMinutes bounds the wait for TERMINATED, the tenant Node gone
	// and the host back in the allocator (default 60: NICo runs its
	// discovery cycle on the released host).
	TimeoutMinutes int
}

// DeprovisionTenantWorkers deletes tenant workers through compute-api
// (DELETE /v1/instances, the same call as for any bare-metal instance) and
// follows the teardown: the bare-metal instance controller's best-effort
// `kubeadm reset` and Node removal, the instance TERMINATED, the
// BareMetalInstance gone, and the host available again in the allocator's
// nodes table once NICo has rediscovered it. Nothing is done by hand.
func DeprovisionTenantWorkers(client nico.Client, req DeprovisionRequest) error {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	def(&req.OrgID, "ncx")
	def(&req.CSCNamespace, LaunchLayerCSCNamespace)
	def(&req.DHNamespace, LaunchLayerDHNamespace)
	if len(req.InstanceTypes) == 0 {
		req.InstanceTypes = []string{DefaultWorkerInstanceType, DefaultGPUWorkerInstanceType}
	}
	if req.TimeoutMinutes <= 0 {
		req.TimeoutMinutes = 60
	}
	if err := client.RunScript(deprovisionScript, map[string]string{
		"DANTE_INSTANCE_TYPES":  strings.Join(req.InstanceTypes, " "),
		"DANTE_ORG_ID":          req.OrgID,
		"DANTE_CSC_NAMESPACE":   req.CSCNamespace,
		"DANTE_DH_NAMESPACE":    req.DHNamespace,
		"DANTE_TIMEOUT_MINUTES": strconv.Itoa(req.TimeoutMinutes),
	}); err != nil {
		return fmt.Errorf("vmaas.DeprovisionTenantWorkers: %w", err)
	}
	return nil
}

const deprovisionScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
csc="${DANTE_CSC_NAMESPACE}"
compute_api="http://$(microk8s kubectl -n "$csc" get svc compute-api -o jsonpath='{.spec.clusterIP}'):8080"
tenant_kubeconfig=` + tenantKubeconfigExpr + `
tk() { kubectl --kubeconfig "$tenant_kubeconfig" "$@"; }
list_ids() { # <status filter: active|terminating|all>
  curl -s -m 20 "$compute_api/v1/instances?org_id=${DANTE_ORG_ID}" | python3 -c '
import json, sys
types = set(sys.argv[1].split())
mode = sys.argv[2]
for i in json.load(sys.stdin).get("instances") or []:
    if i.get("instance_type") not in types:
        continue
    st = i.get("status")
    if mode == "all" or (mode == "active" and st not in ("TERMINATED", "TERMINATING")) or (mode == "terminating" and st == "TERMINATING"):
        print(i["instance_id"])
' "${DANTE_INSTANCE_TYPES}" "$1"
}
# remove_ghost_nodes deletes tenant Node objects named after instances that
# no longer have a BareMetalInstance. The controller deletes the Node during
# TERMINATING, but the host keeps running until NICo reimages it and its
# kubelet re-registers the Node (seen live); once the BareMetalInstance is
# gone nothing in LaunchLayer removes that ghost (Kubernetes only garbage-
# collects Nodes through a cloud provider), so it would sit NotReady forever
# and count as a node in every later check.
remove_ghost_nodes() {
  for id in $(list_ids all); do
    microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get baremetalinstances.launchlayer.nvidia.com "$id" >/dev/null 2>&1 && continue
    if tk get node "$id" >/dev/null 2>&1; then
      echo "removing ghost tenant Node $id (instance TERMINATED, BareMetalInstance gone, kubelet re-registered it after the controller's cleanup)"
      tk delete node "$id" --wait=false >/dev/null 2>&1 || true
    fi
  done
}
ids="$(list_ids active)"
# Instances already TERMINATING (a delete issued earlier) are not deleted
# again -- compute-api rejects a second DELETE -- but they are waited on.
terminating="$(list_ids terminating)"
if [ -z "$ids" ] && [ -z "$terminating" ]; then
  echo "no non-terminated instance of type(s) ${DANTE_INSTANCE_TYPES} owned by ${DANTE_ORG_ID}; nothing to deprovision"
  remove_ghost_nodes
  exit 0
fi
# shard-allocation places bare-metal from inventory's live machine list on
# every hold; a machine is placeable again once NICo reports it Ready.
inventory_api="http://$(microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get svc inventory -o jsonpath='{.spec.clusterIP}'):8080"
available_hosts() {
  curl -s -m 20 "$inventory_api/v1/machines?format=ndjson" | python3 -c 'import json, sys; print(sum(1 for l in sys.stdin if l.strip() and json.loads(l).get("status") == "Ready"))' 2>/dev/null || echo 0
}
avail_before="$(available_hosts)"
if [ -n "$ids" ]; then
  body="$(printf '%s\n' $ids | python3 -c 'import json,sys; print(json.dumps({"instance_ids": sys.stdin.read().split()}))')"
  echo "DELETE $compute_api/v1/instances: $body"
  resp="$(curl -s -m 30 -w '\n%{http_code}' -X DELETE -H 'Content-Type: application/json' --data-binary "$body" "$compute_api/v1/instances")"
  code="${resp##*$'\n'}"
  case "$code" in 2*) echo "delete accepted (HTTP $code)" ;; *) echo "POSTCONDITION FAILED: DELETE -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
fi
[ -z "$terminating" ] || echo "also waiting on instance(s) already terminating: $(echo $terminating)"
ids="$(echo $ids $terminating)"

deadline=$(( $(date +%s) + DANTE_TIMEOUT_MINUTES * 60 ))
last=""
while :; do
  now=""
  all_done=1
  for id in $ids; do
    st="$(curl -s -m 20 "$compute_api/v1/instances/$id" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("status",""))' 2>/dev/null || true)"
    bmi="$(microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get baremetalinstances.launchlayer.nvidia.com "$id" -o jsonpath='{.status.phase}' 2>/dev/null || echo gone)"
    node="$(tk get node "$id" -o name 2>/dev/null || echo gone)"
    if [ "$st" = "TERMINATED" ] && [ "${bmi:-gone}" = "gone" ] && [ "$node" != "gone" ]; then
      echo "removing ghost tenant Node $id (instance TERMINATED, BareMetalInstance gone, kubelet re-registered it after the controller's cleanup)"
      tk delete node "$id" --wait=false >/dev/null 2>&1 || true
      node=gone
    fi
    now="$now [$id status=${st:-?} bmi=${bmi:-gone} node=${node##*/}]"
    [ "$st" = "TERMINATED" ] && [ "${bmi:-gone}" = "gone" ] && [ "$node" = "gone" ] || all_done=0
  done
  if [ "$now" != "$last" ]; then echo "$(date -u +%H:%M:%S)$now"; last="$now"; fi
  if [ "$all_done" = 1 ]; then break; fi
  if [ "$(date +%s)" -ge "$deadline" ]; then echo "POSTCONDITION FAILED: teardown not complete after ${DANTE_TIMEOUT_MINUTES} minutes:$now" >&2; exit 1; fi
  sleep 30
done
echo "instances terminated, BareMetalInstances and tenant Nodes gone; waiting for the hosts to be available again"
# Inventory reports the host Ready again once NICo finished its discovery
# cycle on it, and that is what the allocator reads. The released hosts must
# come back on top of whatever was Ready before.
want=$(( ${avail_before:-0} + $(printf '%s\n' $ids | grep -c .) ))
while :; do
  avail="$(available_hosts)"
  echo "$(date -u +%H:%M:%S) available bare-metal hosts in the allocator: ${avail:-0} (need >= $want: ${avail_before:-0} before + released)"
  [ "${avail:-0}" -ge "$want" ] && break
  if [ "$(date +%s)" -ge "$deadline" ]; then echo "POSTCONDITION FAILED: hosts not back to available after ${DANTE_TIMEOUT_MINUTES} minutes" >&2; exit 1; fi
  sleep 60
done
# The kubelet on a released host keeps re-registering the Node until NICo
# wipes the host, which happens after TERMINATED; sweep once more now that
# the hosts are back in the allocator (i.e. reimaged).
remove_ghost_nodes
echo "deprovisioned: $ids"
`
