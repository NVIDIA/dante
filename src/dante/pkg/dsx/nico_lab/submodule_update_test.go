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

// A lab worktree borrows the submodule objects its source checkout already
// holds, and still populates submodules the checkout never initialized.
func TestSubmoduleUpdateBorrowsSourceObjects(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	env := append(os.Environ(),
		"HOME="+root, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=protocol.file.allow", "GIT_CONFIG_VALUE_0=always",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	run := func(directory, script string) string {
		t.Helper()
		cmd := exec.Command("bash", "-euo", "pipefail", "-c", script)
		cmd.Dir, cmd.Env = directory, env
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", script, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	run(root, `
git init -q -b main nested && git -C nested commit -q --allow-empty -m nested
git init -q -b main module && git -C module submodule --quiet add ../nested nested && git -C module commit -q -m module
# Transport URLs make Git negotiate, as it does with a remote repository.
git init -q -b main upstream && git -C upstream submodule --quiet add ../module module && git -C upstream commit -q -m upstream
git clone -q "file://${PWD}/upstream" populated && git -C populated submodule --quiet update --init --recursive
git clone -q "file://${PWD}/upstream" bare-source`)
	commit := run(root, "git -C module rev-parse HEAD")

	for name, borrowed := range map[string]bool{"populated": true, "bare-source": false} {
		source, output := filepath.Join(root, name), filepath.Join(root, name+"-lab")
		run(root, "git -C "+shellQuote(source)+" worktree add -q --detach "+shellQuote(output)+" HEAD")
		run(root, "source="+shellQuote(source)+"\noutput="+shellQuote(output)+"\n"+submoduleUpdateScript)
		if head := run(output, "git -C module rev-parse HEAD"); head != commit {
			t.Fatalf("%s: module checked out %s, expected %s", name, head, commit)
		}
		if _, err := os.Stat(filepath.Join(output, "module/nested/.git")); err != nil {
			t.Fatalf("%s: nested submodule is not populated: %v", name, err)
		}
		for _, module := range []string{"module", "module/nested"} {
			// Objects found through alternates are not counted as local.
			local := run(filepath.Join(output, module), "git count-objects -v | grep -E '^(count|in-pack): '")
			if borrowed != (local == "count: 0\nin-pack: 0") {
				t.Fatalf("%s: %s holds objects locally (%q); borrowed=%t", name, module, local, borrowed)
			}
		}
	}
}
