// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeStackVM models the two vm commands dpu-stack-keys.sh uses, as vmctl main answers them: `vm inspect <machine>`
// prints the machine's JSON with its stack (or fails for an unknown machine), and `vm stack identity <stack> --public`
// prints only that stack's OpenSSH public key.
const fakeStackVM = `#!/bin/sh
case "$*" in
  "inspect dhs-dpu") echo '{"name": "dhs-dpu", "stack": "dsx-site-dhs", "env": {"X": "y"}}' ;;
  "inspect dh-dpu") echo '{"name": "dh-dpu", "stack": "dsx-site-dh"}' ;;
  "inspect dh2-dpu") echo '{"name": "dh2-dpu", "stack": "dsx-site-dh"}' ;;
  "inspect loose-dpu") echo '{"name": "loose-dpu"}' ;;
  "stack identity dsx-site-dhs --public") echo 'ssh-ed25519 AAAAdhs vm-managed' ;;
  "stack identity dsx-site-dh --public") echo 'ssh-ed25519 AAAAdh vm-managed' ;;
  *) echo "vm: unexpected command: $*" >&2; exit 1 ;;
esac
`

func runDPUStackKeys(t *testing.T, dpus ...string) (string, error) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	dir := t.TempDir()
	vm := filepath.Join(dir, "vm")
	script := filepath.Join(dir, "dpu-stack-keys.sh")
	if err := os.WriteFile(vm, []byte(fakeStackVM), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte(readAsset(t, "assets/site/dpu-stack-keys.sh")), 0o755); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	command := exec.Command(bash, append([]string{script, vm}, dpus...)...)
	command.Stdout, command.Stderr = &stdout, &stderr
	err = command.Run()
	if err != nil {
		return stderr.String(), err
	}
	return stdout.String(), nil
}

// Each DPU's own stack key, once per stack (dh-dpu and dh2-dpu share one here).
func TestDPUStackKeysListsEachStacksKey(t *testing.T) {
	out, err := runDPUStackKeys(t, "dhs-dpu", "dh-dpu", "dh2-dpu")
	if err != nil {
		t.Fatalf("dpu-stack-keys.sh failed: %v: %s", err, out)
	}
	if want := "ssh-ed25519 AAAAdh vm-managed\nssh-ed25519 AAAAdhs vm-managed\n"; out != want {
		t.Fatalf("keys %q, want %q", out, want)
	}
}

func TestDPUStackKeysFailsClosed(t *testing.T) {
	for dpu, want := range map[string]string{"missing-dpu": "cannot inspect missing-dpu",
		"loose-dpu": "loose-dpu is not in a vmctl stack"} {
		out, err := runDPUStackKeys(t, "dh-dpu", dpu)
		if err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: err %v, output %q, want an error with %q", dpu, err, out, want)
		}
	}
}
