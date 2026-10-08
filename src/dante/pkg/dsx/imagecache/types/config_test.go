// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestRuntimeCredentialInheritanceAndSerialization(t *testing.T) {
	parent := Config{Repository: "nvcr.io/org/team", NGCAPIKey: "dummy-secret-key"}
	child := (Config{}).WithDefaults(parent)
	if child.NGCAPIKey != parent.NGCAPIKey || !child.UsesNVCR() {
		t.Fatal("runtime NGC credential was not inherited")
	}
	for _, marshal := range []func(any) ([]byte, error){json.Marshal, yaml.Marshal} {
		data, err := marshal(child)
		if err != nil || strings.Contains(string(data), parent.NGCAPIKey) || strings.Contains(string(data), "NGCAPIKey") {
			t.Fatalf("runtime key escaped serialization: %v", err)
		}
	}
	if got := (Config{NGCAPIKey: "explicit"}).WithDefaults(parent); got.NGCAPIKey != "explicit" {
		t.Fatal("explicit runtime credential was replaced")
	}
}

func TestReferenceInheritance(t *testing.T) {
	global := Config{Repository: "nvcr.io/org/team", Images: map[string]Reference{"service": {Path: "custom-service"}}}
	task := Config{Repository: "registry.example/custom", Images: map[string]Reference{"service": {Tag: "v2"}}}
	merged := task.WithDefaults(global)
	got, err := merged.Resolve("service", "unused", "known")
	if err != nil || got != "registry.example/custom/custom-service:v2" {
		t.Fatalf("%s: %v", got, err)
	}
	merged.Images["service"] = Reference{Tag: "changed"}
	if global.Images["service"].Tag != "" || task.Images["service"].Tag != "v2" {
		t.Fatal("merge mutated caller maps")
	}
}

func TestVMImageSelectionInheritanceDoesNotMutateParent(t *testing.T) {
	global := Config{VMImages: map[string]string{"host-os": "original", "fabric": "inherited"}}
	task := Config{VMImages: map[string]string{"host-os": "selected"}}
	merged := task.WithDefaults(global)
	if merged.VMImages["host-os"] != "selected" || merged.VMImages["fabric"] != "inherited" {
		t.Fatalf("VM disk selections were not inherited: %v", merged.VMImages)
	}
	merged.VMImages["fabric"] = "changed"
	if global.VMImages["fabric"] != "inherited" || task.VMImages["host-os"] != "selected" {
		t.Fatal("merge mutated input VM maps")
	}
	decoded := global
	if err := yaml.Unmarshal([]byte("vm_images:\n  host-os: yaml-override\n"), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.VMImages["host-os"] != "yaml-override" || global.VMImages["host-os"] != "original" {
		t.Fatal("YAML override mutated inherited VM map")
	}
}

func TestKnownAndInitialTags(t *testing.T) {
	for _, tc := range []struct{ common, known, want string }{{"", "", "0.0.1"}, {"", "sha123", "sha123"}, {"override", "sha123", "override"}} {
		got, err := (Config{Repository: "nvcr.io/org/team", Tag: tc.common}).Resolve("image", "image", tc.known)
		if err != nil || got != "nvcr.io/org/team/image:"+tc.want {
			t.Fatalf("%s: %v", got, err)
		}
	}
}

func TestUnsafeAndUnsupportedReferences(t *testing.T) {
	for _, tc := range []struct{ repo, path, tag string }{
		{"https://nvcr.io/org/team", "image", "v1"}, {"user:password@host/ns", "image", "v1"},
		{"nvcr.io/org/team", "dsx/image", "v1"}, {"registry.example/ns", "../image", "v1"},
		{"registry.example/ns", "image", "$(id)"}, {"registry.example/ns", "image", "branch/name"},
	} {
		if _, err := (Config{Repository: tc.repo}).Resolve("test", tc.path, tc.tag); err == nil {
			t.Errorf("accepted invalid ref: %+v", tc)
		}
	}
	if _, err := (Config{Repository: "localhost:5000/a/b"}).Resolve("test", "dsx/image", "v1"); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultPathPreservesLogicalImageName(t *testing.T) {
	for _, key := range []string{"nico", "mono-settings", "auth-callout"} {
		got, err := (Config{Repository: "nvcr.io/org/team"}).Resolve(key, "", "1.0.0")
		if err != nil || got != "nvcr.io/org/team/"+key+":1.0.0" {
			t.Fatalf("original image path was changed: %s: %v", got, err)
		}
	}
}
