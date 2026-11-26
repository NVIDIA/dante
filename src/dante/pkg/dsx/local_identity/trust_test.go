// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
)

func trustRequest() Request {
	req := validRequest()
	req.PKIMounts = []PKIMount{
		{Path: "pki_int/site", CA: "generate", MaxTTL: "87600h", Roles: map[string]map[string]any{"workload": {"allow_any_name": true}}},
		{Path: "pki/site", CA: "lab", Roles: map[string]map[string]any{"backend": {"allowed_domains": "site.example.com"}}},
	}
	req.Certificates = []Certificate{{PKIMount: "pki/site", Role: "backend", CommonName: "*.site.example.com",
		AltNames: []string{"site.example.com"}, TTL: "720h", KVMount: "kv/ssl-certificate", KVPath: "site-example-com"}}
	req.Policies["site-token"] = `path "auth/token/lookup-self" { capabilities = ["read"] }`
	req.Policies["site-kv-read"] = `path "kv/data/site/*" { capabilities = ["read"] }`
	req.Policies["site-pki"] = `path "pki/site/sign/backend" { capabilities = ["create", "update"] }`
	req.Policies["site-identity"] = `path "identity/entity/id/*" { capabilities = ["update"] }`
	req.Policies["site-encoded"] = "cGF0aCAiKiIgeyBjYXBhYmlsaXRpZXMgPSBbInJlYWQiXSB9"
	req.ClusterTrust = &ClusterTrust{KubeconfigPath: "/var/lib/dante/nvke/site.kubeconfig", ClusterName: "site",
		Roles: []string{"vault-secrets-reader", "cert-manager-pki"}, Policies: []string{"site-token"},
		RoleBindings: map[string]RoleBinding{
			"vault-secrets-reader": {BoundClaims: map[string]string{"sub": "system:serviceaccount:*:vault-secrets-reader"}, Policies: []string{"site-kv-read"}},
			"cert-manager-pki":     {BoundSubject: "system:serviceaccount:cert-manager:cert-manager", Policies: []string{"site-pki"}},
		}}
	return req
}

func clusterKeysJSON(t *testing.T) (string, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"issuer": "https://kubernetes.default.svc.cluster.local", "jwks": map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}}}
	data, _ := json.Marshal(doc)
	return string(data), key
}

func trustClient(t *testing.T, store *fakeStore) (Client, *fakeRemote, *rsa.PrivateKey) {
	keys, key := clusterKeysJSON(t)
	remote := &fakeRemote{captures: map[string]string{labCAScript: `{"pem_bundle":"-----BEGIN PRIVATE KEY-----\nX\n-----END PRIVATE KEY-----\n"}`, clusterKeysScript: keys}}
	return storeClient(remote, store), remote, key
}

