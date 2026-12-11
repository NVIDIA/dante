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

// suffixHarness sources a generated bf.cfg suffix as the BFB installer sources bf.cfg, with the installer's target
// commands replaced by recorders, and runs its install hook. MODE is what precedes the suffix in bf.cfg: "dpf" (DPF's
// bf.cfg, which defines its own bfb_custom_action1), "native" (the proxy's marker for NICo's native install), "alone",
// or "default" (the bf.cfg a stock unit's RShim device delivers for a BFB without one: the suffix file already starts
// with the marker, and nothing else precedes it).
// The hook also writes and reads files of the installed root and the consoles directly; ROOT stands in for them: the
// redirections to and from /mnt and the console devices are pointed into it in the sourced copy, nothing else is
// changed, and it starts with the host key that the recorded ssh-keygen would have made.
// The suffix picks the install disk from the PCI bus of the machine it runs on. That lookup is pointed into ROOT too,
// so the result does not depend on the disks of the machine that runs the test; BOARD "nvme" puts an NVMe controller
// there.
const suffixHarness = `set -u
suffix=$1 calls=$2 mode=$3 root=$4 board=${5:-}
command mkdir -p "$root/etc/ssh"
echo "ssh-ed25519 AAAAfakehostkey root@dpu" >"$root/etc/ssh/ssh_host_ed25519_key.pub"
command sed -e "s#\([<>]\)/mnt/#\1$root/#g" -e "s#in /dev/ttyAMA0 /dev/console;#in $root/console;#" \
  -e "s#/sys/bus/pci/devices/#$root/sys/bus/pci/devices/#" "$suffix" >"$root/suffix.sh"
command grep -q "$root/sys/bus/pci/devices/" "$root/suffix.sh" || { echo "the suffix no longer reads the PCI bus" >&2; exit 1; }
if [ "$board" = nvme ]; then
  command mkdir -p "$root/sys/bus/pci/devices/0000:00:05.0"
  echo 0x010802 >"$root/sys/bus/pci/devices/0000:00:05.0/class"
fi
suffix=$root/suffix.sh
ln() { echo "ln $*" >>"$calls"; }
mkdir() { echo "mkdir $*" >>"$calls"; shift; command mkdir -p "$root${1#/mnt}"; }
case $mode in
  dpf) bfb_custom_action1() { echo "dpf-action1" >>"$calls"; } ;;
  native) DSX_SITE_NATIVE_INSTALL=yes ;;
esac
. "$suffix"
chroot() { echo "chroot $*" >>"$calls"; cat >/dev/null; }
dsx_site_platform() { echo "platform $*" >>"$calls"; }
rm() { echo "rm $*" >>"$calls"; }
sed() { echo "sed $*" >>"$calls"; }
bfb_custom_action1 </dev/null
echo "status $? device=$device" >>"$calls"
`

