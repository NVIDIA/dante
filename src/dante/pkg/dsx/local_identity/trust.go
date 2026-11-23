// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	local_identity_types "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity/types"
)

//go:embed lab_ca.sh
var labCAScript string

//go:embed cluster_keys.sh
var clusterKeysScript string

var (
	trustPath = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*(/[a-z0-9][a-z0-9_.-]*)*$`)
	dnsName   = regexp.MustCompile(`^(\*\.)?[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
	ttlValue  = regexp.MustCompile(`^[0-9]+[smhd]$`)
	// hclPathBlock is a path block's quoted label in an HCL policy without comments.
	hclPathBlock = regexp.MustCompile(`\bpath\s*("(?:[^"\\]|\\.)*")\s*=?\s*\{`)
	hclPathWord  = regexp.MustCompile(`\bpath\b`)
	hclQuoted    = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
)

// policyPaths returns the path labels of an ACL policy in HCL or JSON
// syntax. It fails on a policy it cannot read, so a check of the labels
// cannot pass by mistake.
func policyPaths(rules string) ([]string, error) {
	text := strings.TrimSpace(rules)
	// OpenBao also accepts a base64-encoded policy; the task reads only plain HCL or JSON.
	if decoded, err := base64.StdEncoding.DecodeString(text); err == nil && len(decoded) > 0 {
		return nil, fmt.Errorf("the policy is base64-encoded; give it as plain HCL or JSON")
	}
	if strings.HasPrefix(text, "{") {
		var doc map[string]json.RawMessage
		if err := json.Unmarshal([]byte(text), &doc); err != nil {
			return nil, fmt.Errorf("the JSON policy cannot be read: %w", err)
		}
		var blocks []map[string]json.RawMessage
		var one map[string]json.RawMessage
		if raw, ok := doc["path"]; !ok {
			return nil, nil
		} else if err := json.Unmarshal(raw, &one); err == nil {
			blocks = append(blocks, one)
		} else if err := json.Unmarshal(raw, &blocks); err != nil {
			return nil, fmt.Errorf("the JSON policy's path is neither an object nor a list of objects")
		}
		var labels []string
		for _, block := range blocks {
			for label := range block {
				labels = append(labels, label)
			}
		}
		return labels, nil
	}
	code := hclCode(text)
	blocks := hclPathBlock.FindAllStringSubmatch(code, -1)
	// Every path keyword outside a quoted string must start a block the matcher read.
	if len(blocks) != len(hclPathWord.FindAllString(hclQuoted.ReplaceAllString(code, `""`), -1)) {
		return nil, fmt.Errorf("a path rule of the HCL policy cannot be read")
	}
	labels := make([]string, 0, len(blocks))
	for _, block := range blocks {
		label, err := strconv.Unquote(block[1])
		if err != nil {
			return nil, fmt.Errorf("the HCL path %s cannot be read", block[1])
		}
		labels = append(labels, label)
	}
	return labels, nil
}

// hclCode returns an HCL text with its comments (#, // and /* */) blanked
// out and its quoted strings kept.
func hclCode(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '"':
			j := i + 1
			for j < len(text) && text[j] != '"' && text[j] != '\n' {
				if text[j] == '\\' {
					j++
				}
				j++
			}
			end := min(j+1, len(text))
			out.WriteString(text[i:end])
			i = end - 1
		case c == '#' || (c == '/' && i+1 < len(text) && text[i+1] == '/'):
			for i < len(text) && text[i] != '\n' {
				i++
			}
			out.WriteByte('\n')
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				return out.String()
			}
			i += end + 3
			out.WriteByte(' ')
		default:
			out.WriteByte(c)
		}
	}
	return out.String()
}

// tokenSelfService are the auth paths a login may use on its own token.
var tokenSelfService = map[string]bool{"auth/token/lookup-self": true, "auth/token/renew-self": true, "auth/token/revoke-self": true}

// reachesStoreAdmin reports whether a policy path can match a path under
// sys/, auth/ or identity/, where a token could change policies, auth
// methods, roles or its own entity's policies and so give itself more access. A token's own self-service paths are allowed.
func reachesStoreAdmin(label string) bool {
	if tokenSelfService[label] {
		return false
	}
	literal, wildcard := label, false
	if i := strings.IndexAny(label, "*+"); i >= 0 {
		literal, wildcard = label[:i], true
	}
	for _, admin := range []string{"sys/", "auth/", "identity/"} {
		if strings.HasPrefix(literal+"/", admin) || (wildcard && strings.HasPrefix(admin, literal)) {
			return true
		}
	}
	return false
}

