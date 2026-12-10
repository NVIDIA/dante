// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A destroy that took every stack down deletes the guests' own SSH host keys. It keeps them when a stack did not go
// down (its machines can remain in vm's state and name the keys), and when the teardown fails.
func TestDestroyDeletesTheGuestHostKeys(t *testing.T) {
	failing := "case \"$*\" in *\"show --property LoadState\"*) echo loaded;; *is-active*) exit 0;; esac\nexit 1\n"
	for _, test := range []struct {
		name, systemctl, vm string
		ok, deleted         bool
	}{
		{"stacks down", systemctlAbsentUnits, "#!/bin/sh\nexit 0\n", true, true},
		{"a stack did not go down", systemctlAbsentUnits, "#!/bin/sh\nexit 1\n", true, false},
		{"teardown failed", failing, "#!/bin/sh\nexit 0\n", false, false},
	} {
		h := newDestroyHarness(t, test.systemctl)
		h.write(filepath.Join(h.root, "work/dsx-site/bin/vm"), test.vm)
		keys := filepath.Join(h.state, "ssh/guest-host-keys")
		if err := os.MkdirAll(keys, 0o700); err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(keys, "csc-host"), "private")
		output, err := h.destroy(false)
		if (err == nil) != test.ok {
			t.Fatalf("%s: destroy: %v\n%s", test.name, err, output)
		}
		if _, statErr := os.Stat(keys); test.deleted != os.IsNotExist(statErr) {
			t.Errorf("%s: guest host keys deleted = %t, want %t\n%s", test.name, os.IsNotExist(statErr), test.deleted, output)
		}
	}
}

// Each guest that names DSX_GUEST_HOST_KEY gets its own Ed25519 key, made once and kept 0600 in the state directory.
// Only vm stack up gets the keys, and no key reaches the output or the logs.
func TestStartStacksGivesEachGuestItsOwnHostKey(t *testing.T) {
	h := newStackHarness(t)
	seen := filepath.Join(h.dir, "seen")
	for _, stack := range []string{"csc", "dhs"} {
		h.behavior(stack, `env | grep '^DSX_SITE_GUEST_HOST_KEY_' | sort >"`+seen+`-$stack"`+"\n")
	}
	h.behavior("dh", "env | grep -q '^DSX_SITE_GUEST_HOST_KEY_CSC_HOST=' || status=1\n")
	out, err := h.start()
	if err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	keys := filepath.Join(h.dir, "state/ssh/guest-host-keys")
	if info, err := os.Stat(keys); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("key directory: %v %v", info, err)
	}
	private := map[string][]byte{}
	for _, guest := range []string{"csc-host", "csc-host-bmc", "dhs-host-bmc"} {
		info, err := os.Stat(filepath.Join(keys, guest))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s key: %v %v", guest, info, err)
		}
		private[guest], _ = os.ReadFile(filepath.Join(keys, guest))
		public, _ := os.ReadFile(filepath.Join(keys, guest+".pub"))
		if !strings.HasPrefix(string(public), "ssh-ed25519 ") {
			t.Errorf("%s public key: %q", guest, public)
		}
	}
	if _, err := os.Stat(filepath.Join(keys, "dhs-host")); err == nil {
		t.Error("a blank host without DSX_GUEST_HOST_KEY got a key")
	}
	content, err := os.ReadFile(seen + "-csc")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		name, value, _ := strings.Cut(line, "=")
		guest := strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(name, "DSX_SITE_GUEST_HOST_KEY_")), "_", "-")
		decoded, err := base64.StdEncoding.DecodeString(value)
		if err != nil || !bytes.Equal(decoded, private[guest]) {
			t.Errorf("stack up got %s that is not the key of %s", name, guest)
		}
		if strings.Contains(out, value) || strings.Contains(out, string(private[guest][40:80])) {
			t.Errorf("the output holds the key of %s", guest)
		}
	}
	if count := strings.Count(string(content), "\n"); count != 3 {
		t.Errorf("stack up got %d host key variables, want 3", count)
	}
	logs, _ := filepath.Glob(filepath.Join(h.dir, "state/dsx-site-phases/*"))
	for _, log := range logs {
		text, _ := os.ReadFile(log)
		for guest, key := range private {
			if bytes.Contains(text, key[40:80]) || strings.Contains(string(text), base64.StdEncoding.EncodeToString(key)) {
				t.Errorf("%s holds the key of %s", log, guest)
			}
		}
	}
	mustNotContain(t, "the vm calls", h.calls(), "BEGIN OPENSSH")
	// A second run keeps the keys, so the machines' environment does not change.
	if out, err := h.start(); err != nil {
		t.Fatalf("second start: %v\n%s", err, out)
	}
	for guest, key := range private {
		if again, _ := os.ReadFile(filepath.Join(keys, guest)); !bytes.Equal(again, key) {
			t.Errorf("the second run changed the key of %s", guest)
		}
	}
	// A key whose public half was changed is refused.
	h.write(filepath.Join(keys, "csc-host.pub"), "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBadKeyBadKeyBadKeyBadKeyBadKeyBadKeyBadK x\n", 0o644)
	if out, err := h.start(); err == nil || !strings.Contains(out, "the host key of csc-host does not match") {
		t.Errorf("a mismatched public key was accepted: %v\n%s", err, out)
	}
}

