// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"testing"
)

func read(t *testing.T, b *Board, offset uint64) uint64 {
	t.Helper()
	value, err := b.Read(offset, 8)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func write(t *testing.T, b *Board, offset, value uint64) {
	t.Helper()
	if err := b.Write(offset, value, 8); err != nil {
		t.Fatal(err)
	}
}

func TestStockAccessCheckAndBoardIsolation(t *testing.T) {
	a, b := New("board-a/host"), New("board-b/host")
	if read(t, a, FabricDimension) == 0 {
		t.Fatal("RShim is not accessible")
	}
	// rshim_access_check clears this backend and writes KEEPALIVE to others.
	write(t, a, Scratchpad1, 0)
	write(t, b, Scratchpad1, 0x5089836482)
	if read(t, a, Scratchpad1) != 0 {
		t.Fatal("ownership leaked between boards")
	}
	write(t, a, Scratchpad1, 0x5089836482)
	if read(t, a, Scratchpad1) != 0x5089836482 {
		t.Fatal("scratchpad did not retain keepalive")
	}
}

func TestRegisterWidthsDoNotAliasOrConsume(t *testing.T) {
	b := New("board/host")
	write(t, b, Scratchpad1, 0x1122334455667788)
	for _, tt := range []struct {
		offset uint64
		want   uint64
	}{{Scratchpad1, 0x55667788}, {Scratchpad1 + 4, 0x11223344}} {
		got, err := b.Read(tt.offset, 4)
		if err != nil || got != tt.want {
			t.Fatalf("read = %#x, %v", got, err)
		}
	}
	if err := b.Write(Scratchpad1+4, 0xdeadbeef, 4); err != nil {
		t.Fatal(err)
	}
	if got := read(t, b, Scratchpad1); got != 0xdeadbeef55667788 {
		t.Fatalf("dword write = %#x", got)
	}
	for _, tt := range []struct {
		offset uint64
		size   uint32
	}{{Scratchpad1 + 1, 8}, {Scratchpad1, 2}, {BARSize, 8}, {^uint64(0) - 7, 8}, {TileToHostData, 4}} {
		if _, err := b.Read(tt.offset, tt.size); !errors.Is(err, ErrAccess) {
			t.Fatalf("read %#x/%d: %v", tt.offset, tt.size, err)
		}
	}
	if err := b.Write(HostToTileData, 1, 4); !errors.Is(err, ErrAccess) {
		t.Fatal(err)
	}
	if got := read(t, b, HostToTileStatus); got != 0 {
		t.Fatalf("partial FIFO write consumed space: %d", got)
	}
}

func TestBootAndTMFIFOBoundsOrderingAndWrap(t *testing.T) {
	for _, tt := range []struct {
		name         string
		data, status uint64
		capacity     int
		boot         bool
	}{
		{"boot", BootFIFOData, BootFIFOCount, 512, true}, {"tmfifo", HostToTileData, HostToTileStatus, 256, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := New("board/host")
			for round := range 3 {
				for i := range tt.capacity {
					write(t, b, tt.data, uint64(round*tt.capacity+i))
				}
				if got := read(t, b, tt.status); got != uint64(tt.capacity) {
					t.Fatalf("count = %d", got)
				}
				if err := b.Write(tt.data, 99, 8); !errors.Is(err, ErrFull) {
					t.Fatalf("overflow: %v", err)
				}
				for i := 0; i < tt.capacity; {
					var words [7]uint64
					var n int
					var err error
					if tt.boot {
						n, err = b.ReceiveBoot(b.Session(), words[:])
					} else {
						n, err = b.ReceiveHost(b.Session(), words[:])
					}
					if err != nil || n == 0 {
						t.Fatalf("drain = %d, %v", n, err)
					}
					for _, got := range words[:n] {
						if want := uint64(round*tt.capacity + i); got != want {
							t.Fatalf("word = %d, want %d", got, want)
						}
						i++
					}
				}
			}
		})
	}
}

func TestDPUBackpressurePreservesAcceptedPrefix(t *testing.T) {
	b := New("board/host")
	words := make([]uint64, 300)
	for i := range words {
		words[i] = uint64(i)
	}
	n, err := b.SendDPU(b.Session(), words)
	if n != 256 || !errors.Is(err, ErrFull) {
		t.Fatalf("send = %d, %v", n, err)
	}
	if _, err := b.Read(TileToHostData, 4); !errors.Is(err, ErrAccess) {
		t.Fatal(err)
	}
	for i := range 100 {
		if got := read(t, b, TileToHostData); got != uint64(i) {
			t.Fatalf("word = %d", got)
		}
	}
	if n, err := b.SendDPU(b.Session(), words[n:]); n != 44 || err != nil {
		t.Fatalf("retry = %d, %v", n, err)
	}
	for i := 100; i < 300; i++ {
		if got := read(t, b, TileToHostData); got != uint64(i) {
			t.Fatalf("word = %d", got)
		}
	}
	if _, err := b.Read(TileToHostData, 8); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
}

