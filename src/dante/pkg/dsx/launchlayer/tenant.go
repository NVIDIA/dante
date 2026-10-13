// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// TenantRequest describes the LaunchLayer tenant (tenant-mgmt org) that
// owns instance requests. Quota grants per instance type are added later by
// the tasks that submit requests (provision-vmaas-tenant-worker,
// provision-vmaas-vm).
type TenantRequest struct {
	OrgID        string
	OrgName      string
	CSCNamespace string
}

// DefaultTenantOrgID is the org the VMaaS request tasks default to.
const DefaultTenantOrgID = "ncx"

// EnsureTenant creates the tenant in tenant-mgmt (POST /v1/tenants) when
// it does not exist yet. tenant-mgmt starts empty on a fresh deployment
// and compute-api refuses requests from an unknown org, so this runs once
// LaunchLayer CSC is up, before any instance request. Idempotent.
func EnsureTenant(client nico.Client, req TenantRequest) error {
	if strings.TrimSpace(req.OrgID) == "" {
		req.OrgID = DefaultTenantOrgID
	}
	if strings.TrimSpace(req.OrgName) == "" {
		req.OrgName = req.OrgID
	}
	if strings.TrimSpace(req.CSCNamespace) == "" {
		req.CSCNamespace = "launchlayer-csc"
	}
	if err := client.RunScript(ensureTenantScript, map[string]string{
		"DANTE_TENANT_ORG_ID":   req.OrgID,
		"DANTE_TENANT_ORG_NAME": req.OrgName,
		"DANTE_CSC_NAMESPACE":   req.CSCNamespace,
	}); err != nil {
		return fmt.Errorf("launchlayer.EnsureTenant: %s: %w", req.OrgID, err)
	}
	return nil
}

const ensureTenantScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
ip="$(microk8s kubectl -n "${DANTE_CSC_NAMESPACE}" get svc tenant-mgmt -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true)"
[ -n "$ip" ] || { echo "PRECONDITION FAILED: tenant-mgmt Service missing in ${DANTE_CSC_NAMESPACE} (deploy-launch-layer-csc)" >&2; exit 1; }
api="http://$ip:8080"
if curl -s -m 20 "$api/v1/tenants" | python3 -c '
import json, sys
sys.exit(0 if any(t.get("org_id") == sys.argv[1] for t in (json.load(sys.stdin).get("data") or [])) else 1)
' "${DANTE_TENANT_ORG_ID}"; then
  echo "tenant ${DANTE_TENANT_ORG_ID} already exists in tenant-mgmt"
  exit 0
fi
body="$(python3 -c '
import json, sys
print(json.dumps({"org_id": sys.argv[1], "org_name": sys.argv[2], "enabled": True, "tenant_message": "created by dante"}))
' "${DANTE_TENANT_ORG_ID}" "${DANTE_TENANT_ORG_NAME}")"
echo "creating tenant ${DANTE_TENANT_ORG_ID}: POST $api/v1/tenants $body"
resp="$(curl -s -m 30 -w '\n%{http_code}' -X POST -H 'Content-Type: application/json' --data-binary "$body" "$api/v1/tenants")"
code="${resp##*$'\n'}"
case "$code" in 2*) ;; *) echo "POSTCONDITION FAILED: POST $api/v1/tenants -> HTTP $code: ${resp%$'\n'*}" >&2; exit 1 ;; esac
curl -s -m 20 "$api/v1/tenants" | python3 -c '
import json, sys
ok = any(t.get("org_id") == sys.argv[1] for t in (json.load(sys.stdin).get("data") or []))
print("tenant %s %s" % (sys.argv[1], "present" if ok else "MISSING after create"))
sys.exit(0 if ok else 1)
' "${DANTE_TENANT_ORG_ID}"
`
