// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import _ "embed"

//go:embed assets/nico-upgrade.py
var nicoUpgradePython string

// Keep the chart-rendered resources intact except for strategies belonging to
// existing Deployments in this release. Files can contain credentials from Helm
// values, so the entire workspace is private and removed on every exit path.
var nicoWireUpgradeScript = `
  umask 077
  wire_work=$(mktemp -d)
  trap 'rm -rf -- "$wire_work"' EXIT
  export DANTE_WIRE_WORK="$wire_work" DANTE_WIRE_CONFIG="$config"
  helm status "$release" -n "$ns" -o json > "$wire_work/release.json"
  helm get values "$release" -n "$ns" --all -o json > "$wire_work/values.json"
  helm get manifest "$release" -n "$ns" > "$wire_work/manifest.yaml"
  cat > "$wire_work/upgrade.py" <<'DANTE_NICO_UPGRADE_PY'
` + nicoUpgradePython + `
DANTE_NICO_UPGRADE_PY
  python3 "$wire_work/upgrade.py" prepare "$wire_work"
  cat > "$wire_work/post-renderer" <<'DANTE_NICO_POST_RENDERER'
#!/bin/sh
exec python3 "$DANTE_WIRE_WORK/upgrade.py" render "$DANTE_WIRE_WORK"
DANTE_NICO_POST_RENDERER
  chmod 700 "$wire_work/post-renderer"
  echo "  helm upgrade $release $chart -n $ns --reuse-values (merge event-bus environment and preserve existing release Deployment strategies)"
  helm upgrade "$release" "$chart" -n "$ns" --reuse-values -f "$wire_work/overlay.json" --post-renderer "$wire_work/post-renderer" --timeout "${timeout}s" >/dev/null
`
