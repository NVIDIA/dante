// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// KamajiRequest configures the Kamaji operator release. Zero values take
// the dsx-sbom pins.
type KamajiRequest struct {
	ValuesFiles      []string
	Namespace        string
	Version          string
	ImageRepository  string
	ImageTag         string
	CfsslTag         string
	EtcdStorageClass string
	DataStore        string
}

func (r KamajiRequest) withDefaults() KamajiRequest {
	def := func(v *string, d string) {
		if strings.TrimSpace(*v) == "" {
			*v = d
		}
	}
	def(&r.Namespace, KamajiNamespace)
	def(&r.Version, KamajiChartVersion)
	def(&r.ImageRepository, KamajiImageRepo)
	def(&r.ImageTag, KamajiImageTag)
	def(&r.CfsslTag, KamajiCfsslTag)
	def(&r.EtcdStorageClass, "local-path")
	def(&r.DataStore, KamajiDataStore)
	return r
}

// kamajiValues renders assets/values/kamaji.yaml for the request.
func kamajiValues(r KamajiRequest) (string, error) {
	return render(kamajiValuesTemplate, map[string]string{
		"DANTE_KAMAJI_IMAGE_REPOSITORY":   r.ImageRepository,
		"DANTE_KAMAJI_IMAGE_TAG":          r.ImageTag,
		"DANTE_KAMAJI_CFSSL_TAG":          r.CfsslTag,
		"DANTE_KAMAJI_ETCD_STORAGE_CLASS": r.EtcdStorageClass,
		"DANTE_KAMAJI_DATASTORE":          r.DataStore,
	})
}

// DeployKamaji installs or upgrades the Kamaji operator (NVIDIA fork chart,
// dsx-sbom components/kamaji) and waits until the TenantControlPlane CRD
// is served, the operator Deployment is available, its etcd StatefulSet is
// ready, and the named DataStore exists. dsx-sbom applies the
// TenantControlPlane before the operator (ArgoCD wave -50 vs 0) and relies
// on retries; dante orders them explicitly instead.
//
// Idempotent -- `helm upgrade --install`.
func DeployKamaji(client nico.Client, req KamajiRequest) error {
	req = req.withDefaults()
	if err := validateValuesFiles(req.ValuesFiles); err != nil {
		return err
	}
	values, err := kamajiValues(req)
	if err != nil {
		return err
	}
	script, environment := releaseScript(release{
		name: "kamaji", namespace: req.Namespace,
		chartRef: KamajiChartRef, version: req.Version,
		values: []string{values}, valuesFiles: req.ValuesFiles,
		prepareChartScript: kamajiDataStoreSchemaScript(),
	})
	environment["DANTE_KAMAJI_NAMESPACE"] = req.Namespace
	environment["DANTE_KAMAJI_DATASTORE"] = req.DataStore
	if err := client.RunScript(script+kamajiDPFKubeletRefreshScript+kamajiReadyScript+kamajiDPFKubeletVerifyScript, environment); err != nil {
		return fmt.Errorf("vmaas.DeployKamaji: %w", err)
	}
	return nil
}

//go:embed assets/kamaji-datastore-schema.py
var kamajiDataStoreSchemaHelper string

//go:embed assets/kamaji-dpf-kubelet.py
var kamajiDPFKubeletHelper string

func kamajiDataStoreSchemaScript() string {
	return `cat > "$chart_dir/dante-kamaji-datastore-schema.py" <<'DANTE_KAMAJI_SCHEMA_PY'
` + kamajiDataStoreSchemaHelper + `
DANTE_KAMAJI_SCHEMA_PY
chmod 0600 "$chart_dir/dante-kamaji-datastore-schema.py"
DANTE_KAMAJI_DATASTORE_READY_REQUIRED="$(python3 "$chart_dir/dante-kamaji-datastore-schema.py" "$chart_dir/kamaji/crds")" || exit 1
DANTE_KAMAJI_DPF_HELPER="$chart_dir/dante-kamaji-dpf-kubelet.py"
DANTE_KAMAJI_DPF_STATE="$chart_dir/dante-kamaji-dpf-state.json"
cat > "$DANTE_KAMAJI_DPF_HELPER" <<'DANTE_KAMAJI_DPF_HELPER_PY'
` + kamajiDPFKubeletHelper + `
DANTE_KAMAJI_DPF_HELPER_PY
chmod 0600 "$DANTE_KAMAJI_DPF_HELPER"
python3 "$DANTE_KAMAJI_DPF_HELPER" prepare "$chart_dir/kamaji/crds" "$DANTE_KAMAJI_NAMESPACE" "$DANTE_KAMAJI_DPF_STATE"
`
}

