// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package devlab

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const vaultSession = `IFS= read -r VAULT_TOKEN || exit 1
export VAULT_TOKEN VAULT_ADDR=https://127.0.0.1:8200 VAULT_SKIP_VERIFY=true
exec "$@"`

const readCredential = `err=$(mktemp); trap 'rm -f "$err"' EXIT
vault kv get -format=json "$1" 2>"$err" && exit 0
grep -q '^No value found at ' "$err" && { printf null; exit 0; }
exit 1`

type vaultClient struct {
	kube           Kubernetes
	namespace, pod string
	token          []byte
}

func (v vaultClient) run(ctx context.Context, data []byte, args ...string) ([]byte, error) {
	argv := []string{"-n", v.namespace, "exec", "-i", v.pod, "-c", "vault", "--", "sh", "-c", vaultSession, "sh"}
	input := make([]byte, 0, len(v.token)+len(data)+1)
	input = append(input, v.token...)
	input = append(input, '\n')
	return v.kube.Kubectl(ctx, append(input, data...), append(argv, args...)...)
}

// credentialVersion distinguishes a fresh Vault path and the exact empty placeholder
// installed by the stock chart from an established credential or an unfamiliar record.
func credentialVersion(raw []byte) (int, bool, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, true, nil
	}
	var entry struct {
		Data struct {
			Data     map[string]map[string]string
			Metadata struct{ Version int }
		}
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return 0, false, fmt.Errorf("unexpected Vault credential format")
	}
	value := entry.Data.Data["UsernamePassword"]
	if value["password"] != "" {
		return 0, false, nil
	}
	_, hasPassword := value["password"]
	_, hasUser := value["username"]
	if entry.Data.Metadata.Version < 1 || len(entry.Data.Data) != 1 || len(value) != 2 || !hasPassword || !hasUser || value["username"] != "" {
		return 0, false, fmt.Errorf("unrecognized empty Vault credential")
	}
	return entry.Data.Metadata.Version, true, nil
}

func (c Client) secretValue(ctx context.Context, ns, name, key string) ([]byte, error) {
	resource, err := c.Kube.Get(ctx, ns, "secret", name)
	if err != nil {
		return nil, err
	}
	decoded, err := base64.StdEncoding.DecodeString(str(obj(resource["data"])[key]))
	if err != nil || len(decoded) == 0 {
		return nil, fmt.Errorf("missing or invalid Secret %s/%s key %s", ns, name, key)
	}
	return decoded, nil
}

func randomPassword() (string, error) {
	var entropy [8]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", err
	}
	return "M3r" + hex.EncodeToString(entropy[:]), nil
}

// siteUEFIPassword uses the initial firmware password from the deployed simulator
// when configured. With an unset initial password, generate a new rotation target.
func (c Client) siteUEFIPassword(ctx context.Context, namespace, deployment string) (string, error) {
	dep, err := c.Kube.Get(ctx, namespace, "deployment", deployment)
	if err != nil {
		return "", err
	}
	if dep == nil {
		return "", fmt.Errorf("StratumSIM deployment %s/%s unavailable", namespace, deployment)
	}
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	for _, container := range array(spec["containers"]) {
		for _, raw := range array(obj(container)["env"]) {
			env := obj(raw)
			if !strings.HasSuffix(str(env["name"]), "_INITIAL_UEFI_PASSWORD") {
				continue
			}
			ref := obj(obj(env["valueFrom"])["secretKeyRef"])
			pw, err := c.secretValue(ctx, namespace, str(ref["name"]), str(ref["key"]))
			return string(pw), err
		}
	}
	return randomPassword()
}

// initialLockdownCredential mirrors NICo's first-boot v0 seed from the
// established BMC root. Later rotations have independent Vault paths.
func initialLockdownCredential(raw []byte) ([]byte, error) {
	var entry struct {
		Data struct{ Data json.RawMessage }
	}
	_, missing, err := credentialVersion(raw)
	if err != nil || missing || json.Unmarshal(raw, &entry) != nil {
		return nil, fmt.Errorf("cannot seed lockdown credential without an established site root")
	}
	return entry.Data.Data, nil
}