// matchesEveryMount reports whether a policy path is made only of wildcards,
// such as "*" or "+/*", and so covers the paths of every mount.
func matchesEveryMount(label string) bool {
	for _, segment := range strings.Split(strings.TrimSuffix(label, "*"), "/") {
		if segment != "" && segment != "+" {
			return false
		}
	}
	return true
}

// rolePolicies returns the policies a cluster-trust role grants: the shared
// ones and the role's own.
func rolePolicies(t ClusterTrust, role string) []string {
	return mergeNames(t.Policies, t.RoleBindings[role].Policies)
}

// PKIMount, Certificate, ClusterTrust and RoleBinding are the workflow
// settings; see local_identity_types.
type (
	PKIMount     = local_identity_types.PKIMount
	Certificate  = local_identity_types.Certificate
	ClusterTrust = local_identity_types.ClusterTrust
	RoleBinding  = local_identity_types.RoleBinding
)

func validateTrust(req Request) error {
	for _, m := range req.PKIMounts {
		if !trustPath.MatchString(m.Path) {
			return fmt.Errorf("pki mount path %q is not a mount path", m.Path)
		}
		if m.CA != "generate" && m.CA != "lab" {
			return fmt.Errorf("pki mount %s: ca must be generate or lab", m.Path)
		}
		if m.MaxTTL != "" && !ttlValue.MatchString(m.MaxTTL) {
			return fmt.Errorf("pki mount %s: max_ttl %q is not a duration such as 8760h", m.Path, m.MaxTTL)
		}
		for name := range m.Roles {
			if !simpleName.MatchString(name) {
				return fmt.Errorf("pki mount %s: role %q is not a simple name", m.Path, name)
			}
		}
	}
	for _, c := range req.Certificates {
		if !trustPath.MatchString(c.PKIMount) || !trustPath.MatchString(c.KVMount) || !trustPath.MatchString(c.KVPath) {
			return fmt.Errorf("certificate %s: pki_mount, kv_mount and kv_path must be mount paths", c.CommonName)
		}
		if !simpleName.MatchString(c.Role) {
			return fmt.Errorf("certificate %s: role %q is not a simple name", c.CommonName, c.Role)
		}
		for _, name := range append([]string{c.CommonName}, c.AltNames...) {
			if !dnsName.MatchString(name) {
				return fmt.Errorf("certificate name %q is not a DNS name", name)
			}
		}
		if c.TTL != "" && !ttlValue.MatchString(c.TTL) {
			return fmt.Errorf("certificate %s: ttl %q is not a duration", c.CommonName, c.TTL)
		}
	}
	if t := req.ClusterTrust; t != nil {
		if !path.IsAbs(t.KubeconfigPath) || strings.ContainsAny(t.KubeconfigPath, " \t\r\n'\"$`\\") {
			return fmt.Errorf("cluster trust kubeconfig_path must be an absolute path on the target")
		}
		if mount := trustMount(*t); !trustPath.MatchString(mount) {
			return fmt.Errorf("cluster trust mount %q is not a mount path; set mount or cluster_name", mount)
		}
		if len(t.Roles) == 0 {
			return fmt.Errorf("cluster trust needs at least one role")
		}
		for _, list := range [][]string{t.Roles, t.Policies} {
			for _, name := range list {
				if !simpleName.MatchString(name) {
					return fmt.Errorf("cluster trust name %q is not a simple name", name)
				}
			}
		}
		for _, role := range t.Roles {
			for _, name := range rolePolicies(*t, role) {
				if !simpleName.MatchString(name) {
					return fmt.Errorf("cluster trust role %s: policy name %q is not a simple name", role, name)
				}
				// The task checks only the policies it writes, so a role may grant no other policy.
				rules, defined := req.Policies[name]
				if !defined {
					return fmt.Errorf("cluster trust role %s: policy %s is not in policies; the task grants only policies it writes", role, name)
				}
				// A service-account login must not read or write the whole store.
				labels, err := policyPaths(rules)
				if err != nil {
					return fmt.Errorf("cluster trust role %s: policy %s: %w", role, name, err)
				}
				for _, label := range labels {
					if matchesEveryMount(label) {
						return fmt.Errorf("cluster trust role %s: policy %s grants path %q, which covers every mount; give the role a policy that names its own paths", role, name, label)
					}
					if reachesStoreAdmin(label) {
						return fmt.Errorf("cluster trust role %s: policy %s grants path %q, which reaches sys/, auth/ or identity/ and could change the store's policies or logins", role, name, label)
					}
				}
			}
		}
		if t.TTL != "" && !ttlValue.MatchString(t.TTL) {
			return fmt.Errorf("cluster trust ttl %q is not a duration", t.TTL)
		}
		// Every role is bound to service accounts: without a binding, any token of the cluster could use it.
		for _, role := range t.Roles {
			if _, ok := t.RoleBindings[role]; !ok {
				return fmt.Errorf("cluster trust role %s needs role_bindings.%s with bound_subject or bound_claims", role, role)
			}
		}
		for role, binding := range t.RoleBindings {
			if !slices.Contains(t.Roles, role) {
				return fmt.Errorf("cluster trust role_bindings names %q, which is not in roles", role)
			}
			// The binding must name service accounts: a claim every token shares, such as iss, binds nothing.
			if binding.BoundSubject == "" && binding.BoundClaims["sub"] == "" {
				return fmt.Errorf("cluster trust role %s: a binding needs bound_subject or a sub pattern in bound_claims", role)
			}
			// bound_subject is one exact service account.
			if s := binding.BoundSubject; s != "" && (!namesServiceAccounts(s) || strings.Contains(s, "*")) {
				return fmt.Errorf("cluster trust role %s: bound_subject must be system:serviceaccount:<namespace>:<name>", role)
			}
			if sub, ok := binding.BoundClaims["sub"]; ok && !namesServiceAccounts(sub) {
				return fmt.Errorf("cluster trust role %s: bound_claims sub must be system:serviceaccount:<namespace>:<name> with a namespace or name that has no *", role)
			}
			for claim, pattern := range binding.BoundClaims {
				// A pattern of only "*" and ":" (also after the service-account prefix) matches every token.
				rest := strings.TrimPrefix(strings.TrimSpace(pattern), "system:serviceaccount:")
				if strings.TrimSpace(claim) == "" || strings.Trim(rest, "*:") == "" {
					return fmt.Errorf("cluster trust role %s: bound_claims %s matches every service account", role, claim)
				}
			}
		}
	}
	return nil
}