func TestDeploySetsUpPKICertificatesAndClusterTrust(t *testing.T) {
	store := newFakeStore(t)
	client, remote, key := trustClient(t, store)
	req := trustRequest()
	// A generated plan lists the certificate's entry too; the certificate fills it, not the seed.
	req.Plan.Secrets = append(req.Plan.Secrets, SeedSecret{Type: "kv-v2", Mount: "kv/ssl-certificate", Path: "site-example-com", Fields: map[string]string{"tls.key": "random_password"}})
	result, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if store.mounts["pki_int/site"] != "pki" || store.mounts["pki/site"] != "pki" || store.mounts["kv/ssl-certificate"] != "kv2" {
		t.Fatalf("mounts = %v", store.mounts)
	}
	if store.writes["pki_int/site/root/generate/internal"]["common_name"] != "pki_int-site" ||
		!strings.Contains(store.writes["pki/site/config/ca"]["pem_bundle"].(string), "PRIVATE KEY") ||
		store.writes["pki/site/roles/backend"]["allowed_domains"] != "site.example.com" ||
		store.writes["sys/mounts/pki_int/site/tune"]["max_lease_ttl"] != "87600h" {
		t.Fatalf("pki writes = %v", store.writes)
	}
	issue := store.writes["pki/site/issue/backend"]
	if issue["common_name"] != "*.site.example.com" || issue["alt_names"] != "site.example.com" || issue["ttl"] != "720h" {
		t.Fatalf("issue = %v", issue)
	}
	if store.puts["kv/ssl-certificate/site-example-com"] != 1 {
		t.Fatalf("the certificate entry was written %d times; the seed must leave it to the certificate", store.puts["kv/ssl-certificate/site-example-com"])
	}
	if kv := store.kv["kv/ssl-certificate/site-example-com"]; kv["tls.key"] != "KEY\n" || kv["chain.crt"] != "LEAF\nCA\n" || kv["ca.crt"] != "CA\n" {
		t.Fatalf("certificate entry = %v", kv)
	}
	if store.auths["jwt/k8s/site"] != "jwt" {
		t.Fatalf("auths = %v", store.auths)
	}
	cfg := store.writes["auth/jwt/k8s/site/config"]
	pems := cfg["jwt_validation_pubkeys"].([]string)
	block, _ := pem.Decode([]byte(pems[0]))
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil || pub.(*rsa.PublicKey).N.Cmp(key.N) != 0 || cfg["bound_issuer"] != "https://kubernetes.default.svc.cluster.local" {
		t.Fatalf("jwt config = %v (%v)", cfg, err)
	}
	role := store.writes["auth/jwt/k8s/site/role/cert-manager-pki"]
	if role["role_type"] != "jwt" || role["user_claim"] != "sub" || role["token_no_default_policy"] != true || strings.Join(role["token_policies"].([]string), ",") != "site-pki,site-token" ||
		strings.Join(role["bound_audiences"].([]string), ",") != "https://kubernetes.default.svc.cluster.local" ||
		role["bound_subject"] != "system:serviceaccount:cert-manager:cert-manager" || len(role["bound_claims"].(map[string]string)) != 0 {
		t.Fatalf("role = %v", role)
	}
	reader := store.writes["auth/jwt/k8s/site/role/vault-secrets-reader"]
	if reader["bound_subject"] != "" || reader["bound_claims_type"] != "glob" || strings.Join(reader["token_policies"].([]string), ",") != "site-kv-read,site-token" ||
		reader["bound_claims"].(map[string]string)["sub"] != "system:serviceaccount:*:vault-secrets-reader" {
		t.Fatalf("role = %v", reader)
	}
	if result.ClusterTrustMount != "jwt/k8s/site" || len(result.PKIMounts) != 2 || len(result.Certificates) != 1 {
		t.Fatalf("result = %+v", result)
	}
	var kubeconfig string
	for i, script := range remote.scripts {
		if script == clusterKeysScript {
			kubeconfig = remote.env[i]["KUBECONFIG_PATH"]
		}
	}
	if kubeconfig != "/var/lib/dante/nvke/site.kubeconfig" {
		t.Fatalf("cluster keys read through %q", kubeconfig)
	}
}

// A changed binding replaces the old one: a subject replaced by claims is cleared.
func TestRerunReplacesABinding(t *testing.T) {
	store := newFakeStore(t)
	client, _, _ := trustClient(t, store)
	req := trustRequest()
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	req.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundClaims: map[string]string{"sub": "system:serviceaccount:cert-manager:*"}}
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	role := store.writes["auth/jwt/k8s/site/role/cert-manager-pki"]
	if role["bound_subject"] != "" || role["bound_claims"].(map[string]string)["sub"] != "system:serviceaccount:cert-manager:*" {
		t.Fatalf("role kept its old binding: %v", role)
	}
}

