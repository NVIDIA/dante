// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
)

var exportable = true

const testDigest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validRequest() Request {
	return Request{
		Address: "192.0.2.10", DataDir: "/var/lib/dante/local-identity",
		OpenBaoImage: "quay.io/openbao/openbao:2.4.1" + testDigest, KeycloakImage: "quay.io/keycloak/keycloak:26.4.2" + testDigest,
		Namespace: "site-ns", Realm: "site", Audience: "site", ClientScopes: []string{"carbide"},
		TransitKeys: []TransitKey{{Name: "dsx-identity-keys", Type: "rsa-2048", Exportable: &exportable}},
		Policies:    map[string]string{"site-read": `path "*" { capabilities = ["read"] }`},
		Plan: SeedPlan{Secrets: []SeedSecret{
			{Type: "kv-v2", Mount: "kv/components", Path: "app/db", Fields: map[string]string{"username": "literal:app", "password": "random_password"}},
			{Type: "kv-v1", Mount: "services/dsx/clients/nico-rest-site", Path: "client", Fields: map[string]string{"client_secret": "keycloak_client_secret:nico-rest-site"}},
			{Type: "kv-v2", Mount: "kv/components", Path: "dsx-identity-keys/active-kid", Fields: map[string]string{"active_kid": "transit_kid:dsx-identity-keys", "alg": "literal:RS256"}},
		}},
		WaitTimeoutSeconds: 600,
	}
}

