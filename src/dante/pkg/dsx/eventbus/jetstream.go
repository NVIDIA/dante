// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// NatsEventBusChartVersion is the nats-event-bus chart version this whole
// deployment targets -- pinned once here since ApplyJetstreamCRDs and
// DeployReleases both need to agree on it.
const NatsEventBusChartVersion = "2.9.0"

// ApplyJetstreamCRDs pulls the nats-event-bus chart and applies its `nack`
// subchart's JetStream Stream/Consumer/etc CRDs directly. Ported from
// dsx-exchange's scripts/05-apply-jetstream-crds.sh -- helm-diff (used by
// helmfile) never installs CRDs, and a plain `helm upgrade --install`
// against an already-CRD-less cluster doesn't reach into a subchart's own
// crds/ directory either, so this must run before DeployReleases installs
// nats-event-bus-{csc,dh}. Requires SeedNGCCreds to have already run (needs
// the dsx-ngc helm repo). Idempotent -- kubectl apply is safe to re-run.
func ApplyJetstreamCRDs(client nico.Client) error {
	return client.RunScript(applyJetstreamCRDsScript, map[string]string{
		"DANTE_EVENT_BUS_NATS_CHART_VERSION": NatsEventBusChartVersion,
	})
}

const applyJetstreamCRDsScript = `
crds_workdir=$(mktemp -d)
trap 'rm -rf "$crds_workdir"' EXIT

helm pull dsx-ngc/nats-event-bus --version "${DANTE_EVENT_BUS_NATS_CHART_VERSION}" --untar --untardir "$crds_workdir"
microk8s kubectl apply -f "$crds_workdir/nats-event-bus/charts/nack/crds/crds.yml"
`
