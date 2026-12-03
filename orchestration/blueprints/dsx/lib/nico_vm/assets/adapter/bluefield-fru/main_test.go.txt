// SPDX-License-Identifier: MIT
// Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestFirmwareTrialImage(t *testing.T) {
	e, err := newEEPROM("DANTE-FRU-01")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(e.data)); got != "d89a598856e2c02e016a78f5e0f7079bb7103f88fb83275437733570eea0e127" {
		t.Fatalf("unexpected FRU image digest %s", got)
	}
}

func TestPerDeviceSerial(t *testing.T) {
	e, err := newEEPROM("LAB-UNIT-002")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(e.data, []byte("LAB-UNIT-002")) != 2 {
		t.Fatal("serial missing from board or product area")
	}
	for _, offset := range []byte{e.data[3], e.data[4]} {
		start := 8 * int(offset)
		var sum byte
		for _, b := range e.data[start : start+8*int(e.data[start+1])] {
			sum += b
		}
		if sum != 0 {
			t.Fatal("invalid area checksum")
		}
	}
}

func TestManagementMACIsSeparateFromInventory(t *testing.T) {
	e, err := newEEPROM("BF3-020000020001")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.setManagementMAC("02:00:00:02:00:01"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(e.data[0x79:0x7f], []byte{2, 0, 0, 2, 0, 1}) {
		t.Fatal("unexpected bootloader management MAC")
	}
	var sum byte
	for _, b := range e.data[:8] {
		sum += b
	}
	if sum != 0 {
		t.Fatal("invalid relocated header checksum")
	}
	for _, offset := range []byte{e.data[3], e.data[4]} {
		start := 8 * int(offset)
		if start <= 0x7e || !bytes.Contains(e.data[start:start+int(e.data[start+1])*8], []byte("BF3-020000020001")) {
			t.Fatal("MAC overlaps inventory or serial is missing")
		}
	}
}

func TestIPMBInventoryRead(t *testing.T) {
	p, err := newInventoryIPMB("02:00:00:02:00:02", "MT020000020003")
	if err != nil {
		t.Fatal(err)
	}
	// Get FRU Inventory Area Info, addressed to 0x60 by requester 0x40.
	request := []byte{0x28, 0x78, 0x40, 0x04, 0x10, 18, 0x9a}
	transact := func(r []byte) []byte {
		if !p.Start(false) {
			t.Fatal("START NACK")
		}
		for _, v := range r {
			if !p.Write(v) {
				t.Fatal("write NACK")
			}
		}
		p.Stop()
		dest, data := p.I2CReply()
		if len(data) > 0 && dest != 0x20 {
			t.Fatalf("reply destination %x", dest)
		}
		return data
	}
	if got := transact(request); !bytes.Equal(got, []byte{0x2c, 0x94, 0x60, 4, 0x10, 0, 0, 5, 0, 0x87}) {
		t.Fatalf("area info reply %x", got)
	}
	request[len(request)-1]++
	if got := transact(request); len(got) != 0 {
		t.Fatalf("accepted invalid checksum: %x", got)
	}
	var record []byte
	for offset := 0; offset < len(p.areas[fruID]); offset += 25 {
		cc, chunk := p.command(0xa, 0x11, []byte{18, byte(offset), byte(offset >> 8), 25})
		if cc != 0 || len(chunk) < 2 || int(chunk[0]) != len(chunk)-1 {
			t.Fatalf("read FRU offset %d: cc=%x chunk=%x", offset, cc, chunk)
		}
		record = append(record, chunk[1:]...)
	}
	want := "Description:           UID                GuidsNumber\n" +
		"Base GUID:             0000000000000000        0\n" +
		"Base MAC:              020000020002            256\n"
	if len(record) != 1280 || string(bytes.TrimRight(record, "\x00")) != want {
		t.Fatalf("unexpected FRU record %q", bytes.TrimRight(record, "\x00"))
	}
}

func TestDMIInventory(t *testing.T) {
	const serial = "MT020000020003"
	p, err := newInventoryIPMB("02:00:00:02:00:02", serial)
	if err != nil {
		t.Fatal(err)
	}
	for index, name := range []string{"bf_fru", "dmidecode_info"} {
		request := []byte{0, 0, byte(index * 2), 0, 0, 255}
		cc, record := p.command(10, 0x23, request)
		next := []byte{2, 0}
		if index == 1 {
			next = []byte{255, 255}
		}
		if cc != 0 || len(record) < 18 || !bytes.Equal(record[:2], next) || string(record[18:]) != name {
			t.Fatalf("locator %d: cc=%x data=%x", index, cc, record)
		}
	}
	cc, info := p.command(10, 0x10, []byte{dmiID})
	if cc != 0 || !bytes.Equal(info, []byte{0x1e, 5, 0}) {
		t.Fatalf("DMI area info: cc=%x data=%x", cc, info)
	}
	var data []byte
	for offset := 0; offset < 1310; offset += 25 {
		cc, chunk := p.command(10, 0x11, []byte{dmiID, byte(offset), byte(offset >> 8), 25})
		if cc != 0 || len(chunk) < 2 || int(chunk[0]) != len(chunk)-1 {
			t.Fatalf("DMI offset %d: cc=%x data=%x", offset, cc, chunk)
		}
		data = append(data, chunk[1:]...)
	}
	if len(data) != 1310 || !bytes.Contains(data, []byte("Product Serial : "+serial+"\n")) {
		t.Fatal("missing DPU product serial")
	}
}
