// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

// NICoSite identifies the NICo organization and site the DH-tier services
// operate on (inventory, shard-allocation, vpc-shard and the VMaaS
// controllers all carry it in their service configuration). Every lab has
// its own site id, so the values files carry placeholders that are filled
// in at deploy time; an empty SiteID is discovered from NICo REST.
type NICoSite struct {
	Organization string
	SiteID       string
	// NodeType is the inventory node type (product_name, spaces as
	// hyphens) the bare-metal instance types select; empty means
	// DefaultNICoNodeType.
	NodeType string
	// SitePrefix is the NICo site fabric prefix vpc-shard carves tenant
	// VPC prefixes from (values/vpc-shard.yaml site-prefix); NICo rejects a
	// VPC prefix outside its site_fabric_prefixes. Empty means discovered
	// from the site's NICo config, falling back to TenantSitePrefix.
	SitePrefix string
}

const (
	// DefaultNICoOrganization is the organization dante's own NICo labs
	// register their site under.
	DefaultNICoOrganization = "test-org"

	// DefaultNICoNodeType is what QEMU-backed lab hosts report.
	DefaultNICoNodeType = "KVM-Virtual-Machine"

	nicoOrgPlaceholder        = "__NICO_ORG__"
	nicoSiteIDPlaceholder     = "__NICO_SITE_ID__"
	nicoNodeTypePlaceholder   = "__NICO_NODE_TYPE__"
	nicoSitePrefixPlaceholder = "__NICO_SITE_PREFIX__"
)

// discoverSiteFabricPrefixScript prints the first site_fabric_prefixes
// entry of the running NICo API's site configuration
// (nico-system/nico-api-site-config-files, *site-config.toml).
const discoverSiteFabricPrefixScript = `
microk8s kubectl -n nico-system get configmap nico-api-site-config-files -o json 2>/dev/null |
  python3 -c '
import json, re, sys
data = json.load(sys.stdin).get("data") or {}
for name, body in data.items():
    for line in body.splitlines():
        line = line.strip()
        if line.startswith("#"):
            continue
        m = re.match(r"site_fabric_prefixes\s*=\s*\[\s*\"([^\"]+)\"", line)
        if m:
            print(m.group(1)); sys.exit(0)
' 2>/dev/null || true
`

// siteFabricPrefix discovers the NICo site fabric prefix, or returns the
// fallback when the site configuration cannot be read.
func siteFabricPrefix(client nico.Client) string {
	output, err := client.RunScriptCapture(discoverSiteFabricPrefixScript, nil)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(output)
}

// discoverNICoSitesScript lists the organization's NICo sites from the
// control-plane host: a client-credentials token from the lab's Keycloak
// (the same development client the DH services themselves use, via the
// Service cluster IP so a pinned KC_HOSTNAME_URL is honoured) and
// GET /v2/org/<org>/nico/site on nico-rest-api's Service cluster IP.
// Prints a JSON array of {id,name,status}.
const discoverNICoSitesScript = `
set -euo pipefail
kc=$(microk8s kubectl -n nico-rest get svc keycloak -o jsonpath='{.spec.clusterIP}')
api=$(microk8s kubectl -n nico-rest get svc nico-rest-api -o jsonpath='{.spec.clusterIP}')
token=$(curl -fsS --max-time 15 -X POST -H 'Content-Type: application/x-www-form-urlencoded' \
  --data "grant_type=client_credentials&client_id=${DANTE_NICO_CLIENT_ID}&client_secret=${DANTE_NICO_CLIENT_SECRET}" \
  "http://$kc:8082/realms/nico/protocol/openid-connect/token" |
  python3 -c 'import json, sys; print(json.load(sys.stdin)["access_token"])')
curl -fsS --max-time 15 -H "Authorization: Bearer $token" \
  "http://$api:8388/v2/org/${DANTE_NICO_ORG}/nico/site?pageSize=100&pageNumber=1" |
  python3 -c '
import json, sys
body = json.load(sys.stdin)
for key in ("data", "items", "sites"):
    if isinstance(body, dict) and isinstance(body.get(key), list):
        body = body[key]
        break
print(json.dumps([{"id": s.get("id", ""), "name": s.get("name", ""), "status": s.get("status", "")} for s in body]))'
`

