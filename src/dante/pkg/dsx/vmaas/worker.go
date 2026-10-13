// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// WorkerRequest controls ProvisionTenantWorker.
type WorkerRequest struct {
	// InstanceTypes are the LaunchLayer instance types with
	// `compute-form: baremetal-node` to provision one worker of each, in
	// order (default spark-arm-node then spark-arm-gpu-node: the KubeVirt
	// control components pin to the nodeType=cpu worker, VM capacity comes
	// from the nodeType=gpu one).
	InstanceTypes []string
	// InstanceType, when set, provisions that single type instead.
	InstanceType string
	// HostOSProfile optionally overrides the instance type's host OS profile
	// in the request (compute-api host_os_profile).
	HostOSProfile string
	// OrgID, UserID and Username form the request owner. The org must be a
	// tenant with quota (tenant-mgmt).
	OrgID    string
	UserID   string
	Username string
	// VPCID is the BARE_METAL VPC to place the worker in. When empty, the
	// VPC named VPCName in OrgID is used, created through the vpc service if
	// it does not exist.
	VPCID   string
	VPCName string
	// SSHPublicKeyPath on the admin host; when empty an ed25519 keypair is
	// generated under ~/.dante/vmaas and reused on later runs.
	SSHPublicKeyPath string
	// CSCNamespace and DHNamespace locate compute-api/vpc and the
	// BareMetalInstance objects. Defaults launchlayer-csc / launchlayer-dh.
	CSCNamespace string
	DHNamespace  string
	// MaxAllocated is the quota granted to the owner tenant for InstanceType
	// when it has none yet (tenant-mgmt max_instance_grant). Default 2.
	MaxAllocated int
	// TimeoutMinutes bounds the wait for RUNNING + node Ready (default 75:
	// NICo provisioning with verified reboots takes ~30-40 minutes on the
	// lab, then the join).
	TimeoutMinutes int
}

func (r WorkerRequest) withDefaults() WorkerRequest {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	if strings.TrimSpace(r.InstanceType) != "" {
		r.InstanceTypes = []string{r.InstanceType}
	}
	if len(r.InstanceTypes) == 0 {
		r.InstanceTypes = []string{DefaultWorkerInstanceType, DefaultGPUWorkerInstanceType}
	}
	def(&r.OrgID, "ncx")
	def(&r.UserID, "dante")
	def(&r.Username, "dante")
	def(&r.VPCName, DefaultWorkerVPCName)
	def(&r.CSCNamespace, LaunchLayerCSCNamespace)
	def(&r.DHNamespace, LaunchLayerDHNamespace)
	if r.TimeoutMinutes <= 0 {
		r.TimeoutMinutes = 75
	}
	if r.MaxAllocated <= 0 {
		r.MaxAllocated = 2
	}
	return r
}

// WorkerResult reports one worker that joined.
type WorkerResult struct {
	InstanceType string
	InstanceID   string
	VPCID        string
	NodeName     string
	RequestID    string
}

