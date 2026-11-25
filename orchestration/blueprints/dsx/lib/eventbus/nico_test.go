// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"os/exec"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestNICoEventBusScriptsParse(t *testing.T) {
	for name, script := range map[string]string{"wire": wireNICoScript, "values": nicoEventBusValuesScript} {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, "%s: %s", name, string(out))
	}
}

// The wiring must mirror dsx-sbom's nico-core integration: the credential is
// read by nico-api from a Vault-synced Secret in the credential shape NICo
// parses, the Helm upgrade only touches the nico-api keys it owns
// (--reuse-values), and success is NICo actually authenticating on the bus.
func TestWireNICoScriptContract(t *testing.T) {
	for _, want := range []string{
		"vaultAuthRef: vault-secrets-operator-system/vault-dgxc-dsx-auth",
		`printf "{DsxExchangeEventBus={username=%q,password=%q}}"`,
		"CARBIDE_STATIC_CREDENTIAL__MQTT_AUTH_BY_CREDENTIAL_TYPE",
		"CARBIDE_CREDENTIALS_ENV_ENABLED",
		`auth_mode=\"oauth2\"`,
		`scopes=[\"mqtt\"]`,
		"--reuse-values",
		"rollout status deployment/nico-api",
		`grep -q "\"azp\":\"${client_id}\"" "$callout_log"`,
		`--since-time="$since_time"`,
		"DANTE_NICO_EVENT_BUS_CHANGED=",
	} {
		assert.Assert(t, strings.Contains(wireNICoScript, want), "missing %q", want)
	}
	// The client secret must never be echoed.
	assert.Assert(t, !strings.Contains(wireNICoScript, `echo "$client_secret"`))
	assert.Assert(t, !strings.Contains(wireNICoScript, "set -x"))
}

func TestWireNICoRequestDefaults(t *testing.T) {
	r := WireNICoRequest{}.withDefaults()
	assert.Equal(t, r.Release, "nico")
	assert.Equal(t, r.Namespace, "nico-system")
	assert.Equal(t, r.ClientID, NICoEventBusClientID)
	assert.Equal(t, r.MQTTEndpoint, DefaultNICoEventBusMQTTEndpoint)
	assert.Equal(t, r.MQTTPort, DefaultNICoEventBusMQTTPort)
	assert.Equal(t, r.TimeoutSeconds, 300)
}

func TestMarkerValue(t *testing.T) {
	out := "noise\nDANTE_NICO_EVENT_BUS_VALUES={\"dsxExchangeEventBusConfig\":\"{enabled=true}\"}\nDANTE_NICO_EVENT_BUS_CHANGED=true\n"
	assert.Equal(t, markerValue(out, "DANTE_NICO_EVENT_BUS_CHANGED"), "true")
	assert.Equal(t, markerValue(out, "DANTE_NICO_EVENT_BUS_VALUES"), `{"dsxExchangeEventBusConfig":"{enabled=true}"}`)
	assert.Equal(t, markerValue(out, "MISSING"), "")
}

// Tokens for the bus must be minted under the in-cluster Keycloak host so
// their issuer matches what the auth-callout trusts; both the NICo wiring and
// the validation's host-side round trip go through the same constant.
func TestBusTokensUseTheClusterKeycloakIssuer(t *testing.T) {
	assert.Assert(t, strings.Contains(wireNICoScript, `token_url="http://${DANTE_EVENT_BUS_KEYCLOAK_HOST}/realms/${REALM}/protocol/openid-connect/token"`))
	assert.Assert(t, strings.Contains(validateEventBusScript, `-H 'Host: ${KC_HOST}'`))
	assert.Assert(t, strings.Contains(validateEventBusScript, "keycloak_client_secret event-bus launchlayer"))
	assert.Assert(t, strings.Contains(wireNICoScript, `keycloak_client_secret "$REALM" "$client_id"`))
	assert.Equal(t, KeycloakClusterHost, "keycloak.nico-rest.svc.cluster.local:8082")
}
