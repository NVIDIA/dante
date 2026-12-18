// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const growMachineID = "00000000-0000-0000-0000-0000000c5c01"

// growFixture runs grow-dsx-csc-root.sh against a csc-host with an NVMe root: a QMP socket that reports the root
// image's size from the rootsize file (a 512 GiB data disk beside it) and refuses a live resize as QEMU's NVMe controller does, a ps that names the
// socket while csc-host runs, a vm that stops and starts it, and a qemu-img that resizes the image offline.
type growFixture struct {
	*siteScripts
	image string
}

func newGrowFixture(t *testing.T, rootGiB int, running bool) *growFixture {
	s := newSiteScripts(t)
	f := &growFixture{siteScripts: s, image: filepath.Join(s.dir, "csc-host-root.qcow2")}
	s.write(f.image, "", 0o644)
	f.setRoot(int64(rootGiB) << 30)
	if running {
		s.write(filepath.Join(s.dir, "running"), "", 0o644)
	}
	// A short directory: a Unix socket path has a length limit.
	socketDir, err := os.MkdirTemp("", "qmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(socketDir) })
	socket := filepath.Join(socketDir, "qmp.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go f.serveQMP(listener)

	s.stub("ps", "#!/bin/bash\n[[ -f "+filepath.Join(s.dir, "running")+" ]] || exit 0\n"+
		"echo \"qemu-system-aarch64 -uuid "+growMachineID+" -qmp unix:"+socket+",server=on,wait=off\"\n")
	s.stub("qemu-img", "#!/bin/bash\necho \"$*\" >>"+filepath.Join(s.dir, "qemu-img")+"\n"+
		"[[ ! -f "+filepath.Join(s.dir, "qemu-img-fails")+" ]] || exit 1\n"+
		"echo \"$5\" >"+filepath.Join(s.dir, "rootsize")+"\n")
	// The guest's disks: an NVMe root (its size from the rootsize file) and a 512 GiB NVMe data disk; a test adds
	// more with addGuestDisk.
	f.addGuestDisk("nvme0n1", 0, "")
	f.addGuestDisk("nvme1n1", 512<<30, "")
	s.stub("udevadm", "#!/bin/bash\n")
	s.stub("findmnt", "#!/bin/bash\necho /dev/nvme0n1p2\n")
	s.stub("lsblk", "#!/bin/bash\ndir="+s.dir+"\n"+`case "$*" in
  "-srno NAME,TYPE /dev/mapper/ubuntu--vg-ubuntu--lv") printf 'ubuntu--vg-ubuntu--lv lvm\nnvme0n1p3 part\nnvme0n1 disk\n' ;;
  "-srno NAME,TYPE /dev/nvme0n1p2") printf 'nvme0n1p2 part\nnvme0n1 disk\n' ;;
  "-bdno SIZE /dev/nvme0n1") cat "$dir/rootsize" ;;
  "-bdno NAME,SIZE,TYPE")
    if [[ -f $dir/inventory-fails ]]; then echo "nvme0n1 $(cat "$dir/rootsize") disk"; exit 1; fi
    [[ ! -f $dir/inventory-empty ]] || exit 0
    while read -r name size; do
      [[ $name != nvme0n1 ]] || size=$(cat "$dir/rootsize"); echo "$name $size disk"; done <"$dir/disks" ;;
  *) exit 1 ;;
esac
`)
	s.stub("blkid", "#!/bin/bash\ndir="+s.dir+"\n"+`# blkid -o value -s TYPE|LABEL /dev/NAME
f=$dir/blkid-${5#/dev/}-$4
[[ -f $f ]] || exit 2
cat "$f"
`)
	s.vm(`dir=` + s.dir + `
case "$*" in
  "inspect csc-host") [[ -f $dir/running ]] && state=running || state=stopped
    echo "{\"id\": \"` + growMachineID + `\", \"state\": \"$state\"}" ;;
  "stop csc-host") rm -f "$dir/running" ;;
  "start csc-host") [[ ! -f $dir/start-fails ]] || exit 1; touch "$dir/running" ;;
  "shell csc-host -- true") [[ -f $dir/running ]] ;;
  "shell csc-host -- sudo bash -s"*) [[ -f $dir/running ]] || exit 1
    script=$(cat)
    [[ $script != *"lsblk -srno"* ]] || bash -c "$script" ;;
  "shell csc-host -- df -h --output=size /") printf 'Size\n256G\n' ;;
  *) exit 1 ;;
esac
`)
	return f
}

// addGuestDisk lists a whole disk in the guest's lsblk; fstype and label, when set, are what blkid reports for it.
func (f *growFixture) addGuestDisk(name string, bytes int64, fstype string, label ...string) {
	disks := f.read("disks")
	f.write(filepath.Join(f.dir, "disks"), disks+fmt.Sprintf("%s %d\n", name, bytes), 0o644)
	if fstype != "" {
		f.write(filepath.Join(f.dir, "blkid-"+name+"-TYPE"), fstype+"\n", 0o644)
	}
	for _, l := range label {
		f.write(filepath.Join(f.dir, "blkid-"+name+"-LABEL"), l+"\n", 0o644)
	}
}

func (f *growFixture) setRoot(bytes int64) {
	f.write(filepath.Join(f.dir, "rootsize"), strconv.FormatInt(bytes, 10)+"\n", 0o644)
}

func (f *growFixture) serveQMP(listener net.Listener) {
	for {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		go func() {
			defer connection.Close()
			lines := bufio.NewScanner(connection)
			fmt.Fprintln(connection, `{"QMP": {"version": {}, "capabilities": []}}`)
			for lines.Scan() {
				var command struct {
					Execute string `json:"execute"`
				}
				if json.Unmarshal(lines.Bytes(), &command) != nil {
					return
				}
				switch command.Execute {
				case "query-block":
					size, _ := os.ReadFile(filepath.Join(f.dir, "rootsize"))
					fmt.Fprintf(connection, `{"return": [{"device": "vm-root-disk", "inserted": {"image": `+
						`{"virtual-size": %s, "filename": %q, "format": "qcow2"}}}]}`+"\n", strings.TrimSpace(string(size)), f.image)
				case "block_resize":
					fmt.Fprintln(connection, `{"error": {"class": "GenericError", "desc": "Permission conflict on node 'root': `+
						`permissions 'resize' are both required by an unnamed block device and unshared by nvme"}}`)
				default:
					fmt.Fprintln(connection, `{"return": {}}`)
				}
			}
		}()
	}
}

func (f *growFixture) running() bool {
	_, err := os.Stat(filepath.Join(f.dir, "running"))
	return err == nil
}

// An NVMe root cannot grow while csc-host runs: csc-host is stopped, its image grown and csc-host started again.
func TestGrowCSCRootResizesAnNVMeRootOffline(t *testing.T) {
	f := newGrowFixture(t, 8, true)
	out, err := f.run(nil, "grow-dsx-csc-root.sh")
	if err != nil {
		t.Fatalf("grow-dsx-csc-root.sh: %v\n%s", err, out)
	}
	mustContain(t, "the vm calls", f.calls(), "stop csc-host\nstart csc-host\n")
	mustContain(t, "qemu-img", f.read("qemu-img"), fmt.Sprintf("resize -f qcow2 %s %d", f.image, int64(256)<<30))
	if !f.running() {
		t.Fatal("csc-host was left stopped")
	}
}

// A resize that fails while csc-host is stopped starts csc-host again, so that the next run finds it running.
func TestGrowCSCRootStartsCSCHostAgainAfterAFailedResize(t *testing.T) {
	f := newGrowFixture(t, 8, true)
	f.write(filepath.Join(f.dir, "qemu-img-fails"), "", 0o644)
	out, err := f.run(nil, "grow-dsx-csc-root.sh")
	if err == nil {
		t.Fatalf("a failed offline resize passed:\n%s", out)
	}
	mustContain(t, "the output", out, "starting csc-host again after its failed offline root disk resize")
	mustContain(t, "the vm calls", f.calls(), "stop csc-host\nstart csc-host\n")
	if !f.running() {
		t.Fatal("csc-host was left stopped after the failed resize")
	}
	if err := os.Remove(filepath.Join(f.dir, "qemu-img-fails")); err != nil {
		t.Fatal(err)
	}
	if out, err := f.run(nil, "grow-dsx-csc-root.sh"); err != nil {
		t.Fatalf("the run after a failed resize: %v\n%s", err, out)
	}
}

// A csc-host that an earlier run left stopped (its start failed too) is started, and its root grown as usual.
func TestGrowCSCRootStartsAStoppedCSCHost(t *testing.T) {
	f := newGrowFixture(t, 8, false)
	out, err := f.run(nil, "grow-dsx-csc-root.sh")
	if err != nil {
		t.Fatalf("grow-dsx-csc-root.sh with csc-host stopped: %v\n%s", err, out)
	}
	mustContain(t, "the output", out, "csc-host is stopped, as an interrupted offline root disk resize leaves it")
	mustContain(t, "the vm calls", f.calls(), "inspect csc-host\nstart csc-host\nshell csc-host -- true\n", "stop csc-host\nstart csc-host\n")
	if !f.running() {
		t.Fatal("csc-host was left stopped")
	}

	// A root that is already grown is left as it is, without a restart.
	if err := os.Remove(filepath.Join(f.dir, "calls")); err != nil {
		t.Fatal(err)
	}
	if out, err := f.run(nil, "grow-dsx-csc-root.sh"); err != nil {
		t.Fatalf("rerun: %v\n%s", err, out)
	}
	mustNotContain(t, "the vm calls on a rerun", f.calls(), "stop", "start")
}

// A missing or partial inventory cannot establish that the root will remain the smallest disk.
func TestGrowCSCRootRequiresDiskInventory(t *testing.T) {
	for _, mode := range []string{"fails", "empty"} {
		t.Run(mode, func(t *testing.T) {
			f := newGrowFixture(t, 8, true)
			f.write(filepath.Join(f.dir, "inventory-"+mode), "", 0o644)
			out, err := f.run([]string{"DSX_CSC_ROOT_GIB=600"}, "grow-dsx-csc-root.sh")
			if err == nil {
				t.Fatalf("resize proceeded without a complete disk inventory:\n%s", out)
			}
			mustNotContain(t, "the vm calls", f.calls(), "stop", "start")
			if f.read("qemu-img") != "" {
				t.Fatal("the root image was resized")
			}
		})
	}
}

// The CSC OS installer images the smallest disk: a DSX_CSC_ROOT_GIB that is not smaller than the data disk is refused
// before csc-host is stopped.
func TestGrowCSCRootRefusesARootAsLargeAsTheDataDisk(t *testing.T) {
	f := newGrowFixture(t, 8, true)
	out, err := f.run([]string{"DSX_CSC_ROOT_GIB=512"}, "grow-dsx-csc-root.sh")
	if err == nil {
		t.Fatalf("a 512 GiB root beside a 512 GiB data disk was grown:\n%s", out)
	}
	mustContain(t, "the failure", out, "DSX_CSC_ROOT_GIB=512 is not smaller than csc-host's data disk /dev/nvme1n1 (512 GiB)")
	mustNotContain(t, "the vm calls", f.calls(), "stop", "start")
	if f.read("qemu-img") != "" {
		t.Fatal("the root image was resized")
	}
	if out, err := f.run([]string{"DSX_CSC_ROOT_GIB=511"}, "grow-dsx-csc-root.sh"); err != nil {
		t.Fatalf("a 511 GiB root beside a 512 GiB data disk: %v\n%s", err, out)
	}
}

func TestGrowCSCRootRefusesAnAlreadyOversizedRoot(t *testing.T) {
	for _, size := range []int{512, 600} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			f := newGrowFixture(t, size, true)
			out, err := f.run([]string{"DSX_CSC_ROOT_GIB=256"}, "grow-dsx-csc-root.sh")
			if err == nil {
				t.Fatalf("accepted an existing %d GiB root beside a 512 GiB data disk", size)
			}
			mustContain(t, "the failure", out, fmt.Sprintf("root /dev/nvme0n1 (%d GiB)", size), "data disk /dev/nvme1n1 (512 GiB)")
			mustNotContain(t, "the vm calls", f.calls(), "stop", "start", "bash -s nvme", "bash -s 256")
			if f.read("qemu-img") != "" {
				t.Fatal("the root image was resized")
			}
		})
	}
}