// A manifest that takes DSX_GUEST_HOST_KEY from another host variable is refused before anything starts.
func TestStartStacksRefusesAnUnexpectedHostKeySource(t *testing.T) {
	h := newStackHarness(t)
	h.write(h.manifests[2], "version: \"0.4\"\nname: dsx-site-dh\nvms:\n  dh-host:\n    image: nico-local/blank-host\n"+
		"    env:\n      DSX_GUEST_HOST_KEY: {valueFrom: {env: HOME}}\n", 0o644)
	out, err := h.start()
	if err == nil || !strings.Contains(out, "takes DSX_GUEST_HOST_KEY from an unexpected source") {
		t.Fatalf("an unexpected source was accepted: %v\n%s", err, out)
	}
	if _, statErr := os.Stat(filepath.Join(h.dir, "events")); statErr == nil {
		t.Errorf("a stack started:\n%s", h.events())
	}
}

// A guest with a key from its config drive is not rotated: its known_hosts entry comes from the key file, and the
// final SSH check verifies it. A guest without one keeps the rotation. A missing key file stops the run.
func TestHostKeysFromTheConfigDriveAreTrustedWithoutRotation(t *testing.T) {
	run := func(pub bool) (*siteScripts, string, error) {
		s := newSiteScripts(t, "timeout")
		keys := filepath.Join(s.dir, "state/ssh/guest-host-keys")
		if err := os.MkdirAll(keys, 0o700); err != nil {
			t.Fatal(err)
		}
		if pub {
			s.write(filepath.Join(keys, "dh3-host-bmc.pub"), "ssh-ed25519 AAAApreboot dsx-site-dh3-host-bmc\n", 0o644)
		}
		s.vm(`case "$1 $2" in
  "inspect dh3-host") echo '{"image": "nico-local/blank-host", "id": "00000000-0000-0000-0000-000000000001"}' ;;
  "inspect dh3-host-bmc") echo '{"image": "nico-local/bmc", "id": "00000000-0000-0000-0000-000000000003", "env": {"DSX_GUEST_HOST_KEY": "c2VjcmV0"}}' ;;
  "inspect dh3-dpu-bmc") echo '{"image": "nico-local/bmc", "id": "00000000-0000-0000-0000-000000000004"}' ;;
  inspect\ *) exit 1 ;;
  shell\ *) case "$*" in *ssh-keygen*) echo "ssh-ed25519 AAAA$2" ;; esac ;;
esac
`)
		out, err := s.run([]string{"DSX_SITE_ROLES=dh3"}, "rotate-dsx-guest-host-keys.sh")
		return s, out, err
	}
	s, out, err := run(true)
	if err != nil {
		t.Fatalf("rotate-dsx-guest-host-keys.sh: %v\n%s", err, out)
	}
	known, err := os.ReadFile(filepath.Join(s.dir, "state/ssh/identity.known_hosts"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "vm-00000000-0000-0000-0000-000000000003 ssh-ed25519 AAAApreboot\n" +
		"vm-00000000-0000-0000-0000-000000000004 ssh-ed25519 AAAAdh3-dpu-bmc\n"; string(known) != want {
		t.Fatalf("known_hosts:\n%s\nwant:\n%s", known, want)
	}
	mustNotContain(t, "the vm calls", s.calls(), "shell dh3-host-bmc -- sudo sh -c")
	mustContain(t, "the vm calls", s.calls(), "shell dh3-host-bmc -- true", "shell dh3-dpu-bmc -- sudo sh -c")
	mustNotContain(t, "the output", out, "c2VjcmV0")

	if _, out, err := run(false); err == nil || !strings.Contains(out, "dh3-host-bmc.pub is missing") {
		t.Errorf("a missing key file did not stop the run: %v\n%s", err, out)
	}
}

// The addresses in the site manifest are the ones configure-dsx-site-network.sh sets: with every guest's boot-time
// setup finished, it sets only csc-host's address. A guest whose setup failed gets its address as before.
func TestSiteNetworkUsesTheAddressesSetAtBoot(t *testing.T) {
	if err := exec.Command("python3", "-c", "import yaml").Run(); err != nil {
		t.Skip("PyYAML is unavailable")
	}
	// The check runs in the guest: here with a systemctl whose unit failed in the guest named failed, and an ip that
	// shows the guest's site address, except in the guest named moved (its address came from the DHCP hand-off).
	run := func(failed, moved string) (*siteScripts, string) {
		s := newSiteScripts(t)
		s.stub("sudo", "#!/bin/sh\nexit 0\n")
		s.stub("ping", "#!/bin/sh\nexit 0\n")
		s.stub("ip", "#!/bin/sh\necho 'default via 192.0.2.1 dev eth0'\n")
		guestBin := filepath.Join(s.dir, "guest-bin")
		if err := os.MkdirAll(guestBin, 0o755); err != nil {
			t.Fatal(err)
		}
		s.write(filepath.Join(guestBin, "systemctl"), `#!/bin/sh
case "$1" in
  is-active) [ "$GUEST" != "`+failed+`" ] ;;
  is-failed) [ "$GUEST" = "`+failed+`" ] ;;
  *) exit 1 ;;
esac
`, 0o755)
		s.write(filepath.Join(guestBin, "ip"), `#!/bin/sh
address=$CIDR; [ "$GUEST" != "`+moved+`" ] || address=10.99.0.7/24
echo "2: enp1s0    inet $address brd 10.255.255.255 scope global enp1s0"
`, 0o755)
		s.write(filepath.Join(s.dir, "etc/resolv.conf"), "nameserver 192.0.2.53\n", 0o644)
		manifest := s.write(filepath.Join(s.dir, "stack.yaml"), readAsset(t, "assets/site/stack-arm64.yaml"), 0o644)
		s.vm(`case "$*" in
  "network inspect --format json "*) echo '{"host_interface": "br0"}' ;;
  "inspect "*) python3 -c 'import json, sys, yaml
guest = yaml.safe_load(open(sys.argv[1]))["vms"][sys.argv[2]]
env = {name: value.get("value", "from-host") for name, value in (guest.get("env") or {}).items()}
print(json.dumps({"image": guest["image"], "env": env}))' "` + manifest + `" "$2" ;;
  "shell "*" -- sh -c "*) GUEST=$2 CIDR=$8 PATH="` + guestBin + `:$PATH"; export GUEST CIDR PATH; shift 3; exec "$@" ;;
esac
`)
		out, err := s.run(nil, "configure-dsx-site-network.sh")
		if err != nil {
			t.Fatalf("configure-dsx-site-network.sh: %v\n%s", err, out)
		}
		return s, out
	}
	s, out := run("none", "none")
	mustContain(t, "the output", out, "PASS", "csc-dpu ", "(set at boot)")
	for _, line := range strings.Split(s.calls(), "\n") {
		if strings.HasPrefix(line, "cp ") && !strings.Contains(line, "csc-host:") {
			t.Errorf("an address set at boot was set again: %s", line)
		}
	}
	mustContain(t, "the vm calls", s.calls(), "cp "+filepath.Join(s.home, "configure-dsx-guest-network.sh")+" csc-host:")
	for _, guest := range []string{"csc-dpu", "csc-dpu-bmc", "csc-host-bmc", "dhs-dpu-bmc", "dhs-host-bmc", "dh-dpu-bmc",
		"dh-host-bmc", "dh2-dpu-bmc", "dh2-host-bmc", "dh3-dpu-bmc", "dh3-host-bmc"} {
		if !strings.Contains(out, fmt.Sprintf("guest %-14s", guest)) || !strings.Contains(s.calls(), "shell "+guest+" -- sh -c") {
			t.Errorf("%s: its boot-time address setup was not checked", guest)
		}
	}

	for _, test := range []struct{ failed, moved string }{{"dh2-host-bmc", "none"}, {"none", "dh2-host-bmc"}} {
		s, out = run(test.failed, test.moved)
		mustContain(t, "the output", out, "dh2-host-bmc   boot-time address is not in place")
		mustContain(t, "the vm calls", s.calls(), "shell dh2-host-bmc -- sudo sh /tmp/configure-dsx-guest-network.sh "+
			"enp1s0 02:00:00:04:00:04 10.45.1.44/24   10.44.0.0/15,10.45.1.1")
		mustNotContain(t, "the vm calls", s.calls(), "shell dh2-dpu-bmc -- sudo sh /tmp/configure-dsx-guest-network.sh")
	}
}

// guestBoot runs dsx-guest-boot.sh with its paths under a test directory.
func guestBoot(t *testing.T, dir, environment, mode string) (string, error) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "environment"), []byte(environment), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("sh", writeAsset(t, filepath.Join(dir, "assets"), "site/dsx-guest-boot.sh"), mode)
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"), "DSX_GUEST_ENVIRONMENT=" + filepath.Join(dir, "environment"),
		"DSX_GUEST_SSH_DIR=" + filepath.Join(dir, "ssh"), "DSX_GUEST_STATE_DIR=" + filepath.Join(dir, "state"),
		"DSX_GUEST_NETWORK_HELPER=" + filepath.Join(dir, "helper.sh"),
	}
	output, err := command.CombinedOutput()
	return string(output), err
}

