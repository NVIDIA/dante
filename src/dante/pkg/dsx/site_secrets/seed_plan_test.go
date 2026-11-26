// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package site_secrets

import (
	"context"
	"strings"
	"testing"

	local_identity "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity"
)

// renderedHost is fakeHost without the Kustomize Application, which a seed plan cannot read.
type renderedHost struct{ fakeHost }

func (h renderedHost) ReadYAML(ctx context.Context, dir string, recurse bool) ([]byte, error) {
	data, err := h.fakeHost.ReadYAML(ctx, dir, recurse)
	if before, _, ok := strings.Cut(string(data), "kind: Application\nmetadata: {name: overlay}"); ok && strings.HasSuffix(dir, "/apps") {
		return []byte(before), nil
	}
	return data, err
}

// templatedRender adds an object whose store path is still a template, or
// with engine set, one with that unsupported engine.
type templatedRender struct {
	renderedHost
	engine string
}

func (h templatedRender) ReadYAML(ctx context.Context, dir string, recurse bool) ([]byte, error) {
	data, err := h.renderedHost.ReadYAML(ctx, dir, recurse)
	if strings.HasSuffix(dir, "/extras") {
		data = append(data, []byte(`
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: templated, namespace: argocd}
spec: {type: kv-v2, mount: kv/components, path: "{{ .Values.path }}", destination: {name: templated, create: true}}
`)...)
		if h.engine == "dynamic-v1alpha1" {
			data = []byte(strings.Replace(string(data), "apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nmetadata: {name: templated",
				"apiVersion: secrets.hashicorp.com/v1alpha1\nkind: VaultDynamicSecret\nmetadata: {name: templated", 1))
		} else if h.engine != "" {
			data = []byte(strings.Replace(string(data), `type: kv-v2, mount: kv/components, path: "{{ .Values.path }}"`, "type: "+h.engine+", mount: kv/components, path: v3", 1))
		}
	}
	return data, err
}