func TestResetRequiresRealConsumerAndCompletion(t *testing.T) {
	b := New("board/host")
	if err := b.Write(ResetControl, ResetKey, 8); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	b.EnableReset()
	write(t, b, BootControl, 0)
	write(t, b, BootFIFOData, 0xfeed)
	old := b.Session()
	write(t, b, ResetControl, ResetKey)
	if read(t, b, ResetControl) != ResetPending || read(t, b, BootFIFOCount) != 0 {
		t.Fatal("reset did not invalidate FIFO or expose pending state")
	}
	request, ok := b.TakeReset()
	if !ok || request.BootMode != 0 || request.Session == old {
		t.Fatalf("request = %+v, %v", request, ok)
	}
	if _, ok := b.TakeReset(); ok {
		t.Fatal("reset delivered twice")
	}
	if _, err := b.SendDPU(old, []uint64{1}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	// Boot input after the request belongs to the new session. It waits in
	// the FIFO for the consumer, which cannot drain until the reset completes.
	write(t, b, BootFIFOData, 1)
	if err := b.Write(HostToTileData, 1, 8); !errors.Is(err, ErrResetPending) {
		t.Fatal(err)
	}
	if _, err := b.ReceiveBoot(request.Session, make([]uint64, 1)); !errors.Is(err, ErrResetPending) {
		t.Fatal(err)
	}
	if err := b.CompleteReset(old, nil); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if err := b.CompleteReset(request.Session, nil); err != nil {
		t.Fatal(err)
	}
	write(t, b, BootFIFOData, 2)
	if got := read(t, b, ResetControl); got != 0 {
		t.Fatalf("reset still pending: %#x", got)
	}
	words := make([]uint64, 3)
	if n, err := b.ReceiveBoot(request.Session, words); err != nil || !slices.Equal(words[:n], []uint64{1, 2}) {
		t.Fatalf("boot stream=%v error=%v", words[:n], err)
	}
}

func TestFailedResetAndDisconnectDoNotReportSuccess(t *testing.T) {
	b := New("board/host")
	b.EnableReset()
	write(t, b, ResetControl, ResetKey)
	r, _ := b.TakeReset()
	failed := errors.New("DPU power controller unavailable")
	if err := b.CompleteReset(r.Session, failed); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if _, err := b.Read(ResetControl, 8); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if err := b.Write(BootFIFOData, 1, 8); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	b.Disconnect()
	if _, err := b.SendDPU(r.Session, []uint64{1}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if read(t, b, ScratchBufferControl) != 0 {
		t.Fatal("disconnect fabricated a shutdown log")
	}
}

func TestScratchLogMatchesDaemonReadProtocol(t *testing.T) {
	b := New("board/host")
	if err := b.AppendLog(b.Session(), "System Off"); err != nil {
		t.Fatal(err)
	}
	if read(t, b, Semaphore0) != 0 || read(t, b, Semaphore0) != 1 {
		t.Fatal("semaphore is not test-and-set")
	}
	if err := b.AppendLog(b.Session(), "later"); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	count := read(t, b, ScratchBufferControl)
	write(t, b, ScratchBufferControl, 0)
	header := read(t, b, ScratchBufferData)
	if header != 4<<56|2<<48 || count != 3 {
		t.Fatalf("log header=%#x count=%d", header, count)
	}
	var data [16]byte
	binary.LittleEndian.PutUint64(data[:8], read(t, b, ScratchBufferData))
	binary.LittleEndian.PutUint64(data[8:], read(t, b, ScratchBufferData))
	if strings.TrimRight(string(data[:]), "\x00") != "System Off" {
		t.Fatalf("log = %q", data)
	}
	write(t, b, ScratchBufferControl, count)
	write(t, b, Semaphore0, 0)
}

func TestSoftwareInterruptRejectsUnimplementedFirmwareRequests(t *testing.T) {
	for _, sp2 := range []uint64{4, 64, 128, 196} {
		b := New("board/host")
		write(t, b, Scratchpad2, sp2)
		if err := b.Write(SoftwareInterrupt, 4, 8); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("deferred request %#x: %v", sp2, err)
		}
		if read(t, b, Scratchpad2) != sp2 || read(t, b, ScratchBufferControl) != 0 {
			t.Fatal("unsupported firmware command changed its status")
		}
	}
	b := New("board/host")
	for _, value := range []uint64{0, 1, 2, 5, ^uint64(0)} {
		if err := b.Write(SoftwareInterrupt, value, 8); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("SWINT value %#x: %v", value, err)
		}
	}
	if err := b.Write(SoftwareInterrupt, 4, 4); !errors.Is(err, ErrAccess) {
		t.Fatalf("partial command: %v", err)
	}
}

