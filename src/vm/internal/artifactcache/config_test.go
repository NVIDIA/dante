// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package artifactcache

import (
	"strings"
	"testing"
)

func TestReferenceAndValidation(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	ref, err := (Config{Repository: "nvcr.io/org/team"}).Reference("images", key)
	if err != nil || ref.Name() != "nvcr.io/org/team/vmctl-images:inputs-"+strings.Repeat("a", 64) {
		t.Fatalf("reference %s %v", ref, err)
	}
	for _, repo := range []string{"https://nvcr.io/org/team", "nvcr.io/org/team:latest", "nvcr.io/org/team@sha256:abc", "nvcr.io/../team", "nvcr.io/UPPER"} {
		if err := (Config{Repository: repo}).Validate(); err == nil {
			t.Errorf("invalid repository accepted: %s", repo)
		}
	}
	if err := (Config{Publish: true}).Validate(); err == nil {
		t.Fatal("publication without destination accepted")
	}
}
