// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	launchtypes "github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// SettingsPatchRequest controls ApplyLaunchLayerSettings.
type SettingsPatchRequest struct {
	SandboxImage launchtypes.SandboxImage
	// Namespace of the CSC release (settings-internal Service). Default
	// launchlayer-csc.
	Namespace string
	// ServiceName of the internal (unauthenticated) settings Service the
	// chart renders with internalService.enabled. Default settings-internal.
	ServiceName string
	// Username is sent as X-Username, the same way the chart's bootstrap
	// Job identifies itself. Default dante.
	Username string
}

// SettingsPatchPayload returns the settings bootstrap payload embedded in
// values/settings.yaml (settings.bootstrapJob.payloadYaml) converted to the
// JSON body PATCH /v1/settings expects, exactly the way the chart's
// bootstrap Job converts it (v1.1.34 services/settings/cmd/bootstrap-job
// yamlToJSON: YAML anchors resolved, then json.Marshal). Top-level keys
// starting with "_" only exist to hold YAML anchors and are dropped here;
// the settings service ignores them anyway.
func SettingsPatchPayload() ([]byte, error) {
	var values struct {
		Settings struct {
			BootstrapJob struct {
				PayloadYaml string `yaml:"payloadYaml"`
			} `yaml:"bootstrapJob"`
		} `yaml:"settings"`
	}
	if err := yaml.Unmarshal([]byte(settingsValues), &values); err != nil {
		return nil, fmt.Errorf("parse values/settings.yaml: %w", err)
	}
	payloadYaml := values.Settings.BootstrapJob.PayloadYaml
	if strings.TrimSpace(payloadYaml) == "" {
		return nil, fmt.Errorf("values/settings.yaml has no settings.bootstrapJob.payloadYaml")
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(payloadYaml), &doc); err != nil {
		return nil, fmt.Errorf("parse settings bootstrap payload: %w", err)
	}
	for key := range doc {
		if strings.HasPrefix(key, "_") {
			delete(doc, key)
		}
	}
	if len(doc) == 0 {
		return nil, fmt.Errorf("settings bootstrap payload has no top-level keys")
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("marshal settings patch: %w", err)
	}
	return out, nil
}

