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

const (
	// DefaultVMImageName is the golden root image the lab-vm profile clones
	// (settings vm_profiles."lab-vm:1.0.0".root_disk_source_pvc).
	DefaultVMImageName = "ubuntu-24"
	// DefaultVMImageSource is the upstream Ubuntu 24.04 arm64 cloud image;
	// CDI imports it over the tenant workers' egress.
	DefaultVMImageSource = "https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-arm64.img"
	// DefaultVMImageCapacity must cover the image's virtual size (3.5 GiB for
	// noble) and stay small: the lab workers have ~30 GiB disks and CDI also
	// needs a scratch volume of the same size during the import.
	DefaultVMImageCapacity = "6Gi"
	// DefaultVMInstanceType is the vm compute-form instance type
	// (shard-allocation values) whose vm-profile is lab-vm:1.0.0.
	DefaultVMInstanceType = "vm-lab"
	// DefaultVMVPCName is the VIRTUALIZED VPC the lab's VMs join. VMs cannot
	// use the workers' BARE_METAL VPC: vpc-shard builds the tenant namespace
	// and ClusterUserDefinedNetwork only for vpc_type VIRTUALIZED.
	DefaultVMVPCName = "dante-vmaas-vms"
	// VMImageGoldenNamespace is the tenant-cluster namespace vm-image-controller
	// renders golden DataVolumes into (vmaas-services.yaml golden_namespace).
	VMImageGoldenNamespace = "default"
)

// VMImageRequest controls CreateVMImage.
type VMImageRequest struct {
	Name, Source, Capacity, StorageClass, VolumeMode string
	DHNamespace                                      string
	TimeoutMinutes                                   int
	RequireSourceIdentity                            bool
}

func (r VMImageRequest) withDefaults() VMImageRequest {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	def(&r.Name, DefaultVMImageName)
	def(&r.Source, DefaultVMImageSource)
	def(&r.Capacity, DefaultVMImageCapacity)
	def(&r.StorageClass, "longhorn")
	def(&r.VolumeMode, "Block")
	def(&r.DHNamespace, LaunchLayerDHNamespace)
	if r.TimeoutMinutes <= 0 {
		r.TimeoutMinutes = 30
	}
	return r
}

// VMImageResult reports the golden image.
type VMImageResult struct {
	Name, Status, Source, Capacity string
	Created                        bool
}

// CreateVMImage asks the vm-images service (LaunchLayer DH) to import a
// golden root image and waits until it is ready: the VmImage CR lands in the
// DH namespace and vm-image-controller renders a CDI DataVolume in the
// tenant's golden namespace, which is what the lab-vm profile clones from.
// Idempotent: an existing ready image of the same name is adopted; a failed
// one is reported with its last error. "Ready" is verified against the tenant
// cluster: the VmImage status is never re-evaluated by its controller, so
// after the workers are reprovisioned (deprovision-vmaas-tenant-workers) the
// image still reads Ready while its Longhorn volume has no replica left on
// any current node. Such an image is deleted and imported again (unless VMs
// still reference it); otherwise every clone from it hangs on
// FailedAttachVolume.
func CreateVMImage(client nico.Client, req VMImageRequest) (VMImageResult, error) {
	req = req.withDefaults()
	if req.RequireSourceIdentity {
		if err := verifyGoldenImageSource(client, req, true); err != nil {
			return VMImageResult{}, err
		}
	}
	env := map[string]string{
		"DANTE_GOLDEN_NAMESPACE": VMImageGoldenNamespace,
		"DANTE_DH_NAMESPACE":     req.DHNamespace,
		"DANTE_IMAGE_NAME":       req.Name,
		"DANTE_IMAGE_SOURCE":     req.Source,
		"DANTE_IMAGE_CAP":        req.Capacity,
		"DANTE_IMAGE_SC":         req.StorageClass,
		"DANTE_IMAGE_MODE":       req.VolumeMode,
		"DANTE_TIMEOUT_MINUTES":  strconv.Itoa(req.TimeoutMinutes),
	}
	output, err := client.RunScriptCapture(vmImageScript, env)
	if err != nil {
		return VMImageResult{}, fmt.Errorf("vmaas.CreateVMImage: %w", err)
	}
	if req.RequireSourceIdentity {
		if err := verifyGoldenImageSource(client, req, false); err != nil {
			return VMImageResult{}, err
		}
	}
	return VMImageResult{
		Name: req.Name, Source: req.Source, Capacity: req.Capacity,
		Status:  markerValue(output, "DANTE_IMAGE_STATUS"),
		Created: markerValue(output, "DANTE_IMAGE_CREATED") == "true",
	}, nil
}

const vmImageScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
api="http://$(microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get svc vm-images -o jsonpath='{.spec.clusterIP}' 2>/dev/null):8080"
case "$api" in "http://:8080") echo "PRECONDITION FAILED: vm-images Service missing in ${DANTE_DH_NAMESPACE} (enable-vmaas-dh-services)" >&2; exit 1 ;; esac
# status_of prints "<status> <last error>"; a 404 (vm-images answers a
# problem+json with a numeric status) is reported as "absent".
status_of() {
  resp="$(curl -s -m 20 -w '\n%{http_code}' "$api/v1/vm-images/${DANTE_IMAGE_NAME}")"
  code="${resp##*$'\n'}"
  case "$code" in
    404) echo absent; return 0 ;;
    2*) printf '%s' "${resp%$'\n'*}" | python3 -c 'import json,sys
d=json.load(sys.stdin)
print(d.get("status") or "unknown", (d.get("last_error") or "").replace("\n"," ")[:200])' ;;
    *) echo "unreachable HTTP ${code}" ;;
  esac
}
tenant_kubeconfig=` + tenantKubeconfigExpr + `
[ -s "$tenant_kubeconfig" ] || { echo "PRECONDITION FAILED: tenant kubeconfig $tenant_kubeconfig missing (install-vmaas-tenant-sdn extracts it)" >&2; exit 1; }
tk() { kubectl --kubeconfig "$tenant_kubeconfig" "$@"; }
# image_backing_state prints "ok ..." when the golden PVC's Longhorn volume
# still has a non-failed replica on a Longhorn node that exists, else
# "lost ...": the data went away with the workers that held the replicas.
image_backing_state() {
  vol="$(tk -n "${DANTE_GOLDEN_NAMESPACE}" get pvc "${DANTE_IMAGE_NAME}" -o jsonpath='{.spec.volumeName}' 2>/dev/null || true)"
  [ -n "$vol" ] || { echo "lost (no PVC ${DANTE_GOLDEN_NAMESPACE}/${DANTE_IMAGE_NAME} in the tenant cluster)"; return 0; }
  nodes="$(tk -n longhorn-system get nodes.longhorn.io -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}' 2>/dev/null || true)"
  replicas="$(tk -n longhorn-system get replicas.longhorn.io -o jsonpath='{range .items[?(@.spec.volumeName=="'"$vol"'")]}{.spec.nodeID} {.spec.failedAt}{"\n"}{end}' 2>/dev/null || true)"
  live=0; seen=""
  while read -r node failed; do
    [ -n "$node" ] || continue
    seen="$seen $node${failed:+(failed)}"
    [ -z "$failed" ] || continue
    printf '%s\n' "$nodes" | grep -qxF "$node" && live=$((live + 1))
  done <<REPLICAS
$replicas
REPLICAS
  if [ "$live" -ge 1 ]; then echo "ok ($live live replica(s) of $vol)"; else echo "lost (volume $vol has no replica on a current Longhorn node; replicas:${seen:- none})"; fi
}
set -- $(status_of); status="$1"; shift; last_error="$*"
created=false
if [ "$status" = ready ]; then
  backing="$(image_backing_state)"
  case "$backing" in
    ok*) ;;
    *)
      refs="$(microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get vmimages "${DANTE_IMAGE_NAME}" -o jsonpath='{.status.referenceCount}' 2>/dev/null || true)"
      [ "${refs:-0}" = 0 ] || { echo "PRECONDITION FAILED: vm image ${DANTE_IMAGE_NAME} reports ready but its data is gone ($backing) and ${refs} VM(s) still reference it; terminate them (DELETE compute-api /v1/instances) before retrying" >&2; exit 1; }
      echo "vm image ${DANTE_IMAGE_NAME} reports ready but its data is gone: $backing; deleting it and importing again"
      resp="$(curl -s -m 30 -w '\n%{http_code}' -X DELETE "$api/v1/vm-images/${DANTE_IMAGE_NAME}")"
      code="${resp##*$'\n'}"
      case "$code" in 2*|404) ;; *) echo "POSTCONDITION FAILED: DELETE $api/v1/vm-images/${DANTE_IMAGE_NAME} -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
      for attempt in $(seq 1 60); do
        set -- $(status_of); status="$1"
        [ "$status" = absent ] && ! tk -n "${DANTE_GOLDEN_NAMESPACE}" get pvc "${DANTE_IMAGE_NAME}" >/dev/null 2>&1 && break
        [ "$attempt" -ne 60 ] || { echo "POSTCONDITION FAILED: vm image ${DANTE_IMAGE_NAME} still ${status} 5 minutes after DELETE (tenant PVC ${DANTE_GOLDEN_NAMESPACE}/${DANTE_IMAGE_NAME} not released)" >&2; exit 1; }
        sleep 5
      done
      echo "vm image ${DANTE_IMAGE_NAME} deleted"
      ;;
  esac
