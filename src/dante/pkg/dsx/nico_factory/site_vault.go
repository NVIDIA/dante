// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"reflect"
)

// configureVaultRole reuses the declared platform's NICo policy in a new role
// bound only to this site's service account. The original role is read-only.
func (c Client) configureVaultRole(ctx context.Context, r factorytypes.SiteRequest) error {
	secret, e := c.Kube.Get(ctx, r.BaseCoreNamespace, "secret", "nico-vault-token")
	if e != nil {
		return e
	}
	token, e := base64.StdEncoding.DecodeString(str(obj(secret["data"])["token"]))
	if e != nil || len(token) == 0 {
		return fmt.Errorf("platform Vault operator token is unavailable")
	}
	call := func(payload []byte, args ...string) ([]byte, error) {
		input := append(append(append([]byte{}, token...), '\n'), payload...)
		cmd := []string{"-n", "vault", "exec", "-i", "vault-0", "-c", "vault", "--", "sh", "-eu", "-c", `IFS= read -r VAULT_TOKEN; export VAULT_TOKEN; export VAULT_ADDR=https://127.0.0.1:8200 VAULT_SKIP_VERIFY=true; exec "$@"`, "sh", "vault"}
		return c.Kube.Kubectl(ctx, input, append(cmd, args...)...)
	}
	names, e := call(nil, "list", "-format=json", "auth/kubernetes/role")
	if e != nil {
		return e
	}
	var roles []string
	if json.Unmarshal(names, &roles) != nil {
		return fmt.Errorf("invalid Vault role listing")
	}
	name := r.Name + "-api"
	existing := false
	for _, v := range roles {
		existing = existing || v == name
	}
	roleName := "nico-api"
	if existing {
		roleName = name
	}
	raw, e := call(nil, "read", "-format=json", "auth/kubernetes/role/"+roleName)
	if e != nil {
		return e
	}
	var response map[string]any
	if json.Unmarshal(raw, &response) != nil {
		return fmt.Errorf("invalid Vault role response")
	}
	role := obj(response["data"])
	if existing {
		if !reflect.DeepEqual(role["bound_service_account_names"], []any{name}) || !reflect.DeepEqual(role["bound_service_account_namespaces"], []any{r.Name}) {
			return fmt.Errorf("existing Vault role is not scoped to this simulator site")
		}
		return nil
	}
	role["bound_service_account_names"] = []any{name}
	role["bound_service_account_namespaces"] = []any{r.Name}
	payload, _ := json.Marshal(role)
	_, e = call(payload, "write", "-format=json", "auth/kubernetes/role/"+name, "-")
	return e
}
