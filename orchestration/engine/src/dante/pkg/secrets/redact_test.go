// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package secrets

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCompositeRedactionDoesNotMutateExecutionState(t *testing.T) {
	type nested struct {
		Secret   []byte `secret:"true"`
		Password string
		Public   string
	}
	type config struct {
		Values map[string]any
		Ptr    *nested
		Items  []nested
		Array  [1]nested
		Tagged map[string]string `secret:"true"`
	}
	n := nested{[]byte("synthetic-byte-sentinel"), "synthetic-password-sentinel", "visible"}
	original := config{map[string]any{"access_token": "synthetic-token-sentinel", "safe": "visible"}, &n, []nested{n}, [1]nested{n}, map[string]string{"value": "synthetic-map-sentinel"}}
	copy := Copy(original).(config)
	b, err := json.Marshal(copy)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"synthetic-byte-sentinel", "synthetic-password-sentinel", "synthetic-token-sentinel", "synthetic-map-sentinel"} {
		if strings.Contains(string(b), s) {
			t.Fatalf("secret in export: %s", s)
		}
	}
	if original.Ptr.Password != "synthetic-password-sentinel" || original.Tagged["value"] != "synthetic-map-sentinel" || original.Values["access_token"] != "synthetic-token-sentinel" {
		t.Fatal("execution state mutated")
	}
	if copy.Ptr.Public != "visible" || copy.Values["safe"] != "visible" {
		t.Fatal("public data lost")
	}
}

func TestCyclesNilAndSharedPointers(t *testing.T) {
	type node struct {
		Next     *node
		Password string
	}
	n := &node{Password: "synthetic-cycle-sentinel"}
	n.Next = n
	o := Copy(n).(*node)
	if o == n || o.Next != o || o.Password != Mask {
		t.Fatal("unsafe cycle handling")
	}
	var nilNode *node
	if !reflect.ValueOf(Copy(nilNode)).IsNil() {
		t.Fatal("nil pointer changed")
	}
}

func TestJSONPreservesLargeNumbersAndEscapedSecrets(t *testing.T) {
	Add("synthetic-\"quoted\\secret")
	raw := []byte(`{"id":9007199254740993,"value":"synthetic-\"quoted\\secret"}`)
	out, err := JSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "quoted") || !strings.Contains(string(out), "9007199254740993") {
		t.Fatalf("bad sanitized JSON: %s", out)
	}
	if _, err = JSON([]byte("invalid")); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}

func TestOverlappingSlicesRetainTheirLengths(t *testing.T) {
	a := []string{"public-one", "public-two"}
	input := [][]string{a[:1], a[:2]}
	out := Copy(input).([][]string)
	if len(out[0]) != 1 || len(out[1]) != 2 || out[1][1] != "public-two" {
		t.Fatal("overlapping slice data lost")
	}
}

type EmbeddedSecretFields struct {
	Opaque int `json:"opaque" secret:"true"`
}

func TestJSONSecretPathsFollowEmbeddedFieldsAndSharedPointers(t *testing.T) {
	type entry struct{ EmbeddedSecretFields }
	v := &entry{EmbeddedSecretFields{749231}}
	paths := JSONSecretPaths([]*entry{v, v})
	if !paths["/0/opaque"] || !paths["/1/opaque"] {
		t.Fatalf("incorrect JSON field paths: %v", paths)
	}
}

func TestSharedValueVisitedPubliclyBeforeSecretTag(t *testing.T) {
	shared := map[string]any{"opaque": "synthetic-shared-tagged-sentinel"}
	shared["cycle"] = shared
	input := struct {
		Public  map[string]any
		Private map[string]any `secret:"true"`
	}{shared, shared}
	out := Copy(input)
	// The public alias is still sensitive because it shares the tagged value.
	public := reflect.ValueOf(out).FieldByName("Public").Interface().(map[string]any)
	if public["opaque"] != Mask {
		t.Fatal("shared tagged secret escaped through public alias")
	}
	if input.Public["opaque"] != "synthetic-shared-tagged-sentinel" {
		t.Fatal("live alias mutated")
	}
}