fi
case "$status" in
  ready) echo "vm image ${DANTE_IMAGE_NAME} already ready: $backing" ;;
  failed) echo "PRECONDITION FAILED: vm image ${DANTE_IMAGE_NAME} exists and failed: ${last_error}; delete it (DELETE $api/v1/vm-images/${DANTE_IMAGE_NAME}) before retrying" >&2; exit 1 ;;
  absent|unknown)
    body="$(python3 -c 'import json,sys; print(json.dumps({"name": sys.argv[1], "source": sys.argv[2], "capacity": sys.argv[3], "storage_class": sys.argv[4], "volume_mode": sys.argv[5]}))' "${DANTE_IMAGE_NAME}" "${DANTE_IMAGE_SOURCE}" "${DANTE_IMAGE_CAP}" "${DANTE_IMAGE_SC}" "${DANTE_IMAGE_MODE}")"
    echo "POST $api/v1/vm-images: $body"
    resp="$(curl -s -m 30 -w '\n%{http_code}' -X POST -H 'Content-Type: application/json' --data-binary "$body" "$api/v1/vm-images")"
    code="${resp##*$'\n'}"
    case "$code" in 2*) created=true ;; *) echo "POSTCONDITION FAILED: POST $api/v1/vm-images -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
    ;;
  *) echo "vm image ${DANTE_IMAGE_NAME} is ${status}; waiting" ;;
esac
deadline=$(( $(date +%s) + DANTE_TIMEOUT_MINUTES * 60 )); last=""
while :; do
  set -- $(status_of); status="$1"; shift; last_error="$*"
  [ "$status" != "$last" ] && { echo "$(date -u +%H:%M:%S) vm image ${DANTE_IMAGE_NAME}: $status ${last_error}"; last="$status"; }
  case "$status" in
    ready) break ;;
    failed) echo "POSTCONDITION FAILED: vm image ${DANTE_IMAGE_NAME} failed: ${last_error}" >&2; microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get vmimages "${DANTE_IMAGE_NAME}" -o yaml 2>/dev/null | sed -n '/^status:/,$p' | head -40 >&2; exit 1 ;;
  esac
  [ "$(date +%s)" -lt "$deadline" ] || { echo "POSTCONDITION FAILED: vm image ${DANTE_IMAGE_NAME} not ready after ${DANTE_TIMEOUT_MINUTES} minutes (status $status)" >&2; exit 1; }
  sleep 15