func TestValidateRequestRejectsUnsafeOrUnpinnedInputs(t *testing.T) {
	if err := ValidateRequest(validRequest()); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	for name, mutate := range map[string]func(*Request){
		"ipv6 address":    func(r *Request) { r.Address = "2001:db8::1" },
		"relative dir":    func(r *Request) { r.DataDir = "identity" },
		"shell in dir":    func(r *Request) { r.DataDir = "/var/lib/$(id)" },
		"top-level dir":   func(r *Request) { r.DataDir = "/tmp" },
		"moving tag":      func(r *Request) { r.OpenBaoImage = "quay.io/openbao/openbao:latest" },
		"bad realm":       func(r *Request) { r.Realm = "a b" },
		"root policy":     func(r *Request) { r.Policies = map[string]string{"root": "x"} },
		"Default policy":  func(r *Request) { r.Policies = map[string]string{"Default": `path "*" { capabilities = ["read"] }`} },
		"case twins":      func(r *Request) { r.Policies = map[string]string{"site": "path \"a\" {}", "Site": "path \"b\" {}"} },
		"transit type":    func(r *Request) { r.TransitKeys = []TransitKey{{Name: "k", Type: "des"}} },
		"timeout":         func(r *Request) { r.WaitTimeoutSeconds = 5 },
		"unsupported tls": func(r *Request) { r.Plan.Secrets[0].Fields["tls.crt"] = "tls:tls.crt" },
		"path traversal":  func(r *Request) { r.Plan.Secrets[0].Path = "../x" },
		"identity mount": func(r *Request) {
			r.Plan.Secrets = append(r.Plan.Secrets, SeedSecret{Type: "kv-v2", Mount: identityMount, Path: "keycloak/nico-rest-site", Fields: map[string]string{"client_secret": "random_password"}})
		},
		"audience scope": func(r *Request) { r.ClientScopes = append(r.ClientScopes, "site-audience") },
		"certificate in identity mount": func(r *Request) {
			r.Certificates = []Certificate{{PKIMount: "pki/site", Role: "r", CommonName: "a.example.com", KVMount: identityMount, KVPath: "keycloak/x"}}
		},
		"mixed KV versions": func(r *Request) {
			r.Plan.Secrets = append(r.Plan.Secrets, SeedSecret{Type: "kv-v1", Mount: "kv/components", Path: "v1", Fields: map[string]string{"a": "random_password"}})
		},
		"ngc without key": func(r *Request) { r.Plan.Secrets[0].Fields["key"] = "ngc_api_key" },
	} {
		req := validRequest()
		mutate(&req)
		if err := ValidateRequest(req); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestParseSeedPlanAcceptsTheSitePlannerFormat(t *testing.T) {
	plan, err := ParseSeedPlan([]byte(`{"secrets":[{"type":"kv-v2","mount":"kv/components","path":"x","fields":{"password":"random_password?"}}],"review":["kv/components/x password"],"unresolved":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Secrets) != 1 || len(plan.Review) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := ParseSeedPlan([]byte(`{"secrets":[{"type":"kv-v3","mount":"m","path":"p","fields":{"a":"literal:b"}}]}`)); err == nil {
		t.Fatal("unknown KV type accepted")
	}
	if _, err := ParseSeedPlan([]byte(`{"secrets":[]} {"secrets":[]}`)); err == nil {
		t.Fatal("data after the plan accepted")
	}
}

func TestDryRunReturnsPlannedEndpointsWithoutRemoteAccess(t *testing.T) {
	result, err := Client{DryRun: true}.Deploy(context.Background(), validRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result.Validation != "dry-run" || result.VaultAddress != "https://192.0.2.10:8200" ||
		result.IssuerURL != "https://192.0.2.10:8543/realms/site" ||
		result.JWKSURL != "http://192.0.2.10:8580/realms/site/protocol/openid-connect/certs" ||
		result.CAPath != "/var/lib/dante/local-identity/pki/ca.pem" {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Clients) != 1 || result.Clients[0] != "nico-rest-site" {
		t.Fatalf("clients = %v", result.Clients)
	}
}

type fakeRemote struct {
	// replies, when set, answer Captures of bao.sh in order before captures does.
	replies []reply
	scripts []string
	env     []map[string]string
	// runErr fails every Run, as a script that exits non-zero does.
	runErr error
	// captures answers Capture by script; captureErr fails every Capture with that output.
	captures   map[string]string
	captureErr error
}

func (f *fakeRemote) Run(_ context.Context, script string, env map[string]string) error {
	f.scripts, f.env = append(f.scripts, script), append(f.env, env)
	return f.runErr
}

type reply struct {
	out string
	err error
}

func (f *fakeRemote) Capture(_ context.Context, script string, env map[string]string) ([]byte, error) {
	f.scripts, f.env = append(f.scripts, script), append(f.env, env)
	if script == baoScript && len(f.replies) > 0 {
		r := f.replies[0]
		f.replies = f.replies[1:]
		return []byte(r.out), r.err
	}
	return []byte(f.captures[script]), f.captureErr
}

// envOf returns the environment of the last run of script.
func (f *fakeRemote) envOf(script string) map[string]string {
	for i := len(f.scripts) - 1; i >= 0; i-- {
		if f.scripts[i] == script {
			return f.env[i]
		}
	}
	return nil
}

type fakeStore struct {
	namespace string
	mounts    map[string]string
	transit   map[string]TransitKey
	policies  map[string]string
	kv        map[string]map[string]string
	puts      map[string]int
	deleted   []string
	deleteErr error
	writeErr  map[string]error
	publicPEM string
	auths     map[string]string
	writes    map[string]map[string]any
	reads     map[string]map[string]any
}

func newFakeStore(t *testing.T) *fakeStore {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	return &fakeStore{mounts: map[string]string{}, transit: map[string]TransitKey{}, policies: map[string]string{}, kv: map[string]map[string]string{}, puts: map[string]int{},
		publicPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
}

func (s *fakeStore) EnsureNamespace(_ context.Context, ns string) error { s.namespace = ns; return nil }
func (s *fakeStore) EnsureMount(_ context.Context, path, kind string, options map[string]string) error {
	s.mounts[path] = kind + options["version"]
	return nil
}
func (s *fakeStore) EnsureTransitKey(_ context.Context, key TransitKey) error {
	s.transit[key.Name] = key
	return nil
}
func (s *fakeStore) TransitPublicKey(_ context.Context, name string) (string, error) {
	if _, ok := s.transit[name]; !ok {
		return "", errors.New("missing transit key")
	}
	return s.publicPEM, nil
}
func (s *fakeStore) PutPolicy(_ context.Context, name, rules string) error {
	s.policies[name] = rules
	return nil
}

// kvMount fails, as OpenBao does, for a KV call on a mount that is absent or has another version.
func (s *fakeStore) kvMount(version int, mount string) error {
	if s.mounts[mount] != fmt.Sprintf("kv%d", version) {
		return fmt.Errorf("no KV v%d mount at %s (have %q)", version, mount, s.mounts[mount])
	}
	return nil
}

func (s *fakeStore) KVGet(_ context.Context, version int, mount, path string) (map[string]any, error) {
	if err := s.kvMount(version, mount); err != nil {
		return nil, err
	}
	data, ok := s.kv[mount+"/"+path]
	if !ok {
		return nil, errNotFound
	}
	out := map[string]any{}
	for k, v := range data {
		out[k] = v
	}
	return out, nil
}
func (s *fakeStore) KVPut(_ context.Context, version int, mount, path string, data map[string]string) error {
	if err := s.kvMount(version, mount); err != nil {
		return err
	}
	s.kv[mount+"/"+path] = data
	s.puts[mount+"/"+path]++
	return nil
}
func (s *fakeStore) EnsureAuth(_ context.Context, mount, kind string) error {
	if s.auths == nil {
		s.auths = map[string]string{}
	}
	s.auths[mount] = kind
	return nil
}
func (s *fakeStore) Write(_ context.Context, path string, body map[string]any) (map[string]any, error) {
	if s.writes == nil {
		s.writes = map[string]map[string]any{}
	}
	if s.writeErr[path] != nil {
		return nil, s.writeErr[path]
	}
	if mount, role, ok := strings.Cut(path, "/issue/"); ok {
		// OpenBao issues only from an existing PKI mount and role.
		if s.mounts[mount] != "pki" || s.writes[mount+"/roles/"+role] == nil {
			return nil, fmt.Errorf("no PKI role %s on %s", role, mount)
		}
	}
	s.writes[path] = body
	if strings.Contains(path, "/issue/") {
		return map[string]any{"certificate": "LEAF", "private_key": "KEY", "issuing_ca": "CA"}, nil
	}
	return nil, nil
}

func (s *fakeStore) Delete(_ context.Context, path string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	delete(s.writes, path)
	s.deleted = append(s.deleted, path)
	return nil
}
func (s *fakeStore) Read(_ context.Context, path string) (map[string]any, error) {
	if s.reads != nil {
		if out, ok := s.reads[path]; ok {
			return out, nil
		}
	}
	return nil, errNotFound
}

func storeClient(remote *fakeRemote, store *fakeStore) Client {
	return Client{remote: remote, openStore: func(Request) secretStore { return store }}
}

// realmOf decodes the realm that the last Keycloak start imported.
func realmOf(t *testing.T, remote *fakeRemote) map[string]any {
	t.Helper()
	var realm map[string]any
	if err := json.Unmarshal([]byte(remote.envOf(keycloakScript)["REALM_JSON"]), &realm); err != nil {
		t.Fatalf("realm: %v", err)
	}
	return realm
}

func realmClientSecret(t *testing.T, realm map[string]any, id string) string {
	t.Helper()
	for _, c := range realm["clients"].([]any) {
		if client := c.(map[string]any); client["clientId"] == id {
			return client["secret"].(string)
		}
	}
	t.Fatalf("realm has no client %s", id)
	return ""
}

func TestDeploySeedsTheStoreAndImportsTheRealmWithTheSameClientSecret(t *testing.T) {
	remote, store := &fakeRemote{}, newFakeStore(t)
	client := storeClient(remote, store)
	req := validRequest()
	result, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(remote.scripts) != 2 || remote.scripts[0] != startScript || remote.scripts[1] != keycloakScript {
		t.Fatalf("scripts run: %d", len(remote.scripts))
	}
	if env := remote.env[0]; env["OPENBAO_IMAGE"] != req.OpenBaoImage || env["IDENTITY_ADDRESS"] != req.Address || env["KEYCLOAK_IMAGE"] != "" {
		t.Fatalf("start environment = %v", env)
	}
	if env := remote.env[1]; env["KEYCLOAK_IMAGE"] != req.KeycloakImage || env["REALM"] != "site" || env["HTTP_ISSUER"] != "false" {
		t.Fatalf("Keycloak environment = %v", env)
	}
	if result.Validation != "seeded" || result.KVWritten != 3 || result.KVKept != 0 {
		t.Fatalf("result = %+v", result)
	}
	if store.namespace != "site-ns" || store.mounts["kv/components"] != "kv2" || store.mounts["services/dsx/clients/nico-rest-site"] != "kv1" ||
		store.mounts["transit"] != "transit" || store.mounts[identityMount] != "kv2" {
		t.Fatalf("mounts = %v namespace = %q", store.mounts, store.namespace)
	}
	realm := realmOf(t, remote)
	secret := realmClientSecret(t, realm, "nico-rest-site")
	if len(secret) != 32 || store.kv["services/dsx/clients/nico-rest-site/client"]["client_secret"] != secret ||
		store.kv[identityMount+"/keycloak/nico-rest-site"]["client_secret"] != secret {
		t.Fatal("the client secret in Keycloak's realm, the plan entry and the client record differ")
	}
	if got := store.kv["kv/components/app/db"]; got["username"] != "app" || len(got["password"]) != 32 {
		t.Fatalf("app/db = %v", got)
	}
	kid := store.kv["kv/components/dsx-identity-keys/active-kid"]["active_kid"]
	if want, _ := JWKThumbprint(store.publicPEM); kid != want || len(result.ActiveKIDs) != 1 || result.ActiveKIDs[0] != want {
		t.Fatalf("active kid = %q, result = %v", kid, result.ActiveKIDs)
	}
	serialized, _ := json.Marshal(result)
	if strings.Contains(string(serialized), secret) {
		t.Fatal("result carries a secret")
	}

	// A rerun writes no entry and imports the realm with the same secret.
	before := store.kv["kv/components/app/db"]["password"]
	again, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if again.KVWritten != 0 || again.KVKept != 3 || store.kv["kv/components/app/db"]["password"] != before || len(again.ActiveKIDs) != 1 {
		t.Fatalf("rerun replaced existing values or lost the active key ID: %+v", again)
	}
	if realmClientSecret(t, realmOf(t, remote), "nico-rest-site") != secret {
		t.Fatal("a rerun rotated the client secret")
	}
	// A renamed realm imports the same secret that OpenBao and the plan's entries hold.
	req.Realm = "renamed"
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if realmClientSecret(t, realmOf(t, remote), "nico-rest-site") != secret {
		t.Fatal("a renamed realm got a new client secret")
	}
	req.Realm = "site"
	// Overwrite rewrites the plan's entries but keeps the client secret Keycloak holds.
	req.Overwrite = true
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if realmClientSecret(t, realmOf(t, remote), "nico-rest-site") != secret || store.kv["services/dsx/clients/nico-rest-site/client"]["client_secret"] != secret {
		t.Fatal("overwrite rotated the client secret")
	}
}

func TestRealmJSONHasTheSigningKeyScopesAndClients(t *testing.T) {
	req := validRequest()
	data, err := realmJSON(req, map[string]string{"b-client": "secret-b", "a-client": "secret-a"})
	if err != nil {
		t.Fatal(err)
	}
	var realm struct {
		Realm, SSLRequired, DefaultSignatureAlgorithm string
		Components                                    map[string][]struct {
			ProviderID string              `json:"providerId"`
			Config     map[string][]string `json:"config"`
		}
		ClientScopes []struct {
			Name            string
			ProtocolMappers []struct {
				ProtocolMapper string            `json:"protocolMapper"`
				Config         map[string]string `json:"config"`
			} `json:"protocolMappers"`
		} `json:"clientScopes"`
		Clients []struct {
			ClientID, Secret                                          string
			PublicClient, ServiceAccountsEnabled, StandardFlowEnabled bool
			DefaultClientScopes                                       []string
		}
	}
	if err := json.Unmarshal(data, &realm); err != nil {
		t.Fatal(err)
	}
	keys := realm.Components["org.keycloak.keys.KeyProvider"]
	if realm.Realm != "site" || realm.SSLRequired != "external" || realm.DefaultSignatureAlgorithm != "ES256" ||
		len(keys) != 1 || keys[0].ProviderID != "ecdsa-generated" || keys[0].Config["ecdsaEllipticCurveKey"][0] != "P-256" {
		t.Fatalf("realm = %s", data)
	}
	if len(realm.ClientScopes) != 2 || realm.ClientScopes[0].Name != "carbide" || realm.ClientScopes[1].Name != "site-audience" ||
		realm.ClientScopes[1].ProtocolMappers[0].ProtocolMapper != "oidc-audience-mapper" ||
		realm.ClientScopes[1].ProtocolMappers[0].Config["included.custom.audience"] != "site" {
		t.Fatalf("scopes = %+v", realm.ClientScopes)
	}
	if len(realm.Clients) != 2 || realm.Clients[0].ClientID != "a-client" || realm.Clients[0].Secret != "secret-a" ||
		realm.Clients[0].PublicClient || !realm.Clients[0].ServiceAccountsEnabled || realm.Clients[0].StandardFlowEnabled ||
		strings.Join(realm.Clients[0].DefaultClientScopes, ",") != "carbide,site-audience" {
		t.Fatalf("clients = %+v", realm.Clients)
	}
	req.HTTPIssuer = true
	if data, _ := realmJSON(req, nil); !strings.Contains(string(data), `"sslRequired":"none"`) {
		t.Fatalf("an HTTP issuer's realm = %s", data)
	}
	if _, err := realmJSON(req, map[string]string{"a": ""}); err == nil {
		t.Fatal("a client without a secret was accepted")
	}
}

func TestJWKThumbprintMatchesRFC7638Example(t *testing.T) {
	// RFC 7638 section 3.1 example key and its published thumbprint.
	modulus := decodeB64URL(t, "0vx7agoebGcQSuuPiLJXZptN9nndrQmbXEps2aiAFbWhM78LhWx4cbbfAAtVT86zwu1RK7aPFFxuhDR1L6tSoc_BJECPebWKRXjBZCiFV4n3oknjhMstn64tZ_2W-5JsGY4Hc5n9yBXArwl93lqt7_RN5w6Cf0h4QyQ5v-65YGjQR0_FDW2QvzqY368QQMicAtaSqzs8KJZgnYb9c7d0zgdAZHzu6qMQvRL5hajrn1n91CbOpbISD08qNLyrdkt-bFTWhAI4vMQFh6WeZu0fM4lFd2NcRwr3XPksINHaQ-G_xBniIqbw0Ls1jF44-csFCur-kEgU8awapJzKnqDKgw")
	der, err := x509.MarshalPKIXPublicKey(&rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: 65537})
	if err != nil {
		t.Fatal(err)
	}
	got, err := JWKThumbprint(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	if err != nil {
		t.Fatal(err)
	}
	if got != "NzbLsXh8uDCcd-6MNwXF4W_7noWXFZAfHkxZsRGC9Xs" {
		t.Fatalf("thumbprint = %s", got)
	}
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ecDER, _ := x509.MarshalPKIXPublicKey(&ec.PublicKey)
	if kid, err := JWKThumbprint(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: ecDER}))); err != nil || len(kid) != 43 {
		t.Fatalf("EC thumbprint = %q, %v", kid, err)
	}
}

func decodeB64URL(t *testing.T, s string) []byte {
	t.Helper()
	data, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBaoRunnerSendsBodiesOnStdinAndScopesTheNamespace(t *testing.T) {
	remote := &fakeRemote{captures: map[string]string{baoScript: `{"data":{"data":{"password":"p"}}}`}}
	bao := newOpenBao(remote, "/var/lib/dante/local-identity", "192.0.2.10")
	ctx := context.Background()
	remote.captureErr = errors.New("exit 2")
	remote.captures[baoScript] = "No value found at sys/namespaces/site-ns\n"
	if err := bao.EnsureNamespace(ctx, "site-ns"); err == nil {
		t.Fatal("a failed namespace create was accepted")
	}
	remote.captureErr = nil
	remote.captures[baoScript] = ""
	if err := bao.EnsureNamespace(ctx, "site-ns"); err != nil {
		t.Fatal(err)
	}
	if err := bao.KVPut(ctx, 2, "kv/components", "app/db", map[string]string{"password": "value-on-stdin"}); err != nil {
		t.Fatal(err)
	}
	put := remote.envOf(baoScript)
	if put["BAO_ARGS"] != "write\n-format=json\nkv/components/data/app/db\n-" || put["BAO_INPUT"] != `{"data":{"password":"value-on-stdin"}}` ||
		put["BAO_NAMESPACE"] != "site-ns" || put["BAO_ADDRESS"] != "192.0.2.10" || put["IDENTITY_DIR"] != "/var/lib/dante/local-identity" {
		t.Fatalf("put environment = %v", put)
	}
	for _, env := range remote.env {
		if strings.Contains(env["BAO_ARGS"], "value-on-stdin") {
			t.Fatal("a value reached the bao arguments")
		}
	}
	remote.captures[baoScript] = `{"request_id":"r","data":{"data":{"password":"p"},"metadata":{}}}`
	if data, err := bao.KVGet(ctx, 2, "kv/components", "app/db"); err != nil || data["password"] != "p" {
		t.Fatalf("get = %v, %v", data, err)
	}
	if get := remote.envOf(baoScript); get["BAO_ARGS"] != "read\n-format=json\nkv/components/data/app/db" || get["BAO_INPUT"] != "" {
		t.Fatalf("get environment = %v", get)
	}
	remote.captureErr, remote.captures[baoScript] = errors.New("exit 2"), "Error writing data to kv/components/data/app/db: Code: 403. Errors:\n\n* permission denied\n"
	err := bao.KVPut(ctx, 2, "kv/components", "app/db", map[string]string{"password": "value-on-stdin"})
	if err == nil || !strings.Contains(err.Error(), "permission denied") || strings.Contains(err.Error(), "value-on-stdin") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(baoScript, "read -r BAO_TOKEN") || strings.Contains(baoScript, "BAO_TOKEN=") || !strings.Contains(baoScript, "BAO_ADDR=https://") {
		t.Fatal("bao.sh must pass the token on stdin and reach OpenBao over TLS")
	}
}

func TestNKeyValuesShareOneKeyPerIdentityAndUseTheNATSEncoding(t *testing.T) {
	store := newFakeStore(t)
	store.mounts[identityMount] = "kv2"
	v := &valueSource{store: store, kids: map[string]string{}}
	ctx := context.Background()
	get := func(kind string) string {
		value, err := v.value(ctx, kind)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		return value
	}
	seed, public := get("nkey:user:csc/nats-surveyor:seed"), get("nkey:user:csc/nats-surveyor:public")
	if !strings.HasPrefix(seed, "SU") || !strings.HasPrefix(public, "U") || len(seed) != 58 || len(public) != 56 {
		t.Fatalf("user key: seed %d chars, public %d chars", len(seed), len(public))
	}
	if get("nkey:user:csc/nats-surveyor:seed") != seed {
		t.Fatal("the same identity produced a second key")
	}
	if get("nkey:user:csc/other:seed") == seed {
		t.Fatal("two identities share a key")
	}
	// A later run, also after an interrupted one, reads the key back from the store.
	if again, err := (&valueSource{store: store}).value(ctx, "nkey:user:csc/nats-surveyor:public"); err != nil || again != public ||
		store.kv[identityMount+"/nkeys/user/csc/nats-surveyor"]["seed"] != seed {
		t.Fatalf("stored key: %v", err)
	}
	if s := get("nkey:account:csc/nats-auth-signing:seed"); !strings.HasPrefix(s, "SA") {
		t.Fatal("account seed prefix")
	}
	if s, p := get("nkey:curve:csc/nats-xkey:seed"), get("nkey:curve:csc/nats-xkey:public"); !strings.HasPrefix(s, "SX") || !strings.HasPrefix(p, "X") {
		t.Fatal("curve key prefixes")
	}
	// The checksum is CRC-16/XMODEM of everything before it.
	if got := nkeyEncode([]byte("123456789")); got != "GEZDGNBVGY3TQOODGE" {
		// "123456789" has the well-known XMODEM check value 0x31C3, stored little-endian.
		t.Fatalf("encoding = %s", got)
	}
	for _, bad := range []string{"nkey:user:x", "nkey:robot:x:seed", "nkey:user::seed", "nkey:user:x:private"} {
		if _, err := v.value(ctx, bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
}

func TestPlannedResultUsesThePlainHTTPIssuerOnlyWhenAsked(t *testing.T) {
	req := Request{Address: "192.0.2.10", Realm: "site", DataDir: "/var/lib/x"}
	https := PlannedResult(req)
	if https.IssuerURL != "https://192.0.2.10:8543/realms/site" || https.TokenURL != "https://192.0.2.10:8543/realms/site/protocol/openid-connect/token" {
		t.Fatalf("default issuer = %s, token = %s", https.IssuerURL, https.TokenURL)
	}
	req.HTTPIssuer = true
	http := PlannedResult(req)
	if http.IssuerURL != "http://192.0.2.10:8580/realms/site" || http.TokenURL != "http://192.0.2.10:8580/realms/site/protocol/openid-connect/token" || http.JWKSURL != https.JWKSURL {
		t.Fatalf("http issuer = %s, token = %s, jwks = %s", http.IssuerURL, http.TokenURL, http.JWKSURL)
	}
	if !strings.Contains(keycloakScript, `[ "${HTTP_ISSUER:-false}" = true ] && hostname="http://$A:8580"`) || !strings.Contains(keycloakScript, "dante.realm-version") {
		t.Fatal("the Keycloak script does not switch the issuer or start again when it changes")
	}
}

// The bao runner's setup operations: their paths and bodies, and a refusal
// of an existing mount of another type or KV version.
func TestBaoRunnerSetupOperations(t *testing.T) {
	remote := &fakeRemote{captures: map[string]string{}}
	bao := newOpenBao(remote, "/var/lib/dante/local-identity", "192.0.2.10")
	ctx := context.Background()
	call := func(listing string, run func() error) map[string]string {
		t.Helper()
		remote.captures[baoScript] = listing
		if err := run(); err != nil {
			t.Fatal(err)
		}
		return remote.envOf(baoScript)
	}
	none := `{"data":{}}`
	checks := []struct {
		env  map[string]string
		args string
		body string
	}{
		{call(none, func() error { return bao.EnsureMount(ctx, "kv/components", "kv", map[string]string{"version": "2"}) }),
			"write\n-format=json\nsys/mounts/kv/components\n-", `{"options":{"version":"2"},"type":"kv"}`},
		{call(none, func() error { return bao.EnsureAuth(ctx, "jwt/k8s/site", "jwt") }),
			"write\n-format=json\nsys/auth/jwt/k8s/site\n-", `{"type":"jwt"}`},
		{call(none, func() error { return bao.PutPolicy(ctx, "site-read", `path "*" {}`) }),
			"write\n-format=json\nsys/policies/acl/site-read\n-", `{"policy":"path \"*\" {}"}`},
	}
	for _, c := range checks {
		if c.env["BAO_ARGS"] != c.args || c.env["BAO_INPUT"] != c.body {
			t.Errorf("args %q body %q, want %q %q", c.env["BAO_ARGS"], c.env["BAO_INPUT"], c.args, c.body)
		}
	}
	// A missing transit key is created with its type and exportable setting.
	remote.replies = []reply{{"No value found at transit/keys/k\n", errors.New("exit 2")}, {"", nil}}
	if err := bao.EnsureTransitKey(ctx, TransitKey{Name: "k", Type: "rsa-2048", Exportable: &exportable}); err != nil {
		t.Fatal(err)
	}
	if env := remote.envOf(baoScript); env["BAO_ARGS"] != "write\n-format=json\ntransit/keys/k\n-" || env["BAO_INPUT"] != `{"exportable":true,"type":"rsa-2048"}` {
		t.Fatalf("transit create: %v", env)
	}
	// An existing transit key is kept: only the read runs.
	remote.captures[baoScript] = `{"data":{"latest_version":1}}`
	if err := bao.EnsureTransitKey(ctx, TransitKey{Name: "k", Type: "rsa-2048"}); err != nil || remote.envOf(baoScript)["BAO_ARGS"] != "read\n-format=json\ntransit/keys/k" {
		t.Fatalf("transit key: %v %v", err, remote.envOf(baoScript))
	}
	for listing, want := range map[string]map[string]string{
		`{"data":{"kv/components/":{"type":"kv","options":{"version":"1"}}}}`: {"version": "2"},
		`{"data":{"kv/components/":{"type":"pki"}}}`:                          {"version": "2"},
	} {
		remote.captures[baoScript] = listing
		if err := bao.EnsureMount(ctx, "kv/components", "kv", want); err == nil {
			t.Errorf("%s accepted as KV v2", listing)
		}
	}
	remote.captures[baoScript] = `{"data":{"kv/components/":{"type":"kv","options":{"version":"2"}}}}`
	if err := bao.EnsureMount(ctx, "kv/components", "kv", map[string]string{"version": "2"}); err != nil {
		t.Fatal(err)
	}
}

// A missing namespace is created, and later calls are scoped to it.
func TestBaoRunnerCreatesAMissingNamespace(t *testing.T) {
	remote := &fakeRemote{replies: []reply{{"No value found at sys/namespaces/site-ns\n", errors.New("exit 2")}, {"", nil}, {`{"data":{}}`, nil}}}
	bao := newOpenBao(remote, "/var/lib/dante/local-identity", "192.0.2.10")
	ctx := context.Background()
	if err := bao.EnsureNamespace(ctx, "site-ns"); err != nil {
		t.Fatal(err)
	}
	if err := bao.Delete(ctx, "auth/jwt/site/role/old"); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for i, script := range remote.scripts {
		if script == baoScript {
			got = append(got, remote.env[i]["BAO_NAMESPACE"]+" "+strings.ReplaceAll(remote.env[i]["BAO_ARGS"], "\n", " "))
		}
	}
	want := " read -format=json sys/namespaces/site-ns| write -format=json -force sys/namespaces/site-ns|site-ns delete auth/jwt/site/role/old"
	if strings.Join(got, "|") != want {
		t.Fatalf("calls = %q", strings.Join(got, "|"))
	}
}

// The SSH host key is kept in the store, so entries that hold its two halves
// match also when a later run fills only one of them.
func TestSSHHostKeyHalvesMatchAcrossRuns(t *testing.T) {
	store := newFakeStore(t)
	store.mounts[identityMount] = "kv2"
	ctx := context.Background()
	private, err := (&valueSource{store: store}).value(ctx, "ssh_host_key")
	if err != nil {
		t.Fatal(err)
	}
	public, err := (&valueSource{store: store}).value(ctx, "ssh_host_key:public")
	if err != nil || store.kv[identityMount+"/ssh-host-key"]["private"] != private || store.kv[identityMount+"/ssh-host-key"]["public"] != public {
		t.Fatalf("stored key: %v", err)
	}
}
