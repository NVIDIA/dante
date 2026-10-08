// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package ocicopy

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/ocicopy/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPullOCI(t *testing.T) {
	for _, mode := range []string{"copy", "existing", "conflict", "auth", "wrong-copy", "dry-run"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			digest := "sha256:" + strings.Repeat("a", 64)
			script := `#!/bin/sh
printf '%s\n' "$*" >> "$OCI_TEST_DIR/calls"
if [ "$1" = cp ]; then touch "$OCI_TEST_DIR/copied"; exit 0; fi
case "$OCI_TEST_MODE" in
 auth) echo 'unauthorized' >&2; exit 1;;
 conflict) echo "sha256:bbbb"; exit 0;;
 existing) echo "$OCI_TEST_DIGEST"; exit 0;;
esac
if [ -f "$OCI_TEST_DIR/copied" ]; then
 if [ "$OCI_TEST_MODE" = wrong-copy ]; then echo wrong; else echo "$OCI_TEST_DIGEST"; fi
 exit 0
fi
echo 'registry: not found' >&2
exit 1
`
			if err := os.WriteFile(filepath.Join(dir, "oras"), []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			t.Setenv("OCI_TEST_DIR", dir)
			t.Setenv("OCI_TEST_MODE", mode)
			t.Setenv("OCI_TEST_DIGEST", digest)
			t.Setenv("DOCKER_CONFIG", dir)
			old := danteexec.DefaultExecMode
			danteexec.DefaultExecMode = "standard"
			defer func() { danteexec.DefaultExecMode = old }()
			if mode == "dry-run" {
				danteexec.DefaultExecMode = mode
			}
			tls := false
			result, err := Pull(types.Config{DestinationTLS: &tls, Artifacts: []types.Artifact{{Source: "nvcr.io/team/chart@" + digest, Destination: "127.0.0.1:5000/lab/chart:v1"}}})
			wantError := mode == "conflict" || mode == "auth" || mode == "wrong-copy"
			if (err != nil) != wantError {
				t.Fatalf("result %v error %v", result, err)
			}
			calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
			copied := strings.Contains(string(calls), "cp ")
			if copied != (mode == "copy" || mode == "wrong-copy") {
				t.Fatalf("unexpected copy: %s", calls)
			}
			if mode == "dry-run" && (len(calls) > 0 || result.Complete) {
				t.Fatal("dry-run executed or claimed success")
			}
			if mode == "copy" && (!result.Complete || !strings.Contains(string(calls), "--to-plain-http")) {
				t.Fatalf("missing verification or HTTP transport: %s", calls)
			}
		})
	}
}
