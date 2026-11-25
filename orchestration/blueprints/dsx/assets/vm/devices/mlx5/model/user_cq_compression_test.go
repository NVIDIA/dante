// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package model

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

func stockDPDKCQFixture(t *testing.T) (*Model, *memory, []byte) {
	t.Helper()
	m, mem := newTestModel(t)
	eq := createTestEQ(t, m)
	uid := steeringUID(t, m)
	uar := mustCommand(t, m, 0x802, steeringRequest(uid, 16))
	// The 2026-10-24 stock-BFB trace registered one writable 4 KiB MTT
	// page, although CREATE_CQ declared a 64 KiB page. UMEM owns the DMA
	// geometry. Only the physical address and allocated IDs are relocated.
	umem := queueUMEM(t, m, uid, 0x40003)
	// Complete nonzero prefix of the captured 272-byte CREATE_CQ: one
	// 64-byte CQE, basic compression, shared UMEM, doorbell at offset 64.
	prefix, err := hex.DecodeString(
		"04000002000000000000000000000000" +
			"02004000000000010000000000000008" +
			"00000000000000040400000000000000" +
			"00000000000000000000000000000000" +
			"00000000000000000000000000000040" +
			"00000000000000000000000180000000")
	if err != nil {
		t.Fatal(err)
	}
	in := make([]byte, 272)
	copy(in, prefix)
	binary.BigEndian.PutUint16(in[2:4], uid)
	set(in[16:80], "cqc", "uar_page", uint64(uar))
	set(in[16:80], "cqc", "c_eqn_or_apu_element", uint64(eq))
	set(in[16:80], "cqc", "dbr_umem_id", uint64(umem))
	set(in, "create_cq_in", "cq_umem_id", uint64(umem))
	return m, mem, in
}

func TestUserCQStockDPDKBasicCompression(t *testing.T) {
	for _, compression := range []uint64{0, 1} {
		name := "disabled"
		if compression != 0 {
			name = "captured request"
		}
		t.Run(name, func(t *testing.T) {
			m, mem, in := stockDPDKCQFixture(t)
			set(in[16:80], "cqc", "cqe_comp_en", compression)
			id := mustCommand(t, m, 0x400, in)
			cq := m.cqs[id]
			if cq.ring.pageShift != 12 || cq.doorbell != 0x40040 {
				t.Fatalf("CQ lost registered UMEM geometry: %+v", cq)
			}
			// Basic compression permits ordinary CQEs. DPDK's mlx5_rx.c
			// checks op_own's format on each completion and advances by one
			// for an ordinary CQE, even when compression is enabled.
			for cycle := uint32(0); cycle < 3; cycle++ {
				if available, err := m.cqAvailable(id); err != nil || !available {
					t.Fatalf("consumed CQ unavailable: available=%v err=%v", available, err)
				}
				var event [64]byte
				binary.BigEndian.PutUint32(event[44:48], 60+cycle)
				binary.BigEndian.PutUint16(event[60:62], uint16(cycle))
				event[63] = 0x20
				if err := m.completePacket(id, event); err != nil {
					t.Fatal(err)
				}
				event[63] |= byte(cycle & 1)
				if !bytes.Equal(mem.data[0x40000:0x40040], event[:]) {
					t.Fatalf("ordinary CQE payload/format/owner changed: %x", mem.data[0x40000:0x40040])
				}
				if got := mem.writes[len(mem.writes)-2:]; got[0] != 0x40000 || got[1] != 0x4003f {
					t.Fatalf("CQE ownership was not published last: %x", got)
				}
				if available, err := m.cqAvailable(id); err != nil || available {
					t.Fatalf("full CQ accepted: available=%v err=%v", available, err)
				}
				binary.BigEndian.PutUint32(mem.data[0x40040:], cycle+1)
			}
			query := steeringRequest(binary.BigEndian.Uint16(in[2:4]), 16)
			binary.BigEndian.PutUint32(query[8:12], id)
			out := firmware(t, m, 0x402, query, 272)
			if out[0] != 0 || get(out[16:80], "cqc", "cqe_comp_en") != compression || get(out[16:80], "cqc", "producer_counter") != 3 {
				t.Fatalf("query lost compression setting or producer: %x", out)
			}
		})
	}
}

func TestUserCQRejectsEnhancedCompressionLayout(t *testing.T) {
	for _, layout := range []uint64{1, 2, 3} {
		m, _, in := stockDPDKCQFixture(t)
		set(in[16:80], "cqc", "cqe_compression_layout", layout)
		if out := firmware(t, m, 0x400, in, 16); out[0] != 3 || len(m.cqs) != 0 {
			t.Fatalf("accepted unsupported compression layout %d: %x", layout, out)
		}
	}
}
