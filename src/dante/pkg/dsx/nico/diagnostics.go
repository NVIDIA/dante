// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type DiagnosticsRequest struct {
	Namespaces    []string
	TailLines     int
	FollowSeconds int
	RegistryName  string
	SourcePath    string
	ConfigPaths   []string
}

type HelmReleaseInventory struct {
	Name       string `json:"name" yaml:"name"`
	Namespace  string `json:"namespace" yaml:"namespace"`
	Revision   string `json:"revision" yaml:"revision"`
	Status     string `json:"status" yaml:"status"`
	Chart      string `json:"chart" yaml:"chart"`
	AppVersion string `json:"app_version" yaml:"app_version"`
}

type ContainerImageInventory struct {
	Namespace string `json:"namespace" yaml:"namespace"`
	Pod       string `json:"pod" yaml:"pod"`
	Container string `json:"container" yaml:"container"`
	Image     string `json:"image" yaml:"image"`
	ImageID   string `json:"image_id" yaml:"image_id"`
}

type ConfigurationVersion struct {
	Path   string `yaml:"path"`
	SHA256 string `yaml:"sha256"`
}

// DiagnosticsResult is a compact, machine-readable inventory derived from the
// same read-only commands that are streamed into the DANTE report.
type DiagnosticsResult struct {
	ClusterStatus            string
	KubernetesVersion        string
	SourceRevision           string
	RegistryPresent          bool
	NodeCount                int
	ReadyNodeCount           int
	PodCount                 int
	RunningPodCount          int
	CompletedPodCount        int
	PendingPodCount          int
	FailedPodCount           int
	TerminatingPodCount      int
	RestartingPodCount       int
	DeploymentCount          int
	ReadyDeploymentCount     int
	StatefulSetCount         int
	ReadyStatefulSetCount    int
	DaemonSetCount           int
	ReadyDaemonSetCount      int
	JobCount                 int
	FailedJobCount           int
	PVCCount                 int
	BoundPVCCount            int
	HelmReleaseCount         int
	DeployedHelmReleaseCount int
	WarningEventCount        int
	HelmReleases             []HelmReleaseInventory
	ContainerImages          []ContainerImageInventory
	ConfigurationVersions    []ConfigurationVersion
}