// ProvisionTenantWorker requests one cluster-node instance through
// compute-api and follows it until LaunchLayer reports it RUNNING and the
// tenant cluster reports the node Ready. The whole chain is LaunchLayer's
// own: compute-api -> shard-allocation (`compute-form: baremetal-node`) ->
// compute-provisioning (BareMetalInstance with is_cluster_node and the
// cluster_node_profile) -> NICo provisioning of the host -> bare-metal
// instance controller SSH_CONNECTING -> JOINING (`kubeadm join` through the
// mirrored tenant kubeconfig) -> RUNNING. Nothing is done to the host by
// hand.
//
// Idempotent: an existing non-terminated instance of the same type owned
// by the org is adopted instead of requesting another. Requires
// install-vmaas-tenant-sdn (the node cannot turn Ready without a CNI and
// the controller's Joining phase waits for Ready).
func ProvisionTenantWorker(client nico.Client, req WorkerRequest) ([]WorkerResult, error) {
	req = req.withDefaults()
	envFor := func(instanceType string) map[string]string {
		return map[string]string{
			"DANTE_INSTANCE_TYPE":   instanceType,
			"DANTE_HOST_OS_PROFILE": req.HostOSProfile,
			"DANTE_ORG_ID":          req.OrgID,
			"DANTE_USER_ID":         req.UserID,
			"DANTE_USERNAME":        req.Username,
			"DANTE_VPC_ID":          req.VPCID,
			"DANTE_VPC_NAME":        req.VPCName,
			"DANTE_SSH_PUBLIC_KEY":  req.SSHPublicKeyPath,
			"DANTE_CSC_NAMESPACE":   req.CSCNamespace,
			"DANTE_DH_NAMESPACE":    req.DHNamespace,
			"DANTE_TIMEOUT_MINUTES": strconv.Itoa(req.TimeoutMinutes),
			"DANTE_MAX_ALLOCATED":   strconv.Itoa(req.MaxAllocated),
		}
	}
	// Phase 1: submit every request (the hosts then install in parallel).
	type submitted struct{ instanceType, instanceID, requestID string }
	var pending []submitted
	for _, instanceType := range req.InstanceTypes {
		fmt.Printf("submitting tenant worker request for instance type %s\n", instanceType)
		output, err := client.RunScriptCapture(submitWorkerScript, envFor(instanceType))
		if output != "" {
			fmt.Println(strings.TrimRight(output, "\n"))
		}
		if err != nil {
			return nil, fmt.Errorf("vmaas.ProvisionTenantWorker: %s: %w", instanceType, err)
		}
		pending = append(pending, submitted{
			instanceType: instanceType,
			instanceID:   markerValue(output, "DANTE_SUBMITTED_INSTANCE"),
			requestID:    markerValue(output, "DANTE_SUBMITTED_REQUEST"),
		})
	}
	// Phase 2: follow each to RUNNING + node Ready.
	var results []WorkerResult
	for _, p := range pending {
		env := envFor(p.instanceType)
		env["DANTE_INSTANCE_ID"] = p.instanceID
		env["DANTE_REQUEST_ID"] = p.requestID
		fmt.Printf("waiting for the %s worker (instance %s, request %s)\n", p.instanceType, orNone(p.instanceID), orNone(p.requestID))
		if err := client.RunScript(waitWorkerScript, env); err != nil {
			return results, fmt.Errorf("vmaas.ProvisionTenantWorker: %s: %w", p.instanceType, err)
		}
		output, err := client.RunScriptCapture(workerStatusScript, env)
		if err != nil {
			return results, fmt.Errorf("vmaas.ProvisionTenantWorker: %s: report: %w", p.instanceType, err)
		}
		if dante_exec.DefaultExecMode == "dry-run" {
			// Submission, wait and report are recorded, but no live instance
			// or node identity exists until those commands execute.
			results = append(results, WorkerResult{InstanceType: p.instanceType})
			continue
		}
		result := WorkerResult{
			InstanceType: p.instanceType,
			InstanceID:   markerValue(output, "DANTE_WORKER_INSTANCE_ID"),
			VPCID:        markerValue(output, "DANTE_WORKER_VPC_ID"),
			NodeName:     markerValue(output, "DANTE_WORKER_NODE"),
			RequestID:    markerValue(output, "DANTE_WORKER_REQUEST_ID"),
		}
		if result.InstanceID == "" || result.NodeName == "" {
			return results, fmt.Errorf("vmaas.ProvisionTenantWorker: no RUNNING %s instance with a Ready node after the wait:\n%s", p.instanceType, output)
		}
		results = append(results, result)
	}
	return results, nil
}

func orNone(s string) string {
	if s == "" {
		return "<none>"
	}
	return s
}

// workerCommon resolves the CSC service addresses and the tenant kubeconfig
// and defines the compute-api helpers shared by the two worker scripts.
const workerCommon = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
csc="${DANTE_CSC_NAMESPACE}"
svc_ip() { microk8s kubectl -n "$csc" get svc "$1" -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true; }
compute_api="http://$(svc_ip compute-api):8080"
vpc_api="http://$(svc_ip vpc):8080"
tenant_api="http://$(svc_ip tenant-mgmt):8080"
case "$compute_api$vpc_api$tenant_api" in *"http://:"*) echo "PRECONDITION FAILED: compute-api, vpc or tenant-mgmt Service missing in $csc (deploy-launch-layer-csc)" >&2; exit 1 ;; esac
tenant_kubeconfig=` + tenantKubeconfigExpr + `
[ -s "$tenant_kubeconfig" ] || { echo "PRECONDITION FAILED: tenant kubeconfig $tenant_kubeconfig missing (install-vmaas-tenant-sdn extracts it)" >&2; exit 1; }
tk() { kubectl --kubeconfig "$tenant_kubeconfig" "$@"; }
# instances_of_type prints "<instance_id> <status> <request_id>" for every
# non-terminated instance of the requested type owned by the org.
instances_of_type() {
  curl -s -m 20 "$compute_api/v1/instances?org_id=${DANTE_ORG_ID}" | python3 -c '
import json, sys
for i in json.load(sys.stdin).get("instances") or []:
    if i.get("instance_type") == sys.argv[1] and i.get("status") not in ("TERMINATED", "TERMINATING"):
        print(i["instance_id"], i.get("status", ""), i.get("request_id", ""), i.get("vpc_id", ""))
' "${DANTE_INSTANCE_TYPE}"
}
`

// submitWorkerScript ensures the tenant quota, the VPC and the SSH key,
// then submits one request (or adopts an existing instance) and reports
// the instance/request ids as markers. Requests for several instance
// types are submitted back to back so the hosts install in parallel.
const submitWorkerScript = workerCommon + `
existing="$(instances_of_type | head -1)"
if [ -n "$existing" ]; then
  set -- $existing
  echo "adopting existing ${DANTE_INSTANCE_TYPE} instance $1 (status $2, request ${3:-<none>})"
  instance_id="$1"; request_id="$3"
