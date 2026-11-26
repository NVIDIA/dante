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

// The stack pre-up hook seeds the image host keys as wildcard entries. On a rerun against running guests, it must
// keep the UUID-bound keys the post-up rotation gave them (and drop only the old wildcard entries); otherwise every
// running guest fails host key verification and vm stack up waits for readiness forever.
func TestSeedSSHHostKeysKeepsRotatedGuestKeys(t *testing.T) {
	requireTools(t, "bash", "grep")
	content, err := assets.ReadFile("assets/site/setup-dante-hardware-network.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(content)
	start := strings.Index(script, "seed_ssh_host_keys() {")
	end := strings.Index(script[start:], "\n}\n")
	if start < 0 || end < 0 {
		t.Fatal("seed_ssh_host_keys not found")
	}
	function := script[start : start+end+3]

	hardware, state := t.TempDir(), t.TempDir()
	keys := map[string]string{
		"node-arm64/node-arm64":           "ssh-ed25519 AAAAnode new-node",
		"bmc/bmc":                         "ssh-ed25519 AAAAbmc new-bmc",
		"dpu-arm64/dpu-arm64":             "ssh-ed25519 AAAAdpu new-dpu",
		"nvke-node-arm64/nvke-node-arm64": "ssh-ed25519 AAAAnvke new-nvke",
	}
	for name, key := range keys {
		path := filepath.Join(hardware, "nico-local", name+"-ssh_host_ed25519_key.pub")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(key+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	knownHosts := filepath.Join(state, "ssh", "identity.known_hosts")
	if err := os.MkdirAll(filepath.Dir(knownHosts), 0o700); err != nil {
		t.Fatal(err)
	}
	existing := "vm-* ssh-ed25519 AAAAold old-image\nvm-f0eeebc9 ssh-ed25519 AAAArotated csc-host\n"
	if err := os.WriteFile(knownHosts, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", "set -Eeuo pipefail\nstate_dir=$1 hardware_dir=$2\n"+function+"seed_ssh_host_keys\n",
		"bash", state, hardware)
	cmd.Env = append(os.Environ(), "DSX_SITE_HOST_ARCH=arm64")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got, err := os.ReadFile(knownHosts)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"vm-f0eeebc9 ssh-ed25519 AAAArotated csc-host", "vm-* ssh-ed25519 AAAAnode new-node",
		"vm-* ssh-ed25519 AAAAbmc new-bmc", "vm-* ssh-ed25519 AAAAdpu new-dpu", "vm-* ssh-ed25519 AAAAnvke new-nvke"} {
		if !strings.Contains(string(got), want+"\n") {
			t.Errorf("known_hosts lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(string(got), "AAAAold") {
		t.Errorf("known_hosts keeps the old wildcard entry:\n%s", got)
	}
}