done
echo "DANTE_IMAGE_STATUS=${status}"
echo "DANTE_IMAGE_CREATED=${created}"
`

// VMRequest controls ProvisionVM.
type VMRequest struct {
	InstanceType            string
	VMNodeType              string
	OrgID, UserID, Username string
	VPCName, VPCID          string
	SSHPublicKeyPath        string
	VMProfile               string
	MaxAllocated            int
	TimeoutMinutes          int
	CSCNamespace            string
	DHNamespace             string
}

func (r VMRequest) withDefaults() VMRequest {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	def(&r.InstanceType, DefaultVMInstanceType)
	def(&r.OrgID, "ncx")
	def(&r.UserID, "dante")
	def(&r.Username, "dante")
	def(&r.VPCName, DefaultVMVPCName)
	def(&r.CSCNamespace, LaunchLayerCSCNamespace)
	def(&r.DHNamespace, LaunchLayerDHNamespace)
	if r.TimeoutMinutes <= 0 {
		r.TimeoutMinutes = 30
	}
	if r.MaxAllocated <= 0 {
		r.MaxAllocated = 2
	}
	return r
}

// VMResult reports the running VM.
type VMResult struct {
	InstanceType, InstanceID, RequestID, VPCID string
	VMName, Node, IP                           string
}

// ProvisionVM requests one VM instance through compute-api (the same request
// shape as the bare-metal cluster-node flow; the instance type carries the
// vm-profile) and follows it to RUNNING with the KubeVirt VirtualMachine
// running in the tenant cluster. Tenant quota for the instance type and the
// tenant VPC are ensured first, like ProvisionTenantWorker. Not part of any
// default workflow: a VM request consumes worker capacity and the golden
// image must exist (CreateVMImage).
func ProvisionVM(client nico.Client, req VMRequest) (VMResult, error) {
	req = req.withDefaults()
	nodeType, err := vmNodeType(req.VMNodeType)
	if err != nil {
		return VMResult{}, fmt.Errorf("vmaas.ProvisionVM: %w", err)
	}
	env := map[string]string{
		"DANTE_CSC_NAMESPACE":    req.CSCNamespace,
		"DANTE_DH_NAMESPACE":     req.DHNamespace,
		"DANTE_GOLDEN_NAMESPACE": VMImageGoldenNamespace,
		"DANTE_INSTANCE_TYPE":    req.InstanceType,
		"DANTE_VM_NODE_TYPE":     nodeType,
		"DANTE_ORG_ID":           req.OrgID,
		"DANTE_USER_ID":          req.UserID,
		"DANTE_USERNAME":         req.Username,
		"DANTE_VPC_NAME":         req.VPCName,
		"DANTE_VPC_ID":           req.VPCID,
		"DANTE_SSH_PUBLIC_KEY":   req.SSHPublicKeyPath,
		"DANTE_VM_PROFILE":       req.VMProfile,
		"DANTE_MAX_ALLOCATED":    strconv.Itoa(req.MaxAllocated),
		"DANTE_TIMEOUT_MINUTES":  strconv.Itoa(req.TimeoutMinutes),
	}
	if err := client.RunScript(provisionVMScript, env); err != nil {
		return VMResult{}, fmt.Errorf("vmaas.ProvisionVM: %w", err)
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return VMResult{InstanceType: req.InstanceType}, nil
	}
	output, err := client.RunScriptCapture(vmReportScript, env)
	if err != nil {
		return VMResult{}, fmt.Errorf("vmaas.ProvisionVM: report: %w", err)
	}
	result := VMResult{
		InstanceType: req.InstanceType,
		InstanceID:   markerValue(output, "DANTE_VM_INSTANCE_ID"),
		RequestID:    markerValue(output, "DANTE_VM_REQUEST_ID"),
		VPCID:        markerValue(output, "DANTE_VM_VPC_ID"),
		VMName:       markerValue(output, "DANTE_VM_NAME"),
		Node:         markerValue(output, "DANTE_VM_NODE"),
		IP:           markerValue(output, "DANTE_VM_IP"),
	}
	if result.InstanceID == "" {
		return result, fmt.Errorf("vmaas.ProvisionVM: no RUNNING %s instance after the wait:\n%s", req.InstanceType, output)
	}
	return result, nil
}

// provisionVMScript: quota, VPC, SSH key, request (or adoption), then follow
// the request to RUNNING and the VirtualMachineInstance to Running.
const provisionVMScript = workerCommon + vmPlacementScript + `
started=$(date +%s)
# clone_blocker prints the newest FailedAttachVolume event raised in the
# golden namespace since this run started: CDI clones the VM's root disk from
# the golden PVC through a source pod there, and that attach never succeeds
# when the golden image lost its Longhorn replicas (workers reprovisioned).
clone_blocker() {
  tk -n "${DANTE_GOLDEN_NAMESPACE}" get events --field-selector reason=FailedAttachVolume -o json 2>/dev/null | python3 -c '
import datetime, json, sys
since = datetime.datetime.fromtimestamp(int(sys.argv[1]), datetime.timezone.utc)
newest = None
for e in json.load(sys.stdin).get("items") or []:
    ts = e.get("lastTimestamp") or e.get("eventTime") or ""
    try:
        t = datetime.datetime.fromisoformat(ts.replace("Z", "+00:00"))
    except ValueError:
        continue
    if t >= since and (newest is None or t > newest[0]):
        newest = (t, (e.get("message") or "").replace("\n", " ")[:300])
if newest:
    print(newest[1])
' "$started" 2>/dev/null || true
}
# Adopt a live instance of the type, but never one whose request already
# FAILED (compute-api keeps such an instance in CREATED and refuses to delete
# it until provisioning starts; deleting its VirtualInstance CR terminates it).
existing=""
for candidate in "$(instances_of_type | head -1)"; do
  [ -n "$candidate" ] || continue
  set -- $candidate
  req_state="$(curl -s -m 20 "$compute_api/v1/requests/${3:-none}" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("status",""))' 2>/dev/null || true)"
  if [ "$2" = "CREATED" ] && [ "$req_state" = "FAILED" ]; then
    echo "ignoring orphaned ${DANTE_INSTANCE_TYPE} instance $1 (CREATED, request $3 FAILED); delete its VirtualInstance CR in ${DANTE_DH_NAMESPACE} to terminate it"
  else
    existing="$candidate"
  fi