else
  # compute-api rejects a request whose instance type has no quota in the
  # owner tenant ("tenant has no quota for requested instance type", seen
  # live). tenant-mgmt's PUT replaces max_instance_grant wholesale, so the
  # existing grants are read and re-sent with the new one appended.
  grant_update="$(curl -s -m 20 "$tenant_api/v1/tenants" | python3 -c '
import json, sys
org, itype, want = sys.argv[1], sys.argv[2], int(sys.argv[3])
tenants = [t for t in (json.load(sys.stdin).get("data") or []) if t.get("org_id") == org]
if not tenants:
    print("MISSING"); sys.exit(0)
grants = tenants[0].get("max_instance_grant") or []
if any(itype in (g.get("instance_types") or []) for g in grants):
    print("OK"); sys.exit(0)
grants.append({"instance_types": [itype], "max_allocated": want})
print(json.dumps({"max_instance_grant": grants}))
' "${DANTE_ORG_ID}" "${DANTE_INSTANCE_TYPE}" "${DANTE_MAX_ALLOCATED}")"
  case "$grant_update" in
    MISSING) echo "PRECONDITION FAILED: tenant ${DANTE_ORG_ID} does not exist in tenant-mgmt ($tenant_api/v1/tenants); run create-launch-layer-tenant first" >&2; exit 1 ;;
    OK) echo "tenant ${DANTE_ORG_ID} already grants ${DANTE_INSTANCE_TYPE}" ;;
    *)
      echo "tenant ${DANTE_ORG_ID}: granting ${DANTE_INSTANCE_TYPE} (max ${DANTE_MAX_ALLOCATED}): PUT $tenant_api/v1/tenants/${DANTE_ORG_ID} $grant_update"
      resp="$(curl -s -m 30 -w '\n%{http_code}' -X PUT -H 'Content-Type: application/json' --data-binary "$grant_update" "$tenant_api/v1/tenants/${DANTE_ORG_ID}")"
      code="${resp##*$'\n'}"
      case "$code" in 2*) ;; *) echo "POSTCONDITION FAILED: PUT $tenant_api/v1/tenants/${DANTE_ORG_ID} -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
      ;;
  esac

  vpc_id="${DANTE_VPC_ID}"
  if [ -z "$vpc_id" ]; then
    vpc_id="$(curl -s -m 20 "$vpc_api/v1/vpcs?org_id=${DANTE_ORG_ID}&vpc_type=BARE_METAL" | python3 -c '
import json, sys
for v in json.load(sys.stdin).get("vpcs") or []:
    if v.get("name") == sys.argv[1] and v.get("status") != "DELETED":
        print(v["id"]); break
' "${DANTE_VPC_NAME}")"
    if [ -z "$vpc_id" ]; then
      body="$(python3 -c '
import json, sys
# vpc v1.1.34 models.Owner has org_id and user_id only (no username, unlike
# the compute-api owner; unknown fields are a 400).
print(json.dumps({"vpc_name": sys.argv[1], "vpc_type": "BARE_METAL", "description": "dante VMaaS tenant workers",
  "owner": {"org_id": sys.argv[2], "user_id": sys.argv[3]}}))
