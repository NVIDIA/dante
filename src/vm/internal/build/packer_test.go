// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/clients/qemuimg"
	"github.com/nvidia/dante/src/vm/internal/domain"
)

func TestPrepareParentResolvesBackingBeforeContainerHandoff(t *testing.T) {
	for _, tool := range []string{"qemu-img", "qemu-io"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required for the real QCOW handoff regression", tool)
		}
	}
	run := func(tool string, args ...string) {
		t.Helper()
		if output, err := exec.Command(tool, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v\n%s", tool, args, err, output)
		}
	}
	directory := t.TempDir()
	real := filepath.Join(directory, "physical")
	if err := os.MkdirAll(filepath.Join(real, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(directory, "alias")
	if err := os.Symlink(filepath.Join(real, "nested"), alias); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(real, "base.qcow2")
	decoy := filepath.Join(directory, "base.qcow2")
	for index, disk := range []string{base, decoy} {
		run("qemu-img", "create", "-f", "qcow2", disk, "1M")
		pattern := "0x31"
		if index == 1 {
			pattern = "0x72"
		}
		run("qemu-io", "-f", "qcow2", "-c", "write -P "+pattern+" 0 4096", disk)
	}
	// Keep this lexical spelling: filepath.Join would erase the symlink/..
	// semantics and incorrectly choose the decoy instead of physical/base.
	lexical := alias + "/../base.qcow2"
	layer := filepath.Join(directory, "layer.qcow2")
	run("qemu-img", "create", "-f", "qcow2", "-F", "qcow2", "-b", lexical, layer)
	run("qemu-io", "-f", "qcow2", "-c", "write -P 0x45 4096 4096", layer)
	before := filepath.Join(directory, "before.raw")
	run("qemu-img", "convert", "-f", "qcow2", "-O", "raw", layer, before)
	original, err := os.ReadFile(layer)
	if err != nil {
		t.Fatal(err)
	}
	p := Packer{Disks: qemuimg.NewLive()}
	prepared, size, cleanup, err := p.prepareParent(context.Background(), domain.Image{
		DiskPath: layer, Format: "qcow2", ParentHash: "sha256:" + strings.Repeat("a", 64), VirtualSizeBytes: 1 << 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	info, err := p.disks().Inspect(context.Background(), prepared)
	if err != nil {
		t.Fatal(err)
	}
	resolvedBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	if info.BackingFilename != resolvedBase || size != 1<<20 {
		t.Fatalf("prepared backing=%q size=%d, want %q and 1MiB", info.BackingFilename, size, resolvedBase)
	}
	// A container mounts only the resolved file, so the alias/intermediate
	// directory must no longer be needed to access the prepared parent's bytes.
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	run("qemu-img", "compare", "-f", "qcow2", "-F", "raw", prepared, before)
	after, err := os.ReadFile(layer)
	if err != nil || string(after) != string(original) {
		t.Fatalf("original parent changed: %v", err)
	}
}

type missingBackingDisks struct {
	qemuimg.Client
	backing string
	rebased bool
}

func (d *missingBackingDisks) Inspect(context.Context, string) (qemuimg.Info, error) {
	return qemuimg.Info{Format: "qcow2", VirtualSizeBytes: 1024, FullBackingFilename: d.backing}, nil
}

func (d *missingBackingDisks) Rebase(context.Context, qemuimg.RebaseRequest) error {
	d.rebased = true
	return nil
}

func TestPrepareParentRejectsUnresolvableBackingBeforeRebase(t *testing.T) {
	disks := &missingBackingDisks{backing: filepath.Join(t.TempDir(), "missing.qcow2")}
	_, _, cleanup, err := (Packer{Disks: disks}).prepareParent(context.Background(), domain.Image{
		DiskPath: "parent.qcow2", Format: "qcow2", ParentHash: "sha256:" + strings.Repeat("a", 64),
	})
	if err == nil || !strings.Contains(err.Error(), "backing path could not be resolved") || disks.rebased {
		t.Fatalf("expected unresolved backing failure without rebase, got %v, rebased=%v", err, disks.rebased)
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
}
