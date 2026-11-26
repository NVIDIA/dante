// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"golang.org/x/crypto/ssh"
)

// identityMount is the KV v2 mount that holds the values that several
// places share: each Keycloak client's secret, at keycloak/<client>, each
// NKey, at nkeys/<type>/<identity>, and the SSH host key, at ssh-host-key. A rerun, also after an
// interrupted run, reuses them.
const identityMount = "dante-local-identity"

// seed applies a request to a started OpenBao and returns the Keycloak client
// secrets for the realm. Generated values go only to OpenBao, and the client
// secrets also to the realm file, which keycloak.sh writes with mode 0600.
func seed(ctx context.Context, store secretStore, req Request, result *Result) (map[string]string, error) {
	if err := store.EnsureNamespace(ctx, req.Namespace); err != nil {
		return nil, fmt.Errorf("OpenBao namespace %q: %w", req.Namespace, err)
	}
	mounts := req.Plan.Mounts()
	mounts[identityMount] = 2
	for _, mount := range sortedKeys(mounts) {
		if err := store.EnsureMount(ctx, mount, "kv", map[string]string{"version": fmt.Sprint(mounts[mount])}); err != nil {
			return nil, fmt.Errorf("OpenBao KV mount %s: %w", mount, err)
		}
	}
	if len(req.TransitKeys) > 0 {
		if err := store.EnsureMount(ctx, "transit", "transit", nil); err != nil {
			return nil, fmt.Errorf("OpenBao transit mount: %w", err)
		}
	}
	for _, key := range req.TransitKeys {
		if err := store.EnsureTransitKey(ctx, key); err != nil {
			return nil, fmt.Errorf("OpenBao transit key %s: %w", key.Name, err)
		}
	}
	for _, name := range sortedKeys(req.Policies) {
		if err := store.PutPolicy(ctx, name, req.Policies[name]); err != nil {
			return nil, fmt.Errorf("OpenBao policy %s: %w", name, err)
		}
	}
	// A client keeps its first secret, also with Overwrite: Keycloak holds the same one.
	clientSecrets := map[string]string{}
	for _, client := range result.Clients {
		// Keyed by client only: a renamed realm keeps the secrets that the plan's entries hold.
		path := "keycloak/" + client
		data, err := store.KVGet(ctx, 2, identityMount, path)
		if secret, _ := data["client_secret"].(string); err == nil && secret != "" {
			clientSecrets[client] = secret
			continue
		} else if err != nil && !errors.Is(err, errNotFound) {
			return nil, fmt.Errorf("OpenBao %s/%s: %w", identityMount, path, err)
		}
		clientSecrets[client] = randomPassword()
		if err := store.KVPut(ctx, 2, identityMount, path, map[string]string{"client_secret": clientSecrets[client]}); err != nil {
			return nil, fmt.Errorf("OpenBao %s/%s: %w", identityMount, path, err)
		}
	}

	// Certificates fill their own entries after the seed.
	issued := map[[2]string]bool{}
	for _, cert := range req.Certificates {
		issued[[2]string{cert.KVMount, cert.KVPath}] = true
	}
	values := valueSource{req: req, clientSecrets: clientSecrets, store: store, kids: map[string]string{}}
	for _, secret := range req.Plan.Secrets {
		if issued[[2]string{secret.Mount, secret.Path}] {
			continue
		}
		version := 2
		if secret.Type == "kv-v1" {
			version = 1
		}
		if !req.Overwrite {
			_, err := store.KVGet(ctx, version, secret.Mount, secret.Path)
			if err == nil {
				result.KVKept++
				// A kept entry still names its active key IDs in the result.
				for _, kind := range secret.Fields {
					if name, _ := splitKind(kind); name == "transit_kid" {
						if _, err := values.value(ctx, kind); err != nil {
							return nil, fmt.Errorf("seed %s/%s: %w", secret.Mount, secret.Path, err)
						}
					}
				}
				continue
			}
			if !errors.Is(err, errNotFound) {
				return nil, fmt.Errorf("OpenBao %s/%s: %w", secret.Mount, secret.Path, err)
			}
		}
		data := map[string]string{}
		for _, field := range sortedKeys(secret.Fields) {
			value, err := values.value(ctx, secret.Fields[field])
			if err != nil {
				return nil, fmt.Errorf("seed %s/%s field %s: %w", secret.Mount, secret.Path, field, err)
			}
			data[field] = value
		}
		if err := store.KVPut(ctx, version, secret.Mount, secret.Path, data); err != nil {
			return nil, fmt.Errorf("OpenBao %s/%s: %w", secret.Mount, secret.Path, err)
		}
		result.KVWritten++
	}
	result.ActiveKIDs = sortedKeys(values.kids)
	return clientSecrets, nil
}