done
if [ -n "$existing" ]; then
  set -- $existing
  echo "adopting existing ${DANTE_INSTANCE_TYPE} instance $1 (status $2, request ${3:-<none>})"
  instance_id="$1"; request_id="$3"
else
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
    MISSING) echo "PRECONDITION FAILED: tenant ${DANTE_ORG_ID} does not exist in tenant-mgmt; run create-launch-layer-tenant first" >&2; exit 1 ;;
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
    vpc_id="$(curl -s -m 20 "$vpc_api/v1/vpcs?org_id=${DANTE_ORG_ID}&vpc_type=VIRTUALIZED" | python3 -c '
import json, sys
for v in json.load(sys.stdin).get("vpcs") or []:
    if v.get("name") == sys.argv[1] and v.get("status") != "DELETED":
        print(v["id"]); break
' "${DANTE_VPC_NAME}")"
    if [ -z "$vpc_id" ]; then
      body="$(python3 -c '
import json, sys
print(json.dumps({"vpc_name": sys.argv[1], "vpc_type": "VIRTUALIZED", "description": "dante VMaaS virtual machines",
  "owner": {"org_id": sys.argv[2], "user_id": sys.argv[3]}}))
' "${DANTE_VPC_NAME}" "${DANTE_ORG_ID}" "${DANTE_USER_ID}")"
      echo "creating VIRTUALIZED VPC ${DANTE_VPC_NAME}: $body"
      resp="$(curl -s -m 30 -w '\n%{http_code}' -X POST -H 'Content-Type: application/json' --data-binary "$body" "$vpc_api/v1/vpcs")"
      code="${resp##*$'\n'}"
      case "$code" in 2*) ;; *) echo "POSTCONDITION FAILED: POST $vpc_api/v1/vpcs -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
      vpc_id="$(printf '%s' "${resp%$'\n'*}" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"
    fi
  fi
  # vpc-shard materializes a VIRTUALIZED VPC as a NICo backing VPC plus the
  # tenant namespace (named after the VPC id) and its ClusterUserDefinedNetwork.
  for attempt in $(seq 1 60); do
    status="$(curl -s -m 20 "$vpc_api/v1/vpcs/$vpc_id" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("status",""))' 2>/dev/null || true)"
    [ "$status" = "READY" ] && tk get namespace "$vpc_id" >/dev/null 2>&1 && break
    [ "$attempt" -ne 60 ] || { echo "PRECONDITION FAILED: VPC $vpc_id status ${status:-<none>} / tenant namespace $vpc_id missing after 5 minutes (vpc-shard udn must be enabled)" >&2; exit 1; }
    sleep 5
  done
  echo "VIRTUALIZED VPC $vpc_id READY with tenant namespace $vpc_id: $(tk get clusteruserdefinednetworks -o name 2>/dev/null | grep -F "$vpc_id" | head -1)"
  key_path="${DANTE_SSH_PUBLIC_KEY:-${HOME}/.dante/vmaas/tenant-worker-ssh.pub}"
  [ -f "$key_path" ] || { echo "PRECONDITION FAILED: SSH public key $key_path not found (provision-vmaas-tenant-worker generates it)" >&2; exit 1; }
  # shard-allocation lists VM candidates live on every hold: tenant Nodes
  # with the nodeType label that are Ready, not cordoned, carry no NoExecute
  # taint and are labelled kubevirt.io/schedulable=true. Apply the same rule.
  live="$(vm_candidates)" || { echo "PRECONDITION FAILED: cannot query live VM candidates" >&2; exit 1; }
  avail="${live%% *}"
  [ "${avail:-0}" -ge 1 ] || { echo "PRECONDITION FAILED: no tenant ${DANTE_VM_NODE_TYPE} node is a live VM candidate (Ready, uncordoned, no NoExecute taint, kubevirt.io/schedulable=true)" >&2; exit 1; }
  echo "live VM candidates: ${avail} ${DANTE_VM_NODE_TYPE} node(s) (${live#* })"
  body="$(python3 -c '
