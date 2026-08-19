// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

// buildDestroyClusterStateScript is deliberately self-contained: it does not
// invoke the upstream broad cleaner because that cleaner removes cert-manager.
// Every deletion below is constrained to an explicit NICo-owned name or group.
func buildDestroyClusterStateScript() string {
	return `
command -v kubectl >/dev/null 2>&1 || { echo 'kubectl is required for NICo cluster-state cleanup' >&2; exit 1; }
command -v jq >/dev/null 2>&1 || { echo 'jq is required for NICo cluster-state cleanup' >&2; exit 1; }
command -v helm >/dev/null 2>&1 || { echo 'helm is required for NICo cluster-state cleanup' >&2; exit 1; }
kubectl cluster-info >/dev/null 2>&1 || { echo 'Kubernetes is unavailable; cleanup cannot be verified' >&2; exit 1; }

_TIMEOUT="${DANTE_NICO_CLEAN_TIMEOUT:-600}"
case "${_TIMEOUT}" in
  ''|*[!0-9]*) echo 'cleanup timeout must be a positive integer' >&2; exit 1 ;;
esac
[ "${_TIMEOUT}" -gt 0 ] || { echo 'cleanup timeout must be positive' >&2; exit 1; }

# An interrupted prior cleanup pod contains a stale PV snapshot and must not be
# allowed to keep deleting while this run inventories the cluster.
if ! kubectl delete pod -n kube-system -l nico-lpp-sweep=true \
  --ignore-not-found --grace-period=0 --wait --timeout="${_TIMEOUT}s" >/dev/null 2>&1; then
  echo 'could not terminate stale NICo local-path sweep pods' >&2
  exit 1
fi
if ! _STALE_SWEEP_PODS="$(kubectl get pod -n kube-system -l nico-lpp-sweep=true -o name 2>/dev/null)"; then
  echo 'could not verify stale NICo local-path sweep pod absence' >&2
  exit 1
fi
if [ -n "${_STALE_SWEEP_PODS}" ]; then
  echo 'stale NICo local-path sweep pods are still running; refusing concurrent cleanup' >&2
  exit 1
fi

readonly _STACK_NS='nico-system forge-system vault external-secrets postgres metallb-system dpf-operator-system nico-rest nico-mat temporal flow monitoring otel tempo loki'
readonly _STACK_NS_RE='^(nico-system|forge-system|vault|external-secrets|postgres|metallb-system|dpf-operator-system|nico-rest|nico-mat|temporal|flow|monitoring|otel|tempo|loki)$'
readonly _DELETE_NS="${_STACK_NS}"

_is_target_crd() {
  case "$1" in
    *.external-secrets.io|*.generators.external-secrets.io|*.metallb.io|*.acid.zalan.do|*.monitoring.coreos.com|sites.forge.nvidia.io|*.dpu.nvidia.com|applications.argoproj.io|appprojects.argoproj.io|applicationsets.argoproj.io|*.kamaji.clastix.io|*.nfd.k8s-sigs.io|*.maintenance.nvidia.com) return 0 ;;
    *) return 1 ;;
  esac
}

_is_target_rbac_name() {
  case "$1" in
    eso-postgres-ns-role|eso-postgres-ns-rolebinding|flow-vault-tokens-writer|vault-pki-config-reader|vault-server-binding|postgres-operator|postgres-pod|local-path-provisioner-role|local-path-provisioner-bind|cert-manager-policy:dpf-approval-policy|external-secrets-cert-controller|external-secrets-controller|external-secrets-edit|external-secrets-servicebindings|external-secrets-view|metallb:controller|metallb:speaker) return 0 ;;
    *) return 1 ;;
  esac
}

_is_target_release() {
  case "$1:$2" in
    nico-machine-a-tron:nico-mat|nico-rest-site-agent:nico-rest|flow:flow|nico-rest:nico-rest|temporal:temporal|nico:nico-system|obs:monitoring|otel-agent:otel|otel-collector-gateway:otel|tempo:tempo|loki:loki|dpf-operator:dpf-operator-system|nico-prereqs:nico-system|argo-cd:dpf-operator-system|kamaji:dpf-operator-system|maintenance-operator:dpf-operator-system|node-feature-discovery:dpf-operator-system|external-secrets:external-secrets|vault:vault|postgres-operator:postgres|metallb:metallb-system) return 0 ;;
    *) return 1 ;;
  esac
}

_delete_all_kind() {
  _kind="$1"
  shift
  if kubectl get "${_kind}" "$@" -o name >/dev/null 2>&1; then
    kubectl delete "${_kind}" --all "$@" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  fi
}

_dpf_object_rows() {
  _kind="$1"
  if ! _dpf_namespaced_apis="$(kubectl api-resources --namespaced=true -o name)"; then
    echo 'could not discover namespaced APIs during DPF cleanup' >&2
    return 1
  fi
  if ! _dpf_cluster_apis="$(kubectl api-resources --namespaced=false -o name)"; then
    echo 'could not discover cluster-scoped APIs during DPF cleanup' >&2
    return 1
  fi
  if printf '%s\n' "${_dpf_namespaced_apis}" | \
       awk -v kind="${_kind}" '$0 == kind || index($0, kind ".") == 1 { found=1 } END { exit !found }'; then
    if ! _dpf_json="$(kubectl get "${_kind}" -n dpf-operator-system -o json)"; then
      echo "could not inventory ${_kind} in dpf-operator-system" >&2
      return 1
    fi
    printf '%s' "${_dpf_json}" | \
      jq -r '.items[] | [(.metadata.namespace // "dpf-operator-system"),.metadata.name] | @tsv'
  elif printf '%s\n' "${_dpf_cluster_apis}" | \
       awk -v kind="${_kind}" '$0 == kind || index($0, kind ".") == 1 { found=1 } END { exit !found }'; then
    if ! _dpf_json="$(kubectl get "${_kind}" -o json)"; then
      echo "could not inventory cluster-scoped ${_kind}" >&2
      return 1
    fi
    printf '%s' "${_dpf_json}" | jq -r '.items[] | select(
      .metadata.name == "default" or
      (.metadata.annotations["meta.helm.sh/release-namespace"] // "") == "dpf-operator-system" or
      (.metadata.labels["app.kubernetes.io/part-of"] // "") == "dpf-operator"
    ) | ["__cluster__",.metadata.name] | @tsv'
  fi
}

_delete_dpf_objects() {
  _kind="$1"
  if ! _dpf_rows="$(_dpf_object_rows "${_kind}")"; then
    return 1
  fi
  while IFS="$(printf '\t')" read -r _object_ns _object_name; do
    [ -n "${_object_name}" ] || continue
    if [ "${_object_ns}" = '__cluster__' ]; then
      kubectl delete "${_kind}/${_object_name}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
    else
      kubectl delete "${_kind}/${_object_name}" -n "${_object_ns}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
    fi
  done <<EOF_DANTE_DPF_DELETE
${_dpf_rows}
EOF_DANTE_DPF_DELETE
}

_uninstall_release() {
  _release="$1"
  _namespace="$2"
  if helm status "${_release}" -n "${_namespace}" >/dev/null 2>&1; then
    echo "Uninstalling Helm release ${_namespace}/${_release}"
    helm uninstall "${_release}" -n "${_namespace}" --wait --timeout "${_TIMEOUT}s" >/dev/null 2>&1 || \
      echo "WARNING: Helm uninstall did not finish for ${_namespace}/${_release}; exact cleanup and verification will continue" >&2
  fi
}

# Capture positive preservation evidence before any mutation. UID checks prove
# cert-manager was preserved rather than deleted and recreated.
_CM_NS_UID="$(kubectl get namespace cert-manager -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
_CM_RELEASE=false
if helm status cert-manager -n cert-manager >/dev/null 2>&1; then _CM_RELEASE=true; fi
_CM_DEPLOY_ROWS="$(kubectl get deployment -n cert-manager -l app.kubernetes.io/instance=cert-manager -o json 2>/dev/null | jq -r '.items[] | [.metadata.name,.metadata.uid] | @tsv' | sort)"
_CM_CRD_ROWS="$(kubectl get crd -o json | jq -r '.items[] | select(
  .metadata.name == "certificates.cert-manager.io" or
  .metadata.name == "certificaterequests.cert-manager.io" or
  .metadata.name == "clusterissuers.cert-manager.io" or
  .metadata.name == "issuers.cert-manager.io" or
  .metadata.name == "challenges.acme.cert-manager.io" or
  .metadata.name == "orders.acme.cert-manager.io"
) | [.metadata.name,.metadata.uid] | @tsv' | sort)"
_CM_MUTATING_UID="$(kubectl get mutatingwebhookconfiguration cert-manager-webhook -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
_CM_VALIDATING_UID="$(kubectl get validatingwebhookconfiguration cert-manager-webhook -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
[ -n "${_CM_NS_UID}" ] || { echo 'cert-manager namespace is required and must be preserved' >&2; exit 1; }
[ "${_CM_RELEASE}" = true ] || { echo 'the existing cert-manager Helm release is required and must be preserved' >&2; exit 1; }
[ -n "${_CM_DEPLOY_ROWS}" ] || { echo 'cert-manager deployments are missing' >&2; exit 1; }
[ -n "${_CM_CRD_ROWS}" ] || { echo 'cert-manager CRDs are missing' >&2; exit 1; }
[ -n "${_CM_MUTATING_UID}" ] && [ -n "${_CM_VALIDATING_UID}" ] || { echo 'cert-manager webhooks are missing' >&2; exit 1; }
if ! kubectl get deployment -n cert-manager -l app.kubernetes.io/instance=cert-manager -o json | \
  jq -e 'all(.items[]; (.spec.replicas // 0) > 0 and (.status.availableReplicas // 0) >= (.spec.replicas // 0))' >/dev/null; then
  echo 'cert-manager is not ready before cleanup; refusing to mutate the cluster' >&2
  exit 1
fi

# Inventory target volumes before deleting claims. Any local-path PV outside
# the exact NICo namespace set makes removing the shared provisioner unsafe.
_PV_JSON="$(kubectl get pv -o json)" || { echo 'could not inventory PersistentVolumes' >&2; exit 1; }
_PVC_JSON="$(kubectl get pvc -A -o json)" || { echo 'could not inventory PersistentVolumeClaims' >&2; exit 1; }
_OTHER_LOCAL_PVS="$(printf '%s' "${_PV_JSON}" | jq -r --arg re "${_STACK_NS_RE}" '.items[] | select(
  ((.spec.storageClassName == "local-path" or .spec.storageClassName == "local-path-persistent") or
   (.metadata.annotations["pv.kubernetes.io/provisioned-by"] // "") == "rancher.io/local-path") and
  ((.spec.claimRef.namespace // "") | test($re) | not)
) | .metadata.name')"
if [ -n "${_OTHER_LOCAL_PVS}" ]; then
  echo 'Refusing to remove the NICo local-path provisioner because non-NICo PVs use it:' >&2
  printf '  %s\n' ${_OTHER_LOCAL_PVS} >&2
  exit 1
fi
_OTHER_LOCAL_PVCS="$(printf '%s' "${_PVC_JSON}" | jq -r --arg re "${_STACK_NS_RE}" '.items[] | select(
  ((.spec.storageClassName // "") == "local-path" or (.spec.storageClassName // "") == "local-path-persistent") and
  (.metadata.namespace | test($re) | not)
) | (.metadata.namespace + "/" + .metadata.name)')"
if [ -n "${_OTHER_LOCAL_PVCS}" ]; then
  echo 'Refusing to remove the NICo local-path provisioner because non-NICo PVCs request it:' >&2
  printf '  %s\n' ${_OTHER_LOCAL_PVCS} >&2
  exit 1
fi

_INVALID_TARGET_PVS="$(printf '%s' "${_PV_JSON}" | jq -r --arg re "${_STACK_NS_RE}" '.items[] | select(
    ((.spec.storageClassName == "local-path" or .spec.storageClassName == "local-path-persistent") or
     ((.metadata.annotations["pv.kubernetes.io/provisioned-by"] // "") == "rancher.io/local-path")) and
    ((.spec.claimRef.namespace // "") | test($re)) and
    (((.metadata.name // "") | test("^pvc-[a-z0-9-]+$") | not) or
     ((.spec.hostPath.path // .spec.local.path // "") | test("^/[A-Za-z0-9._/-]+$") | not) or
     ((.spec.claimRef.name // "") | test("^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$") | not) or
     ([.spec.nodeAffinity.required.nodeSelectorTerms[]?.matchExpressions[]? |
       select(.key == "kubernetes.io/hostname") | .values[]?] | length) != 1)
  ) | .metadata.name')"
[ -z "${_INVALID_TARGET_PVS}" ] || { echo "Target PV metadata is unsafe to transport: ${_INVALID_TARGET_PVS}" >&2; exit 1; }

_TARGET_PV_ROWS="$(printf '%s' "${_PV_JSON}" | jq -r --arg re "${_STACK_NS_RE}" '.items[] | select(
    ((.spec.storageClassName == "local-path" or .spec.storageClassName == "local-path-persistent") or
     ((.metadata.annotations["pv.kubernetes.io/provisioned-by"] // "") == "rancher.io/local-path")) and
    ((.spec.claimRef.namespace // "") | test($re))
  ) | [
    .metadata.name,
    (.spec.hostPath.path // .spec.local.path // ""),
    (.spec.claimRef.namespace // ""),
    (.spec.claimRef.name // ""),
    ([.spec.nodeAffinity.required.nodeSelectorTerms[]?.matchExpressions[]? | select(.key == "kubernetes.io/hostname") | .values[]?][0] // "")
  ] | @tsv')"

_LOCAL_PATH_ROOT="${DANTE_NICO_LOCAL_PATH_DIR:-}"
_DISCOVERED_ROOT=''
_LPP_CONFIGMAP_JSON="$(kubectl get configmap -n local-path-storage -o json)" || {
  echo 'could not inventory local-path-storage ConfigMaps' >&2
  exit 1
}
while IFS="$(printf '\t')" read -r _pv _path _claim_ns _claim _node; do
  [ -n "${_pv}" ] || continue
  case "${_path}" in /*) ;; *) echo "Host path is not absolute for pv/${_pv}: ${_path}" >&2; exit 1 ;; esac
  case "${_path}" in *[!A-Za-z0-9._/-]*) echo "Unsafe host path for pv/${_pv}: ${_path}" >&2; exit 1 ;; esac
  case "${_path}" in *'..'*|*'//'*) echo "Non-canonical host path for pv/${_pv}: ${_path}" >&2; exit 1 ;; esac
  _base="${_path##*/}"
  _root="${_path%/*}"
  [ -n "${_root}" ] && [ "${_root}" != / ] || { echo "PV path uses the host root directly: ${_path}" >&2; exit 1; }
  [ "${_base}" = "${_pv}_${_claim_ns}_${_claim}" ] || { echo "PV path does not exactly encode its claim: ${_path}" >&2; exit 1; }
  [ -n "${_node}" ] || { echo "PV ${_pv} has no owning node affinity" >&2; exit 1; }
  kubectl get node "${_node}" >/dev/null 2>&1 || { echo "PV ${_pv} refers to missing node ${_node}" >&2; exit 1; }
  if [ -z "${_DISCOVERED_ROOT}" ]; then _DISCOVERED_ROOT="${_root}"; fi
  [ "${_DISCOVERED_ROOT}" = "${_root}" ] || { echo 'NICo PVs span multiple local-path roots; set up separate verified cleanup' >&2; exit 1; }
done <<EOF_DANTE_PVS
${_TARGET_PV_ROWS}
EOF_DANTE_PVS

if [ -n "${_LOCAL_PATH_ROOT}" ] && [ -n "${_DISCOVERED_ROOT}" ] && [ "${_LOCAL_PATH_ROOT}" != "${_DISCOVERED_ROOT}" ]; then
  echo "Configured local path ${_LOCAL_PATH_ROOT} does not contain the inventoried NICo PVs under ${_DISCOVERED_ROOT}" >&2
  exit 1
fi
_LPP_CONFIG="$(printf '%s' "${_LPP_CONFIGMAP_JSON}" | jq -r \
  '.items[] | select(.metadata.name == "local-path-config") | .data["config.json"] // empty')" || {
  echo 'could not select local-path provisioner configuration' >&2
  exit 1
}
_LPP_ROOT=''
if [ -n "${_LPP_CONFIG}" ]; then
  _LPP_PATHS="$(printf '%s' "${_LPP_CONFIG}" | jq -er '[.nodePathMap[]?.paths[]?] | unique | .[]')" || { echo 'could not parse local-path provisioner roots' >&2; exit 1; }
  [ "$(printf '%s\n' "${_LPP_PATHS}" | sed '/^$/d' | wc -l)" -eq 1 ] || { echo 'local-path provisioner has multiple roots; explicit per-root cleanup is required' >&2; exit 1; }
  _LPP_ROOT="${_LPP_PATHS}"
fi
if [ -n "${_DISCOVERED_ROOT}" ] && [ -n "${_LPP_ROOT}" ] && [ "${_DISCOVERED_ROOT}" != "${_LPP_ROOT}" ]; then
  echo "Inventoried NICo PV root ${_DISCOVERED_ROOT} differs from local-path configuration ${_LPP_ROOT}" >&2
  exit 1
fi
if [ -n "${_LOCAL_PATH_ROOT}" ] && [ -n "${_LPP_ROOT}" ] && [ "${_LOCAL_PATH_ROOT}" != "${_LPP_ROOT}" ]; then
  echo "Configured local path ${_LOCAL_PATH_ROOT} differs from local-path provisioner configuration ${_LPP_ROOT}" >&2
  exit 1
fi
if [ -z "${_LOCAL_PATH_ROOT}" ]; then _LOCAL_PATH_ROOT="${_DISCOVERED_ROOT:-${_LPP_ROOT}}"; fi
[ -n "${_LOCAL_PATH_ROOT}" ] || _LOCAL_PATH_ROOT='/opt/local-path-provisioner'
case "${_LOCAL_PATH_ROOT}" in /*) ;; *) echo "Local-path root is not absolute: ${_LOCAL_PATH_ROOT}" >&2; exit 1 ;; esac
case "${_LOCAL_PATH_ROOT}" in *[!A-Za-z0-9._/-]*) echo "Unsafe local-path root: ${_LOCAL_PATH_ROOT}" >&2; exit 1 ;; esac
case "${_LOCAL_PATH_ROOT}" in /|*'..'*|*'//'*) echo "Unsafe local-path root: ${_LOCAL_PATH_ROOT}" >&2; exit 1 ;; esac

_SWEEP_IMAGE="${DANTE_NICO_SWEEP_IMAGE:-}"
if [ -z "${_SWEEP_IMAGE}" ]; then
  _HELPER_YAML="$(printf '%s' "${_LPP_CONFIGMAP_JSON}" | jq -r \
    '.items[] | select(.metadata.name == "local-path-config") | .data["helperPod.yaml"] // empty')" || {
    echo 'could not select local-path helper pod configuration' >&2
    exit 1
  }
  _SWEEP_IMAGE="$(printf '%s\n' "${_HELPER_YAML}" | awk '$1 == "image:" {print $2; exit}')"
fi
[ -n "${_SWEEP_IMAGE}" ] || _SWEEP_IMAGE='busybox:1.36'
case "${_SWEEP_IMAGE}" in *[!A-Za-z0-9._/:@-]*) echo "Unsafe sweep image: ${_SWEEP_IMAGE}" >&2; exit 1 ;; esac

# Make both Retain and Delete target volumes reclaimable while the provisioner
# is still available. Bound volumes are not force-deleted: their claims first
# disappear through the exact namespace deletion below.
while IFS="$(printf '\t')" read -r _pv _path _claim_ns _claim _node; do
  [ -n "${_pv}" ] || continue
  kubectl patch pv "${_pv}" -p '{"spec":{"persistentVolumeReclaimPolicy":"Delete"}}' >/dev/null
done <<EOF_DANTE_PATCH_PVS
${_TARGET_PV_ROWS}
EOF_DANTE_PATCH_PVS

echo 'NICo cluster inventory captured; beginning confirmed teardown'

# Application layers first. These are no-ops on a partially destroyed cluster.
for _pair in \
  nico-machine-a-tron:nico-mat \
  nico-rest-site-agent:nico-rest \
  flow:flow \
  nico-rest:nico-rest \
  temporal:temporal \
  obs:monitoring \
  otel-agent:otel \
  otel-collector-gateway:otel \
  tempo:tempo \
  loki:loki \
  nico:nico-system; do
  _uninstall_release "${_pair%%:*}" "${_pair#*:}"
done

# DPF custom resources must be removed while their controllers can finalize.
for _kind in \
  dpudeployments dpuservicechains dpuservices dpusets \
  dpuserviceinterfaces dpuservicetemplates dpuserviceconfigurations dpuservicenads \
  dpudevices dpunodes dpus bfbs bluefieldsoftwares dpuflavors \
  dpfoperatorconfigs dpuclusters tenantcontrolplanes isolationclasses \
  applications.argoproj.io appprojects.argoproj.io; do
  _delete_dpf_objects "${_kind}"
done
_delete_dpf_objects datastores.kamaji.clastix.io

_dpf_deadline=$(( $(date +%s) + 120 ))
while [ "$(date +%s)" -lt "${_dpf_deadline}" ]; do
  _dpf_remaining=''
  for _kind in \
    dpudeployments dpuservicechains dpuservices dpusets \
    dpuserviceinterfaces dpuservicetemplates dpuserviceconfigurations dpuservicenads \
    dpudevices dpunodes dpus dpunodemaintenances bfbs bluefieldsoftwares dpuflavors \
    dpfoperatorconfigs dpuclusters tenantcontrolplanes isolationclasses \
    applications.argoproj.io appprojects.argoproj.io datastores.kamaji.clastix.io; do
    if ! _dpf_rows="$(_dpf_object_rows "${_kind}")"; then
      exit 1
    fi
    [ -z "${_dpf_rows}" ] || _dpf_remaining="${_dpf_remaining} ${_kind}"
  done
  [ -z "${_dpf_remaining}" ] && break
  sleep 3
done

for _kind in \
  dpudeployments dpuservicechains dpuservices dpusets \
  dpuserviceinterfaces dpuservicetemplates dpuserviceconfigurations dpuservicenads \
  dpudevices dpunodes dpus dpunodemaintenances bfbs bluefieldsoftwares dpuflavors \
  dpfoperatorconfigs dpuclusters tenantcontrolplanes isolationclasses \
  applications.argoproj.io appprojects.argoproj.io datastores.kamaji.clastix.io; do
  if ! _dpf_rows="$(_dpf_object_rows "${_kind}")"; then
    exit 1
  fi
  while IFS="$(printf '\t')" read -r _object_ns _object_name; do
    [ -n "${_object_name}" ] || continue
    if [ "${_object_ns}" = '__cluster__' ]; then
      kubectl patch "${_kind}/${_object_name}" --type merge -p '{"metadata":{"finalizers":[]}}' >/dev/null 2>&1 || true
    else
      kubectl patch "${_kind}/${_object_name}" -n "${_object_ns}" --type merge -p '{"metadata":{"finalizers":[]}}' >/dev/null 2>&1 || true
    fi
  done <<EOF_DANTE_FINALIZERS
${_dpf_rows}
EOF_DANTE_FINALIZERS
done
_uninstall_release dpf-operator dpf-operator-system

# MetalLB admission must remain available while its custom resources vanish.
for _kind in bgpadvertisements.metallb.io l2advertisements.metallb.io bgppeers.metallb.io ipaddresspools.metallb.io bfdprofiles.metallb.io communities.metallb.io servicel2statuses.metallb.io; do
  _delete_all_kind "${_kind}" -n metallb-system
done

# Remove the prerequisite chart while PostgreSQL, Vault, ESO, and cert-manager
# controllers are still alive. Then remove hook-policy leftovers explicitly.
_uninstall_release nico-prereqs nico-system

_delete_all_kind postgresqls.acid.zalan.do -n postgres
for _namespace in ${_STACK_NS}; do _delete_all_kind externalsecrets.external-secrets.io -n "${_namespace}"; done
kubectl delete clusterexternalsecret \
  nico-roots-eso nico-db-eso nico-rest-db-eso flow-db-eso psm-db-eso nsm-db-eso \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete clustersecretstore cert-manager-ns-secretstore postgres-ns-secretstore \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete clusterissuer selfsigned-bootstrap site-issuer vault-nico-issuer nico-rest-ca-issuer \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete certificaterequestpolicy dpf-approval-policy \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
for _namespace in forge-system nico-system; do _delete_all_kind sites.forge.nvidia.io -n "${_namespace}"; done

# Resources installed into the preserved cert-manager namespace by NICo.
kubectl delete certificate site-root -n cert-manager --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete certificaterequest -n cert-manager -l cert-manager.io/certificate-name=site-root \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete secret site-root ca-signing-secret vault-nicoca-issuer-token -n cert-manager \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete serviceaccount cert-manager-vault-nicoca-issuer eso-cert-manager-ns -n cert-manager \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete role eso-secret-reader -n cert-manager --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete rolebinding eso-secret-reader -n cert-manager --ignore-not-found --wait=false >/dev/null 2>&1 || true

# Purge the few exact NICo/ESO objects that can be placed in default. Never
# bulk-delete the default namespace.
kubectl delete deployment,replicaset,pod,service,secret,serviceaccount,configmap \
  -n default -l app.kubernetes.io/name=external-secrets --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete secret external-secrets-webhook nico-root nico-roots -n default \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete serviceaccount argo-workflow eso-default-ns external-secrets external-secrets-cert-controller external-secrets-webhook \
  -n default --ignore-not-found --wait=false >/dev/null 2>&1 || true
_DEFAULT_EVENT_JSON="$(kubectl get event -n default -o json)" || { echo 'Could not inventory default namespace Events' >&2; exit 1; }
_DEFAULT_NICO_EVENTS="$(printf '%s' "${_DEFAULT_EVENT_JSON}" | jq -r '.items[] | select(
  .involvedObject.kind == "ClusterSecretStore" and
  (.involvedObject.name == "cert-manager-ns-secretstore" or .involvedObject.name == "postgres-ns-secretstore")
) | .metadata.name')" || { echo 'Could not select NICo default namespace Events' >&2; exit 1; }
for _event in ${_DEFAULT_NICO_EVENTS}; do
  kubectl delete event "${_event}" -n default --ignore-not-found --wait=false >/dev/null 2>&1 || true
done
kubectl delete pod -n kube-system -l ncx-preflight=true --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete pod -n kube-system -l nico-lpp-sweep=true --ignore-not-found --grace-period=0 --wait=true >/dev/null 2>&1 || true

# Operator releases are last among Helm objects. cert-manager is intentionally
# absent from this list.
for _pair in \
  argo-cd:dpf-operator-system \
  kamaji:dpf-operator-system \
  maintenance-operator:dpf-operator-system \
  node-feature-discovery:dpf-operator-system \
  external-secrets:external-secrets \
  vault:vault \
  postgres-operator:postgres \
  metallb:metallb-system; do
  _uninstall_release "${_pair%%:*}" "${_pair#*:}"
done

# Remove target namespaces, but keep local-path-storage until every target PV
# has been reclaimed and its exact host path verified absent.
kubectl delete namespace ${_DELETE_NS} --ignore-not-found --wait=false >/dev/null 2>&1 || true
_target_namespaces_present() {
  _namespace_json="$(kubectl get namespace -o json)" || return 1
  printf '%s' "${_namespace_json}" | jq -r --arg re "${_STACK_NS_RE}" \
    '.items[] | select(.metadata.name | test($re)) | .metadata.name'
}

_namespaced_objects() {
  _inventory_namespace="$1"
  if ! _inventory_resources="$(kubectl api-resources --verbs=list --namespaced=true -o name)"; then
    echo "could not discover namespaced API resources while inspecting ${_inventory_namespace}" >&2
    return 1
  fi
  [ -n "${_inventory_resources}" ] || {
    echo 'namespaced API discovery returned no resources' >&2
    return 1
  }
  while IFS= read -r _inventory_resource; do
    [ -n "${_inventory_resource}" ] || continue
    if ! _inventory_objects="$(kubectl get "${_inventory_resource}" -n "${_inventory_namespace}" \
         --ignore-not-found -o name)"; then
      echo "could not inventory ${_inventory_resource} in namespace ${_inventory_namespace}" >&2
      return 1
    fi
    if [ -n "${_inventory_objects}" ]; then
      printf '%s\n' "${_inventory_objects}"
    fi
  done <<EOF_DANTE_NAMESPACED_APIS
${_inventory_resources}
EOF_DANTE_NAMESPACED_APIS
}

_empty_and_finalize_namespace() {
  _cleanup_namespace="$1"
  _object_deadline=$(( $(date +%s) + 60 ))
  while :; do
    if ! _namespace_objects="$(_namespaced_objects "${_cleanup_namespace}")"; then
      return 1
    fi
    [ -z "${_namespace_objects}" ] && break
    while IFS= read -r _object; do
      [ -n "${_object}" ] || continue
      kubectl patch "${_object}" -n "${_cleanup_namespace}" --type merge \
        -p '{"metadata":{"finalizers":[]}}' >/dev/null 2>&1 || true
      kubectl delete "${_object}" -n "${_cleanup_namespace}" --ignore-not-found \
        --wait=false >/dev/null 2>&1 || true
    done <<EOF_DANTE_NAMESPACE_OBJECTS
${_namespace_objects}
EOF_DANTE_NAMESPACE_OBJECTS
    [ "$(date +%s)" -lt "${_object_deadline}" ] || break
    sleep 2
  done
  if [ -n "${_namespace_objects}" ]; then
    echo "refusing to finalize namespace ${_cleanup_namespace}; namespaced objects remain:" >&2
    printf '%s\n' "${_namespace_objects}" >&2
    return 1
  fi
  if ! _namespace_inventory="$(kubectl get namespace -o json)"; then
    echo "could not inventory namespaces before finalizing ${_cleanup_namespace}" >&2
    return 1
  fi
  if ! _namespace_document="$(printf '%s' "${_namespace_inventory}" | jq -c --arg name "${_cleanup_namespace}" \
       '.items[] | select(.metadata.name == $name)')"; then
    echo "could not select namespace ${_cleanup_namespace} from inventory" >&2
    return 1
  fi
  [ -n "${_namespace_document}" ] || return 0
  if ! _finalize_document="$(printf '%s' "${_namespace_document}" | jq '.spec.finalizers=[]')"; then
    echo "could not construct finalization document for namespace ${_cleanup_namespace}" >&2
    return 1
  fi
  printf '%s' "${_finalize_document}" | \
    kubectl replace --raw "/api/v1/namespaces/${_cleanup_namespace}/finalize" -f - >/dev/null
}

_deadline=$(( $(date +%s) + _TIMEOUT ))
while :; do
  if ! _remaining_ns="$(_target_namespaces_present)"; then
    echo 'could not inventory namespaces while waiting for NICo deletion' >&2
    exit 1
  fi
  [ -z "${_remaining_ns}" ] && break
  [ "$(date +%s)" -lt "${_deadline}" ] || break
  sleep 3
done

# A confirmed teardown may recover exact target namespaces held by abandoned
# finalizers. The scope never expands beyond the explicit namespace allowlist.
if [ -n "${_remaining_ns}" ]; then
  echo "Clearing finalizers in stuck NICo namespaces:${_remaining_ns}" >&2
  for _namespace in ${_remaining_ns}; do
    _empty_and_finalize_namespace "${_namespace}"
  done
  _deadline=$(( $(date +%s) + 60 ))
  while :; do
    if ! _remaining_ns="$(_target_namespaces_present)"; then
      echo 'could not verify namespaces after finalizer recovery' >&2
      exit 1
    fi
    [ -z "${_remaining_ns}" ] && break
    [ "$(date +%s)" -lt "${_deadline}" ] || break
    sleep 2
  done
fi
[ -z "${_remaining_ns}" ] || { echo "NICo namespaces did not terminate:${_remaining_ns}" >&2; exit 1; }
for _namespace in ${_DELETE_NS}; do
  if ! _namespace_objects="$(_namespaced_objects "${_namespace}")"; then
    exit 1
  fi
  [ -z "${_namespace_objects}" ] || {
    echo "objects remain addressable in deleted namespace ${_namespace}:" >&2
    printf '%s\n' "${_namespace_objects}" >&2
    exit 1
  }
done

# Give the still-running local-path provisioner a bounded chance to reclaim all
# target PVs after their PVC namespaces disappear. A Bound target PV is never
# force-deleted: that would erase data underneath a live claim.
_target_local_pvs() {
  if ! _target_pv_json="$(kubectl get pv -o json)"; then
    echo 'could not inventory target PersistentVolumes' >&2
    return 1
  fi
  printf '%s' "${_target_pv_json}" | jq -r --arg re "${_STACK_NS_RE}" '.items[] | select(
    ((.spec.storageClassName == "local-path" or .spec.storageClassName == "local-path-persistent") or
     ((.metadata.annotations["pv.kubernetes.io/provisioned-by"] // "") == "rancher.io/local-path")) and
    ((.spec.claimRef.namespace // "") | test($re))
  ) | .metadata.name'
}

_deadline=$(( $(date +%s) + _TIMEOUT ))
while :; do
  if ! _remaining_target_pvs="$(_target_local_pvs)"; then
    exit 1
  fi
  [ -z "${_remaining_target_pvs}" ] && break
  [ "$(date +%s)" -lt "${_deadline}" ] || break
  sleep 3
done

if [ -n "${_remaining_target_pvs}" ]; then
  for _pv in ${_remaining_target_pvs}; do
    _pv_inventory="$(kubectl get pv -o json)" || { echo 'Could not inventory PVs before forced target cleanup' >&2; exit 1; }
    _pv_read="$(printf '%s' "${_pv_inventory}" | jq -c --arg name "${_pv}" '.items[] | select(.metadata.name == $name)')" || {
      echo "Could not select target pv/${_pv} from inventory" >&2
      exit 1
    }
    [ -n "${_pv_read}" ] || continue
    _phase="$(printf '%s' "${_pv_read}" | jq -er '.status.phase')" || { echo "Could not parse phase for target pv/${_pv}" >&2; exit 1; }
    case "${_phase}" in
      Released|Available|Failed) ;;
      *) echo "Refusing to force-delete target pv/${_pv} in phase ${_phase}" >&2; exit 1 ;;
    esac
    kubectl delete pv "${_pv}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
    _pv_inventory="$(kubectl get pv -o json)" || { echo 'Could not re-inventory PVs during forced target cleanup' >&2; exit 1; }
    _pv_after_delete="$(printf '%s' "${_pv_inventory}" | jq -c --arg name "${_pv}" '.items[] | select(.metadata.name == $name)')" || {
      echo "Could not re-select deleting pv/${_pv} from inventory" >&2
      exit 1
    }
    [ -n "${_pv_after_delete}" ] || continue
    _phase="$(printf '%s' "${_pv_after_delete}" | jq -er '.status.phase')" || { echo "Could not re-parse phase for target pv/${_pv}" >&2; exit 1; }
    [ "${_phase}" != Bound ] || { echo "Target pv/${_pv} became Bound during deletion" >&2; exit 1; }
    printf '%s' "${_pv_after_delete}" | jq -e '.metadata.deletionTimestamp != null' >/dev/null || {
      echo "Deletion was not accepted for target pv/${_pv}; refusing to clear finalizers" >&2
      exit 1
    }
    kubectl patch pv "${_pv}" --type merge -p '{"metadata":{"finalizers":null}}' >/dev/null
  done
fi

_deadline=$(( $(date +%s) + 60 ))
while :; do
  if ! _remaining_target_pvs="$(_target_local_pvs)"; then
    exit 1
  fi
  [ -z "${_remaining_target_pvs}" ] && break
  [ "$(date +%s)" -lt "${_deadline}" ] || break
  sleep 2
done
[ -z "${_remaining_target_pvs}" ] || { echo "Target PersistentVolumes remain: ${_remaining_target_pvs}" >&2; exit 1; }

_PV_JSON_NOW="$(kubectl get pv -o json)" || { echo 'could not re-inventory PersistentVolumes before host-path sweep' >&2; exit 1; }
_OTHER_LOCAL_PVS_NOW="$(printf '%s' "${_PV_JSON_NOW}" | jq -r --arg re "${_STACK_NS_RE}" '.items[] | select(
  ((.spec.storageClassName == "local-path" or .spec.storageClassName == "local-path-persistent") or
   ((.metadata.annotations["pv.kubernetes.io/provisioned-by"] // "") == "rancher.io/local-path")) and
  ((.spec.claimRef.namespace // "") | test($re) | not)
) | .metadata.name')"
[ -z "${_OTHER_LOCAL_PVS_NOW}" ] || { echo "Non-NICo local-path PVs appeared during cleanup: ${_OTHER_LOCAL_PVS_NOW}" >&2; exit 1; }

# Sweep orphan directories on every node. This catches directories whose PV
# objects disappeared during an interrupted earlier attempt. The pod removes
# only direct children that encode an exact target namespace and have no live
# PV; all other directories are untouched.
_SWEEP_RUN="$(date +%s)-$$"
_SWEEP_SNAPSHOT="$(date +%s)"
sleep 1
_SWEEP_PV_JSON="$(kubectl get pv -o json)" || { echo 'Could not inventory live PVs before host-path sweep' >&2; exit 1; }
_LIVE_PVS="$(printf '%s' "${_SWEEP_PV_JSON}" | jq -r '.items[].metadata.name')" || { echo 'Could not parse live PVs before host-path sweep' >&2; exit 1; }
_SWEEP_NODE_JSON="$(kubectl get nodes -o json)" || { echo 'Could not inventory nodes before host-path sweep' >&2; exit 1; }
_SWEEP_NODES="$(printf '%s' "${_SWEEP_NODE_JSON}" | jq -r '.items[].metadata.name')" || { echo 'Could not parse nodes before host-path sweep' >&2; exit 1; }
[ -n "${_SWEEP_NODES}" ] || { echo 'No Kubernetes nodes are available for host-path verification' >&2; exit 1; }

_SWEEP_COMMAND="$(cat <<'EOF_DANTE_SWEEP_COMMAND'
set -eu
failed=0
printf 'node=%s\n' "${NODE_NAME}"
for d in /host/pvc-*; do
  [ -d "${d}" ] || continue
  b="${d##*/}"
  case "${b}" in *[!A-Za-z0-9._-]*) printf 'skipped-unsafe=%s\n' "${b}"; continue ;; esac
  pv="${b%%_*}"
  rest="${b#*_}"
  ns="${rest%%_*}"
  case " ${STACK_NS} " in *" ${ns} "*) ;; *) printf 'skipped=%s\n' "${b}"; continue ;; esac
  claim="${rest#*_}"
  case "${pv}" in pvc-?*) ;; *) printf 'failed-format=%s\n' "${b}"; failed=$((failed + 1)); continue ;; esac
  if [ "${claim}" = "${rest}" ] || [ -z "${claim}" ]; then
    printf 'failed-format=%s\n' "${b}"
    failed=$((failed + 1))
    continue
  fi
  case "${claim}" in *[!A-Za-z0-9.-]*|*_* ) printf 'failed-format=%s\n' "${b}"; failed=$((failed + 1)); continue ;; esac
  if printf '%s\n' "${LIVE_PVS}" | grep -qxF "${pv}"; then
    printf 'failed-live=%s\n' "${b}"
    failed=$((failed + 1))
    continue
  fi
  mt="$(stat -c %Y "${d}" 2>/dev/null || printf 'invalid')"
  case "${mt}" in ''|*[!0-9]*) printf 'failed-stat=%s\n' "${b}"; failed=$((failed + 1)); continue ;; esac
  if [ "${mt}" -ge "${SNAPSHOT_TS}" ]; then
    printf 'failed-newer=%s\n' "${b}"
    failed=$((failed + 1))
    continue
  fi
  if rm -rf "${d}" 2>/dev/null && [ ! -e "${d}" ]; then
    printf 'removed=%s\n' "${b}"
  else
    printf 'failed-remove=%s\n' "${b}"
    failed=$((failed + 1))
  fi
done
printf 'target-leftovers=%s\n' "${failed}"
printf 'sweep=done\n'
[ "${failed}" -eq 0 ]
EOF_DANTE_SWEEP_COMMAND
)"

_cleanup_sweep_pods() {
  _cleanup_status=$?
  trap - EXIT
  if ! kubectl delete pod -n kube-system -l "nico-lpp-run=${_SWEEP_RUN}" \
    --ignore-not-found --grace-period=0 --wait --timeout="${_TIMEOUT}s" >/dev/null 2>&1; then
    echo 'failed to terminate this run local-path sweep pods' >&2
    _cleanup_status=1
  fi
  if ! _cleanup_remaining="$(kubectl get pod -n kube-system -l "nico-lpp-run=${_SWEEP_RUN}" -o name 2>/dev/null)"; then
    echo 'failed to verify this run local-path sweep pod absence' >&2
    _cleanup_status=1
  elif [ -n "${_cleanup_remaining}" ]; then
    echo "local-path sweep pods remain: ${_cleanup_remaining}" >&2
    _cleanup_status=1
  fi
  exit "${_cleanup_status}"
}
trap _cleanup_sweep_pods EXIT

_sweep_index=0
for _node in ${_SWEEP_NODES}; do
  _sweep_index=$(( _sweep_index + 1 ))
  _pod="dante-nico-lpp-${_SWEEP_RUN}-${_sweep_index}"
  jq -n \
    --arg name "${_pod}" \
    --arg run "${_SWEEP_RUN}" \
    --arg node "${_node}" \
    --arg root "${_LOCAL_PATH_ROOT}" \
    --arg image "${_SWEEP_IMAGE}" \
    --arg command "${_SWEEP_COMMAND}" \
    --arg stackNS "${_STACK_NS}" \
    --arg livePVs "${_LIVE_PVS}" \
    --arg snapshot "${_SWEEP_SNAPSHOT}" \
    --argjson deadline "${_TIMEOUT}" \
    '{
      apiVersion:"v1", kind:"Pod",
      metadata:{name:$name,namespace:"kube-system",labels:{"nico-lpp-sweep":"true","nico-lpp-run":$run}},
      spec:{
        nodeName:$node,restartPolicy:"Never",automountServiceAccountToken:false,
        activeDeadlineSeconds:$deadline,tolerations:[{operator:"Exists"}],
        volumes:[{name:"host",hostPath:{path:$root,type:"Directory"}}],
        containers:[{
          name:"sweep",image:$image,imagePullPolicy:"IfNotPresent",
          securityContext:{runAsUser:0,allowPrivilegeEscalation:false,capabilities:{drop:["ALL"],add:["DAC_OVERRIDE","DAC_READ_SEARCH"]}},
          volumeMounts:[{name:"host",mountPath:"/host"}],
          env:[
            {name:"NODE_NAME",value:$node},{name:"STACK_NS",value:$stackNS},
            {name:"LIVE_PVS",value:$livePVs},{name:"SNAPSHOT_TS",value:$snapshot}
          ],
          command:["sh","-c",$command],
          resources:{requests:{cpu:"10m",memory:"16Mi"},limits:{memory:"64Mi"}}
        }]
      }
    }' | kubectl apply -f - >/dev/null

  _deadline=$(( $(date +%s) + _TIMEOUT ))
  _phase=''
  while [ "$(date +%s)" -lt "${_deadline}" ]; do
    _phase="$(kubectl get pod "${_pod}" -n kube-system -o jsonpath='{.status.phase}' 2>/dev/null || true)"
    case "${_phase}" in Succeeded|Failed) break ;; esac
    sleep 2
  done
  _logs="$(kubectl logs "${_pod}" -n kube-system 2>/dev/null || true)"
  printf '%s\n' "${_logs}"
  if [ "${_phase}" != Succeeded ] || ! printf '%s\n' "${_logs}" | grep -qx 'sweep=done' || \
     ! printf '%s\n' "${_logs}" | grep -qx 'target-leftovers=0'; then
    echo "Host-path sweep failed on node ${_node} (phase=${_phase:-unknown})" >&2
    exit 1
  fi
  kubectl delete pod "${_pod}" -n kube-system --ignore-not-found --grace-period=0 \
    --wait --timeout="${_TIMEOUT}s" >/dev/null
done
trap - EXIT

# Remove operator cluster-scoped leftovers. Exact names cover hook resources;
# Helm ownership annotations cover optional DPF/observability releases without
# using unsafe substring deletion.
for _kind in clusterrole clusterrolebinding; do
  if ! _rbac_json="$(kubectl get "${_kind}" -o json)"; then
    echo "Could not inventory ${_kind} resources before deletion" >&2
    exit 1
  fi
  _managed_rbac="$(printf '%s' "${_rbac_json}" | jq -r --arg re "${_STACK_NS_RE}" '.items[] | select(
    ((.metadata.annotations["meta.helm.sh/release-namespace"] // "") | test($re))
  ) | .metadata.name')" || { echo "Could not select managed ${_kind} resources" >&2; exit 1; }
  for _name in ${_managed_rbac}; do
    kubectl delete "${_kind}/${_name}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  done
  _rbac_names="$(printf '%s' "${_rbac_json}" | jq -r '.items[].metadata.name')" || { echo "Could not list ${_kind} names" >&2; exit 1; }
  while IFS= read -r _name; do
    [ -n "${_name}" ] || continue
    if _is_target_rbac_name "${_name}"; then
      kubectl delete "${_kind}/${_name}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
    fi
  done <<EOF_DANTE_RBAC
${_rbac_names}
EOF_DANTE_RBAC
done
kubectl delete validatingwebhookconfiguration \
  externalsecret-validate secretstore-validate metallb-webhook-configuration \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete mutatingwebhookconfiguration vault-agent-injector-cfg \
  --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete priorityclass postgres-operator-pod --ignore-not-found --wait=false >/dev/null 2>&1 || true

_TARGET_CRDS=''
_CRD_JSON="$(kubectl get crd -o json)" || { echo 'Could not inventory CRDs before deletion' >&2; exit 1; }
_CRD_NAMES="$(printf '%s' "${_CRD_JSON}" | jq -r '.items[].metadata.name')" || { echo 'Could not list CRD names before deletion' >&2; exit 1; }
while IFS= read -r _crd; do
  [ -n "${_crd}" ] || continue
  if _is_target_crd "${_crd}"; then
    _TARGET_CRDS="${_TARGET_CRDS} ${_crd}"
    kubectl delete crd "${_crd}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  fi
done <<EOF_DANTE_CRDS
${_CRD_NAMES}
EOF_DANTE_CRDS
_OWNED_POLICY_CRD="$(printf '%s' "${_CRD_JSON}" | jq -r '.items[] | select(
  .metadata.name == "certificaterequestpolicies.policy.cert-manager.io" and
  (.metadata.annotations["meta.helm.sh/release-namespace"] // "") == "dpf-operator-system"
) | .metadata.name')" || { echo 'Could not select the DPF-owned certificate policy CRD' >&2; exit 1; }
if [ -n "${_OWNED_POLICY_CRD}" ]; then
  _TARGET_CRDS="${_TARGET_CRDS} ${_OWNED_POLICY_CRD}"
  kubectl delete crd "${_OWNED_POLICY_CRD}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
fi

_deadline=$(( $(date +%s) + _TIMEOUT ))
while :; do
  _crd_inventory="$(kubectl get crd -o json)" || { echo 'Could not inventory CRDs while waiting for deletion' >&2; exit 1; }
  _crd_names_now="$(printf '%s' "${_crd_inventory}" | jq -r '.items[].metadata.name')" || {
    echo 'Could not parse CRD inventory while waiting for deletion' >&2
    exit 1
  }
  _remaining_crds=''
  for _crd in ${_TARGET_CRDS}; do
    if printf '%s\n' "${_crd_names_now}" | grep -qxF "${_crd}"; then
      _remaining_crds="${_remaining_crds} ${_crd}"
    fi
  done
  [ -z "${_remaining_crds}" ] && break
  [ "$(date +%s)" -lt "${_deadline}" ] || break
  sleep 3
done
[ -z "${_remaining_crds}" ] || { echo "NICo CRDs did not terminate:${_remaining_crds}" >&2; exit 1; }

# The provisioner is no longer needed now that its PV objects and directories
# are both gone. Remove its exact cluster objects and namespace last.
_FINAL_PV_JSON="$(kubectl get pv -o json)" || { echo 'Could not perform final local-path PV safety inventory' >&2; exit 1; }
_FINAL_PVC_JSON="$(kubectl get pvc -A -o json)" || { echo 'Could not perform final local-path PVC safety inventory' >&2; exit 1; }
_FINAL_LOCAL_PVS="$(printf '%s' "${_FINAL_PV_JSON}" | jq -r '.items[] | select(
  (.spec.storageClassName == "local-path" or .spec.storageClassName == "local-path-persistent") or
  ((.metadata.annotations["pv.kubernetes.io/provisioned-by"] // "") == "rancher.io/local-path")
) | .metadata.name')" || { echo 'Could not select final local-path PVs' >&2; exit 1; }
_FINAL_LOCAL_PVCS="$(printf '%s' "${_FINAL_PVC_JSON}" | jq -r '.items[] | select(
  (.spec.storageClassName // "") == "local-path" or (.spec.storageClassName // "") == "local-path-persistent"
) | (.metadata.namespace + "/" + .metadata.name)')" || { echo 'Could not select final local-path PVCs' >&2; exit 1; }
if [ -n "${_FINAL_LOCAL_PVS}" ] || [ -n "${_FINAL_LOCAL_PVCS}" ]; then
  echo "Refusing to remove local-path provisioner; PVs=${_FINAL_LOCAL_PVS:-none} PVCs=${_FINAL_LOCAL_PVCS:-none}" >&2
  exit 1
fi
kubectl delete storageclass local-path local-path-persistent --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete clusterrole local-path-provisioner-role --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete clusterrolebinding local-path-provisioner-bind --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl delete namespace local-path-storage --ignore-not-found --wait=false >/dev/null 2>&1 || true
kubectl wait --for=delete namespace/local-path-storage --timeout="${_TIMEOUT}s" >/dev/null 2>&1 || true
_namespace_inventory="$(kubectl get namespace -o json)" || { echo 'Could not verify local-path-storage namespace deletion' >&2; exit 1; }
_namespace_names="$(printf '%s' "${_namespace_inventory}" | jq -r '.items[].metadata.name')" || {
  echo 'Could not parse namespace inventory after local-path cleanup' >&2
  exit 1
}
if printf '%s\n' "${_namespace_names}" | grep -qxF local-path-storage; then
  echo 'Clearing finalizers in stuck local-path-storage namespace' >&2
  _empty_and_finalize_namespace local-path-storage
  kubectl wait --for=delete namespace/local-path-storage --timeout=60s >/dev/null 2>&1 || true
  _namespace_inventory="$(kubectl get namespace -o json)" || { echo 'Could not re-verify local-path-storage namespace deletion' >&2; exit 1; }
  _namespace_names="$(printf '%s' "${_namespace_inventory}" | jq -r '.items[].metadata.name')" || {
    echo 'Could not parse namespaces after local-path finalizer cleanup' >&2
    exit 1
  }
  if printf '%s\n' "${_namespace_names}" | grep -qxF local-path-storage; then
    echo 'local-path-storage namespace did not terminate' >&2
    exit 1
  fi
fi
_local_path_objects="$(_namespaced_objects local-path-storage)" || exit 1
[ -z "${_local_path_objects}" ] || { echo "objects remain addressable in deleted local-path-storage namespace: ${_local_path_objects}" >&2; exit 1; }

# Strict postconditions. A zero exit is the contract consumed by Dante; every
# targeted object class is checked again rather than trusting delete commands.
_VERIFY_FAILED=0
_verify_absent() {
  _verify_output=''
  if _verify_output="$("$@" -o name 2>&1)"; then
    echo "Unexpected surviving resource: $*" >&2
    _VERIFY_FAILED=1
    return
  fi
  case "${_verify_output}" in
    *'(NotFound)'*|*' not found'*|*"doesn't have a resource type"*) ;;
    *) echo "Could not verify resource absence for $*: ${_verify_output}" >&2; _VERIFY_FAILED=1 ;;
  esac
}

if ! _HELM_VERIFY_JSON="$(helm list -A -o json)"; then
  echo 'Could not inventory Helm releases during final verification' >&2
  _VERIFY_FAILED=1
  _HELM_VERIFY_ROWS=''
elif ! _HELM_VERIFY_ROWS="$(printf '%s' "${_HELM_VERIFY_JSON}" | jq -r '.[] | [.name,.namespace] | @tsv')"; then
  echo 'Could not parse Helm releases during final verification' >&2
  _VERIFY_FAILED=1
  _HELM_VERIFY_ROWS=''
fi
while IFS="$(printf '\t')" read -r _release _namespace; do
  [ -n "${_release}" ] || continue
  if _is_target_release "${_release}" "${_namespace}"; then
    echo "Unexpected surviving Helm release: ${_namespace}/${_release}" >&2
    _VERIFY_FAILED=1
  fi
done <<EOF_DANTE_RELEASE_VERIFY
${_HELM_VERIFY_ROWS}
EOF_DANTE_RELEASE_VERIFY

for _namespace in ${_DELETE_NS} local-path-storage; do
  _verify_absent kubectl get namespace "${_namespace}"
done
if ! _FINAL_TARGET_PVS="$(_target_local_pvs)"; then
  echo 'Could not inventory target PersistentVolumes during final verification' >&2
  _VERIFY_FAILED=1
elif [ -n "${_FINAL_TARGET_PVS}" ]; then
  echo 'Target local-path PersistentVolumes survived cleanup' >&2
  _VERIFY_FAILED=1
fi
for _storage_class in local-path local-path-persistent; do
  _verify_absent kubectl get storageclass "${_storage_class}"
done
if ! _CRD_VERIFY_JSON="$(kubectl get crd -o json)"; then
  echo 'Could not inventory CRDs during final verification' >&2
  _VERIFY_FAILED=1
  _CRD_VERIFY_NAMES=''
elif ! _CRD_VERIFY_NAMES="$(printf '%s' "${_CRD_VERIFY_JSON}" | jq -r '.items[].metadata.name')"; then
  echo 'Could not parse CRDs during final verification' >&2
  _VERIFY_FAILED=1
  _CRD_VERIFY_NAMES=''
fi
while IFS= read -r _crd; do
  [ -n "${_crd}" ] || continue
  if _is_target_crd "${_crd}"; then
    echo "Unexpected surviving CRD: ${_crd}" >&2
    _VERIFY_FAILED=1
  fi
done <<EOF_DANTE_CRD_VERIFY
${_CRD_VERIFY_NAMES}
EOF_DANTE_CRD_VERIFY
if printf '%s' "${_CRD_VERIFY_JSON}" | jq -e 'any(.items[];
    .metadata.name == "certificaterequestpolicies.policy.cert-manager.io" and
    (.metadata.annotations["meta.helm.sh/release-namespace"] // "") == "dpf-operator-system"
  )' >/dev/null; then
  echo 'DPF-owned CertificateRequestPolicy CRD survived cleanup' >&2
  _VERIFY_FAILED=1
fi

for _kind in clusterrole clusterrolebinding; do
  if ! _RBAC_VERIFY_JSON="$(kubectl get "${_kind}" -o json)"; then
    echo "Could not inventory ${_kind} resources during final verification" >&2
    _VERIFY_FAILED=1
    _RBAC_VERIFY_JSON='{"items":[]}'
    _RBAC_VERIFY_NAMES=''
  elif ! _RBAC_VERIFY_NAMES="$(printf '%s' "${_RBAC_VERIFY_JSON}" | jq -r '.items[].metadata.name')"; then
    echo "Could not parse ${_kind} resources during final verification" >&2
    _VERIFY_FAILED=1
    _RBAC_VERIFY_NAMES=''
  fi
  while IFS= read -r _name; do
    [ -n "${_name}" ] || continue
    if _is_target_rbac_name "${_name}"; then
      echo "Unexpected surviving ${_kind}: ${_name}" >&2
      _VERIFY_FAILED=1
    fi
  done <<EOF_DANTE_RBAC_VERIFY
${_RBAC_VERIFY_NAMES}
EOF_DANTE_RBAC_VERIFY
  if printf '%s' "${_RBAC_VERIFY_JSON}" | jq -e --arg re "${_STACK_NS_RE}" 'any(.items[];
      ((.metadata.annotations["meta.helm.sh/release-namespace"] // "") | test($re)))' >/dev/null; then
    echo "Helm-owned NICo ${_kind} resources survived cleanup" >&2
    _VERIFY_FAILED=1
  fi
done

for _resource in \
  validatingwebhookconfiguration/externalsecret-validate \
  validatingwebhookconfiguration/secretstore-validate \
  validatingwebhookconfiguration/metallb-webhook-configuration \
  mutatingwebhookconfiguration/vault-agent-injector-cfg \
  priorityclass/postgres-operator-pod; do
  _verify_absent kubectl get "${_resource}"
done
_verify_absent kubectl get certificaterequestpolicy dpf-approval-policy
for _name in selfsigned-bootstrap site-issuer vault-nico-issuer nico-rest-ca-issuer; do
  _verify_absent kubectl get clusterissuer "${_name}"
done
for _name in cert-manager-ns-secretstore postgres-ns-secretstore; do
  _verify_absent kubectl get clustersecretstore "${_name}"
done
for _name in nico-roots-eso nico-db-eso nico-rest-db-eso flow-db-eso psm-db-eso nsm-db-eso; do
  _verify_absent kubectl get clusterexternalsecret "${_name}"
done
for _resource in \
  certificate/site-root secret/site-root secret/ca-signing-secret secret/vault-nicoca-issuer-token \
  serviceaccount/cert-manager-vault-nicoca-issuer serviceaccount/eso-cert-manager-ns \
  role/eso-secret-reader rolebinding/eso-secret-reader; do
  _verify_absent kubectl get "${_resource}" -n cert-manager
done
if ! _SITE_CERT_REQUESTS="$(kubectl get certificaterequest -n cert-manager \
     -l cert-manager.io/certificate-name=site-root -o name 2>/dev/null)"; then
  echo 'Could not verify site-root CertificateRequest absence' >&2
  _VERIFY_FAILED=1
elif [ -n "${_SITE_CERT_REQUESTS}" ]; then
  echo "site-root CertificateRequests survived cleanup: ${_SITE_CERT_REQUESTS}" >&2
  _VERIFY_FAILED=1
fi
for _resource in \
  secret/external-secrets-webhook secret/nico-root secret/nico-roots \
  serviceaccount/argo-workflow serviceaccount/eso-default-ns serviceaccount/external-secrets \
  serviceaccount/external-secrets-cert-controller serviceaccount/external-secrets-webhook; do
  _verify_absent kubectl get "${_resource}" -n default
done
if ! _DEFAULT_ESO_OBJECTS="$(kubectl get deployment,replicaset,pod,service,secret,serviceaccount,configmap -n default \
     -l app.kubernetes.io/name=external-secrets -o name 2>/dev/null)"; then
  echo 'Could not verify External Secrets object absence in the default namespace' >&2
  _VERIFY_FAILED=1
elif [ -n "${_DEFAULT_ESO_OBJECTS}" ]; then
  echo 'External Secrets resources survived in the default namespace' >&2
  _VERIFY_FAILED=1
fi
if ! _DEFAULT_EVENT_JSON="$(kubectl get event -n default -o json)"; then
  echo 'Could not verify NICo Event absence in the default namespace' >&2
  _VERIFY_FAILED=1
elif printf '%s' "${_DEFAULT_EVENT_JSON}" | jq -e 'any(.items[];
    .involvedObject.kind == "ClusterSecretStore" and
    (.involvedObject.name == "cert-manager-ns-secretstore" or .involvedObject.name == "postgres-ns-secretstore")
  )' >/dev/null; then
  echo 'NICo ClusterSecretStore Events survived in the default namespace' >&2
  _VERIFY_FAILED=1
fi
if ! _PREFLIGHT_PODS="$(kubectl get pod -n kube-system -l ncx-preflight=true -o name 2>/dev/null)"; then
  echo 'Could not verify NICo preflight pod absence' >&2
  _VERIFY_FAILED=1
elif [ -n "${_PREFLIGHT_PODS}" ]; then
  echo 'NICo preflight pods survived cleanup' >&2
  _VERIFY_FAILED=1
fi
if ! _FINAL_SWEEP_PODS="$(kubectl get pod -n kube-system -l nico-lpp-sweep=true -o name 2>/dev/null)"; then
  echo 'Could not verify NICo local-path sweep pod absence' >&2
  _VERIFY_FAILED=1
elif [ -n "${_FINAL_SWEEP_PODS}" ]; then
  echo 'NICo local-path sweep pods survived cleanup' >&2
  _VERIFY_FAILED=1
fi
if ! _APISERVICE_JSON="$(kubectl get apiservice -o json)"; then
  echo 'Could not verify APIService discovery cleanup' >&2
  _VERIFY_FAILED=1
elif printf '%s' "${_APISERVICE_JSON}" | jq -e 'any(.items[]; .metadata.name | test(
    "(acid[.]zalan[.]do|forge[.]nvidia[.]io|monitoring[.]coreos[.]com|external-secrets[.]io|generators[.]external-secrets[.]io|metallb[.]io|dpu[.]nvidia[.]com|kamaji[.]clastix[.]io|nfd[.]k8s-sigs[.]io|maintenance[.]nvidia[.]com)$"
  ))' >/dev/null; then
  echo 'NICo operator APIService discovery entries survived cleanup' >&2
  _VERIFY_FAILED=1
fi

# Positive preservation proof: the same namespace, deployments, CRDs, and
# webhooks must still exist with their original UIDs and all deployments ready.
_CURRENT_CM_NS_UID="$(kubectl get namespace cert-manager -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
_CURRENT_CM_DEPLOY_ROWS="$(kubectl get deployment -n cert-manager -l app.kubernetes.io/instance=cert-manager -o json 2>/dev/null | jq -r '.items[] | [.metadata.name,.metadata.uid] | @tsv' | sort)"
_CURRENT_CM_CRD_ROWS="$(kubectl get crd -o json | jq -r '.items[] | select(
  .metadata.name == "certificates.cert-manager.io" or
  .metadata.name == "certificaterequests.cert-manager.io" or
  .metadata.name == "clusterissuers.cert-manager.io" or
  .metadata.name == "issuers.cert-manager.io" or
  .metadata.name == "challenges.acme.cert-manager.io" or
  .metadata.name == "orders.acme.cert-manager.io"
) | [.metadata.name,.metadata.uid] | @tsv' | sort)"
_CURRENT_CM_MUTATING_UID="$(kubectl get mutatingwebhookconfiguration cert-manager-webhook -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
_CURRENT_CM_VALIDATING_UID="$(kubectl get validatingwebhookconfiguration cert-manager-webhook -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
if [ "${_CURRENT_CM_NS_UID}" != "${_CM_NS_UID}" ] || \
   [ "${_CURRENT_CM_DEPLOY_ROWS}" != "${_CM_DEPLOY_ROWS}" ] || \
   [ "${_CURRENT_CM_CRD_ROWS}" != "${_CM_CRD_ROWS}" ] || \
   [ "${_CURRENT_CM_MUTATING_UID}" != "${_CM_MUTATING_UID}" ] || \
   [ "${_CURRENT_CM_VALIDATING_UID}" != "${_CM_VALIDATING_UID}" ] || \
   ! helm status cert-manager -n cert-manager >/dev/null 2>&1 || \
   ! kubectl get namespace default kube-system >/dev/null 2>&1 || \
   ! kubectl get deployment -n cert-manager -l app.kubernetes.io/instance=cert-manager -o json | \
     jq -e 'all(.items[]; (.spec.replicas // 0) > 0 and (.status.availableReplicas // 0) >= (.spec.replicas // 0))' >/dev/null; then
  echo 'cert-manager or the Kubernetes base changed during NICo cleanup' >&2
  _VERIFY_FAILED=1
fi

[ "${_VERIFY_FAILED}" -eq 0 ] || { echo 'NICo cluster-state verification failed' >&2; exit 1; }
echo 'DANTE_NICO_CLUSTER_STATE_VERIFIED=true'
echo 'Complete NICo Kubernetes footprint removed; MicroK8s and cert-manager preserved'
`
}