func TestDiagnosticsIncludeOperationAndAttachment(t *testing.T) {
	b := New("board-a/host")
	_, err := b.Read(0x7000, 8)
	want := "RShim operation failed\n  attachment: board-a/host\n  operation: read\n  register: 0x7000\n  system error: operation is not implemented"
	if err == nil || err.Error() != want {
		t.Fatalf("diagnostic = %v", err)
	}
}

// The host daemon reads the TMFIFO status and then that many words. A DPU that
// disconnects or resets in between must not fault the device: the daemon keeps
// the same RShim attachment across DPU reboots.
func TestHostReadsZeroForWordsADisconnectOrResetDiscarded(t *testing.T) {
	for _, discard := range []string{"disconnect", "reset"} {
		t.Run(discard, func(t *testing.T) {
			b := New("board/host")
			b.EnableReset()
			if n, err := b.SendDPU(b.Session(), []uint64{7, 8, 9}); n != 3 || err != nil {
				t.Fatalf("send = %d, %v", n, err)
			}
			if got := read(t, b, TileToHostStatus); got != 3 {
				t.Fatalf("status = %d", got)
			}
			if got := read(t, b, TileToHostData); got != 7 {
				t.Fatalf("word = %d", got)
			}
			if discard == "disconnect" {
				b.Disconnect()
			} else if err := b.Write(ResetControl, ResetKey, 8); err != nil {
				t.Fatal(err)
			}
			// The two words the status still promised read as zero.
			for range 2 {
				if got := read(t, b, TileToHostData); got != 0 {
					t.Fatalf("discarded word = %d", got)
				}
			}
			// A read the status never promised is still a protocol fault.
			if _, err := b.Read(TileToHostData, 8); !errors.Is(err, ErrEmpty) {
				t.Fatalf("unpromised read: %v", err)
			}
		})
	}
}

func TestDiscardedWordsAreReadBeforeWordsSentAfterTheDisconnect(t *testing.T) {
	b := New("board/host")
	if n, err := b.SendDPU(b.Session(), []uint64{7, 8}); n != 2 || err != nil {
		t.Fatalf("send = %d, %v", n, err)
	}
	if got := read(t, b, TileToHostStatus); got != 2 {
		t.Fatalf("status = %d", got)
	}
	b.Disconnect()
	if n, err := b.SendDPU(b.Session(), []uint64{5}); n != 1 || err != nil {
		t.Fatalf("send after disconnect = %d, %v", n, err)
	}
	// The two promised words read as zero; the new word is not among them.
	for range 2 {
		if got := read(t, b, TileToHostData); got != 0 {
			t.Fatalf("discarded word = %d", got)
		}
	}
	if got := read(t, b, TileToHostStatus); got != 1 {
		t.Fatalf("status after the discarded words = %d", got)
	}
	if got := read(t, b, TileToHostData); got != 5 {
		t.Fatalf("new word = %d", got)
	}
}

func TestTheHighDwordOfAStatusReadKeepsDiscardedWords(t *testing.T) {
	b := New("board/host")
	if n, err := b.SendDPU(b.Session(), []uint64{7}); n != 1 || err != nil {
		t.Fatalf("send = %d, %v", n, err)
	}
	if got, err := b.Read(TileToHostStatus, 4); got != 1 || err != nil {
		t.Fatalf("status low dword = %d, %v", got, err)
	}
	b.Disconnect()
	if got, err := b.Read(TileToHostStatus+4, 4); got != 0 || err != nil {
		t.Fatalf("status high dword = %d, %v", got, err)
	}
	if got := read(t, b, TileToHostData); got != 0 {
		t.Fatalf("discarded word = %d", got)
	}
}

func TestAStatusReadForgetsDiscardedWords(t *testing.T) {
	b := New("board/host")
	if n, err := b.SendDPU(b.Session(), []uint64{7, 8}); n != 2 || err != nil {
		t.Fatalf("send = %d, %v", n, err)
	}
	if got := read(t, b, TileToHostStatus); got != 2 {
		t.Fatalf("status = %d", got)
	}
	b.Disconnect()
	if got := read(t, b, TileToHostStatus); got != 0 {
		t.Fatalf("status after disconnect = %d", got)
	}
	if _, err := b.Read(TileToHostData, 8); !errors.Is(err, ErrEmpty) {
		t.Fatalf("read after an empty status: %v", err)
	}
}
