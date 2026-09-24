// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

func TestMakeComputeFirmwarePackageHeaderMatchesPayloadOffset(t *testing.T) {
	const payloadSize = 32
	path := filepath.Join(t.TempDir(), "compute.fwpkg")
	if err := makeComputeFirmwarePackage(path, payloadSize); err != nil {
		t.Fatal(err)
	}

	packageBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	headerSize := int(binary.LittleEndian.Uint16(packageBytes[17:19]))
	if want := len(packageBytes) - payloadSize; headerSize != want {
		t.Fatalf("PLDM header size is %d, want payload offset %d", headerSize, want)
	}

	checksumOffset := headerSize - 4
	checksum := binary.LittleEndian.Uint32(packageBytes[checksumOffset:headerSize])
	if want := crc32.ChecksumIEEE(packageBytes[:checksumOffset]); checksum != want {
		t.Fatalf("PLDM header checksum is %#x, want %#x", checksum, want)
	}
}