// The guest installs its own key from the config drive in place of the image's keys, and refuses a value that is
// not an Ed25519 private key without touching the key it has.
func TestGuestBootInstallsTheHostKey(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is unavailable")
	}
	dir := t.TempDir()
	ssh := filepath.Join(dir, "ssh")
	if err := os.MkdirAll(ssh, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ssh_host_ed25519_key", "ssh_host_ed25519_key.pub", "ssh_host_rsa_key", "ssh_host_rsa_key.pub"} {
		if err := os.WriteFile(filepath.Join(ssh, name), []byte("image "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	key := filepath.Join(dir, "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	private, _ := os.ReadFile(key)
	public, _ := os.ReadFile(key + ".pub")
	encoded := base64.StdEncoding.EncodeToString(private)

	if out, err := guestBoot(t, dir, "OTHER='x'\n", "host-key"); err != nil {
		t.Fatalf("without a key: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(ssh, "ssh_host_ed25519_key")); string(got) != "image ssh_host_ed25519_key" {
		t.Fatal("a guest without DSX_GUEST_HOST_KEY changed its key")
	}
	for _, bad := range []string{"not-base64!", base64.StdEncoding.EncodeToString([]byte("not a key"))} {
		if out, err := guestBoot(t, dir, "DSX_GUEST_HOST_KEY='"+bad+"'\n", "host-key"); err == nil {
			t.Errorf("value %q was accepted:\n%s", bad, out)
		}
		if got, _ := os.ReadFile(filepath.Join(ssh, "ssh_host_ed25519_key")); string(got) != "image ssh_host_ed25519_key" {
			t.Fatalf("a bad value %q replaced the key", bad)
		}
	}
	out, err := guestBoot(t, dir, "DSX_GUEST_HOST_KEY='"+encoded+"'\n", "host-key")
	if err != nil {
		t.Fatalf("host-key: %v\n%s", err, out)
	}
	if strings.Contains(out, encoded[:40]) || strings.Contains(out, "OPENSSH") {
		t.Errorf("the output holds the key:\n%s", out)
	}
	installed, _ := os.ReadFile(filepath.Join(ssh, "ssh_host_ed25519_key"))
	installedPublic, _ := os.ReadFile(filepath.Join(ssh, "ssh_host_ed25519_key.pub"))
	if !bytes.Equal(installed, private) || strings.Join(strings.Fields(string(installedPublic))[:2], " ") !=
		strings.Join(strings.Fields(string(public))[:2], " ") {
		t.Fatalf("installed key differs from the config drive's:\n%s", installedPublic)
	}
	if info, _ := os.Stat(filepath.Join(ssh, "ssh_host_ed25519_key")); info.Mode().Perm() != 0o600 {
		t.Errorf("private key mode %o", info.Mode().Perm())
	}
	for _, name := range []string{"ssh_host_rsa_key", "ssh_host_rsa_key.pub"} {
		if _, err := os.Stat(filepath.Join(ssh, name)); err == nil {
			t.Errorf("%s was kept", name)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(ssh, ".dsx-guest-host-key.*")); len(leftovers) != 0 {
		t.Errorf("temporary files were left: %v", leftovers)
	}
	// The next boot finds the key in place.
	if out, err := guestBoot(t, dir, "DSX_GUEST_HOST_KEY='"+encoded+"'\n", "host-key"); err != nil || strings.Contains(out, "installed") {
		t.Errorf("second boot: %v\n%s", err, out)
	}
}

// The guest applies its address once with configure-dsx-guest-network.sh's arguments ("-" is an empty one), and not
// again at a later boot. A failed apply is tried again at the next boot.
func TestGuestBootAppliesTheAddressOnce(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	helper := func(status int) {
		script := fmt.Sprintf("#!/bin/sh\nfor a in \"$@\"; do printf '[%%s]' \"$a\"; done >>%s\necho >>%s\nexit %d\n", calls, calls, status)
		if err := os.WriteFile(filepath.Join(dir, "helper.sh"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const value = "enp1s0 02:00:00:01:00:01 10.44.1.11/24 - - 10.44.0.0/15,10.44.1.1"
	helper(1)
	if out, err := guestBoot(t, dir, "DSX_GUEST_NETWORK='"+value+"'\n", "network"); err == nil {
		t.Fatalf("a failed helper passed:\n%s", out)
	}
	helper(0)
	for range 2 {
		if out, err := guestBoot(t, dir, "DSX_GUEST_NETWORK='"+value+"'\n", "network"); err != nil {
			t.Fatalf("network: %v\n%s", err, out)
		}
	}
	content, _ := os.ReadFile(calls)
	const args = "[enp1s0][02:00:00:01:00:01][10.44.1.11/24][][][10.44.0.0/15,10.44.1.1]\n"
	if string(content) != args+args {
		t.Errorf("helper calls:\n%s\nwant the failed one and one more:\n%s", content, args+args)
	}
	if out, err := guestBoot(t, dir, "DSX_GUEST_NETWORK='a b'\n", "network"); err == nil {
		t.Errorf("two arguments were accepted:\n%s", out)
	}
}

// Every image the site builds carries the two boot-time units, enabled, and the units run at the right point of the
// boot: the host key before sshd, the address after the first boot hook (cloud-init.target, not multi-user.target,
// which cloud-final.service comes after).
func TestGuestImagesCarryTheBootUnits(t *testing.T) {
	for _, name := range []string{"assets/site/build-vmctl-images.sh", "assets/site/nvke/build-nvke-vmctl-image.sh"} {
		script := readAsset(t, name)
		mustContain(t, name, script,
			"for file in dsx-guest-boot.sh dsx-guest-host-key.service dsx-guest-network.service configure-dsx-guest-network.sh; do",
			"install -m 0755 /tmp/dsx-guest-boot.sh /usr/local/libexec/dsx-guest-boot",
			"install -m 0755 /tmp/configure-dsx-guest-network.sh /usr/local/libexec/configure-dsx-guest-network",
			"systemctl enable dsx-guest-host-key.service dsx-guest-network.service")
	}
	mustContain(t, "dsx-guest-host-key.service", readAsset(t, "assets/site/dsx-guest-host-key.service"),
		"DefaultDependencies=no", "After=local-fs.target cloud-init.service cloud-init-network.service", "Before=ssh.service ssh.socket",
		"ExecStart=/usr/local/libexec/dsx-guest-boot host-key")
	network := readAsset(t, "assets/site/dsx-guest-network.service")
	mustContain(t, "dsx-guest-network.service", network, "After=cloud-final.service vm-nico-node-bootstrap.service",
		"ExecStart=/usr/local/libexec/dsx-guest-boot network", "WantedBy=cloud-init.target")
	mustNotContain(t, "dsx-guest-network.service", network, "multi-user.target")
}