// A role removed from roles is deleted from the mount: its service account loses the login.
func TestRerunRemovesARoleNoLongerConfigured(t *testing.T) {
	store := newFakeStore(t)
	client, _, _ := trustClient(t, store)
	req := trustRequest()
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	req.ClusterTrust.Roles = []string{"vault-secrets-reader"}
	delete(req.ClusterTrust.RoleBindings, "cert-manager-pki")
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if strings.Join(store.deleted, ",") != "auth/jwt/k8s/site/role/cert-manager-pki" || store.writes["auth/jwt/k8s/site/role/vault-secrets-reader"] == nil {
		t.Fatalf("deleted = %v", store.deleted)
	}
	// A run that stops while it writes roles has recorded them first, so a retry without a role removes it.
	store.writeErr = map[string]error{"auth/jwt/k8s/site/role/vault-secrets-reader": errors.New("interrupted")}
	req.ClusterTrust.Roles = []string{"cert-manager-pki", "vault-secrets-reader"}
	req.ClusterTrust.RoleBindings = map[string]RoleBinding{
		"cert-manager-pki":     {BoundSubject: "system:serviceaccount:cert-manager:cert-manager"},
		"vault-secrets-reader": {BoundClaims: map[string]string{"sub": "system:serviceaccount:*:vault-secrets-reader"}},
	}
	if _, err := client.Deploy(context.Background(), req); err == nil {
		t.Fatal("a failed role write passed")
	}
	store.writeErr = nil
	if !strings.Contains(store.kv[identityMount+"/trust/jwt/k8s/site"]["roles"], "vault-secrets-reader") {
		t.Fatalf("the role was not recorded before it was written: %v", store.kv[identityMount+"/trust/jwt/k8s/site"])
	}
	store.writes["auth/jwt/k8s/site/role/vault-secrets-reader"] = map[string]any{}
	// A failed removal fails the run and keeps the role in the record, so the next run removes it.
	req.ClusterTrust.Roles = []string{"cert-manager-pki"}
	req.ClusterTrust.RoleBindings = map[string]RoleBinding{"cert-manager-pki": {BoundSubject: "system:serviceaccount:cert-manager:cert-manager"}}
	store.deleteErr = errors.New("permission denied")
	if _, err := client.Deploy(context.Background(), req); err == nil {
		t.Fatal("a failed role removal passed")
	}
	if !strings.Contains(store.kv[identityMount+"/trust/jwt/k8s/site"]["roles"], "vault-secrets-reader") {
		t.Fatalf("the record dropped a role it could not remove: %v", store.kv[identityMount+"/trust/jwt/k8s/site"])
	}
	store.deleteErr = nil
	if _, err := client.Deploy(context.Background(), req); err != nil || store.writes["auth/jwt/k8s/site/role/vault-secrets-reader"] != nil {
		t.Fatalf("retry: %v", err)
	}
	if store.kv[identityMount+"/trust/jwt/k8s/site"]["roles"] != "cert-manager-pki" {
		t.Fatalf("record = %v", store.kv[identityMount+"/trust/jwt/k8s/site"])
	}
	req.ClusterTrust.Roles = []string{"vault-secrets-reader"}
	req.ClusterTrust.RoleBindings = map[string]RoleBinding{"vault-secrets-reader": {BoundClaims: map[string]string{"sub": "system:serviceaccount:*:vault-secrets-reader"}}}
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	store.deleted = nil
	// A role on the mount that the task did not write is not its to remove.
	store.writes["auth/jwt/k8s/site/role/other-owner"] = map[string]any{}
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if store.writes["auth/jwt/k8s/site/role/other-owner"] == nil || len(store.deleted) != 0 {
		t.Fatalf("deleted = %v", store.deleted)
	}
}

