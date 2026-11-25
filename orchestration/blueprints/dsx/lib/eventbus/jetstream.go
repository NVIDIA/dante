// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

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
func ApplyJetstreamCRDs(client nico.Client, overrides ...nico_types.HelmReleaseOverride) error {
	var selection nico_types.HelmReleaseOverride
	if len(overrides) > 0 {
		selection = overrides[0]
	}
	ref, version := selection.Resolve("dsx-ngc/nats-event-bus", NatsEventBusChartVersion)
	return client.RunScript(applyJetstreamCRDsScript, map[string]string{
		"DANTE_EVENT_BUS_NATS_CHART_VERSION": version,
		"DANTE_EVENT_BUS_NATS_CHART_REF":     ref,
	})
}

const applyJetstreamCRDsScript = `
crds_workdir=$(mktemp -d)
trap 'rm -rf "$crds_workdir"' EXIT

if [ -d "${DANTE_EVENT_BUS_NATS_CHART_REF}" ]; then
  mkdir -p "$crds_workdir/nats-event-bus"
  cp -a "${DANTE_EVENT_BUS_NATS_CHART_REF}/." "$crds_workdir/nats-event-bus/"
else
  version_args=()
  if [ -n "${DANTE_EVENT_BUS_NATS_CHART_VERSION}" ]; then
    version_args=(--version "${DANTE_EVENT_BUS_NATS_CHART_VERSION}")
  fi
  helm pull "${DANTE_EVENT_BUS_NATS_CHART_REF}" "${version_args[@]}" --untar --untardir "$crds_workdir"
fi
for archive in "$crds_workdir/nats-event-bus/charts/"nack-*.tgz; do
  [ -f "$archive" ] || continue
  tar -xzf "$archive" -C "$crds_workdir/nats-event-bus/charts"
done
microk8s kubectl apply --server-side -f "$crds_workdir/nats-event-bus/charts/nack/crds/"
`