// resolveNICoSite fills in SiteID when the configuration leaves it empty.
// Exactly one site must exist in the organization; otherwise the operator
// has to pick with nico_site_id.
func resolveNICoSite(client nico.Client, site NICoSite) (NICoSite, error) {
	if strings.TrimSpace(site.Organization) == "" {
		site.Organization = DefaultNICoOrganization
	}
	if strings.TrimSpace(site.NodeType) == "" {
		site.NodeType = DefaultNICoNodeType
	}
	if strings.TrimSpace(site.SitePrefix) == "" {
		if prefix := siteFabricPrefix(client); prefix != "" {
			site.SitePrefix = prefix
			log.Notice("launch-layer DH tenant site prefix discovered from the NICo site configuration", "site_prefix", prefix)
		} else {
			site.SitePrefix = TenantSitePrefix
			log.Notice("launch-layer DH tenant site prefix: NICo site configuration unreadable, using the default", "site_prefix", TenantSitePrefix)
		}
	}
	if strings.TrimSpace(site.SiteID) != "" {
		return site, nil
	}
	output, err := client.RunScriptCapture(discoverNICoSitesScript, map[string]string{
		"DANTE_NICO_ORG":           site.Organization,
		"DANTE_NICO_CLIENT_ID":     "ncx-service",
		"DANTE_NICO_CLIENT_SECRET": "nico-local-secret",
	})
	if err != nil {
		return site, fmt.Errorf("launchlayer: list NICo sites of organization %q (set nico_site_id to skip discovery): %w", site.Organization, err)
	}
	id, err := singleSiteID(output)
	if err != nil {
		return site, fmt.Errorf("launchlayer: organization %q: %w (set nico_site_id explicitly)", site.Organization, err)
	}
	site.SiteID = id
	log.Notice("launch-layer DH services bound to NICo site", "org", site.Organization, "site_id", id)
	return site, nil
}

// singleSiteID parses the discovery output (the last JSON array in it) and
// returns the only site's id.
func singleSiteID(output string) (string, error) {
	start, end := strings.LastIndex(output, "["), strings.LastIndex(output, "]")
	if start < 0 || end <= start {
		return "", fmt.Errorf("no site list in NICo REST response: %q", strings.TrimSpace(output))
	}
	var sites []nico.MachineFlowSite
	if err := json.Unmarshal([]byte(output[start:end+1]), &sites); err != nil {
		return "", fmt.Errorf("parse NICo site list: %w", err)
	}
	switch len(sites) {
	case 0:
		return "", fmt.Errorf("has no NICo site")
	case 1:
		if sites[0].ID == "" {
			return "", fmt.Errorf("site %q has no id", sites[0].Name)
		}
		return sites[0].ID, nil
	}
	names := make([]string, 0, len(sites))
	for _, s := range sites {
		names = append(names, fmt.Sprintf("%s=%s", s.Name, s.ID))
	}
	return "", fmt.Errorf("has %d NICo sites (%s)", len(sites), strings.Join(names, ", "))
}

// withNICoSite fills the organization, site-id, node-type and site-prefix
// placeholders in the DH values files.
func withNICoSite(values []string, site NICoSite) []string {
	out := make([]string, len(values))
	for i, v := range values {
		v = strings.ReplaceAll(v, nicoOrgPlaceholder, site.Organization)
		v = strings.ReplaceAll(v, nicoSiteIDPlaceholder, site.SiteID)
		v = strings.ReplaceAll(v, nicoNodeTypePlaceholder, site.NodeType)
		out[i] = strings.ReplaceAll(v, nicoSitePrefixPlaceholder, site.SitePrefix)
	}
	return out
}