// CollectDiagnostics streams read-only Kubernetes state and container logs.
func (c Client) CollectDiagnostics(req DiagnosticsRequest) (DiagnosticsResult, error) {
	if !c.remote {
		return DiagnosticsResult{}, fmt.Errorf("NICo diagnostics currently require a remote SSH client")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		_, err := c.remoteScript(c.withRemoteKubeconfig("kubectl get nodes -o wide\n"), nil)
		return DiagnosticsResult{
			ClusterStatus: "DryRun", KubernetesVersion: "dry-run", SourceRevision: "dry-run", RegistryPresent: true,
			NodeCount: 1, ReadyNodeCount: 1, PodCount: 1, RunningPodCount: 1,
			DeploymentCount: 1, ReadyDeploymentCount: 1,
			HelmReleases:    []HelmReleaseInventory{{Name: "dry-run", Status: "deployed"}},
			ContainerImages: []ContainerImageInventory{{Image: "dry-run", ImageID: "dry-run"}},
		}, err
	}
	tailLines := normalizeDiagnosticsTailLines(req.TailLines)
	followSeconds := normalizeDiagnosticsFollowSeconds(req.FollowSeconds)
	registryName := strings.TrimSpace(req.RegistryName)
	if registryName == "" {
		registryName = "nico-registry"
	}
	var script strings.Builder
	fmt.Fprintf(&script, `
registry_name=%s
source_path=%s
# Docker's disk usage report reads every image layer and takes tens of seconds
# on a build host. Start it now and print it after the other sections.
`+diagnosticsCleanup+`docker_usage=$(mktemp) || docker_usage=
if [ -n "${docker_usage}" ]; then
  docker system df >"${docker_usage}" 2>&1 &
  docker_usage_pid=$!
fi
echo '=== NICo diagnostic collection metadata ==='
date --iso-8601=seconds || true
printf 'host='; hostname || true
printf 'user='; id || true
printf 'kubernetes-context='; kubectl config current-context || true
echo '=== Spark host platform and pressure ==='
uname -a || true
uptime || true
lscpu || true
free -h || true
df -hT || true
df -ih || true
vmstat 1 5 || true
echo '=== Spark GPU and thermal state ==='
nvidia-smi || true
sensors || true
echo '=== Spark host networking and listeners ==='
ip -brief address || true
ip route || true
ss -s || true
ss -lntup || true
echo '=== Spark host top processes by CPU ==='
ps -eo pid,ppid,user,stat,etime,pcpu,pmem,rss,args --sort=-pcpu | head -80 || true
echo '=== Spark host top processes by memory ==='
ps -eo pid,ppid,user,stat,etime,pcpu,pmem,rss,args --sort=-rss | head -80 || true
echo '=== Spark kernel warnings and errors ==='
(sudo -n dmesg --level=emerg,alert,crit,err,warn 2>/dev/null || dmesg --level=emerg,alert,crit,err,warn 2>/dev/null || true) | tail -300
echo '=== Docker daemon and NICo host containers ==='
docker version || true
docker info || true
docker ps -a --no-trunc || true
docker images --digests || true
docker network ls || true
docker volume ls || true
echo '=== Docker service status and recent logs ==='
systemctl status docker --no-pager -l || true
(sudo -n journalctl -u docker --since '-30 minutes' --no-pager -n 300 2>/dev/null || journalctl -u docker --since '-30 minutes' --no-pager -n 300 2>/dev/null || true)
echo '=== NICo registry status, catalog, and logs ==='
docker inspect --format 'name={{.Name}} state={{.State.Status}} started={{.State.StartedAt}} image={{.Config.Image}}' "${registry_name}" 2>/dev/null || true
docker port "${registry_name}" || true
curl --silent --show-error --max-time 10 "http://127.0.0.1:5000/v2/_catalog" || true
echo
docker logs --tail 300 "${registry_name}" 2>&1 || true
echo '=== MicroK8s status, version, add-ons, and services ==='
sudo microk8s version || true
sudo microk8s status || true
snap info microk8s || true
systemctl --no-pager --full status 'snap.microk8s.*' || true
(timeout 20s sudo -n journalctl -u 'snap.microk8s.*' --since '-30 minutes' --no-pager -n 500 2>/dev/null || echo 'MicroK8s journal read incomplete or exceeded 20 seconds; continuing with live cluster diagnostics')
echo '=== MicroK8s containerd pods, containers, images, and resource use ==='
sudo microk8s ctr namespaces list || true
sudo microk8s ctr --namespace k8s.io containers list || true
sudo microk8s ctr --namespace k8s.io images list || true
sudo /snap/microk8s/current/bin/crictl pods || true
sudo /snap/microk8s/current/bin/crictl ps -a || true
sudo /snap/microk8s/current/bin/crictl stats || true
echo '=== Kubernetes API and cluster readiness ==='
kubectl version || true
kubectl cluster-info || true
kubectl get --raw='/readyz?verbose' || true
echo
kubectl get --raw='/livez?verbose' || true
echo
echo '=== Kubernetes API resources and custom resource definitions ==='
kubectl api-resources -o wide || true
kubectl get customresourcedefinitions.apiextensions.k8s.io -o wide || true
echo '=== Kubernetes nodes and node conditions ==='
kubectl get nodes -o wide || true
kubectl describe nodes || true
echo '=== Kubernetes namespaces and workload inventory ==='
kubectl get namespaces || true
kubectl get pods --all-namespaces -o wide || true
kubectl get deployments,statefulsets,daemonsets --all-namespaces -o wide || true
kubectl get jobs,cronjobs --all-namespaces -o wide || true
echo '=== Kubernetes services, endpoints, ingress, and network policy ==='
kubectl get services,endpointslices,ingresses,networkpolicies --all-namespaces -o wide || true
echo '=== Kubernetes storage inventory ==='
kubectl get storageclasses,persistentvolumes || true
kubectl get persistentvolumeclaims --all-namespaces -o wide || true
echo '=== Kubernetes disruption budgets and autoscaling ==='
kubectl get poddisruptionbudgets,horizontalpodautoscalers --all-namespaces -o wide || true
echo '=== Kubernetes resource metrics when metrics-server is available ==='
kubectl top nodes || true
kubectl top pods --all-namespaces --containers || true
echo '=== Helm releases and release status ==='
helm version || true
helm list --all-namespaces --all || true
while IFS=$'\t' read -r release namespace; do
  [ -n "${release}" ] || continue
  echo "=== Helm status ${namespace}/${release} ==="
  helm status "${release}" --namespace "${namespace}" || true
  echo "=== Helm history ${namespace}/${release} ==="
  helm history "${release}" --namespace "${namespace}" || true
done < <(helm list --all-namespaces --all -o json 2>/dev/null | jq -r '.[] | [.name,.namespace] | @tsv' || true)
echo '=== NICo host processes ==='
ps -eo pid,ppid,etime,stat,args --sort=etime \
  | grep -E '[s]etup\.sh|[u]nseal_vault\.sh|[h]elmfile|[h]elm |[k]ubectl|[m]inikube' \
  || true
for setup_pid in $(pgrep -f '[h]elm-prereqs/setup\.sh' || true); do
  printf 'setup.sh pid=%%s wait-channel=' "${setup_pid}"
  cat "/proc/${setup_pid}/wchan" 2>/dev/null || true
  ps -eo pid,ppid,etime,stat,wchan:24,args --ppid "${setup_pid}" || true
done
echo '=== NICo Kubernetes nodes ==='
kubectl get nodes -o wide || true
echo '=== NICo Kubernetes pods ==='
kubectl get pods --all-namespaces -o wide || true
echo '=== NICo PostgreSQL activity and blockers ==='
postgres_primary="$(kubectl get pods -n postgres \
  -l application=spilo,cluster-name=nico-pg-cluster,spilo-role=master \
  -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
if [ -n "${postgres_primary}" ]; then
  kubectl exec -n postgres -c postgres "${postgres_primary}" -- \
    su postgres -c "psql -X -d postgres -P pager=off -c \"SELECT pid, usename, application_name, state, wait_event_type, wait_event, pg_blocking_pids(pid) AS blocking_pids, now() - query_start AS query_age, left(query, 160) AS query FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND (state <> 'idle' OR cardinality(pg_blocking_pids(pid)) > 0) ORDER BY query_start NULLS LAST;\"" \
    || true
  kubectl exec -n postgres -c postgres "${postgres_primary}" -- \
    su postgres -c "psql -X -d postgres -P pager=off -c \"SELECT datname, pg_get_userbyid(datdba) AS owner FROM pg_database ORDER BY datname;\"" \
    || true
else
  echo 'PostgreSQL primary pod not found'
fi
echo '=== NICo REST standalone PostgreSQL activity and blockers ==='
rest_postgres="$(kubectl get pods -n postgres \
  -l app=postgres \
  -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
if [ -n "${rest_postgres}" ]; then
  kubectl exec -n postgres "${rest_postgres}" -- \
    psql -X -U postgres -d postgres -P pager=off -c "SELECT datname, usename, application_name, state, wait_event_type, wait_event, count(*) AS connections FROM pg_stat_activity WHERE pid <> pg_backend_pid() GROUP BY datname, usename, application_name, state, wait_event_type, wait_event ORDER BY connections DESC, datname;" \
    || true
  kubectl exec -n postgres "${rest_postgres}" -- \
    psql -X -U postgres -d postgres -P pager=off -c "SELECT pid, datname, usename, application_name, state, wait_event_type, wait_event, pg_blocking_pids(pid) AS blocking_pids, now() - query_start AS query_age, left(query, 160) AS query FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND (state <> 'idle' OR cardinality(pg_blocking_pids(pid)) > 0) ORDER BY query_start NULLS LAST;" \
    || true
  kubectl exec -n postgres "${rest_postgres}" -- \
    psql -X -U postgres -d postgres -P pager=off -c "SHOW max_connections;" \
    || true
else
  echo 'NICo REST standalone PostgreSQL pod not found'
fi
echo '=== Temporal frontend client probe ==='
if kubectl get deployment temporal-admintools -n temporal >/dev/null 2>&1; then
  temporal_frontend_pod_ip="$(kubectl get pods -n temporal \
    -l app.kubernetes.io/component=frontend \
    -o jsonpath='{.items[0].status.podIP}' 2>/dev/null || true)"
  for temporal_address in temporal-frontend.temporal.svc.cluster.local.:7233 temporal-frontend-headless.temporal.svc.cluster.local.:7233 "${temporal_frontend_pod_ip}:7233"; do
    [ "${temporal_address}" != ":7233" ] || continue
    echo "Temporal namespace-list probe address=${temporal_address}"
    timeout 15s kubectl exec -n temporal deployment/temporal-admintools -- \
      temporal operator namespace list \
        --address "${temporal_address}" \
        --tls-cert-path /var/secrets/temporal/certs/server-interservice/tls.crt \
        --tls-key-path /var/secrets/temporal/certs/server-interservice/tls.key \
        --tls-ca-path /var/secrets/temporal/certs/server-interservice/ca.crt \
        --tls-server-name interservice.server.temporal.local \
      || true
  done
else
  echo 'Temporal admin tools deployment not found'
fi
echo '=== Temporal frontend Service dataplane ==='
kubectl get service temporal-frontend -n temporal -o wide || true
kubectl get service temporal-frontend -n temporal -o yaml || true
kubectl get endpointslice -n temporal \
  -l kubernetes.io/service-name=temporal-frontend -o yaml || true
temporal_service_ip="$(kubectl get service temporal-frontend -n temporal \
  -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true)"
temporal_frontend_pod_ip="$(kubectl get pods -n temporal \
  -l app.kubernetes.io/component=frontend \
  -o jsonpath='{.items[0].status.podIP}' 2>/dev/null || true)"
if kubectl get deployment temporal-admintools -n temporal >/dev/null 2>&1; then
  for temporal_target in \
    "temporal-frontend.temporal.svc.cluster.local.:7233" \
    "temporal-frontend-headless.temporal.svc.cluster.local.:7233" \
    "${temporal_service_ip}:7233" \
    "${temporal_frontend_pod_ip}:7233"; do
    [ "${temporal_target}" != ":7233" ] || continue
    echo "Temporal TCP probe target=${temporal_target}"
    temporal_host="${temporal_target%%:*}"
    temporal_port="${temporal_target##*:}"
    kubectl exec -n temporal deployment/temporal-admintools -- \
      bash -c "timeout 5 bash -c '</dev/tcp/${temporal_host}/${temporal_port}'" \
      || true
  done
fi
echo '=== kube-proxy dataplane rules ==='
sudo nft list tables || true
sudo nft list table ip kube-proxy || true
if [ -n "${temporal_service_ip}" ]; then
  sudo iptables-save | grep -F "${temporal_service_ip}" || true
fi
echo '=== NICo system secret names ==='
kubectl get secrets -n nico-system \
  -o custom-columns='NAME:.metadata.name,TYPE:.type,AGE:.metadata.creationTimestamp' \
  || true
echo '=== NICo system ExternalSecrets ==='
kubectl get externalsecrets.external-secrets.io -n nico-system -o wide || true
echo '=== cert-manager issuers and certificates ==='
kubectl get clusterissuers.cert-manager.io -o wide || true
kubectl describe clusterissuers.cert-manager.io || true
kubectl get issuers.cert-manager.io --all-namespaces -o wide || true
kubectl describe issuers.cert-manager.io --all-namespaces || true
kubectl get certificates.cert-manager.io --all-namespaces -o wide || true
kubectl describe certificates.cert-manager.io --all-namespaces || true
kubectl get certificaterequests.cert-manager.io --all-namespaces -o wide || true
kubectl describe certificaterequests.cert-manager.io --all-namespaces || true
kubectl get orders.acme.cert-manager.io --all-namespaces -o wide || true
kubectl get challenges.acme.cert-manager.io --all-namespaces -o wide || true
echo '=== NICo Kubernetes recent events ==='
kubectl get events --all-namespaces --sort-by=.metadata.creationTimestamp || true
echo '=== NICo Kubernetes warning events ==='
kubectl get events --all-namespaces --field-selector type=Warning --sort-by=.metadata.creationTimestamp || true
echo '=== NICo diagnostic structured inventory ==='
inventory_json="$(kubectl get nodes,pods,deployments,statefulsets,daemonsets,jobs,persistentvolumeclaims --all-namespaces -o json 2>/dev/null || printf '{"items":[]}')"
helm_json="$(helm list --all-namespaces --all -o json 2>/dev/null || printf '[]')"
container_images_json="$(kubectl get pods --all-namespaces -o json 2>/dev/null | jq '[.items[] as $pod | $pod.status.containerStatuses[]? | {namespace:$pod.metadata.namespace,pod:$pod.metadata.name,container:.name,image:.image,image_id:(.imageID//"")}] | unique_by(.namespace,.pod,.container,.image,.image_id)' 2>/dev/null || printf '[]')"
cluster_status="$(sudo microk8s status --wait-ready 2>/dev/null | head -1 || true)"
if [ -z "${cluster_status}" ] && kubectl cluster-info >/dev/null 2>&1; then
  cluster_status="microk8s is running"
fi
printf 'DANTE_NICO_DIAG_CLUSTER_STATUS=%%s\n' "${cluster_status}"
printf 'DANTE_NICO_DIAG_KUBERNETES_VERSION=%%s\n' "$(kubectl version -o json 2>/dev/null | jq -r '.serverVersion.gitVersion // ""' 2>/dev/null || true)"
if [ -n "${source_path}" ] && git -C "${source_path}" rev-parse --verify HEAD >/dev/null 2>&1; then
  printf 'DANTE_NICO_DIAG_SOURCE_REVISION=%%s\n' "$(git -C "${source_path}" rev-parse HEAD)"
else
  echo 'DANTE_NICO_DIAG_SOURCE_REVISION='
fi
printf 'DANTE_NICO_DIAG_HELM_RELEASES_B64=%%s\n' "$(printf '%%s' "${helm_json}" | base64 | tr -d '\n')"
printf 'DANTE_NICO_DIAG_CONTAINER_IMAGES_B64=%%s\n' "$(printf '%%s' "${container_images_json}" | base64 | tr -d '\n')"
if docker inspect "${registry_name}" >/dev/null 2>&1; then
  echo 'DANTE_NICO_DIAG_REGISTRY_PRESENT=1'
else
  echo 'DANTE_NICO_DIAG_REGISTRY_PRESENT=0'
fi
printf 'DANTE_NICO_DIAG_NODE_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Node")] | length')"
printf 'DANTE_NICO_DIAG_READY_NODE_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Node") | select(any(.status.conditions[]?; .type=="Ready" and .status=="True"))] | length')"
printf 'DANTE_NICO_DIAG_POD_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Pod")] | length')"
printf 'DANTE_NICO_DIAG_RUNNING_POD_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Pod" and .status.phase=="Running" and .metadata.deletionTimestamp==null)] | length')"
printf 'DANTE_NICO_DIAG_COMPLETED_POD_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Pod" and .status.phase=="Succeeded")] | length')"
printf 'DANTE_NICO_DIAG_PENDING_POD_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Pod" and .status.phase=="Pending")] | length')"
printf 'DANTE_NICO_DIAG_FAILED_POD_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Pod" and .status.phase=="Failed")] | length')"
printf 'DANTE_NICO_DIAG_TERMINATING_POD_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Pod" and .metadata.deletionTimestamp!=null)] | length')"
printf 'DANTE_NICO_DIAG_RESTARTING_POD_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Pod") | select(([.status.containerStatuses[]?.restartCount] | add // 0) > 0)] | length')"
printf 'DANTE_NICO_DIAG_DEPLOYMENT_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Deployment")] | length')"
printf 'DANTE_NICO_DIAG_READY_DEPLOYMENT_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Deployment") | select((.status.readyReplicas//0)==(.spec.replicas//0))] | length')"
printf 'DANTE_NICO_DIAG_STATEFULSET_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="StatefulSet")] | length')"
printf 'DANTE_NICO_DIAG_READY_STATEFULSET_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="StatefulSet") | select((.status.readyReplicas//0)==(.spec.replicas//0))] | length')"
printf 'DANTE_NICO_DIAG_DAEMONSET_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="DaemonSet")] | length')"
printf 'DANTE_NICO_DIAG_READY_DAEMONSET_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="DaemonSet") | select((.status.numberReady//0)==(.status.desiredNumberScheduled//0))] | length')"
printf 'DANTE_NICO_DIAG_JOB_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Job")] | length')"
printf 'DANTE_NICO_DIAG_FAILED_JOB_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="Job") | select((.status.failed//0)>0)] | length')"
printf 'DANTE_NICO_DIAG_PVC_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="PersistentVolumeClaim")] | length')"
printf 'DANTE_NICO_DIAG_BOUND_PVC_COUNT=%%s\n' "$(echo "${inventory_json}" | jq '[.items[] | select(.kind=="PersistentVolumeClaim" and .status.phase=="Bound")] | length')"
printf 'DANTE_NICO_DIAG_HELM_RELEASE_COUNT=%%s\n' "$(echo "${helm_json}" | jq 'length')"
printf 'DANTE_NICO_DIAG_DEPLOYED_HELM_RELEASE_COUNT=%%s\n' "$(echo "${helm_json}" | jq '[.[] | select(.status=="deployed")] | length')"
printf 'DANTE_NICO_DIAG_WARNING_EVENT_COUNT=%%s\n' "$(kubectl get events --all-namespaces --field-selector type=Warning -o json 2>/dev/null | jq '.items | length' || echo 0)"
`, shellQuote(registryName), shellQuote(strings.TrimSpace(req.SourcePath)))
	for index, configPath := range req.ConfigPaths {
		configPath = strings.TrimSpace(configPath)
		if configPath == "" {
			continue
		}
		fmt.Fprintf(&script, `
config_path=%s
if [ -f "${config_path}" ]; then
  printf 'DANTE_NICO_DIAG_CONFIG_%d=%%s,%%s\n' "$(printf '%%s' "${config_path}" | base64 | tr -d '\n')" "$(sha256sum "${config_path}" | awk '{print $1}')"
fi
`, shellQuote(configPath), index)
	}
	script.WriteString(diagnosticsNamespaceScript(req.Namespaces, tailLines))
	script.WriteString(`
echo '=== Docker disk usage ==='
if [ -n "${docker_usage}" ]; then
  wait "${docker_usage_pid}" || true
  cat "${docker_usage}" || true
  rm -f "${docker_usage}"
else
  # No temporary file could be created; read the report now.
  docker system df || true
fi
`)
	if followSeconds > 0 {
		followNamespaces := make([]string, 0, len(req.Namespaces))
		for _, namespace := range req.Namespaces {
			namespace = strings.TrimSpace(namespace)
			if namespace != "" {
				followNamespaces = append(followNamespaces, shellQuote(namespace))
			}
		}
		fmt.Fprintf(&script, `
echo '=== NICo live container stdout/stderr follow ==='
follow_pids=()
follow_namespaces=(%s)
for namespace in "${follow_namespaces[@]}"; do
  while IFS= read -r pod; do
    [ -n "${pod}" ] || continue
    echo "=== Following namespace ${namespace}: pod ${pod} ==="
    timeout --signal=TERM --kill-after=5s %ds \
      kubectl logs -n "${namespace}" "${pod}" \
        --all-containers=true --prefix=true --follow --since=1s --ignore-errors=true &
    follow_pids+=("$!")
  done < <(kubectl get pods -n "${namespace}" -o name 2>/dev/null | sed 's#^pod/##')
done
for follow_pid in "${follow_pids[@]}"; do
  wait "${follow_pid}" || true
done
echo '=== NICo live container stdout/stderr follow complete ==='
`, strings.Join(followNamespaces, " "), followSeconds)
	}
	output, err := c.remoteScript(c.withRemoteKubeconfig(script.String()), nil)
	if err != nil {
		return DiagnosticsResult{}, fmt.Errorf("collect remote NICo Kubernetes diagnostics: %w", err)
	}
	return parseDiagnosticsResult(output, len(req.ConfigPaths)), nil
}