func TestGrowCSCRootRecognizesReimagedLVMRootOnRerun(t *testing.T) {
	f := newGrowFixture(t, 256, true)
	f.stub("findmnt", "#!/bin/bash\necho /dev/mapper/ubuntu--vg-ubuntu--lv\n")
	if out, err := f.run(nil, "grow-dsx-csc-root.sh"); err != nil {
		t.Fatalf("grow after reimage: %v\n%s", err, out)
	}
	mustContain(t, "the vm calls", f.calls(), "sudo bash -s 256 nvme0n1")
	mustNotContain(t, "the vm calls", f.calls(), "sudo bash -s nvme0n1")
}

// After a reimage the OS ISO is still in csc-host's virtual drive, and vmctl's config drive may be attached: neither is
// the data disk the root is compared with, however small.
func TestGrowCSCRootIgnoresInstallMediaAndTheConfigDrive(t *testing.T) {
	f := newGrowFixture(t, 8, true)
	f.addGuestDisk("vda", 4<<30, "iso9660")
	f.addGuestDisk("vdb", 1<<20, "vfat", "cidata")
	if out, err := f.run([]string{"DSX_CSC_ROOT_GIB=256"}, "grow-dsx-csc-root.sh"); err != nil {
		t.Fatalf("a 256 GiB root was refused beside a 4 GiB OS ISO and the config drive: %v\n%s", err, out)
	}
	f.addGuestDisk("vdc", 128<<30, "")
	out, err := f.run([]string{"DSX_CSC_ROOT_GIB=256"}, "grow-dsx-csc-root.sh")
	if err == nil {
		t.Fatalf("a 256 GiB root beside a 128 GiB data disk was grown:\n%s", out)
	}
	mustContain(t, "the failure", out, "csc-host's data disk /dev/vdc (128 GiB)")
}
