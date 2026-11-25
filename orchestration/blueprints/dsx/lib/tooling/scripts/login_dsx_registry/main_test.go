// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDockerAuthenticationSelection(t *testing.T) {
	for name, data := range map[string]string{
		"direct":         `{"auths":{"nvcr.io":{"auth":"test-only"}}}`,
		"identity token": `{"auths":{"https://nvcr.io/v1/":{"identitytoken":"test-only"}}}`,
		"helper":         `{"credHelpers":{"nvcr.io":"test-helper"}}`,
		"store":          `{"credsStore":"test-store"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("DOCKER_CONFIG", dir)
			if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if !hasDockerAuth("nvcr.io") {
				t.Fatal("configured Docker authentication was ignored")
			}
		})
	}
}

func TestNVCRKeyIsNotSentToAnotherRegistry(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("DSX_NVCR_KEY", "test-key-must-not-be-sent")
	err := authenticate("registry.invalid", "", "")
	if err == nil || !strings.Contains(err.Error(), "no authentication configured") {
		t.Fatalf("expected local credential preflight, got %v", err)
	}
	if strings.Contains(err.Error(), "test-key-must-not-be-sent") {
		t.Fatal("credential leaked through an error")
	}
}