func seedOverrides(t *testing.T, yaml string) local_identity.SeedPlan {
	t.Helper()
	overrides, err := ParseSeedOverrides([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return overrides
}

func TestSeedPlanListsTheRendersEntriesWithTheMostSpecificOverride(t *testing.T) {
	overrides := seedOverrides(t, `
secrets:
  - {mount: kv/ngc, path: "*", fields: {key: ngc_api_key}}
  - {mount: kv/components, path: "*", fields: {v: "literal:glob-{*}"}}
  - {mount: kv/components, path: x, fields: {v: random_base64_32}}
  - {mount: kv/components, path: y, fields: {v: random_hex32}}
  - {mount: kv/components, path: absent, fields: {token: random_password}}
  - {mount: "services/dsx/clients/*", path: client, fields: {secret: "keycloak_client_secret:{*}"}}
  - {mount: kv/components, path: extra, fields: {k: "literal:added"}}
`)
	client := Client{host: renderedHost{}, helm: &fakeHelm{}}
	plan, err := client.SeedPlan(context.Background(), site1, overrides)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]local_identity.SeedSecret{}
	for _, entry := range plan.Secrets {
		got[entry.Mount+"/"+entry.Path] = entry
	}
	want := map[string]map[string]string{
		"kv/components/nico-rest/db":                 {"password": "random_password", "v": "literal:glob-nico-rest/db"},
		"kv/components/x":                            {"v": "random_base64_32"},
		"kv/components/y":                            {"v": "random_hex32"},
		"kv/components/absent":                       {"token": "random_password"},
		"kv/components/extra":                        {"k": "literal:added"},
		"kv/ngc/api-key":                             {"key": "ngc_api_key"},
		"services/dsx/clients/nico-rest-site/client": {"client_id": "random_password", "secret": "keycloak_client_secret:nico-rest-site"},
	}
	if len(got) != len(want) {
		t.Fatalf("plan = %+v", plan.Secrets)
	}
	for key, fields := range want {
		entry, ok := got[key]
		if !ok || len(entry.Fields) != len(fields) {
			t.Fatalf("%s = %+v", key, entry)
		}
		for field, kind := range fields {
			if entry.Fields[field] != kind {
				t.Errorf("%s field %s = %q, want %q", key, field, entry.Fields[field], kind)
			}
		}
	}
	for key, entry := range got {
		if want := map[bool]string{true: "kv-v1", false: "kv-v2"}[strings.HasPrefix(key, "services/dsx/clients/")]; entry.Type != want {
			t.Errorf("%s type = %s, want %s", key, entry.Type, want)
		}
	}
	// The transit export is a dynamic secret no override names: the store makes it, not the seed.
	if _, ok := got["transit/export/signing-key/dsx-identity-keys"]; ok {
		t.Fatal("a dynamic secret without an override is in the plan")
	}
	if len(plan.Review) != 1 || !strings.Contains(plan.Review[0], "chart nico-rest") {
		t.Fatalf("review = %v", plan.Review)
	}
}

func TestSeedPlanFailsClosed(t *testing.T) {
	overrides := seedOverrides(t, "secrets:\n  - {mount: kv/components, path: y, fields: {v: random_hex32}}\n")
	_, err := Client{host: renderedHost{}, helm: &fakeHelm{}}.SeedPlan(context.Background(), site1, overrides)
	if err == nil || !strings.Contains(err.Error(), "kv/components/absent") || !strings.Contains(err.Error(), "kv/ngc/api-key") {
		t.Fatalf("entries without fields: err = %v", err)
	}
	// The Kustomize Application's source cannot be read, so its entries would be missing.
	if _, err := (Client{host: fakeHost{}, helm: &fakeHelm{}}).SeedPlan(context.Background(), site1, overrides); err == nil ||
		!strings.Contains(err.Error(), "overlay") {
		t.Fatalf("unreadable source: err = %v", err)
	}
	// A later exact override wins for an entry that the render does not show.
	later := seedOverrides(t, "secrets:\n  - {mount: kv/components, path: y, fields: {v: random_hex32}}\n  - {mount: kv/components, path: absent, fields: {token: random_password}}\n  - {mount: kv/ngc, path: \"*\", fields: {key: ngc_api_key}}\n  - {mount: kv/components, path: extra, fields: {k: \"literal:built-in\"}}\n  - {mount: kv/components, path: extra, fields: {k: \"literal:site\"}}\n")
	if plan, err := (Client{host: renderedHost{}, helm: &fakeHelm{}}).SeedPlan(context.Background(), site1, later); err != nil {
		t.Fatal(err)
	} else {
		found := false
		for _, entry := range plan.Secrets {
			if entry.Path == "extra" {
				found = true
				if entry.Fields["k"] != "literal:site" {
					t.Fatalf("extra = %v", entry.Fields)
				}
			}
		}
		if !found {
			t.Fatal("the plan has no extra entry")
		}
	}
	// An object whose store path is still a template names no entry: the plan fails.
	templated := &fakeHelm{}
	templatedHost := templatedRender{renderedHost: renderedHost{}}
	if _, err := (Client{host: templatedHost, helm: templated}).SeedPlan(context.Background(), site1, later); err == nil ||
		!strings.Contains(err.Error(), "does not name") {
		t.Fatalf("templated path: err = %v", err)
	}
	// An unsupported engine would leave its entry out: the plan fails too.
	if _, err := (Client{host: templatedRender{renderedHost: renderedHost{}, engine: "kv-v3"}, helm: &fakeHelm{}}).SeedPlan(context.Background(), site1, later); err == nil ||
		!strings.Contains(err.Error(), "unsupported secret engine") {
		t.Fatalf("unsupported engine: err = %v", err)
	}
	if _, err := (Client{host: templatedRender{renderedHost: renderedHost{}, engine: "dynamic-v1alpha1"}, helm: &fakeHelm{}}).SeedPlan(context.Background(), site1, later); err == nil ||
		!strings.Contains(err.Error(), "unsupported API version") {
		t.Fatalf("unsupported dynamic secret version: err = %v", err)
	}
	for _, bad := range []string{
		"secrets:\n  - {mount: kv/a, path: \"*/*\", fields: {v: random_password}}\n",
		"secrets:\n  - {mount: kv/a, path: b, fields: {}}\n",
		"secrets:\n  - {mount: kv/a, path: b, fields: {v: tls}}\n",
		"secrets: [",
		"secrets: []\n---\nsecrets: []\n",
		"secrets:\n  - {mount: kv/a, path: ../b, fields: {v: random_password}}\n",
		"secrets:\n  - {mount: kv/a, path: b, fieldz: {v: random_password}}\n",
		"secrets:\n  - {type: kv-v3, mount: kv/a, path: b, fields: {v: random_password}}\n",
	} {
		if _, err := ParseSeedOverrides([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := ParseSeedOverrides(DefaultSeedOverrides); err != nil {
		t.Fatalf("built-in overrides: %v", err)
	}
}