// namesServiceAccounts reports whether a sub pattern starts with the
// service-account prefix and fixes its namespace or its name.
func namesServiceAccounts(pattern string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(pattern), "system:serviceaccount:")
	namespace, name, found := strings.Cut(rest, ":")
	if !ok || !found || namespace == "" || name == "" || strings.Contains(name, ":") {
		return false
	}
	return (namespace != "" && !strings.Contains(namespace, "*")) || (name != "" && !strings.Contains(name, "*"))
}

// trustMount is the cluster trust's auth mount: mount, or jwt/k8s/<cluster_name>.
func trustMount(t ClusterTrust) string {
	if t.Mount == "" && t.ClusterName != "" {
		return "jwt/k8s/" + t.ClusterName
	}
	return t.Mount
}

// clusterKeys is what cluster_keys.sh reads from the cluster's API server.
type clusterKeys struct {
	Issuer string `json:"issuer"`
	JWKS   struct {
		Keys []jwk `json:"keys"`
	} `json:"jwks"`
}

type jwk struct {
	Kty string `json:"kty"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// jwksToPEM converts the cluster's RSA service-account keys to PEM public
// keys, the form OpenBao's jwt_validation_pubkeys takes.
func jwksToPEM(keys []jwk) ([]string, error) {
	var out []string
	for _, k := range keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return nil, fmt.Errorf("service-account key modulus: %w", err)
		}
		e, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			return nil, fmt.Errorf("service-account key exponent: %w", err)
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		der, err := x509.MarshalPKIXPublicKey(pub)
		if err != nil {
			return nil, err
		}
		out = append(out, string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the cluster published no RSA service-account keys")
	}
	sort.Strings(out)
	return out, nil
}

// applyTrust configures PKI mounts, issues certificates into KV and sets up
// the cluster's JWT auth mount. Every step is idempotent: existing mounts,
// CAs and certificate entries are kept (a certificate is reissued only with
// Overwrite), roles and the auth configuration are rewritten.
func (c Client) applyTrust(ctx context.Context, store secretStore, req Request, result *Result) error {
	// The planned lists are rebuilt from what this run finds or creates.
	result.PKIMounts, result.Certificates, result.ClusterTrustMount = nil, nil, ""
	labBundle := ""
	for _, m := range req.PKIMounts {
		maxTTL := m.MaxTTL
		if maxTTL == "" {
			maxTTL = "8760h"
		}
		if err := store.EnsureMount(ctx, m.Path, "pki", nil); err != nil {
			return fmt.Errorf("OpenBao PKI mount %s: %w", m.Path, err)
		}
		if _, err := store.Write(ctx, "sys/mounts/"+m.Path+"/tune", map[string]any{"max_lease_ttl": maxTTL}); err != nil {
			return fmt.Errorf("OpenBao PKI mount %s tune: %w", m.Path, err)
		}
		ca, err := store.Read(ctx, m.Path+"/cert/ca")
		if err != nil && !errors.Is(err, errNotFound) {
			return fmt.Errorf("OpenBao PKI mount %s CA: %w", m.Path, err)
		}
		if cert, _ := ca["certificate"].(string); !strings.Contains(cert, "BEGIN CERTIFICATE") {
			switch m.CA {
			case "generate":
				name := m.CommonName
				if name == "" {
					name = strings.ReplaceAll(m.Path, "/", "-")
				}
				if _, err := store.Write(ctx, m.Path+"/root/generate/internal", map[string]any{"common_name": name, "ttl": maxTTL}); err != nil {
					return fmt.Errorf("OpenBao PKI mount %s root: %w", m.Path, err)
				}
			case "lab":
				if labBundle == "" {
					raw, err := c.remote.Capture(ctx, labCAScript, map[string]string{"IDENTITY_DIR": req.DataDir})
					if err != nil {
						return fmt.Errorf("read the lab CA: %w", err)
					}
					var bundle struct {
						PEMBundle string `json:"pem_bundle"`
					}
					if err := json.Unmarshal(raw, &bundle); err != nil || !strings.Contains(bundle.PEMBundle, "PRIVATE KEY") {
						return fmt.Errorf("the lab CA bundle is incomplete")
					}
					labBundle = bundle.PEMBundle
				}
				if _, err := store.Write(ctx, m.Path+"/config/ca", map[string]any{"pem_bundle": labBundle}); err != nil {
					return fmt.Errorf("OpenBao PKI mount %s CA import: %w", m.Path, err)
				}
			}
		}
		for _, role := range sortedKeys(m.Roles) {
			if _, err := store.Write(ctx, m.Path+"/roles/"+role, m.Roles[role]); err != nil {
				return fmt.Errorf("OpenBao PKI role %s/%s: %w", m.Path, role, err)
			}
		}
		result.PKIMounts = append(result.PKIMounts, m.Path)
	}

	for _, cert := range req.Certificates {
		if err := store.EnsureMount(ctx, cert.KVMount, "kv", map[string]string{"version": "2"}); err != nil {
			return fmt.Errorf("OpenBao KV mount %s: %w", cert.KVMount, err)
		}
		if !req.Overwrite {
			_, err := store.KVGet(ctx, 2, cert.KVMount, cert.KVPath)
			if err == nil {
				result.Certificates = append(result.Certificates, cert.KVMount+"/"+cert.KVPath)
				continue
			}
			if !errors.Is(err, errNotFound) {
				return fmt.Errorf("OpenBao %s/%s: %w", cert.KVMount, cert.KVPath, err)
			}
		}
		body := map[string]any{"common_name": cert.CommonName}
		if len(cert.AltNames) > 0 {
			body["alt_names"] = strings.Join(cert.AltNames, ",")
		}
		if cert.TTL != "" {
			body["ttl"] = cert.TTL
		}
		issued, err := store.Write(ctx, cert.PKIMount+"/issue/"+cert.Role, body)
		if err != nil {
			return fmt.Errorf("issue %s from %s/%s: %w", cert.CommonName, cert.PKIMount, cert.Role, err)
		}
		crt, _ := issued["certificate"].(string)
		key, _ := issued["private_key"].(string)
		issuingCA, _ := issued["issuing_ca"].(string)
		if crt == "" || key == "" || issuingCA == "" {
			return fmt.Errorf("issue %s: the response has no certificate, key or issuing CA", cert.CommonName)
		}
		chain := crt + "\n" + issuingCA + "\n"
		if err := store.KVPut(ctx, 2, cert.KVMount, cert.KVPath, map[string]string{
			"ca.crt": issuingCA + "\n", "chain.crt": chain, "tls.crt": crt + "\n", "tls.key": key + "\n",
		}); err != nil {
			return fmt.Errorf("OpenBao %s/%s: %w", cert.KVMount, cert.KVPath, err)
		}
		result.Certificates = append(result.Certificates, cert.KVMount+"/"+cert.KVPath)
	}

	if req.ClusterTrust == nil {
		return nil
	}
	t := *req.ClusterTrust
	t.Mount = trustMount(t)
	raw, err := c.remote.Capture(ctx, clusterKeysScript, map[string]string{"KUBECONFIG_PATH": t.KubeconfigPath})
	if err != nil {
		return fmt.Errorf("read the cluster's service-account keys: %w", err)
	}
	var keys clusterKeys
	if err := json.Unmarshal(raw, &keys); err != nil {
		return fmt.Errorf("decode the cluster's service-account keys: %w", err)
	}
	pems, err := jwksToPEM(keys.JWKS.Keys)
	if err != nil {
		return err
	}
	if err := store.EnsureAuth(ctx, t.Mount, "jwt"); err != nil {
		return fmt.Errorf("OpenBao auth mount %s: %w", t.Mount, err)
	}
	config := map[string]any{"jwt_validation_pubkeys": pems}
	if keys.Issuer != "" {
		config["bound_issuer"] = keys.Issuer
	}
	if _, err := store.Write(ctx, "auth/"+t.Mount+"/config", config); err != nil {
		return fmt.Errorf("OpenBao auth %s config: %w", t.Mount, err)
	}
	audiences := append([]string(nil), t.Audiences...)
	if keys.Issuer != "" {
		audiences = append(audiences, keys.Issuer)
	}
	audiences = mergeNames(audiences)
	ttl := t.TTL
	if ttl == "" {
		ttl = "1h"
	}
	// The task records the roles it writes per mount, before writing them, so a retry after an interrupted
	// run can still remove them. It removes only roles from that record and touches no other role.
	record := "trust/" + t.Mount
	previous, err := store.KVGet(ctx, 2, identityMount, record)
	if err != nil && !errors.Is(err, errNotFound) {
		return fmt.Errorf("OpenBao %s/%s: %w", identityMount, record, err)
	}
	recorded, _ := previous["roles"].(string)
	owned := mergeNames(strings.Split(recorded, ","), t.Roles)
	owned = slices.DeleteFunc(owned, func(role string) bool { return role == "" })
	putRecord := func(roles []string) error {
		if strings.Join(roles, ",") == recorded {
			return nil
		}
		recorded = strings.Join(roles, ",")
		if err := store.KVPut(ctx, 2, identityMount, record, map[string]string{"roles": recorded}); err != nil {
			return fmt.Errorf("OpenBao %s/%s: %w", identityMount, record, err)
		}
		return nil
	}
	if err := putRecord(owned); err != nil {
		return err
	}
	for _, role := range t.Roles {
		body := map[string]any{"role_type": "jwt", "user_claim": "sub", "bound_audiences": audiences, "token_policies": rolePolicies(t, role), "token_ttl": ttl,
			// OpenBao's default policy can be changed outside this task: a role grants only the policies it names.
			"token_no_default_policy": true,
			// Written on every run, so removing a binding from the settings removes it from the role.
			"bound_subject": t.RoleBindings[role].BoundSubject, "bound_claims": map[string]string{}, "bound_claims_type": "glob"}
		if claims := t.RoleBindings[role].BoundClaims; len(claims) > 0 {
			body["bound_claims"] = claims
		}
		if _, err := store.Write(ctx, "auth/"+t.Mount+"/role/"+role, body); err != nil {
			return fmt.Errorf("OpenBao auth %s role %s: %w", t.Mount, role, err)
		}
	}
	// A recorded role that roles no longer names is removed, so its service account loses the login.
	for _, role := range owned {
		if !slices.Contains(t.Roles, role) {
			if err := store.Delete(ctx, "auth/"+t.Mount+"/role/"+role); err != nil {
				return fmt.Errorf("OpenBao auth %s role %s: %w", t.Mount, role, err)
			}
		}
	}
	if err := putRecord(mergeNames(t.Roles)); err != nil {
		return err
	}
	result.ClusterTrustMount = t.Mount
	result.ClusterIssuer = keys.Issuer
	return nil
}
