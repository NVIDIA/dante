// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"strings"
	"testing"
)

// Guest filesystem trim must release unused root-overlay clusters. Config
// drives remain read-only and must not inherit writable disk options.
func TestCommandRootDiskForwardsDiscard(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			_, args, err := commandForHost(StartRequest{Name: "node", Architecture: arch, CPUs: 2, MemoryMiB: 1024, DiskPath: "/root.qcow2", ConfigDrivePath: "/config.raw"}, Runtime{}, arch)
			if err != nil {
				t.Fatal(err)
			}
			root, config := false, false
			for i := 0; i+1 < len(args); i++ {
				if args[i] != "-drive" {
					continue
				}
				drive := args[i+1]
				if strings.HasPrefix(drive, "file=/root.qcow2,") {
					root = true
					if !strings.Contains(drive, ",discard=unmap") {
						t.Fatalf("root disk must forward guest discard: %s", drive)
					}
				}
				if strings.HasPrefix(drive, "file=/config.raw,") {
					config = true
					if strings.Contains(drive, ",discard=") || !strings.Contains(drive, ",readonly=on") {
						t.Fatalf("config drive must remain read-only without discard: %s", drive)
					}
				}
			}
			if !root || !config {
				t.Fatalf("missing disks: root=%t config=%t", root, config)
			}
		})
	}
}
