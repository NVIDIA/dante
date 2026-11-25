// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"encoding/json"
	"fmt"
)

// AudienceScopeName names the client scope that adds the site audience.
func AudienceScopeName(audience string) string { return audience + "-audience" }

type realmScope struct {
	Name            string           `json:"name"`
	Protocol        string           `json:"protocol"`
	ProtocolMappers []map[string]any `json:"protocolMappers,omitempty"`
}

type realmClient struct {
	ClientID                  string           `json:"clientId"`
	Enabled                   bool             `json:"enabled"`
	PublicClient              bool             `json:"publicClient"`
	ServiceAccountsEnabled    bool             `json:"serviceAccountsEnabled"`
	StandardFlowEnabled       bool             `json:"standardFlowEnabled"`
	DirectAccessGrantsEnabled bool             `json:"directAccessGrantsEnabled"`
	ClientAuthenticatorType   string           `json:"clientAuthenticatorType"`
	Secret                    string           `json:"secret"`
	DefaultClientScopes       []string         `json:"defaultClientScopes"`
	ProtocolMappers           []map[string]any `json:"protocolMappers"`
}

// realmJSON renders the Keycloak realm that keycloak.sh imports: an ES256
// default signing key (the DSX Event Bus auth callout accepts only ES256
// access tokens), the client scopes, an audience scope, and one confidential
// client-credentials client for each name in secrets, with that secret.
func realmJSON(req Request, secrets map[string]string) ([]byte, error) {
	sslRequired := "external"
	if req.HTTPIssuer {
		// Keycloak otherwise answers "HTTPS required" to clients outside private address ranges.
		sslRequired = "none"
	}
	audienceScope := AudienceScopeName(req.Audience)
	scopes := []realmScope{}
	for _, name := range req.ClientScopes {
		scopes = append(scopes, realmScope{Name: name, Protocol: "openid-connect"})
	}
	scopes = append(scopes, realmScope{Name: audienceScope, Protocol: "openid-connect", ProtocolMappers: []map[string]any{{
		"name": "audience", "protocol": "openid-connect", "protocolMapper": "oidc-audience-mapper",
		"config": map[string]string{"included.custom.audience": req.Audience, "access.token.claim": "true", "introspection.token.claim": "true"},
	}}})
	defaultScopes := append(append([]string(nil), req.ClientScopes...), audienceScope)
	clients := []realmClient{}
	for _, name := range sortedKeys(secrets) {
		if secrets[name] == "" {
			return nil, fmt.Errorf("client %s in the Keycloak realm has no secret", name)
		}
		clients = append(clients, realmClient{
			ClientID: name, Enabled: true, ServiceAccountsEnabled: true, ClientAuthenticatorType: "client-secret",
			Secret: secrets[name], DefaultClientScopes: defaultScopes,
			// The client_id claim, as Keycloak's service_account scope adds it.
			ProtocolMappers: []map[string]any{{
				"name": "client_id", "protocol": "openid-connect", "protocolMapper": "oidc-usersessionmodel-note-mapper",
				"config": map[string]string{"user.session.note": "client_id", "claim.name": "client_id", "jsonType.label": "String",
					"access.token.claim": "true", "id.token.claim": "true", "introspection.token.claim": "true"},
			}},
		})
	}
	return json.Marshal(map[string]any{
		"realm": req.Realm, "enabled": true, "sslRequired": sslRequired, "defaultSignatureAlgorithm": "ES256",
		"components": map[string]any{"org.keycloak.keys.KeyProvider": []map[string]any{{
			"name": "dante-es256", "providerId": "ecdsa-generated", "subComponents": map[string]any{},
			"config": map[string][]string{"priority": {"200"}, "enabled": {"true"}, "active": {"true"}, "ecdsaEllipticCurveKey": {"P-256"}},
		}}},
		"clientScopes": scopes,
		"clients":      clients,
	})
}