type valueSource struct {
	req           Request
	clientSecrets map[string]string
	store         secretStore
	sshKey        *sshHostKey
	nkeys         map[string]nkeyPair
	kids          map[string]string
}

func (v *valueSource) value(ctx context.Context, kind string) (string, error) {
	name, arg := splitKind(kind)
	switch name {
	case "literal":
		return arg, nil
	case "random_password":
		return randomPassword(), nil
	case "random_hex32":
		return hex.EncodeToString(randomBytes(32)), nil
	case "random_base64_32":
		return base64.StdEncoding.EncodeToString(randomBytes(32)), nil
	case "ngc_api_key":
		return strings.TrimSpace(v.req.NGCAPIKey), nil
	case "keycloak_client_secret":
		secret, ok := v.clientSecrets[arg]
		if !ok {
			return "", fmt.Errorf("client %s is not in the Keycloak realm", arg)
		}
		return secret, nil
	case "ssh_host_key":
		if v.sshKey == nil {
			key, err := v.storedSSHHostKey(ctx)
			if err != nil {
				return "", err
			}
			v.sshKey = &key
		}
		if arg == "public" {
			return v.sshKey.public, nil
		}
		return v.sshKey.private, nil
	case "nkey":
		kind, identity, part, err := splitNKey(arg)
		if err != nil {
			return "", err
		}
		// One key per identity, kept in the store, so every field and entry that names it holds the same key.
		pair, ok := v.nkeys[kind+":"+identity]
		if !ok {
			if pair, err = v.storedNKey(ctx, kind, identity); err != nil {
				return "", err
			}
			if v.nkeys == nil {
				v.nkeys = map[string]nkeyPair{}
			}
			v.nkeys[kind+":"+identity] = pair
		}
		if part == "public" {
			return pair.public, nil
		}
		return pair.seed, nil
	case "transit_kid":
		public, err := v.store.TransitPublicKey(ctx, arg)
		if err != nil {
			return "", err
		}
		kid, err := JWKThumbprint(public)
		if err != nil {
			return "", fmt.Errorf("transit key %s: %w", arg, err)
		}
		v.kids[kid] = arg
		return kid, nil
	}
	return "", fmt.Errorf("unsupported value kind %q", name)
}

// storedSSHHostKey returns the SSH host key from the store, or generates and
// stores one, so entries that hold its two halves match also after an
// interrupted run.
func (v *valueSource) storedSSHHostKey(ctx context.Context) (sshHostKey, error) {
	const path = "ssh-host-key"
	data, err := v.store.KVGet(ctx, 2, identityMount, path)
	if private, _ := data["private"].(string); err == nil && private != "" {
		public, _ := data["public"].(string)
		return sshHostKey{private: private, public: public}, nil
	} else if err != nil && !errors.Is(err, errNotFound) {
		return sshHostKey{}, fmt.Errorf("OpenBao %s/%s: %w", identityMount, path, err)
	}
	key, err := newSSHHostKey()
	if err != nil {
		return key, err
	}
	if err := v.store.KVPut(ctx, 2, identityMount, path, map[string]string{"private": key.private, "public": key.public}); err != nil {
		return key, fmt.Errorf("OpenBao %s/%s: %w", identityMount, path, err)
	}
	return key, nil
}

// storedNKey returns the identity's NKey from the store, or generates and
// stores one.
func (v *valueSource) storedNKey(ctx context.Context, kind, identity string) (nkeyPair, error) {
	path := "nkeys/" + kind + "/" + identity
	data, err := v.store.KVGet(ctx, 2, identityMount, path)
	if seed, _ := data["seed"].(string); err == nil && seed != "" {
		public, _ := data["public"].(string)
		return nkeyPair{seed: seed, public: public}, nil
	} else if err != nil && !errors.Is(err, errNotFound) {
		return nkeyPair{}, fmt.Errorf("OpenBao %s/%s: %w", identityMount, path, err)
	}
	pair, err := newNKey(kind)
	if err != nil {
		return pair, err
	}
	if err := v.store.KVPut(ctx, 2, identityMount, path, map[string]string{"seed": pair.seed, "public": pair.public}); err != nil {
		return pair, fmt.Errorf("OpenBao %s/%s: %w", identityMount, path, err)
	}
	return pair, nil
}

