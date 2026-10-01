// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcatalog

import "github.com/nvidia/dante/src/dante/pkg/dsx/chartcatalog/types"

type remoteEntry struct {
	group string
	chart types.RemoteChart
}

// These are concrete versions referenced by the DSX tasks and runnable profiles.
// Packaged dependencies are discovered from the actual fetched archives.
var upstreamCharts = []remoteEntry{
	{"launch-layer", types.RemoteChart{Name: "mono-launch-layer", Version: "v1.1.0-rc.11", Repository: "https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev/"}},
	{"launch-layer", types.RemoteChart{Name: "cloudnative-pg", Version: "0.27.1", Repository: "https://cloudnative-pg.github.io/charts"}},
	{"launch-layer", types.RemoteChart{Name: "cluster", Version: "0.8.1", Repository: "https://cloudnative-pg.github.io/charts"}},
	{"exchange", types.RemoteChart{Name: "gateway-helm", Version: "1.8.0", Repository: "oci://docker.io/envoyproxy"}},
	{"exchange", types.RemoteChart{Name: "vault-secrets-operator", Version: "0.10.0", Repository: "https://helm.releases.hashicorp.com"}},
	{"exchange", types.RemoteChart{Name: "nats-event-bus", Version: "2.9.0", Repository: "https://helm.ngc.nvidia.com/0837451325059433/components-dev/"}},
	{"vmaas", types.RemoteChart{Name: "kamaji", Version: "1.4.0", Repository: "oci://ghcr.io/nvidia/charts"}},
	{"vmaas", types.RemoteChart{Name: "multus", Version: "1.0.9", Repository: "https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev/"}},
	{"vmaas", types.RemoteChart{Name: "frr-k8s", Version: "0.0.25-1", Repository: "https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev/"}},
	{"vmaas", types.RemoteChart{Name: "ovn-kubernetes", Version: "1.5.14", Repository: "https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev/"}},
	{"vmaas", types.RemoteChart{Name: "reflector", Version: "10.0.22", Repository: "https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev/"}},
	{"vmaas", types.RemoteChart{Name: "longhorn", Version: "1.7.2", Repository: "https://charts.longhorn.io"}},
	{"vmaas", types.RemoteChart{Name: "gpu-operator", Version: "v26.3.0", Repository: "https://helm.ngc.nvidia.com/nvidia"}},
	{"vmaas", types.RemoteChart{Name: "kyverno", Version: "3.7.1", Repository: "https://kyverno.github.io/kyverno"}},
	{"nico", types.RemoteChart{Name: "metallb", Version: "0.14.5", Repository: "https://metallb.github.io/metallb"}},
	{"nico", types.RemoteChart{Name: "postgres-operator", Version: "1.15.1", Repository: "https://opensource.zalando.com/postgres-operator/charts/postgres-operator"}},
	{"nico", types.RemoteChart{Name: "postgres-operator", Version: "1.11.0", Repository: "https://opensource.zalando.com/postgres-operator/charts/postgres-operator"}},
	{"nico", types.RemoteChart{Name: "cert-manager", Version: "v1.17.1", Repository: "https://charts.jetstack.io"}},
	{"nico", types.RemoteChart{Name: "vault", Version: "0.25.0", Repository: "https://helm.releases.hashicorp.com"}},
	{"nico", types.RemoteChart{Name: "external-secrets", Version: "0.14.3", Repository: "https://charts.external-secrets.io"}},
	{"nico", types.RemoteChart{Name: "argo-cd", Version: "9.4.1", Repository: "https://argoproj.github.io/argo-helm"}},
	{"nico", types.RemoteChart{Name: "kamaji", Version: "1.2.0", Repository: "oci://ghcr.io/nvidia/charts"}},
	{"nico", types.RemoteChart{Name: "maintenance-operator-chart", Version: "0.3.0", Repository: "oci://ghcr.io/mellanox"}},
	{"nico", types.RemoteChart{Name: "node-feature-discovery", Version: "0.18.3", Repository: "https://kubernetes-sigs.github.io/node-feature-discovery/charts"}},
	{"nico", types.RemoteChart{Name: "loki", Version: "5.15.0", Repository: "https://grafana.github.io/helm-charts"}},
	{"nico", types.RemoteChart{Name: "tempo", Version: "2.2.3", Repository: "https://grafana-community.github.io/helm-charts"}},
	{"nico", types.RemoteChart{Name: "opentelemetry-collector", Version: "0.106.0", Repository: "https://open-telemetry.github.io/opentelemetry-helm-charts"}},
	{"nico", types.RemoteChart{Name: "kube-prometheus-stack", Version: "59.1.0", Repository: "https://prometheus-community.github.io/helm-charts"}},
	{"nico-dpf", types.RemoteChart{Name: "dpu-networking", Version: "v26.4.0", Repository: "oci://nvcr.io/nvidia/doca"}},
	{"nico-dpf", types.RemoteChart{Name: "doca-hbn", Version: "3.4.0", Repository: "https://helm.ngc.nvidia.com/nvidia/doca"}},
}