func TestTrustRerunKeepsCAsAndCertificates(t *testing.T) {
	store := newFakeStore(t)
	store.reads = map[string]map[string]any{
		"pki_int/site/cert/ca": {"certificate": "-----BEGIN CERTIFICATE-----"},
		"pki/site/cert/ca":     {"certificate": "-----BEGIN CERTIFICATE-----"},
	}
	store.kv["kv/ssl-certificate/site-example-com"] = map[string]string{"tls.key": "OLD"}
	client, remote, _ := trustClient(t, store)
	if _, err := client.Deploy(context.Background(), trustRequest()); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.writes["pki_int/site/root/generate/internal"]; ok {
		t.Fatal("an existing root was regenerated")
	}
	if _, ok := store.writes["pki/site/config/ca"]; ok {
		t.Fatal("an existing CA was imported again")
	}
	if _, ok := store.writes["pki/site/issue/backend"]; ok || store.kv["kv/ssl-certificate/site-example-com"]["tls.key"] != "OLD" {
		t.Fatal("an existing certificate was reissued")
	}
	for _, script := range remote.scripts {
		if script == labCAScript {
			t.Fatal("the lab CA was read although no mount needed it")
		}
	}
	if store.writes["pki/site/roles/backend"] == nil || store.writes["auth/jwt/k8s/site/config"] == nil {
		t.Fatal("roles and the auth configuration are not rewritten on a rerun")
	}
}

func TestValidateTrustRejectsUnsafeSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Request){
		"pki path":      func(r *Request) { r.PKIMounts[0].Path = "../pki" },
		"pki ca":        func(r *Request) { r.PKIMounts[0].CA = "external" },
		"pki ttl":       func(r *Request) { r.PKIMounts[0].MaxTTL = "ten years" },
		"cert name":     func(r *Request) { r.Certificates[0].CommonName = "bad name" },
		"cert kv path":  func(r *Request) { r.Certificates[0].KVPath = "" },
		"trust config":  func(r *Request) { r.ClusterTrust.KubeconfigPath = "relative" },
		"trust roles":   func(r *Request) { r.ClusterTrust.Roles = nil },
		"trust no name": func(r *Request) { r.ClusterTrust.ClusterName, r.ClusterTrust.Mount = "", "" },
		"binding role":  func(r *Request) { r.ClusterTrust.RoleBindings["absent"] = RoleBinding{BoundSubject: "x"} },
		"match-all claim": func(r *Request) {
			r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundClaims: map[string]string{"sub": "**"}}
		},
		"unbound role": func(r *Request) { delete(r.ClusterTrust.RoleBindings, "cert-manager-pki") },
		"issuer-only binding": func(r *Request) {
			r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundClaims: map[string]string{"iss": "https://kubernetes.default.svc"}}
		},
		"no account name": func(r *Request) {
			r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundClaims: map[string]string{"sub": "system:serviceaccount:cert-manager:"}}
		},
		"not a service account": func(r *Request) {
			r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundSubject: "admin"}
		},
		"leading glob": func(r *Request) {
			r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundClaims: map[string]string{"sub": "*system:serviceaccount:*:*"}}
		},
		"any service account": func(r *Request) {
			r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundClaims: map[string]string{"sub": "system:serviceaccount:*:*"}}
		},
		"empty binding": func(r *Request) { r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{} },
		"empty claim": func(r *Request) {
			r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundClaims: map[string]string{"sub": " "}}
		},
	} {
		req := trustRequest()
		mutate(&req)
		if err := ValidateRequest(req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := ValidateRequest(trustRequest()); err != nil {
		t.Fatal(err)
	}
}

// A service-account login must not get a policy that covers the whole store,
// shared by every role or a role's own, nor a policy the task does not write
// and so cannot check (root, or one already in OpenBao).
func TestValidateTrustRejectsAPolicyForEveryPath(t *testing.T) {
	own := func(policies ...string) func(*Request) {
		return func(r *Request) {
			r.ClusterTrust.RoleBindings["cert-manager-pki"] = RoleBinding{BoundSubject: "system:serviceaccount:cert-manager:cert-manager", Policies: policies}
		}
	}
	for name, c := range map[string]struct {
		mutate func(*Request)
		want   string
	}{
		"shared":       {func(r *Request) { r.ClusterTrust.Policies = []string{"site-read"} }, `grants path "*"`},
		"role's own":   {own("site-pki", "site-read"), `grants path "*"`},
		"later stanza": {func(r *Request) { r.Policies["site-token"] += "\npath  \"*\"{ capabilities = [\"list\"] }" }, `grants path "*"`},
		"JSON syntax":  {func(r *Request) { r.Policies["site-token"] = `{"path": {"*": {"capabilities": ["read"]}}}` }, `grants path "*"`},
		"comment":      {func(r *Request) { r.Policies["site-token"] = "path \"*\" /* all */ { capabilities = [\"read\"] }" }, `grants path "*"`},
		"JSON escape":  {func(r *Request) { r.Policies["site-token"] = `{"path": {"\u002a": {"capabilities": ["read"]}}}` }, `grants path "*"`},
		"JSON list":    {func(r *Request) { r.Policies["site-token"] = `{"path": [{"kv/x": {}}, {"+/*": {}}]}` }, `grants path "+/*"`},
		"every mount":  {func(r *Request) { r.Policies["site-token"] = `path "+/*" { capabilities = ["read"] }` }, `grants path "+/*"`},
		"policy write": {func(r *Request) {
			r.Policies["site-token"] = `path "sys/policies/acl/site-token" { capabilities = ["update"] }`
		}, "reaches sys/, auth/ or identity/"},
		"sys glob":       {func(r *Request) { r.Policies["site-token"] = `path "sy*" { capabilities = ["update"] }` }, "reaches sys/, auth/ or identity/"},
		"any first part": {func(r *Request) { r.Policies["site-token"] = `path "+/policies/acl/x" { capabilities = ["update"] }` }, "reaches sys/, auth/ or identity/"},
		"auth role": {func(r *Request) {
			r.Policies["site-token"] = `path "auth/jwt/k8s/site/role/*" { capabilities = ["update"] }`
		}, "reaches sys/, auth/ or identity/"},
		"identity":        {own("site-pki", "site-identity"), "reaches sys/, auth/ or identity/"},
		"base64":          {own("site-pki", "site-encoded"), "base64-encoded"},
		"identity glob":   {func(r *Request) { r.Policies["site-token"] = `path "iden*" { capabilities = ["update"] }` }, "reaches sys/, auth/ or identity/"},
		"sys exact":       {func(r *Request) { r.Policies["site-token"] = `path "sys" { capabilities = ["read"] }` }, "reaches sys/, auth/ or identity/"},
		"unreadable":      {func(r *Request) { r.Policies["site-token"] = `path = "*"` }, "cannot be read"},
		"root":            {func(r *Request) { r.ClusterTrust.Policies = []string{"root"} }, "not in policies"},
		"role's own root": {own("site-pki", "root"), "not in policies"},
		"existing policy": {own("site-pki", "admin"), "not in policies"},
		"not a name":      {own("Site PKI"), "not a simple name"},
	} {
		req := trustRequest()
		c.mutate(&req)
		if err := ValidateRequest(req); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
	// A wildcard after a mount's name is a narrow rule, and a policy no role grants may cover every path.
	req := trustRequest()
	req.Policies["site-token"] = `path "kv/+/data/site/*" { capabilities = ["read"] }`
	if err := ValidateRequest(req); err != nil {
		t.Fatal(err)
	}
	// Comments and globs inside a path label are read as such.
	req.Policies["site-token"] = "# path \"*\" { }\npath \"kv/data/site/*\" { capabilities = [\"read\"] } // \"*\"\npath \"kv/+/config\" {}\npath \"kv/data/path/*\" {}\npath \"auth/token/renew-self\" {}\npath \"system/x\" {}"
	if err := ValidateRequest(req); err != nil {
		t.Fatal(err)
	}
}

func TestJWKSToPEMNeedsAnRSAKey(t *testing.T) {
	if _, err := jwksToPEM([]jwk{{Kty: "EC"}}); err == nil {
		t.Fatal("no RSA key accepted")
	}
}
