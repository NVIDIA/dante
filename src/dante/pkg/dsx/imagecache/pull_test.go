// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package imagecache

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPullMissingContainerFailsWithoutBuilding(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	tool := `#!/bin/sh
printf '%s\n' "$*" >> "$PULL_TEST_LOG"
echo 'manifest unknown' >&2
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(tool), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("PULL_TEST_LOG", log)
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "standard"
	defer func() { danteexec.DefaultExecMode = old }()
	_, err := PullImages(cachetypes.PullConfig{Images: []cachetypes.PullImage{{Name: "missing", Source: "nvcr.io/test/image:v1", Platform: "linux/arm64"}}})
	if err == nil || !strings.Contains(err.Error(), "container builds are disabled") {
		t.Fatalf("unexpected result: %v", err)
	}
	calls, _ := os.ReadFile(log)
	if string(calls) != "manifest inspect nvcr.io/test/image:v1\n" {
		t.Fatalf("unexpected commands: %s", calls)
	}
}
func TestPullDryRunHasNoExtractionSideEffects(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	defer func() { danteexec.DefaultExecMode = old }()
	dir := filepath.Join(t.TempDir(), "untouched")
	_, err := PullImages(cachetypes.PullConfig{WorkingDirectory: dir, Images: []cachetypes.PullImage{{Name: "scout", Source: "nvcr.io/test/image:v1", Platform: "linux/arm64", ExtractPath: "/release"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("dry-run created extraction directory")
	}
}
