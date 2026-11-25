// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"strings"
)

// ConfigureDevelopmentAuth grants a Keycloak service account development-only
// provider and tenant roles for one NICo organization. It never writes NICo's
// application database.
func (c Client) ConfigureDevelopmentAuth(req DevelopmentAuthRequest) error {
	if !c.remote {
		return fmt.Errorf("NICo development authentication requires a remote client")
	}
	organization := strings.TrimSpace(req.Organization)
	clientID := strings.TrimSpace(req.ClientID)
	adminUser := strings.TrimSpace(req.AdminUser)
	if !safeSiteValue.MatchString(organization) {
		return fmt.Errorf("NICo development auth organization must match [A-Za-z0-9][A-Za-z0-9._-]*")
	}
	if !safeSiteValue.MatchString(clientID) {
		return fmt.Errorf("NICo development auth client ID must match [A-Za-z0-9][A-Za-z0-9._-]*")
	}
	if adminUser == "" || req.AdminPassword == "" {
		return fmt.Errorf("NICo development auth Keycloak administrator credentials are required")
	}
	script := fmt.Sprintf(`
keycloak_pod="$(kubectl get pods -n nico-rest -l app=keycloak -o jsonpath='{.items[0].metadata.name}')"
[ -n "${keycloak_pod}" ] || { echo 'Keycloak pod is unavailable' >&2; exit 1; }
kcadm() { kubectl exec -n nico-rest "${keycloak_pod}" -- /opt/keycloak/bin/kcadm.sh "$@"; }
kcadm config credentials --server http://127.0.0.1:8080 --realm master --user %s --password %s >/dev/null
client_uuid="$(kcadm get clients -r nico -q clientId=%s --fields id --format csv --noquotes | tr -d '\r' | head -1)"
[ -n "${client_uuid}" ] || { echo 'development Keycloak client was not found' >&2; exit 1; }
service_user="$(kcadm get "clients/${client_uuid}/service-account-user" -r nico --fields id --format csv --noquotes | tr -d '\r' | head -1)"
[ -n "${service_user}" ] || { echo 'development Keycloak service account was not found' >&2; exit 1; }
for role in %s %s; do
  if ! kcadm get roles -r nico --fields name --format csv --noquotes | tr -d '\r' | grep -Fxq "${role}"; then
    kcadm create roles -r nico -s "name=${role}" >/dev/null
  fi
  kcadm add-roles -r nico --uid "${service_user}" --rolename "${role}" >/dev/null
done
`, shellQuote(adminUser), shellQuote(req.AdminPassword), shellQuote(clientID),
		shellQuote(organization+":NICO_PROVIDER_ADMIN"), shellQuote(organization+":NICO_TENANT_ADMIN"))
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), nil); err != nil {
		return fmt.Errorf("configure NICo development identity through Keycloak: %w", err)
	}
	return nil
}

// RestartRESTAPI reloads the rendered authentication ConfigMap after Helm
// updates it. The upstream chart does not currently checksum that ConfigMap in
// the Deployment pod template.
func (c Client) RestartRESTAPI() error {
	return c.RestartRESTAPIWithTimeout(600)
}

// RestartRESTAPIWithTimeout reloads authentication within the release's
// configured readiness deadline. Nonpositive values select the 600-second default.
func (c Client) RestartRESTAPIWithTimeout(timeoutSeconds int) error {
	if !c.remote {
		return fmt.Errorf("restarting NICo REST requires a remote client")
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 600
	}
	script := fmt.Sprintf(`
kubectl rollout restart deployment/nico-rest-api -n nico-rest
kubectl rollout status deployment/nico-rest-api -n nico-rest --timeout=%ds
`, timeoutSeconds)
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), nil); err != nil {
		return fmt.Errorf("restart NICo REST API after development auth configuration: %w", err)
	}
	return nil
}