' "${DANTE_VPC_NAME}" "${DANTE_ORG_ID}" "${DANTE_USER_ID}")"
      echo "creating BARE_METAL VPC ${DANTE_VPC_NAME}: $body"
      resp="$(curl -s -m 30 -w '\n%{http_code}' -X POST -H 'Content-Type: application/json' --data-binary "$body" "$vpc_api/v1/vpcs")"
      code="${resp##*$'\n'}"
      case "$code" in 2*) ;; *) echo "POSTCONDITION FAILED: POST $vpc_api/v1/vpcs -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
      vpc_id="$(printf '%s' "${resp%$'\n'*}" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"
    fi
  fi
  for attempt in $(seq 1 60); do
    status="$(curl -s -m 20 "$vpc_api/v1/vpcs/$vpc_id" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("status",""))' 2>/dev/null || true)"
    [ "$status" = "READY" ] && break
    [ "$attempt" -ne 60 ] || { echo "PRECONDITION FAILED: VPC $vpc_id status ${status:-<none>}, not READY" >&2; exit 1; }
    sleep 5
  done
  echo "VPC $vpc_id READY"

  key_path="${DANTE_SSH_PUBLIC_KEY}"
  if [ -z "$key_path" ]; then
    key_path="${HOME}/.dante/vmaas/tenant-worker-ssh.pub"
    if [ ! -f "$key_path" ]; then
      mkdir -p "$(dirname "$key_path")"
      ssh-keygen -q -t ed25519 -N '' -C dante-vmaas-tenant-worker -f "${key_path%.pub}"
      echo "generated tenant SSH keypair ${key_path%.pub}"
    fi
  fi
  [ -f "$key_path" ] || { echo "PRECONDITION FAILED: SSH public key $key_path not found" >&2; exit 1; }

  # shard-allocation rejects a request outright when no host is free at that
  # moment ("reject capacity", request FAILED within seconds, seen live) --
  # it does not queue. It lists bare-metal candidates live from inventory on
  # every hold (status Ready is placeable; InUse only with a permanent
  # reservation; anything else is unschedulable). A host released by a
  # delete is Ready again only after NICo's cleanup and rediscovery, so wait
  # for one first.
  inventory_api="http://$(microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get svc inventory -o jsonpath='{.spec.clusterIP}'):8080"
  deadline=$(( $(date +%s) + DANTE_TIMEOUT_MINUTES * 60 ))
  while :; do
    avail="$(curl -s -m 20 "$inventory_api/v1/machines?format=ndjson" | python3 -c 'import json, sys; print(sum(1 for l in sys.stdin if l.strip() and json.loads(l).get("status") == "Ready"))' 2>/dev/null || echo 0)"
    [ "${avail:-0}" -ge 1 ] && { echo "inventory has ${avail} Ready bare-metal host(s) for the allocator"; break; }
    if [ "$(date +%s)" -ge "$deadline" ]; then echo "PRECONDITION FAILED: no Ready bare-metal host in inventory after ${DANTE_TIMEOUT_MINUTES} minutes" >&2; exit 1; fi
    echo "$(date -u +%H:%M:%S) no Ready bare-metal host in inventory yet (released hosts come back after NICo rediscovery); waiting"
    sleep 60
  done

  body="$(python3 -c '
import json, sys
req = {"instance_type": sys.argv[1], "num_instances": 1, "vpc_id": sys.argv[2],
       "ssh_public_key": open(sys.argv[3]).read().strip(), "fulfillment_strategy": "BEST_EFFORT",
       "owner": {"org_id": sys.argv[4], "user_id": sys.argv[5], "username": sys.argv[6]},
       "security_groups": {"primary_network_interface": [], "gpu_network_interface": []}}
if sys.argv[7]:
    req["host_os_profile"] = sys.argv[7]
print(json.dumps(req))
' "${DANTE_INSTANCE_TYPE}" "$vpc_id" "$key_path" "${DANTE_ORG_ID}" "${DANTE_USER_ID}" "${DANTE_USERNAME}" "${DANTE_HOST_OS_PROFILE}")"
  echo "POST $compute_api/v1/requests: $(printf '%s' "$body" | python3 -c 'import json,sys; d=json.load(sys.stdin); d["ssh_public_key"]=d["ssh_public_key"][:24]+"..."; print(json.dumps(d))')"
  resp="$(curl -s -m 30 -w '\n%{http_code}' -X POST -H 'Content-Type: application/json' --data-binary "$body" "$compute_api/v1/requests")"
  code="${resp##*$'\n'}"
  case "$code" in 2*) ;; *) echo "POSTCONDITION FAILED: POST $compute_api/v1/requests -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
  request_id="$(printf '%s' "${resp%$'\n'*}" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("request_id") or d.get("id") or "")')"
  echo "request ${request_id:-<unknown>} accepted (HTTP $code)"
  instance_id=""
