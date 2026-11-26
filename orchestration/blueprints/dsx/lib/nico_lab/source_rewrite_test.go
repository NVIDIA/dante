// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckoutSourceAcceptsTaskScopedGitURLRewrite(t *testing.T) {
	directory := t.TempDir()
	git := func(arguments ...string) string {
		t.Helper()
		command := exec.Command("git", arguments...)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", arguments, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	origin := filepath.Join(directory, "mirror")
	git("init", origin)
	if err := os.WriteFile(filepath.Join(origin, "README"), []byte("fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("-C", origin, "add", "README")
	git("-C", origin, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "fixture")
	revision := git("-C", origin, "rev-parse", "HEAD")
	config := filepath.Join(directory, "gitconfig")
	repository := "https://git.example.invalid/team/source.git"
	git("config", "--file", config, "url.file://"+origin+".insteadOf", repository)
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	checkout := filepath.Join(directory, "checkout")
	request := SourceCheckoutRequest{Repository: repository, Revision: revision, SourcePath: checkout, Update: true}
	for i := 0; i < 2; i++ {
		if _, err := NewLocalClient().CheckoutSource(request); err != nil {
			t.Fatalf("checkout %d: %v", i, err)
		}
	}
	if actual := git("-C", checkout, "remote", "get-url", "origin"); actual == repository {
		t.Fatal("fixture did not activate URL rewrite")
	}
	if raw := git("-C", checkout, "config", "--get", "remote.origin.url"); raw != repository {
		t.Fatalf("raw origin=%s", raw)
	}
	request.Repository = "https://git.example.invalid/team/different.git"
	if _, err := NewLocalClient().CheckoutSource(request); err == nil {
		t.Fatal("accepted genuinely different origin")
	}
}