// settingsPatchSections lists the top-level keys and, for map-valued
// sections, their entries, so the post-PATCH verification can check every
// one landed. Sorted for stable output.
func settingsPatchSections(patch []byte) (string, error) {
	var doc map[string]any
	if err := json.Unmarshal(patch, &doc); err != nil {
		return "", err
	}
	var lines []string
	for key, value := range doc {
		if section, ok := value.(map[string]any); ok && len(section) > 0 {
			for entry := range section {
				lines = append(lines, key+"\t"+entry)
			}
			continue
		}
		lines = append(lines, key+"\t")
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n"), nil
}

// ApplyLaunchLayerSettings PATCHes the embedded settings bootstrap payload
// (host_os_profiles, vm_profiles, cluster_node_profiles, ...) into the
// running settings service through settings-internal, then reads the
// settings back and verifies every section and entry of the payload is
// present.
//
// Why this exists next to the chart's own bootstrap Job: that Job is a
// post-install hook only, so once the CSC release is installed a changed
// payload never reaches the service on `helm upgrade` -- the values
// ConfigMap updates, the settings do not (seen live: the Job had seeded an
// older payload; later profile additions in values/settings.yaml were
// invisible to the services until PATCHed). PATCH /v1/settings deep-merges
// (v1.1.34 settings handler), so re-applying is idempotent and never
// removes entries added out of band. Requires deploy-launch-layer-csc.
func ApplyLaunchLayerSettings(client nico.Client, req SettingsPatchRequest) error {
	if strings.TrimSpace(req.Namespace) == "" {
		req.Namespace = "launchlayer-csc"
	}
	if strings.TrimSpace(req.ServiceName) == "" {
		req.ServiceName = "settings-internal"
	}
	if strings.TrimSpace(req.Username) == "" {
		req.Username = "dante"
	}
	patch, err := SettingsPatchPayload()
	if err != nil {
		return fmt.Errorf("launchlayer.ApplyLaunchLayerSettings: %w", err)
	}
	patch, err = settingsPatchWithSandbox(patch, req.SandboxImage)
	if err != nil {
		return fmt.Errorf("launchlayer.ApplyLaunchLayerSettings: %w", err)
	}
	if sandboxImageEnabled(req.SandboxImage) {
		if err := client.RunScript(sandboxImageScript(req.SandboxImage, true), nil); err != nil {
			return fmt.Errorf("launchlayer.ApplyLaunchLayerSettings sandbox archive preflight: %w", err)
		}
	}
	sections, err := settingsPatchSections(patch)
	if err != nil {
		return fmt.Errorf("launchlayer.ApplyLaunchLayerSettings: %w", err)
	}
	if err := client.RunScript(applySettingsScript, map[string]string{
		"DANTE_SETTINGS_NAMESPACE":       req.Namespace,
		"DANTE_SETTINGS_SANDBOX_PROFILE": req.SandboxImage.ClusterNodeProfile,
		"DANTE_SETTINGS_SERVICE":         req.ServiceName,
		"DANTE_SETTINGS_USERNAME":        req.Username,
		"DANTE_SETTINGS_PATCH":           string(patch),
		"DANTE_SETTINGS_SECTIONS":        sections,
	}); err != nil {
		return fmt.Errorf("launchlayer.ApplyLaunchLayerSettings: %w", err)
	}
	return nil
}

// applySettingsScript talks to the settings-internal ClusterIP from the
// admin host (MicroK8s routes Service IPs on the node), the same endpoint
// the chart's bootstrap Job uses (BS_BOOTSTRAP_SETTINGS_BASE_URL).
const applySettingsScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
ns="${DANTE_SETTINGS_NAMESPACE}"
svc="${DANTE_SETTINGS_SERVICE}"
ip="$(microk8s kubectl -n "$ns" get svc "$svc" -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true)"
port="$(microk8s kubectl -n "$ns" get svc "$svc" -o jsonpath='{.spec.ports[0].port}' 2>/dev/null || true)"
if [ -z "$ip" ] || [ -z "$port" ]; then
  echo "PRECONDITION FAILED: Service $ns/$svc not found (deploy-launch-layer-csc with settings.internalService.enabled must have run)" >&2
  exit 1
fi
base="http://$ip:$port"
for attempt in $(seq 1 60); do
  # The internal router serves /healthz (v1.1.34 handlers/settings.go); the
  # /readyz probe lives on the probe port, not here.
  if [ "$(curl -s -m 5 -o /dev/null -w '%{http_code}' "$base/healthz" 2>/dev/null)" = "200" ]; then
    break
  fi
  [ "$attempt" -ne 60 ] || { echo "PRECONDITION FAILED: $base/healthz never returned 200" >&2; exit 1; }
  sleep 5
done

patch="$(mktemp)"; resp="$(mktemp)"; trap 'rm -f "$patch" "$resp"' EXIT
printf '%s' "${DANTE_SETTINGS_PATCH}" > "$patch"
echo "settings: PATCH $base/v1/settings ($(wc -c < "$patch") bytes, sections: $(printf '%s\n' "${DANTE_SETTINGS_SECTIONS}" | cut -f1 | sort -u | tr '\n' ' '))"
code="$(curl -s -m 60 -o "$resp" -w '%{http_code}' -X PATCH \
  -H 'Content-Type: application/json' -H "X-Username: ${DANTE_SETTINGS_USERNAME}" \
  --data-binary @"$patch" "$base/v1/settings" || true)"
case "$code" in
  2*) echo "settings: PATCH accepted (HTTP $code)" ;;
  *) echo "POSTCONDITION FAILED: PATCH $base/v1/settings returned HTTP ${code:-<none>}:" >&2; head -c 2000 "$resp" >&2; echo >&2; exit 1 ;;
esac

curl -s -m 30 "$base/v1/settings" > "$resp"
python3 - "$resp" <<'PYEOF'
import json, os, sys
live = json.load(open(sys.argv[1]))
missing = []
for line in os.environ["DANTE_SETTINGS_SECTIONS"].splitlines():
    if not line.strip():
        continue
    section, _, entry = line.partition("\t")
    if section not in live or live[section] is None:
        missing.append(section)
    elif entry and (not isinstance(live[section], dict) or entry not in live[section]):
        missing.append(f"{section}/{entry}")
profile = os.environ.get("DANTE_SETTINGS_SANDBOX_PROFILE", "")
if profile:
    expected = json.loads(os.environ["DANTE_SETTINGS_PATCH"])["cluster_node_profiles"][profile]["pre_join_script"]
    actual = live.get("cluster_node_profiles", {}).get(profile, {}).get("pre_join_script")
    if actual != expected:
        missing.append("cluster_node_profiles/" + profile + "/pre_join_script exact sandbox preparation")
if missing:
    print("POSTCONDITION FAILED: settings read back without: " + ", ".join(sorted(set(missing))), file=sys.stderr)
    sys.exit(1)
for section in ("host_os_profiles", "vm_profiles", "cluster_node_profiles"):
    if isinstance(live.get(section), dict):
        print(f"settings: {section}: {', '.join(sorted(live[section]))}")
PYEOF
`
