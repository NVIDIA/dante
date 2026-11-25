// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package local_identity runs a lab secret store (OpenBao) and OpenID Connect
// provider (Keycloak) on a target host and seeds them for a DSX OS site whose
// rendered applications point spec.vault and spec.authServices at them.
package local_identity

import (
	"encoding/json"
	"fmt"
	"net"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	local_identity_types "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity/types"
)

// Ports are fixed so rendered site manifests can name the endpoints before the
// services exist. OpenBao serves TLS on 8200; Keycloak issues tokens over
// HTTPS on 8543 and serves JWKS over HTTP on 8580.
const (
	OpenBaoTLSPort   = 8200
	KeycloakTLSPort  = 8543
	KeycloakHTTPPort = 8580
)

var (
	pinnedImage = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(:[0-9]+)?/[a-z0-9._/-]+(:[A-Za-z0-9._-]+)?@sha256:[0-9a-f]{64}$`)
	simpleName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	mountPath   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)
)

// Request describes one local identity deployment and its seed.
type Request struct {
	Address       string
	DataDir       string
	OpenBaoImage  string
	KeycloakImage string
	// Namespace is the OpenBao namespace the site's applications use; empty
	// selects the root namespace.
	Namespace    string
	Realm        string
	Audience     string
	ClientScopes []string
	Clients      []string
	TransitKeys  []TransitKey
	Policies     map[string]string
	Plan         SeedPlan
	// NGCAPIKey fills plan fields of kind ngc_api_key. It is never copied into results.
	NGCAPIKey string `json:"-"`
	// Overwrite replaces KV entries that already exist; by default a rerun keeps them.
	Overwrite bool
	// HTTPIssuer makes Keycloak's plain-HTTP listener its public address, so
	// tokens carry an http:// issuer. For private networks only: for site applications that do
	// strict OpenID Connect discovery and cannot be given the lab CA.
	HTTPIssuer         bool
	WaitTimeoutSeconds int
	// PKIMounts, Certificates and ClusterTrust set up the store's trust for a
	// site cluster after the seed; see trust.go.
	PKIMounts    []PKIMount
	Certificates []Certificate
	ClusterTrust *ClusterTrust
}

// TransitKey is an OpenBao transit key created when absent.
type TransitKey = local_identity_types.TransitKey

// SeedPlan lists the secrets a rendered site reads. Each field names how its
// value is produced, as "kind" or "kind:argument"; a trailing "?" marks a
// value that was derived by guesswork and should be reviewed.
type SeedPlan struct {
	Secrets []SeedSecret `json:"secrets"`
	Review  []string     `json:"review,omitempty"`
}

// SeedSecret is one KV entry.
type SeedSecret struct {
	Type   string            `json:"type"`
	Mount  string            `json:"mount"`
	Path   string            `json:"path"`
	Fields map[string]string `json:"fields"`
}

// Result is safe to store in workflow results: it carries endpoints and
// counts, never credentials.
type Result = local_identity_types.Result

// ParseSeedPlan reads a plan in the JSON format the site seed planner writes.
func ParseSeedPlan(data []byte) (SeedPlan, error) {
	var plan SeedPlan
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	if err := decoder.Decode(&plan); err != nil {
		return plan, fmt.Errorf("seed plan is not valid JSON: %w", err)
	}
	if decoder.More() {
		return plan, fmt.Errorf("seed plan has data after its JSON object")
	}
	return plan, plan.Validate()
}

// Validate checks every entry and value kind without generating anything.
func (p SeedPlan) Validate() error {
	seen, versions := map[string]bool{}, map[string]string{}
	for i, secret := range p.Secrets {
		where := fmt.Sprintf("seed plan secret %d (%s/%s)", i, secret.Mount, secret.Path)
		if secret.Type != "kv-v1" && secret.Type != "kv-v2" {
			return fmt.Errorf("%s: type must be kv-v1 or kv-v2", where)
		}
		if !mountPath.MatchString(secret.Mount) || !mountPath.MatchString(secret.Path) || strings.Contains(secret.Mount+"/"+secret.Path, "..") {
			return fmt.Errorf("%s: mount and path must be relative slash-separated names", where)
		}
		if version, ok := versions[secret.Mount]; ok && version != secret.Type {
			return fmt.Errorf("%s: mount %s has entries of %s and %s", where, secret.Mount, version, secret.Type)
		}
		versions[secret.Mount] = secret.Type
		key := secret.Mount + "\x00" + secret.Path
		if seen[key] {
			return fmt.Errorf("%s: duplicate entry", where)
		}
		seen[key] = true
		if len(secret.Fields) == 0 {
			return fmt.Errorf("%s: no fields", where)
		}
		for field, kind := range secret.Fields {
			if strings.TrimSpace(field) == "" {
				return fmt.Errorf("%s: empty field name", where)
			}
			if err := validateKind(kind); err != nil {
				return fmt.Errorf("%s field %s: %w", where, field, err)
			}
		}
	}
	return nil
}

// Mounts returns the KV mounts the plan needs, by KV version.
func (p SeedPlan) Mounts() map[string]int {
	mounts := map[string]int{}
	for _, secret := range p.Secrets {
		version := 2
		if secret.Type == "kv-v1" {
			version = 1
		}
		mounts[secret.Mount] = version
	}
	return mounts
}

// ClientsFromPlan names the Keycloak clients the plan's
// services/dsx/clients/<name> mounts and keycloak_client_secret fields expect.
func (p SeedPlan) ClientsFromPlan() []string {
	set := map[string]bool{}
	for _, secret := range p.Secrets {
		if strings.HasPrefix(secret.Mount, "services/dsx/clients/") {
			set[path.Base(secret.Mount)] = true
		}
		for _, kind := range secret.Fields {
			name, arg := splitKind(kind)
			if name == "keycloak_client_secret" && arg != "" {
				set[arg] = true
			}
		}
	}
	return sortedKeys(set)
}

// ValidateRequest validates a complete request before any connection is made.
func ValidateRequest(req Request) error {
	if ip := net.ParseIP(req.Address); ip == nil || ip.To4() == nil {
		return fmt.Errorf("local identity address must be an IPv4 address on the target host")
	}
	// The same rule as destroy-local-identity's, so every deployment can be removed.
	if err := ValidateDestroyRequest(DestroyRequest{DataDir: req.DataDir}); err != nil {
		return err
	}
	for name, image := range map[string]string{"openbao_image": req.OpenBaoImage, "keycloak_image": req.KeycloakImage} {
		if !pinnedImage.MatchString(image) {
			return fmt.Errorf("local identity %s must be pinned by digest (repository[:tag]@sha256:<64 hex>)", name)
		}
	}
	if req.Namespace != "" && !simpleName.MatchString(req.Namespace) {
		return fmt.Errorf("local identity namespace %q is not a simple name", req.Namespace)
	}
	for label, value := range map[string]string{"realm": req.Realm, "audience": req.Audience} {
		if !simpleName.MatchString(value) {
			return fmt.Errorf("local identity %s %q is not a simple name", label, value)
		}
	}
	for _, list := range [][]string{req.ClientScopes, req.Clients} {
		for _, name := range list {
			if !simpleName.MatchString(name) {
				return fmt.Errorf("local identity name %q is not a simple name", name)
			}
		}
	}
	for _, key := range req.TransitKeys {
		if !simpleName.MatchString(key.Name) {
			return fmt.Errorf("transit key name %q is not a simple name", key.Name)
		}
		switch key.Type {
		case "rsa-2048", "rsa-3072", "rsa-4096", "ecdsa-p256", "ecdsa-p384", "ed25519", "aes256-gcm96":
		default:
			return fmt.Errorf("transit key %s has unsupported type %q", key.Name, key.Type)
		}
	}
	folded := map[string]bool{}
	for name, rules := range req.Policies {
		// OpenBao compares policy names without case: Default is its default policy, which every token gets.
		lower := strings.ToLower(name)
		if !simpleName.MatchString(name) || lower == "root" || lower == "default" || folded[lower] {
			return fmt.Errorf("policy name %q is not allowed (root and default, in any case, and names that differ only in case)", name)
		}
		folded[lower] = true
		if strings.TrimSpace(rules) == "" {
			return fmt.Errorf("policy %s has no rules", name)
		}
	}
	if req.WaitTimeoutSeconds < 30 || req.WaitTimeoutSeconds > 3600 {
		return fmt.Errorf("local identity wait_timeout_seconds must be between 30 and 3600")
	}
	if err := req.Plan.Validate(); err != nil {
		return err
	}
	// The task's own mount holds the shared values: a plan entry there could replace a client secret.
	if _, ok := req.Plan.Mounts()[identityMount]; ok {
		return fmt.Errorf("seed plan entries may not use the mount %s, which the task keeps for itself", identityMount)
	}
	for _, c := range req.Certificates {
		if c.KVMount == identityMount {
			return fmt.Errorf("certificate %s may not use the mount %s, which the task keeps for itself", c.CommonName, identityMount)
		}
	}
	// Certificate entries are KV v2: a plan must not declare their mounts otherwise.
	kvV2 := map[string]bool{}
	for _, c := range req.Certificates {
		kvV2[c.KVMount] = true
	}
	for mount, version := range req.Plan.Mounts() {
		if kvV2[mount] && version != 2 {
			return fmt.Errorf("seed plan mount %s must be kv-v2: the task writes KV v2 entries there", mount)
		}
	}
	if slices.Contains(req.ClientScopes, AudienceScopeName(req.Audience)) {
		return fmt.Errorf("client scope %s is the audience scope the task creates; remove it from client_scopes", AudienceScopeName(req.Audience))
	}
	if err := validateTrust(req); err != nil {
		return err
	}
	for _, secret := range req.Plan.Secrets {
		for field, kind := range secret.Fields {
			if name, _ := splitKind(kind); name == "ngc_api_key" && strings.TrimSpace(req.NGCAPIKey) == "" {
				return fmt.Errorf("seed plan %s/%s field %s needs an NGC API key", secret.Mount, secret.Path, field)
			}
		}
	}
	return nil
}

// PlannedResult returns the endpoints a request will serve.
func PlannedResult(req Request) Result {
	clients := mergeNames(req.Clients, req.Plan.ClientsFromPlan())
	transit := make([]string, 0, len(req.TransitKeys))
	for _, key := range req.TransitKeys {
		transit = append(transit, key.Name)
	}
	issuerBase := fmt.Sprintf("https://%s:%d/realms/%s", req.Address, KeycloakTLSPort, req.Realm)
	if req.HTTPIssuer {
		issuerBase = fmt.Sprintf("http://%s:%d/realms/%s", req.Address, KeycloakHTTPPort, req.Realm)
	}
	result := Result{
		Address:      req.Address,
		VaultAddress: fmt.Sprintf("https://%s:%d", req.Address, OpenBaoTLSPort),
		Namespace:    req.Namespace,
		Realm:        req.Realm,
		Audience:     req.Audience,
		IssuerURL:    issuerBase,
		JWKSURL:      fmt.Sprintf("http://%s:%d/realms/%s/protocol/openid-connect/certs", req.Address, KeycloakHTTPPort, req.Realm),
		TokenURL:     issuerBase + "/protocol/openid-connect/token",
		CAPath:       path.Join(req.DataDir, "pki", "ca.pem"),
		Clients:      clients,
		TransitKeys:  transit,
		Review:       append([]string(nil), req.Plan.Review...),
	}
	for _, m := range req.PKIMounts {
		result.PKIMounts = append(result.PKIMounts, m.Path)
	}
	for _, c := range req.Certificates {
		result.Certificates = append(result.Certificates, c.KVMount+"/"+c.KVPath)
	}
	if req.ClusterTrust != nil {
		result.ClusterTrustMount = trustMount(*req.ClusterTrust)
	}
	return result
}

var supportedKinds = map[string]bool{
	"literal": true, "random_password": true, "random_hex32": true, "random_base64_32": true,
	"ngc_api_key": true, "keycloak_client_secret": true, "ssh_host_key": true, "transit_kid": true,
	"nkey": true,
}

func validateKind(kind string) error {
	name, arg := splitKind(kind)
	if name == "" {
		return fmt.Errorf("empty value kind")
	}
	if !supportedKinds[name] {
		return fmt.Errorf("value kind %q is not supported (supported: %s)", name, strings.Join(sortedKeys(supportedKinds), ", "))
	}
	switch name {
	case "nkey":
		if _, _, _, err := splitNKey(arg); err != nil {
			return err
		}
	case "keycloak_client_secret", "transit_kid":
		if !simpleName.MatchString(arg) {
			return fmt.Errorf("value kind %s needs a simple name argument", name)
		}
	case "ssh_host_key":
		if arg != "" && arg != "private" && arg != "public" {
			return fmt.Errorf("ssh_host_key argument must be private or public")
		}
	}
	return nil
}

func splitKind(kind string) (string, string) {
	name, arg, _ := strings.Cut(strings.TrimSuffix(strings.TrimSpace(kind), "?"), ":")
	return name, arg
}

func mergeNames(lists ...[]string) []string {
	set := map[string]bool{}
	for _, list := range lists {
		for _, name := range list {
			set[name] = true
		}
	}
	return sortedKeys(set)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