const kamajiDPFKubeletRefreshScript = `
# An unchanged operator template may retain a cache from before the schema fix.
python3 "$DANTE_KAMAJI_DPF_HELPER" refresh "$DANTE_KAMAJI_DPF_STATE"
`

const kamajiDPFKubeletVerifyScript = `
# An accepted CRD/TCP field does not prove that this operator supports it.
# Read back the real generated tenant configuration after operator readiness.
python3 "$DANTE_KAMAJI_DPF_HELPER" verify "$DANTE_KAMAJI_DPF_STATE"
`

const kamajiReadyScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
ns="${DANTE_KAMAJI_NAMESPACE}"
ds="${DANTE_KAMAJI_DATASTORE}"
echo "kamaji: waiting for the TenantControlPlane CRD"
microk8s kubectl wait --for=condition=Established --timeout=120s crd/tenantcontrolplanes.kamaji.clastix.io
microk8s kubectl wait --for=condition=Established --timeout=120s crd/datastores.kamaji.clastix.io
echo "kamaji: waiting for the operator deployment"
microk8s kubectl -n "$ns" rollout status deployment/kamaji --timeout=300s
# A rollout can report complete and then crash-loop (OOMKilled on the chart's
# default 100Mi limit). Watch the operator for a settling period and fail on
# any restart or non-Running state instead of declaring victory too early.
echo "kamaji: confirming the operator stays up"
pod="$(microk8s kubectl -n "$ns" get pods -l app.kubernetes.io/name=kamaji -o jsonpath='{.items[0].metadata.name}')"
restarts_before="$(microk8s kubectl -n "$ns" get pod "$pod" -o jsonpath='{.status.containerStatuses[0].restartCount}')"
for attempt in $(seq 1 12); do
  sleep 5
  phase="$(microk8s kubectl -n "$ns" get pod "$pod" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  restarts="$(microk8s kubectl -n "$ns" get pod "$pod" -o jsonpath='{.status.containerStatuses[0].restartCount}' 2>/dev/null || echo 0)"
  if [ "$phase" != "Running" ] || [ "${restarts:-0}" -gt "${restarts_before:-0}" ]; then
    echo "POSTCONDITION FAILED: kamaji operator pod $pod phase=$phase restarts=$restarts (was $restarts_before)" >&2
    microk8s kubectl -n "$ns" get pod "$pod" -o jsonpath='{.status.containerStatuses[0].lastState}' >&2; echo >&2
    microk8s kubectl -n "$ns" logs "$pod" --previous --tail=30 >&2 2>&1 || true
    exit 1
  fi
done
echo "kamaji: waiting for etcd"
for sts in $(microk8s kubectl -n "$ns" get statefulset -o name); do
  microk8s kubectl -n "$ns" rollout status "$sts" --timeout=300s
done
echo "kamaji: waiting for DataStore $ds"
for attempt in $(seq 1 60); do
  if microk8s kubectl get datastore "$ds" >/dev/null 2>&1; then
    break
  fi
  [ "$attempt" -ne 60 ] || { echo "POSTCONDITION FAILED: DataStore $ds was never created" >&2; exit 1; }
  sleep 5
done
microk8s kubectl get datastore "$ds"
if [ "${DANTE_KAMAJI_DATASTORE_READY_REQUIRED:-0}" = "1" ]; then
  echo "kamaji: waiting for DataStore validation readiness"
  microk8s kubectl wait --for=jsonpath='{.status.ready}'=true --timeout=300s "datastore/$ds"
  microk8s kubectl get datastore "$ds" -o json | python3 -c '
import json,sys
value=json.load(sys.stdin)
status=value.get("status", {})
if status.get("ready") is not True or status.get("observedGeneration") != value["metadata"]["generation"]:
    raise SystemExit("POSTCONDITION FAILED: DataStore readiness is stale or false")
'
fi
`

// render substitutes DANTE_* placeholders and refuses to hand back a
// document that still contains one, so a missing key fails loudly here
// rather than as a cryptic apply error on the target.
func render(template string, values map[string]string) (string, error) {
	// Longest keys first: DANTE_TENANT_NAMESPACE must not be clipped by
	// DANTE_TENANT_NAME (strings.Replacer resolves same-position matches
	// in argument order, and map iteration order is random).
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	pairs := make([]string, 0, len(values)*2)
	for _, k := range keys {
		pairs = append(pairs, k, values[k])
	}
	out := strings.NewReplacer(pairs...).Replace(template)
	if idx := strings.Index(out, "DANTE_"); idx >= 0 {
		end := idx
		for end < len(out) && (out[end] == '_' || (out[end] >= 'A' && out[end] <= 'Z')) {
			end++
		}
		return "", fmt.Errorf("vmaas: unrendered placeholder %s", out[idx:end])
	}
	return out, nil
}
