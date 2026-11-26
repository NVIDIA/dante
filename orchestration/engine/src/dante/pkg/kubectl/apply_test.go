// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"os"
	"path/filepath"
	"testing"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestServerSideApplyPreservesConflicts(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "execute"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	bin := t.TempDir()
	script := `#!/bin/sh
server_side=false
for arg do
  case "$arg" in
    --server-side) server_side=true ;;
    --force-conflicts) exit 90 ;;
  esac
done
[ "$server_side" = true ] || exit 91
if [ "$APPLY_CONFLICT" = true ]; then
  echo 'Apply failed with a field ownership conflict' >&2
  exit 1
fi
`
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, conflict := range []string{"false", "true"} {
		t.Setenv("APPLY_CONFLICT", conflict)
		err := (client{}).ApplyByManifest(ApplyByManifestRequest{ManifestPath: "crds.yaml", ServerSide: true})
		if (err != nil) != (conflict == "true") {
			t.Fatalf("conflict=%s: %v", conflict, err)
		}
	}
}