import json, sys
req = {"instance_type": sys.argv[1], "num_instances": 1, "vpc_id": sys.argv[2],
       "ssh_public_key": open(sys.argv[3]).read().strip(), "fulfillment_strategy": "BEST_EFFORT",
       "owner": {"org_id": sys.argv[4], "user_id": sys.argv[5], "username": sys.argv[6]},
       "security_groups": {"primary_network_interface": [], "gpu_network_interface": []}}
if sys.argv[7]:
    req["vm_profile"] = sys.argv[7]
print(json.dumps(req))
' "${DANTE_INSTANCE_TYPE}" "$vpc_id" "$key_path" "${DANTE_ORG_ID}" "${DANTE_USER_ID}" "${DANTE_USERNAME}" "${DANTE_VM_PROFILE}")"
  echo "POST $compute_api/v1/requests: $(printf '%s' "$body" | python3 -c 'import json,sys; d=json.load(sys.stdin); d["ssh_public_key"]=d["ssh_public_key"][:24]+"..."; print(json.dumps(d))')"
  resp="$(curl -s -m 30 -w '\n%{http_code}' -X POST -H 'Content-Type: application/json' --data-binary "$body" "$compute_api/v1/requests")"
  code="${resp##*$'\n'}"
  case "$code" in 2*) ;; *) echo "POSTCONDITION FAILED: POST $compute_api/v1/requests -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
  request_id="$(printf '%s' "${resp%$'\n'*}" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("request_id") or d.get("id") or "")')"
  echo "request ${request_id:-<unknown>} accepted (HTTP $code)"
  instance_id=""
