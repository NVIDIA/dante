// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// vaultPathMatches reports whether a Vault policy path pattern covers path: "+" matches one segment, and a trailing
// "*" matches any suffix.
func vaultPathMatches(pattern, path string) bool {
	prefix := strings.HasSuffix(pattern, "*")
	ps, xs := strings.Split(strings.TrimSuffix(pattern, "*"), "/"), strings.Split(path, "/")
	if len(xs) < len(ps) || !prefix && len(xs) != len(ps) {
		return false
	}
	for i, p := range ps {
		if prefix && i == len(ps)-1 {
			return strings.HasPrefix(strings.Join(xs[i:], "/"), p)
		}
		if p != "+" && p != xs[i] {
			return false
		}
	}
	return true
}

var policyRule = regexp.MustCompile(`path "([^"]+)" \{ capabilities = \[([^\]]*)\] \}`)

// Each CSC role of the example has its own narrow policy. These are the Vault calls the rendered SBOM's consumers
// make with each role (seen on a live site, 2026-11-24): every one must be allowed, and a role must not read what
// only another consumer needs. A missing path showed up as "403 permission denied" (the event-bus Issuer's sign,
// dsx-identity-keys' client credentials).
func TestDsxOsSimNcpdkExamplePoliciesCoverEachRolesCalls(t *testing.T) {
	data, err := os.ReadFile("../../../docs/examples/dsx/dsx-os-sim-ncpdk/dante.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Tasks struct {
			Identity struct {
				Policies     map[string]string `yaml:"policies"`
				ClusterTrust struct {
					Policies     []string `yaml:"policies"`
					RoleBindings map[string]struct {
						Policies []string `yaml:"policies"`
					} `yaml:"role_bindings"`
				} `yaml:"cluster_trust"`
			} `yaml:"deploy-local-identity"`
		} `yaml:"tasks"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	identity := doc.Tasks.Identity
	allowed := func(role, capability, path string) bool {
		binding, ok := identity.ClusterTrust.RoleBindings[role]
		if !ok {
			t.Fatalf("no role binding for %s", role)
		}
		for _, name := range append(append([]string{}, identity.ClusterTrust.Policies...), binding.Policies...) {
			hcl, ok := identity.Policies[name]
			if !ok {
				t.Fatalf("role %s names undefined policy %s", role, name)
			}
			for _, rule := range policyRule.FindAllStringSubmatch(hcl, -1) {
				if vaultPathMatches(rule[1], path) && strings.Contains(rule[2], `"`+capability+`"`) {
					return true
				}
			}
		}
		return false
	}
	for _, call := range []struct{ role, capability, path string }{
		{"vault-secrets-reader", "read", "kv/components/data/cnpg-shared/carbide-db-credentials"},
		{"vault-secrets-reader", "read", "kv/ngc/data/dsx/api-key/forge-pull-secret"},
		{"vault-secrets-reader", "read", "kv/ssl-certificate/data/dev-dsx-nvidia-com"},
		{"vault-secrets-reader", "read", "services/dsx/clients/carbide-event-bus/issue/creds"},
		{"dsx-identity-keys", "read", "services/dsx/clients/dsx-identity-keys/issue/creds"},
		{"dsx-identity-keys", "read", "kv/components/data/dsx-identity-keys/active-kid"},
		{"dsx-identity-keys", "read", "transit/export/signing-key/dsx-identity-keys"},
		{"dsx-identity-server", "update", "pki_int/staging-dsx-nvidia-com/root/sign-intermediate"},
		{"cert-manager-pki", "update", "pki/dev-dsx-nvidia-com/sign/dsx-dev-pki-backend-role"},
		{"event-bus-mtls-issuer", "update", "pki/dev-dsx-nvidia-com/sign/dsx-dev-pki-backend-role"},
		{"event-bus-mtls-issuer", "update", "auth/token/renew-self"},
	} {
		if !allowed(call.role, call.capability, call.path) {
			t.Errorf("role %s may not %s %s", call.role, call.capability, call.path)
		}
	}
	for _, call := range []struct{ role, capability, path string }{
		{"event-bus-mtls-issuer", "read", "kv/components/data/cnpg-shared/carbide-db-credentials"},
		{"dsx-identity-keys", "read", "services/dsx/clients/carbide-event-bus/issue/creds"},
		{"cert-manager-pki", "update", "pki_int/staging-dsx-nvidia-com/root/sign-intermediate"},
	} {
		if allowed(call.role, call.capability, call.path) {
			t.Errorf("role %s may %s %s, which only another consumer needs", call.role, call.capability, call.path)
		}
	}
}
