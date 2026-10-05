// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package packer

import (
	"reflect"
	"strconv"
	"testing"
)

func TestParsePortableRecipeCacheMetadata(t *testing.T) {
	output := "0,,ui,say,local.vm_ssh_identity: " + strconv.Quote("instance") + "\n" +
		"0,,ui,say,local.vm_cache_inputs: " + strconv.Quote(`["../provision.sh"]`) + "\n" +
		"0,,ui,say,local.vm_cache_remote_inputs: " + strconv.Quote(`["file:https://example.test/SHA256SUMS"]`) + "\n" +
		"0,,ui,say,local.vm_cache_ignore_variables: " + strconv.Quote(`["serial_log"]`) + "\n"
	recipe, err := parseInspection(output)
	if err != nil {
		t.Fatal(err)
	}
	if recipe.SSHIdentity != "instance" || len(recipe.CacheInputs) != 1 || recipe.CacheInputs[0] != "../provision.sh" || len(recipe.CacheRemoteInputs) != 1 || recipe.CacheRemoteInputs[0] != "file:https://example.test/SHA256SUMS" || len(recipe.CacheIgnoreVariables) != 1 {
		t.Fatalf("incorrect recipe metadata: %+v", recipe)
	}
}

func TestParseInspectionListsDeclaredVariablesWithoutDependingOnValues(t *testing.T) {
	output := "0,,ui,say,> input-variables:\n" +
		"0,,ui,say,var.ubuntu_image_url: \"https://example.test/ubuntu.img\"\n" +
		"0,,ui,say,var.vm_ssh_private_key_file: \"<sensitive>\"\n" +
		"0,,ui,say,var.required_helper: <unknown>\n" +
		"0,,ui,say,local.vm_arch: \"aarch64\"\n"
	recipe, err := parseInspection(output)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"required_helper", "ubuntu_image_url", "vm_ssh_private_key_file"}
	if !reflect.DeepEqual(recipe.DeclaredVariables, want) {
		t.Fatalf("declared variable names = %v, want %v", recipe.DeclaredVariables, want)
	}
	empty, err := parseInspection("0,,ui,say,> input-variables:\n0,,ui,say,local.vm_arch: \"aarch64\"\n")
	if err != nil || empty.DeclaredVariables == nil || len(empty.DeclaredVariables) != 0 {
		t.Fatalf("empty declared variable section must remain authoritative: %+v %v", empty, err)
	}
	unknown, err := parseInspection("0,,ui,say,local.vm_arch: \"aarch64\"\n")
	if err != nil || unknown.DeclaredVariables != nil {
		t.Fatalf("absent variable metadata must preserve conservative hashing: %+v %v", unknown, err)
	}
}

func TestParsePortableRecipeRejectsInvalidMarkerAndInputs(t *testing.T) {
	for _, test := range []struct{ field, value string }{{"vm_ssh_identity", "shared"}, {"vm_cache_inputs", "null"}, {"vm_cache_inputs", `["same","same"]`}, {"vm_cache_ignore_variables", `[1]`}, {"vm_cache_remote_inputs", `[null]`}} {
		output := "0,,ui,say,local." + test.field + ": " + strconv.Quote(test.value) + "\n"
		if _, err := parseInspection(output); err == nil {
			t.Fatalf("accepted %s=%s", test.field, test.value)
		}
	}
}