fi

echo "DANTE_SUBMITTED_INSTANCE=${instance_id}"
echo "DANTE_SUBMITTED_REQUEST=${request_id:-}"

`

// waitWorkerScript follows one submitted request to RUNNING + node Ready.
const waitWorkerScript = workerCommon + `
instance_id="${DANTE_INSTANCE_ID}"
request_id="${DANTE_REQUEST_ID}"
deadline=$(( $(date +%s) + DANTE_TIMEOUT_MINUTES * 60 ))
last=""
while :; do
  req_status=""
  if [ -n "${request_id:-}" ]; then
    req_status="$(curl -s -m 20 "$compute_api/v1/requests?org_id=${DANTE_ORG_ID}" | python3 -c '
import json, sys
for r in json.load(sys.stdin).get("requests") or []:
    if r.get("request_id") == sys.argv[1]:
        print(r.get("status", "")); break
' "$request_id" 2>/dev/null || true)"
  fi
  if [ -z "$instance_id" ]; then
    line="$(instances_of_type | { if [ -n "${request_id:-}" ]; then awk -v r="$request_id" '$3==r'; else cat; fi; } | head -1)"
    [ -z "$line" ] || { set -- $line; instance_id="$1"; }
  fi
  inst_status=""; bmi=""; node=""
  if [ -n "$instance_id" ]; then
    inst_status="$(curl -s -m 20 "$compute_api/v1/instances/$instance_id" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("status",""))' 2>/dev/null || true)"
    bmi="$(microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get baremetalinstances.launchlayer.nvidia.com "$instance_id" \
      -o jsonpath='{.status.phase}{" "}{.status.statusMessage}{" "}{range .status.conditions[?(@.status=="True")]}{.type}{","}{end}' 2>/dev/null || true)"
    node="$(tk get node "$instance_id" -o jsonpath='{range .status.conditions[?(@.type=="Ready")]}{.status}{end}' 2>/dev/null || true)"
  fi
  now="request=${req_status:-?} instance=${instance_id:-<none>} status=${inst_status:-?} bmi=[${bmi:-<none>}] node-ready=${node:-<absent>}"
  if [ "$now" != "$last" ]; then echo "$(date -u +%H:%M:%S) $now"; last="$now"; fi
  if [ "$inst_status" = "RUNNING" ] && [ "$node" = "True" ]; then
    echo "worker $instance_id RUNNING and Ready in the tenant cluster"
    tk get node "$instance_id" -o wide
    break
  fi
  case "$req_status:$inst_status:${bmi%% *}" in
    FAILED:*|*:FAILED:*|*:ERROR:*|*:TERMINATED:*|*:*:FAILED|*:*:Failed)
      echo "POSTCONDITION FAILED: worker provisioning failed ($now)" >&2
      [ -z "$instance_id" ] || microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get baremetalinstances.launchlayer.nvidia.com "$instance_id" -o yaml 2>/dev/null | sed -n '/^status:/,$p' >&2 || true
      exit 1 ;;
  esac
  if [ "$(date +%s)" -ge "$deadline" ]; then
    echo "POSTCONDITION FAILED: worker not RUNNING+Ready after ${DANTE_TIMEOUT_MINUTES} minutes ($now)" >&2
    [ -z "$instance_id" ] || microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get baremetalinstances.launchlayer.nvidia.com "$instance_id" -o yaml 2>/dev/null | sed -n '/^status:/,$p' >&2 || true
    tk get nodes -o wide >&2 2>/dev/null || true
    exit 1
  fi
  sleep 30
done

`

// workerStatusScript reports the RUNNING worker with a Ready node as
// markers for the Go side.
const workerStatusScript = workerCommon + `
instances_of_type | while read -r id status request vpc; do
  [ "$status" = "RUNNING" ] || continue
  if [ "$(tk get node "$id" -o jsonpath='{range .status.conditions[?(@.type=="Ready")]}{.status}{end}' 2>/dev/null)" = "True" ]; then
    echo "DANTE_WORKER_INSTANCE_ID=$id"
    echo "DANTE_WORKER_REQUEST_ID=$request"
    echo "DANTE_WORKER_VPC_ID=$vpc"
    echo "DANTE_WORKER_NODE=$id"
    break
  fi
done
`