// diagnosticsCleanup removes the report files when collection ends, also when
// it stops early. It runs under errexit, so stopping readers that have
// already finished must not fail.
const diagnosticsCleanup = `namespace_outputs=()
trap 'kill $(jobs -p) 2>/dev/null || :; rm -f ${docker_usage:+"${docker_usage}"} ${namespace_outputs[@]+"${namespace_outputs[@]}"}' EXIT
`

// diagnosticsNamespaceScript returns the shell that prints each namespace's
// resources, pod descriptions, and container logs. Each namespace is read in
// the background into its own file, and the files are printed in the
// configured order once all are complete. A namespace whose file cannot be
// created is read and printed after the namespaces ahead of it instead.
func diagnosticsNamespaceScript(namespaces []string, tailLines int) string {
	var script strings.Builder
	fmt.Fprintf(&script, `
namespace_report() {
  local namespace=$1 pod
  echo "=== Namespace ${namespace}: resources ==="
  kubectl get all -n "${namespace}" -o wide || true
  while IFS= read -r pod; do
    [ -n "${pod}" ] || continue
    echo "=== Namespace ${namespace}: describe pod ${pod} ==="
    kubectl describe pod -n "${namespace}" "${pod}" || true
    echo "=== Namespace ${namespace}: logs for pod ${pod} ==="
    kubectl logs -n "${namespace}" "${pod}" --all-containers=true --prefix=true --tail=%d || true
    echo "=== Namespace ${namespace}: previous logs for pod ${pod} ==="
    kubectl logs -n "${namespace}" "${pod}" --all-containers=true --prefix=true --previous --tail=%d || true
  done < <(kubectl get pods -n "${namespace}" -o name 2>/dev/null | sed 's#^pod/##')
}
# Prints the namespaces read so far, in the order they were started.
namespace_print() {
  local index
  for index in "${!namespace_outputs[@]}"; do
    wait "${namespace_pids[${index}]}" || true
    cat "${namespace_outputs[${index}]}" || true
    rm -f "${namespace_outputs[${index}]}"
  done
  namespace_outputs=()
  namespace_pids=()
}
namespace_outputs=()
namespace_pids=()
`, tailLines, tailLines)
	for _, namespace := range namespaces {
		namespace = strings.TrimSpace(namespace)
		if namespace == "" {
			continue
		}
		fmt.Fprintf(&script, `
if namespace_output=$(mktemp); then
  namespace_report %[1]s >"${namespace_output}" 2>&1 &
  namespace_pids+=("$!")
  namespace_outputs+=("${namespace_output}")
else
  namespace_print
  namespace_report %[1]s 2>&1 || true
fi
`, shellQuote(namespace))
	}
	script.WriteString("\nnamespace_print\n")
	return script.String()
}