// EnsureSiteCredentials initializes the stock Site Explorer prerequisites on a fresh Devlab site.
func (c Client) EnsureSiteCredentials(ctx context.Context, tokenNamespace, tokenSecret, vaultNamespace, vaultPod, simNamespace, simDeployment, initialUEFISecret string) error {
	for _, name := range []string{tokenNamespace, tokenSecret, vaultNamespace, vaultPod} {
		if !dnsLabel.MatchString(name) || len(name) > 63 {
			return fmt.Errorf("invalid Devlab credential bootstrap target")
		}
	}
	if ((initialUEFISecret != "" || simDeployment != "") && !dnsLabel.MatchString(simNamespace)) || (simDeployment != "" && !dnsLabel.MatchString(simDeployment)) || (initialUEFISecret != "" && !dnsLabel.MatchString(initialUEFISecret)) {
		return fmt.Errorf("invalid Devlab UEFI credential source")
	}
	if c.DryRun {
		return nil
	}
	token, err := c.secretValue(ctx, tokenNamespace, tokenSecret, "token")
	if err != nil {
		return err
	}
	if bytes.ContainsAny(token, "\r\n") {
		return fmt.Errorf("invalid Vault token")
	}
	vault := vaultClient{c.Kube, vaultNamespace, vaultPod, token}
	const bmcRoot = "machines/bmc/site/root"
	const lockdownV0 = "machines/nic_lockdown_ikm/site/root/v0"
	for _, path := range []string{bmcRoot, lockdownV0, "machines/all_dpus/site_default/uefi-metadata-items/auth", "machines/all_hosts/site_default/uefi-metadata-items/auth"} {
		key := "secrets/" + path
		raw, err := vault.run(ctx, nil, "sh", "-c", readCredential, "sh", key)
		if err != nil {
			return fmt.Errorf("read %s: %w", key, err)
		}
		version, initialize, err := credentialVersion(raw)
		if err != nil {
			return fmt.Errorf("read %s: %w", key, err)
		}
		if !initialize {
			continue
		}
		var payload []byte
		if path == lockdownV0 {
			if version != 0 {
				return fmt.Errorf("unexpected empty lockdown credential at %s", key)
			}
			root, readErr := vault.run(ctx, nil, "sh", "-c", readCredential, "sh", "secrets/"+bmcRoot)
			if readErr != nil {
				return fmt.Errorf("read site root for lockdown seed: %w", readErr)
			}
			payload, err = initialLockdownCredential(root)
		} else {
			user := "admin"
			var password string
			if path == bmcRoot {
				user = "root"
				password, err = randomPassword()
			} else if initialUEFISecret != "" {
				var secret []byte
				secret, err = c.secretValue(ctx, simNamespace, initialUEFISecret, "password")
				password = string(secret)
			} else if simDeployment == "" {
				password, err = randomPassword()
			} else {
				password, err = c.siteUEFIPassword(ctx, simNamespace, simDeployment)
			}
			if err == nil {
				payload, err = json.Marshal(map[string]any{"UsernamePassword": map[string]string{"username": user, "password": password}})
			}
		}
		if err != nil {
			return err
		}
		if _, err = vault.run(ctx, payload, "vault", "kv", "put", "-cas="+strconv.Itoa(version), key, "-"); err != nil {
			// A concurrent writer may have completed the same bootstrap.
			current, readErr := vault.run(ctx, nil, "sh", "-c", readCredential, "sh", key)
			_, missing, parseErr := credentialVersion(current)
			if readErr != nil || parseErr != nil || missing {
				return fmt.Errorf("initialize %s: %w", key, err)
			}
		}
	}
	return nil
}
