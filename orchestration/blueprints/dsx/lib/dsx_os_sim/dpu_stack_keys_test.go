// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeStackVM models the two vm commands dpu-stack-keys.sh uses, as vmctl main answers them: `vm inspect <machine>`
// prints the machine's JSON with its stack (or fails for an unknown machine), and `vm stack identity <stack> --public`
// prints only that stack's OpenSSH public key. The four DPF DPUs are in four stacks, as split-dsx-site-stack.py
// writes them; twin-dpu shares dh-dpu's stack.
const fakeStackVM = `#!/bin/sh
case "$*" in
  "inspect dhs-dpu") echo '{"name": "dhs-dpu", "stack": "dsx-site-dhs", "env": {"X": "y"}}' ;;
  "inspect dh-dpu") echo '{"name": "dh-dpu", "stack": "dsx-site-dh", "env": {"X": "y"}}' ;;
  "inspect dh2-dpu") echo '{"name": "dh2-dpu", "stack": "dsx-site-dh2", "env": {"X": "y"}}' ;;
  "inspect dh3-dpu") echo '{"name": "dh3-dpu", "stack": "dsx-site-dh3", "env": {"X": "y"}}' ;;
  "inspect twin-dpu") echo '{"name": "twin-dpu", "stack": "dsx-site-dh"}' ;;
  "inspect loose-dpu") echo '{"name": "loose-dpu"}' ;;
  "stack identity dsx-site-dhs --public") echo 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPofPqdBM1Aau138dszgmeV22jNe5CQdW19pgcsB1AKW vm-managed' ;;
  "stack identity dsx-site-dh --public") echo 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIDp9422kjq7ZsDRSFswK9Rxz0hsLfPYUyPSjVNpYwg2 vm-managed' ;;
  "stack identity dsx-site-dh2 --public") echo 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPZ7ruyST8UzHxInucRgQMBdyX79i+iWKTyRmSc+mi8H vm-managed' ;;
  "stack identity dsx-site-dh3 --public") echo 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFhReugdEwWdaPxQu3kaJth0BFL8YKYPx6wLWRiioeSd vm-managed' ;;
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

// Each DPU's own stack key, once per stack, in C-locale order.
func TestDPUStackKeysListsEachStacksKey(t *testing.T) {
	out, err := runDPUStackKeys(t, "dhs-dpu", "dh-dpu", "dh2-dpu", "dh3-dpu", "twin-dpu")
	if err != nil {
		t.Fatalf("dpu-stack-keys.sh failed: %v: %s", err, out)
	}
	want := []string{
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFhReugdEwWdaPxQu3kaJth0BFL8YKYPx6wLWRiioeSd vm-managed",
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIDp9422kjq7ZsDRSFswK9Rxz0hsLfPYUyPSjVNpYwg2 vm-managed",
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPZ7ruyST8UzHxInucRgQMBdyX79i+iWKTyRmSc+mi8H vm-managed",
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPofPqdBM1Aau138dszgmeV22jNe5CQdW19pgcsB1AKW vm-managed",
	}
	if got := strings.Split(strings.TrimSuffix(out, "\n"), "\n"); !reflect.DeepEqual(got, want) {
		t.Fatalf("keys %q, want %q", got, want)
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