// nkeyPair is a NATS NKey: the seed (private half) and the public key, in
// NATS's text encoding.
type nkeyPair struct{ seed, public string }

// NKey prefix bytes, as github.com/nats-io/nkeys defines them.
var nkeyPrefixes = map[string]byte{"account": 0, "user": 20 << 3, "curve": 23 << 3}

const nkeySeedPrefix = 18 << 3

// splitNKey parses "<user|account|curve>:<identity>:<seed|public>".
func splitNKey(arg string) (kind, identity, part string, err error) {
	parts := strings.Split(arg, ":")
	if len(parts) != 3 || parts[1] == "" || (parts[2] != "seed" && parts[2] != "public") {
		return "", "", "", fmt.Errorf("value kind nkey needs <user|account|curve>:<identity>:<seed|public>")
	}
	if _, ok := nkeyPrefixes[parts[0]]; !ok {
		return "", "", "", fmt.Errorf("nkey type %q is not user, account or curve", parts[0])
	}
	return parts[0], parts[1], parts[2], nil
}

// newNKey generates an Ed25519 NKey, or an X25519 one for kind curve.
func newNKey(kind string) (nkeyPair, error) {
	var private, public []byte
	if kind == "curve" {
		key, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return nkeyPair{}, fmt.Errorf("generate curve key: %w", err)
		}
		private, public = key.Bytes(), key.PublicKey().Bytes()
	} else {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nkeyPair{}, fmt.Errorf("generate %s key: %w", kind, err)
		}
		private, public = priv.Seed(), pub
	}
	prefix := nkeyPrefixes[kind]
	return nkeyPair{
		seed:   nkeyEncode(append([]byte{nkeySeedPrefix | prefix>>5, (prefix & 31) << 3}, private...)),
		public: nkeyEncode(append([]byte{prefix}, public...)),
	}, nil
}

// nkeyEncode appends the CRC-16/XMODEM checksum (little-endian) and encodes
// the result as unpadded base32.
func nkeyEncode(raw []byte) string {
	var crc uint16
	for _, b := range raw {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(append(raw, byte(crc), byte(crc>>8)))
}

func randomBytes(n int) []byte {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return buf
}

// randomPassword returns 32 URL-safe characters (192 bits).
func randomPassword() string { return base64.RawURLEncoding.EncodeToString(randomBytes(24)) }

type sshHostKey struct{ private, public string }

func newSSHHostKey() (sshHostKey, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return sshHostKey{}, err
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		return sshHostKey{}, err
	}
	sshPublic, err := ssh.NewPublicKey(public)
	if err != nil {
		return sshHostKey{}, err
	}
	return sshHostKey{
		private: string(pem.EncodeToMemory(block)),
		public:  strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPublic))),
	}, nil
}

// JWKThumbprint returns the RFC 7638 SHA-256 thumbprint (base64url, no
// padding) of a PEM public key, the key ID dsx-identity publishes.
func JWKThumbprint(publicPEM string) (string, error) {
	block, _ := pem.Decode([]byte(publicPEM))
	if block == nil {
		return "", fmt.Errorf("public key is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", err
	}
	b64 := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
	var canonical []byte
	switch key := parsed.(type) {
	case *rsa.PublicKey:
		// Members in lexicographic order, no whitespace (RFC 7638 section 3).
		canonical, err = json.Marshal(struct {
			E   string `json:"e"`
			Kty string `json:"kty"`
			N   string `json:"n"`
		}{b64(big.NewInt(int64(key.E)).Bytes()), "RSA", b64(key.N.Bytes())})
	case *ecdsa.PublicKey:
		size := (key.Curve.Params().BitSize + 7) / 8
		point, ecdhErr := key.ECDH()
		if ecdhErr != nil {
			return "", ecdhErr
		}
		raw := point.Bytes() // 0x04 || X || Y
		canonical, err = json.Marshal(struct {
			Crv string `json:"crv"`
			Kty string `json:"kty"`
			X   string `json:"x"`
			Y   string `json:"y"`
		}{key.Curve.Params().Name, "EC", b64(raw[1 : 1+size]), b64(raw[1+size:])})
	default:
		return "", fmt.Errorf("unsupported public key type %T", parsed)
	}
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return b64(sum[:]), nil
}