// The virtual-board suffix is the whole bf.cfg of NICo's native install: it must run without DPF's bf.cfg before it,
// skip only the normalization of DPF's cloud-init seed there, and behave as before after DPF's bf.cfg.
func TestBFCfgSuffixRunsWithAndWithoutDPFsBFCfg(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not available")
	}
	if exec.Command(python, "-c", "import yaml").Run() != nil {
		t.Skip("python3 has no yaml module")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not available")
	}
	dir := t.TempDir()
	stack := `vms:
  dh-dpu:
    image: nico-local/blank-dpu
    nics:
      - {mac: "02:00:00:03:00:02", network: dh-oob}
      - {mac: "02:00:00:03:00:03", network: dh-wire0}
      - {mac: "02:00:00:03:00:04", network: dh-wire1}
      - {mac: "02:00:00:03:00:05", network: dh-host-link}
      - {mac: "02:00:00:03:00:06", network: dh-dpu-tmfifo}
  dh-host:
    image: nico-local/node
`
	for name, content := range map[string]string{"stack.yaml": stack, "harness.sh": suffixHarness,
		"keys.pub": "ssh-ed25519 " + strings.Repeat("A", 68) + " vm\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	suffix := filepath.Join(dir, "suffix.sh")
	generate := exec.Command(python, "assets/site/dpf-bfcfg/make-bfcfg-suffix.py", filepath.Join(dir, "stack.yaml"),
		filepath.Join(dir, "keys.pub"), suffix)
	if output, err := generate.CombinedOutput(); err != nil {
		t.Fatalf("make-bfcfg-suffix.py: %v\n%s", err, output)
	}
	// The default bf.cfg of a stock unit's RShim device, as stock-dpu-bmc-roles.py composes it.
	generated, err := os.ReadFile(suffix)
	if err != nil {
		t.Fatal(err)
	}
	marker := "DSX_SITE_NATIVE_INSTALL=yes\n"
	if !strings.Contains(readAsset(t, "assets/site/stock-dpu-bmc-roles.py"), `NATIVE_INSTALL = "DSX_SITE_NATIVE_INSTALL=yes\n"`) {
		t.Fatal("stock-dpu-bmc-roles.py no longer starts the default bf.cfg with the native-install marker")
	}
	deviceDefault := filepath.Join(dir, "default.sh")
	if err := os.WriteFile(deviceDefault, append([]byte(marker), generated...), 0o600); err != nil {
		t.Fatal(err)
	}
	const normalize = "chroot /mnt python3 /usr/local/libexec/rshim-cloud-config"
	for _, check := range []struct {
		mode              string
		prior, normalized bool
		nvme              bool
	}{
		{mode: "dpf", prior: true, normalized: true},
		{mode: "native"},
		// Without the proxy's marker nothing is skipped: the suffix after DPF's bf.cfg is unchanged.
		{mode: "alone", normalized: true},
		// A stock unit's RShim device delivers its default as the whole bf.cfg: it must skip the DPF-only step by
		// itself, or that step fails without DPF's seed and the hook stops before it sets the virtual UART.
		{mode: "default"},
		// A board with an NVMe controller: the disk is the NVMe one, and the virtio partition links are not made.
		{mode: "default", nvme: true},
		{mode: "dpf", prior: true, normalized: true, nvme: true},
	} {
		name, board, device := check.mode, "", "/dev/vda"
		if check.nvme {
			name, board, device = check.mode+"-nvme", "nvme", "/dev/nvme0n1"
		}
		calls := filepath.Join(dir, name+".calls")
		root := filepath.Join(dir, name+".root")
		source := suffix
		if check.mode == "default" {
			source = deviceDefault
		}
		run := exec.Command(bash, filepath.Join(dir, "harness.sh"), source, calls, check.mode, root, board)
		if output, err := run.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, output)
		}
		raw, err := os.ReadFile(calls)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		recorded := "\n" + string(raw)
		if lines[len(lines)-1] != "status 0 device="+device || lines[len(lines)-2] != "chroot /mnt update-grub" {
			t.Errorf("%s: the install hook did not finish:\n%s", name, raw)
		}
		if got := strings.Contains(recorded, "\nln -sfn vda1 /dev/vdap1\n"); got == check.nvme {
			t.Errorf("%s: virtio partition links made: %v, want %v\n%s", name, got, !check.nvme, raw)
		}
		for _, want := range []string{"\nplatform /mnt\n", "\nchroot /mnt ssh-keygen -A\n",
			"\nchroot /mnt systemctl enable rshim-platform-network.service "} {
			if !strings.Contains(recorded, want) {
				t.Errorf("%s: the virtual-board step %q did not run:\n%s", name, strings.TrimSpace(want), raw)
			}
		}
		// cloud-init must keep the host key the hook made, and that key goes to the console with a nonce, in every mode.
		kept, err := os.ReadFile(filepath.Join(root, "etc/cloud/cloud.cfg.d/99-preserve-ssh-host-keys.cfg"))
		if err != nil || string(kept) != "ssh_deletekeys: false\n" {
			t.Errorf("%s: the hook did not tell cloud-init to keep the host keys: %q, %v", name, kept, err)
		}
		console, _ := os.ReadFile(filepath.Join(root, "console"))
		if fields := strings.Fields(string(console)); len(fields) != 4 || fields[0] != "DSX-HOSTKEY" || len(fields[1]) != 32 ||
			fields[2] != "ssh-ed25519" || fields[3] != "AAAAfakehostkey" {
			t.Errorf("%s: the hook did not print the host key with a nonce on the console: %q", name, console)
		}
		if got := strings.Contains(recorded, "\ndpf-action1\n"); got != check.prior {
			t.Errorf("%s: DPF's own install hook ran: %v, want %v", name, got, check.prior)
		}
		if got := strings.Contains(recorded, "\n"+normalize+"\n"); got != check.normalized {
			t.Errorf("%s: DPF's cloud-init seed normalized: %v, want %v\n%s", name, got, check.normalized, raw)
		}
	}
}
