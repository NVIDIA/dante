// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"testing"
	"time"
)

func bootBytes(words ...uint64) []byte {
	data := make([]byte, len(words)*8)
	for i, word := range words {
		binary.LittleEndian.PutUint64(data[i*8:], word)
	}
	return data
}

func TestBootDMAQueueRetainsLegacyCapacityAndWraps(t *testing.T) {
	b := New("mixed/host")
	for round := range 3 {
		var want []uint64
		// Occupy every DMA slot, interleaved with all legacy FIFO words.
		for i := range BootWords {
			word := uint64(round*1000 + i)
			write(t, b, BootFIFOData, word)
			want = append(want, word)
			if i%DMAQueueChunks == 0 && i/DMAQueueChunks < DMAQueueChunks {
				data := bootBytes(word+10000, word+20000)
				if err := b.SendBootDMA(b.Session(), data); err != nil {
					t.Fatal(err)
				}
				want = append(want, word+10000, word+20000)
			}
		}
		if got := read(t, b, BootFIFOCount); got != BootWords {
			t.Fatalf("legacy capacity=%d", got)
		}
		if err := b.Write(BootFIFOData, 0, 8); !errors.Is(err, ErrFull) {
			t.Fatal(err)
		}
		if available, err := b.BootDMAAvailable(b.Session()); available || err != nil {
			t.Fatalf("DMA capacity=%t %v", available, err)
		}
		if err := b.SendBootDMA(b.Session(), bootBytes(999)); !errors.Is(err, ErrFull) {
			t.Fatal(err)
		}
		// Odd buffer sizes cannot split a word or reorder the next segment.
		var got []uint64
		var data [25]byte
		for {
			n, err := b.ReceiveBootBytes(b.Session(), data[:])
			if err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
			if n%8 != 0 || n > 24 {
				t.Fatalf("drain size=%d", n)
			}
			for i := 0; i < n; i += 8 {
				got = append(got, binary.LittleEndian.Uint64(data[i:]))
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("mixed stream mismatch round %d", round)
		}
		if read(t, b, BootFIFOCount) != 0 {
			t.Fatal("legacy words retained after drain")
		}
	}
}

func TestBootDMAQueueBoundedChunksAndReset(t *testing.T) {
	b := New("bounded/host")
	for range DMAQueueChunks {
		if err := b.SendBootDMA(b.Session(), make([]byte, DMAMaxChunk)); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.SendBootDMA(b.Session(), bootBytes(1)); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	for range BootWords {
		write(t, b, BootFIFOData, 1)
	}
	old := b.Session()
	b.Disconnect()
	if n, err := b.ReceiveBootBytes(old, make([]byte, 8)); n != 0 || !errors.Is(err, ErrStale) {
		t.Fatalf("old session=%d %v", n, err)
	}
	if n, err := b.ReceiveBootBytes(b.Session(), make([]byte, 8)); n != 0 || err != nil {
		t.Fatalf("reset retained bytes=%d %v", n, err)
	}
	if read(t, b, BootFIFOCount) != 0 {
		t.Fatal("reset retained legacy count")
	}
	if available, err := b.BootDMAAvailable(b.Session()); !available || err != nil {
		t.Fatalf("reset retained DMA capacity=%t %v", available, err)
	}
	for _, data := range [][]byte{nil, make([]byte, 7), make([]byte, DMAMaxChunk+8)} {
		if err := b.SendBootDMA(b.Session(), data); !errors.Is(err, ErrAccess) {
			t.Fatal(err)
		}
	}
}

// A host daemon resets the DPU into boot-stream mode and starts
// its upload while the lifecycle owner is still powering the DPU off. The
// first chunk used to fail with ErrResetPending, which ended the guest stream
// and left the boot consumer with an empty BFB.
func TestBootInputDuringPendingResetIsDeliveredAfterReset(t *testing.T) {
	b := New("pending/host")
	b.EnableReset()
	write(t, b, BootControl, 0)
	write(t, b, BootFIFOData, 99) // Discarded by the reset.
	write(t, b, ResetControl, ResetKey)
	session := b.Session()
	if read(t, b, ResetControl) != ResetPending {
		t.Fatal("reset is not pending")
	}
	// The upload begins before the reset is taken or completed.
	if available, err := b.BootDMAAvailable(session); !available || err != nil {
		t.Fatalf("pending reset rejected DMA capacity=%t %v", available, err)
	}
	if err := b.SendBootDMA(session, bootBytes(1, 2)); err != nil {
		t.Fatalf("pending reset rejected first chunk: %v", err)
	}
	write(t, b, BootFIFOData, 3)
	request, ok := b.TakeReset()
	if !ok || request.Session != session || request.BootMode != 0 {
		t.Fatalf("request=%+v %t", request, ok)
	}
	if err := b.SendBootDMA(session, bootBytes(4)); err != nil {
		t.Fatalf("taken reset rejected chunk: %v", err)
	}
	// Genuine capacity limits still apply while the reset is pending.
	for range DMAQueueChunks - 2 {
		if err := b.SendBootDMA(session, bootBytes(5)); err != nil {
			t.Fatal(err)
		}
	}
	if available, err := b.BootDMAAvailable(session); available || err != nil {
		t.Fatalf("full queue capacity=%t %v", available, err)
	}
	if err := b.SendBootDMA(session, bootBytes(6)); !errors.Is(err, ErrFull) {
		t.Fatalf("overrun during pending reset: %v", err)
	}
	for range BootWords - 1 {
		write(t, b, BootFIFOData, 7)
	}
	if err := b.Write(BootFIFOData, 8, 8); !errors.Is(err, ErrFull) {
		t.Fatalf("legacy overrun during pending reset: %v", err)
	}
	// The consumer and stale producers still observe the reset boundary.
	if n, err := b.ReceiveBootBytes(session, make([]byte, 8)); n != 0 || !errors.Is(err, ErrResetPending) {
		t.Fatalf("consumer ran before reset completion: %d %v", n, err)
	}
	if err := b.SendBootDMA(session-1, bootBytes(9)); !errors.Is(err, ErrStale) {
		t.Fatalf("old session accepted: %v", err)
	}
	if err := b.CompleteReset(request.Session, nil); err != nil {
		t.Fatal(err)
	}
	want := []uint64{1, 2, 3, 4}
	for range DMAQueueChunks - 2 {
		want = append(want, 5)
	}
	for range BootWords - 1 {
		want = append(want, 7)
	}
	data := make([]byte, (len(want)+1)*8)
	n, err := b.ReceiveBootBytes(session, data)
	if err != nil || n != len(want)*8 {
		t.Fatalf("received %d bytes, want %d: %v", n, len(want)*8, err)
	}
	for i, word := range want {
		if got := binary.LittleEndian.Uint64(data[i*8:]); got != word {
			t.Fatalf("word %d=%d want %d", i, got, word)
		}
	}
}

func TestBootInputAfterFailedResetIsRejected(t *testing.T) {
	b := New("failed/host")
	b.EnableReset()
	write(t, b, ResetControl, ResetKey)
	if err := b.SendBootDMA(b.Session(), bootBytes(1)); err != nil {
		t.Fatal(err)
	}
	request, _ := b.TakeReset()
	failed := errors.New("DPU power controller unavailable")
	if err := b.CompleteReset(request.Session, failed); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if _, err := b.BootDMAAvailable(b.Session()); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if err := b.SendBootDMA(b.Session(), bootBytes(2)); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if err := b.Write(BootFIFOData, 3, 8); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if _, err := b.ReceiveBootBytes(b.Session(), make([]byte, 8)); !errors.Is(err, failed) {
		t.Fatal(err)
	}
}

func TestBootDMAQueueConcurrentProducerConsumer(t *testing.T) {
	b := New("concurrent/host")
	session := b.Session()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const chunks = 256
	done := make(chan error, 1)
	go func() {
		var data [24]byte
		for received := 0; received < chunks; {
			if err := ctx.Err(); err != nil {
				done <- err
				return
			}
			n, err := b.ReceiveBootBytes(session, data[:])
			if err != nil {
				done <- err
				return
			}
			for i := 0; i < n; i += 8 {
				if word := binary.LittleEndian.Uint64(data[i:]); word != uint64(received) {
					done <- fmt.Errorf("word %d=%d", received, word)
					return
				}
				received++
			}
			runtime.Gosched()
		}
		done <- nil
	}()
	for i := range chunks {
		data := bootBytes(uint64(i))
		for {
			if err := ctx.Err(); err != nil {
				t.Fatal(err)
			}
			err := b.SendBootDMA(session, data)
			if err == nil {
				break
			}
			if !errors.Is(err, ErrFull) {
				t.Fatal(err)
			}
			runtime.Gosched()
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
