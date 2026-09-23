// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
)

var pldmPackageUUID = [16]byte{0xf0, 0x18, 0x87, 0x8c, 0xcb, 0x7d, 0x49, 0x43, 0x98, 0x00, 0xa0, 0x2f, 0x05, 0x9a, 0xca, 0x02}

func makeComputeFirmwarePackage(path string, payloadSize uint32) error {
	packageVersion := []byte("GB200-P4978_RMS_TEST")
	deviceVersion := []byte("BMC")
	componentVersion := []byte("1.0.0")
	recordLength := 2 + 1 + 4 + 1 + 1 + 2 + 1 + len(deviceVersion) + 2 + 2 + len(deviceVersion)
	headerSize := 16 + 1 + 2 + 13 + 2 + 1 + 1 + len(packageVersion) + 1 + recordLength + 2 + 24 + len(componentVersion) + 4

	buffer := make([]byte, 0, headerSize)
	buffer = append(buffer, pldmPackageUUID[:]...)
	buffer = append(buffer, 1)
	buffer = binary.LittleEndian.AppendUint16(buffer, uint16(headerSize))
	buffer = append(buffer, make([]byte, 13)...)
	buffer = binary.LittleEndian.AppendUint16(buffer, 8)
	buffer = append(buffer, 1, byte(len(packageVersion)))
	buffer = append(buffer, packageVersion...)
	buffer = append(buffer, 1)
	buffer = binary.LittleEndian.AppendUint16(buffer, uint16(recordLength))
	buffer = append(buffer, 1)
	buffer = binary.LittleEndian.AppendUint32(buffer, 0)
	buffer = append(buffer, 1, byte(len(deviceVersion)))
	buffer = binary.LittleEndian.AppendUint16(buffer, 0)
	buffer = append(buffer, 1)
	buffer = append(buffer, deviceVersion...)
	buffer = binary.LittleEndian.AppendUint16(buffer, 0)
	buffer = binary.LittleEndian.AppendUint16(buffer, uint16(len(deviceVersion)))
	buffer = append(buffer, deviceVersion...)
	buffer = binary.LittleEndian.AppendUint16(buffer, 1)
	buffer = binary.LittleEndian.AppendUint16(buffer, 0x000a)
	buffer = binary.LittleEndian.AppendUint16(buffer, 1)
	buffer = binary.LittleEndian.AppendUint32(buffer, 0)
	buffer = binary.LittleEndian.AppendUint16(buffer, 0)
	buffer = binary.LittleEndian.AppendUint16(buffer, 1)
	buffer = binary.LittleEndian.AppendUint32(buffer, uint32(headerSize))
	buffer = binary.LittleEndian.AppendUint32(buffer, payloadSize)
	buffer = append(buffer, 1, byte(len(componentVersion)))
	buffer = append(buffer, componentVersion...)
	buffer = binary.LittleEndian.AppendUint32(buffer, crc32.ChecksumIEEE(buffer))

	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create compute firmware package: %w", err)
	}
	defer file.Close()

	if _, err := file.Write(buffer); err != nil {
		return fmt.Errorf("write compute firmware package header: %w", err)
	}

	if err := file.Truncate(int64(len(buffer)) + int64(payloadSize)); err != nil {
		return fmt.Errorf("size compute firmware package: %w", err)
	}

	return nil
}

func makeSparseFile(path string, size int64) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()

	return file.Truncate(size)
}