func parseDiagnosticsResult(output string, configPathCount int) DiagnosticsResult {
	result := DiagnosticsResult{
		ClusterStatus:            remoteMarker(output, "DANTE_NICO_DIAG_CLUSTER_STATUS"),
		KubernetesVersion:        remoteMarker(output, "DANTE_NICO_DIAG_KUBERNETES_VERSION"),
		SourceRevision:           remoteMarker(output, "DANTE_NICO_DIAG_SOURCE_REVISION"),
		RegistryPresent:          remoteMarker(output, "DANTE_NICO_DIAG_REGISTRY_PRESENT") == "1",
		NodeCount:                diagnosticMarkerInt(output, "DANTE_NICO_DIAG_NODE_COUNT"),
		ReadyNodeCount:           diagnosticMarkerInt(output, "DANTE_NICO_DIAG_READY_NODE_COUNT"),
		PodCount:                 diagnosticMarkerInt(output, "DANTE_NICO_DIAG_POD_COUNT"),
		RunningPodCount:          diagnosticMarkerInt(output, "DANTE_NICO_DIAG_RUNNING_POD_COUNT"),
		CompletedPodCount:        diagnosticMarkerInt(output, "DANTE_NICO_DIAG_COMPLETED_POD_COUNT"),
		PendingPodCount:          diagnosticMarkerInt(output, "DANTE_NICO_DIAG_PENDING_POD_COUNT"),
		FailedPodCount:           diagnosticMarkerInt(output, "DANTE_NICO_DIAG_FAILED_POD_COUNT"),
		TerminatingPodCount:      diagnosticMarkerInt(output, "DANTE_NICO_DIAG_TERMINATING_POD_COUNT"),
		RestartingPodCount:       diagnosticMarkerInt(output, "DANTE_NICO_DIAG_RESTARTING_POD_COUNT"),
		DeploymentCount:          diagnosticMarkerInt(output, "DANTE_NICO_DIAG_DEPLOYMENT_COUNT"),
		ReadyDeploymentCount:     diagnosticMarkerInt(output, "DANTE_NICO_DIAG_READY_DEPLOYMENT_COUNT"),
		StatefulSetCount:         diagnosticMarkerInt(output, "DANTE_NICO_DIAG_STATEFULSET_COUNT"),
		ReadyStatefulSetCount:    diagnosticMarkerInt(output, "DANTE_NICO_DIAG_READY_STATEFULSET_COUNT"),
		DaemonSetCount:           diagnosticMarkerInt(output, "DANTE_NICO_DIAG_DAEMONSET_COUNT"),
		ReadyDaemonSetCount:      diagnosticMarkerInt(output, "DANTE_NICO_DIAG_READY_DAEMONSET_COUNT"),
		JobCount:                 diagnosticMarkerInt(output, "DANTE_NICO_DIAG_JOB_COUNT"),
		FailedJobCount:           diagnosticMarkerInt(output, "DANTE_NICO_DIAG_FAILED_JOB_COUNT"),
		PVCCount:                 diagnosticMarkerInt(output, "DANTE_NICO_DIAG_PVC_COUNT"),
		BoundPVCCount:            diagnosticMarkerInt(output, "DANTE_NICO_DIAG_BOUND_PVC_COUNT"),
		HelmReleaseCount:         diagnosticMarkerInt(output, "DANTE_NICO_DIAG_HELM_RELEASE_COUNT"),
		DeployedHelmReleaseCount: diagnosticMarkerInt(output, "DANTE_NICO_DIAG_DEPLOYED_HELM_RELEASE_COUNT"),
		WarningEventCount:        diagnosticMarkerInt(output, "DANTE_NICO_DIAG_WARNING_EVENT_COUNT"),
	}
	_ = decodeDiagnosticsJSONMarker(output, "DANTE_NICO_DIAG_HELM_RELEASES_B64", &result.HelmReleases)
	_ = decodeDiagnosticsJSONMarker(output, "DANTE_NICO_DIAG_CONTAINER_IMAGES_B64", &result.ContainerImages)
	for index := 0; index < configPathCount; index++ {
		parts := strings.SplitN(remoteMarker(output, fmt.Sprintf("DANTE_NICO_DIAG_CONFIG_%d", index)), ",", 2)
		if len(parts) != 2 {
			continue
		}
		path, err := base64.StdEncoding.DecodeString(parts[0])
		if err != nil {
			continue
		}
		result.ConfigurationVersions = append(result.ConfigurationVersions, ConfigurationVersion{Path: string(path), SHA256: parts[1]})
	}
	return result
}

func decodeDiagnosticsJSONMarker(output, name string, target any) error {
	encoded := remoteMarker(output, name)
	if encoded == "" {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

func diagnosticMarkerInt(output, key string) int {
	value, _ := strconv.Atoi(remoteMarker(output, key))
	return value
}

func normalizeDiagnosticsTailLines(value int) int {
	if value == 0 || value < -1 {
		return 200
	}
	return value
}

func normalizeDiagnosticsFollowSeconds(value int) int {
	if value < 0 {
		return 0
	}
	return value
}