fi
deadline=$(( $(date +%s) + DANTE_TIMEOUT_MINUTES * 60 )); last=""
while :; do
  if [ -z "$instance_id" ]; then
    set -- $(instances_of_type | head -1); instance_id="${1:-}"
  fi
  req_status="$(curl -s -m 20 "$compute_api/v1/requests?org_id=${DANTE_ORG_ID}" | python3 -c '
import json, sys
for r in json.load(sys.stdin).get("requests") or []:
    if r.get("request_id") == sys.argv[1]:
        print(r.get("status", "")); break
' "${request_id:-}" 2>/dev/null || true)"
  inst_status=""; [ -n "$instance_id" ] && inst_status="$(curl -s -m 20 "$compute_api/v1/instances/$instance_id?org_id=${DANTE_ORG_ID}" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("status",""))' 2>/dev/null || true)"
  vi_phase="$(microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get virtualinstances "${instance_id:-none}" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  vmi="$(tk get vmi -A -l "launchlayer.nvidia.com/instance-id=${instance_id:-none}" -o jsonpath='{range .items[*]}{.metadata.namespace}/{.metadata.name} {.status.phase} {.status.nodeName}{end}' 2>/dev/null || true)"
  [ -n "$vmi" ] || vmi="$(tk get vmi -A -o jsonpath='{range .items[*]}{.metadata.namespace}/{.metadata.name} {.status.phase} {.status.nodeName}{"\n"}{end}' 2>/dev/null | grep -F "${instance_id:-@@}" | head -1 || true)"
  now="request=${req_status:-?} instance=${instance_id:-<none>} status=${inst_status:-?} virtualinstance=${vi_phase:-<none>} vmi=[${vmi:-<none>}]"
  [ "$now" != "$last" ] && { echo "$(date -u +%H:%M:%S) $now"; last="$now"; }
  case "$inst_status" in RUNNING) case "$vmi" in *" Running "*)
    vm_require_placement "${vmi##* }" || exit 1
    echo "VM instance $instance_id RUNNING with its VirtualMachineInstance Running on nodeType=${DANTE_VM_NODE_TYPE}"; break
    ;; esac ;; esac
  case "$req_status$inst_status" in *FAILED*|*ERROR*) echo "POSTCONDITION FAILED: VM provisioning failed ($now)" >&2; [ -n "$instance_id" ] && microk8s kubectl -n "${DANTE_DH_NAMESPACE}" get virtualinstances "$instance_id" -o yaml 2>/dev/null | sed -n '/^status:/,$p' | head -40 >&2; exit 1 ;; esac
  blocker="$(clone_blocker)"
  [ -z "$blocker" ] || { echo "POSTCONDITION FAILED: the VM's root disk clone cannot attach the golden image ($blocker); the golden image has no usable data left: terminate the instance (DELETE $compute_api/v1/instances {\"instance_ids\":[\"${instance_id:-?}\"]}), rerun create-vmaas-vm-image (it re-imports a lost image) and retry" >&2; exit 1; }
  [ "$(date +%s)" -lt "$deadline" ] || { echo "POSTCONDITION FAILED: VM not RUNNING after ${DANTE_TIMEOUT_MINUTES} minutes ($now)" >&2; exit 1; }
  sleep 20
done
`

// vmReportScript prints the RUNNING VM instance of the type as markers.
const vmReportScript = workerCommon + `
set -- $(instances_of_type | head -1)
id="${1:-}"; request="${3:-}"; vpc="${4:-}"
[ -n "$id" ] || exit 0
vmi="$(tk get vmi -A -o jsonpath='{range .items[*]}{.metadata.namespace}/{.metadata.name} {.status.nodeName} {.status.interfaces[0].ipAddress}{"\n"}{end}' 2>/dev/null | grep -F "$id" | head -1 || true)"
set -- ${vmi:-- - -}
echo "DANTE_VM_INSTANCE_ID=$id"
echo "DANTE_VM_REQUEST_ID=$request"
echo "DANTE_VM_VPC_ID=$vpc"
echo "DANTE_VM_NAME=${1:-}"
echo "DANTE_VM_NODE=${2:-}"
echo "DANTE_VM_IP=${3:-}"
`
