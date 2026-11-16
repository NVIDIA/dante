// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package endpoint

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/vm/devices/rshim/bootstream"
	"github.com/nvidia/dante/src/vm/devices/rshim/model"
	"github.com/nvidia/dante/src/vm/internal/devicefs"
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
	"github.com/nvidia/dante/src/vm/pkg/device"
)

func TestReceiveBootPreservesBackpressuredStreamAndClosingTail(t *testing.T) {
	board := model.New("boot")
	if err := board.Write(model.BootControl, 0, 8); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var output bytes.Buffer
	done := make(chan error, 1)
	go func() { _, err := receiveBoot(ctx, board, board.Session(), &output); done <- err }()
	// More than two FIFO capacities; the producer must retain rejected words.
	const count = model.BootWords*2 + 3
	for i := 0; i < count; i++ {
		if i == count-1 {
			if err := board.Write(model.BootControl, 1, 8); err != nil {
				t.Fatal(err)
			}
			time.Sleep(25 * time.Millisecond) // stock release restores mode before its tail
		}
		for {
			err := board.Write(model.BootFIFOData, uint64(i), 8)
			if err == nil {
				break
			}
			if !errors.Is(err, model.ErrFull) {
				t.Fatal(err)
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond):
			}
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if output.Len() != count*8 {
		t.Fatalf("bytes=%d want=%d", output.Len(), count*8)
	}
	for i := 0; i < count; i++ {
		if word := binary.LittleEndian.Uint64(output.Bytes()[i*8:]); word != uint64(i) {
			t.Fatalf("word %d=%d", i, word)
		}
	}
}

func TestReceiveBootDMAChunksAndStockClosingTail(t *testing.T) {
	board := model.New("dma-boot")
	if err := board.Write(model.BootControl, 0, 8); err != nil {
		t.Fatal(err)
	}
	if err := board.Write(model.BootFIFOData, 0, 8); err != nil {
		t.Fatal(err)
	}
	chunk := make([]byte, model.DMAMaxChunk)
	for i := 0; i < len(chunk)/8; i++ {
		binary.LittleEndian.PutUint64(chunk[i*8:], uint64(i+1))
	}
	if err := board.SendBootDMA(board.Session(), chunk); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var output bytes.Buffer
	done := make(chan error, 1)
	go func() { _, err := receiveBoot(ctx, board, board.Session(), &output); done <- err }()
	if err := board.Write(model.BootControl, 1, 8); err != nil {
		t.Fatal(err)
	}
	time.Sleep(25 * time.Millisecond)
	count := len(chunk)/8 + 2
	if err := board.Write(model.BootFIFOData, uint64(count-1), 8); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if output.Len() != count*8 {
		t.Fatalf("bytes=%d want=%d", output.Len(), count*8)
	}
	for i := range count {
		if got := binary.LittleEndian.Uint64(output.Bytes()[i*8:]); got != uint64(i) {
			t.Fatalf("word %d=%d", i, got)
		}
	}
}

type failedBootWriter struct{ err error }

func (w failedBootWriter) Write([]byte) (int, error) { return 0, w.err }
func TestReceiveBootCancellationStaleSessionAndWriteFailure(t *testing.T) {
	for _, test := range []string{"cancel", "stale", "writer"} {
		t.Run(test, func(t *testing.T) {
			board := model.New("boot")
			if err := board.Write(model.BootControl, 0, 8); err != nil {
				t.Fatal(err)
			}
			session := board.Session()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			writer := io.Discard
			var want error
			switch test {
			case "cancel":
				cancel()
				want = context.Canceled
			case "stale":
				board.Disconnect()
				want = model.ErrStale
			case "writer":
				want = errors.New("disk full")
				writer = failedBootWriter{want}
				if err := board.Write(model.BootFIFOData, 123, 8); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := receiveBoot(ctx, board, session, writer); !errors.Is(err, want) {
				t.Fatal(err)
			}
		})
	}
}

func bootFilesystem(t *testing.T) device.FileSystem {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	owner, err := devicefs.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	storage, err := owner.FS()
	if err != nil {
		t.Fatal(err)
	}
	return storage
}

type bootChip struct {
	*controlledChip
	poweredOff chan struct{}
	booted     chan device.BootMedia
}

func (c *bootChip) PowerOff(context.Context) error {
	c.mu.Lock()
	c.state = device.ChipState{Power: "off"}
	c.mu.Unlock()
	c.poweredOff <- struct{}{}
	return nil
}
func (c *bootChip) BootMedia(_ context.Context, media device.BootMedia, _ io.Reader) error {
	c.booted <- media
	return errors.New("unexpected boot of invalid media")
}
func TestBootResetPowersOffAndRejectsInvalidStreamWithoutStartingGuest(t *testing.T) {
	board := model.New("boot")
	chip := &bootChip{controlledChip: &controlledChip{state: device.ChipState{Power: "on", Generation: "first"}, peers: make(chan net.Conn, 1)}, poweredOff: make(chan struct{}, 2), booted: make(chan device.BootMedia, 1)}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	storage := bootFilesystem(t)
	done := make(chan error, 1)
	warnings := make(chan error, 2)
	go func() {
		done <- (Transport{Board: board, FS: storage, Warn: func(err error) { warnings <- err }}).Control(ctx, chip)
	}()
	defer func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	console := waitConsole(t, chip.controlledChip)
	defer func() {
		if err := console.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := board.Write(model.BootControl, 0, 8); err != nil {
		t.Fatal(err)
	}
	if err := board.Write(model.ResetControl, model.ResetKey, 8); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chip.poweredOff:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for {
		state, err := board.Read(model.ResetControl, 8)
		if err != nil {
			t.Fatal(err)
		}
		if state == 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if err := board.Write(model.BootFIFOData, 0, 8); err != nil {
		t.Fatal(err)
	}
	if err := board.Write(model.BootControl, 1, 8); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-warnings:
		if err == nil {
			t.Fatal("invalid boot lacked a diagnostic")
		}
	case <-ctx.Done():
		t.Fatal("invalid BFB was not rejected", ctx.Err())
	}
	select {
	case <-chip.booted:
		t.Fatal("invalid BFB started guest")
	default:
	}
	entries, err := fs.ReadDir(storage, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "boot.lock" {
			t.Fatalf("leaked staging %s", entry.Name())
		}
	}
	// The same live attachment accepts another boot request after rejection.
	if err := board.Write(model.BootControl, 0, 8); err != nil {
		t.Fatal(err)
	}
	if err := board.Write(model.ResetControl, model.ResetKey, 8); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chip.poweredOff:
	case <-ctx.Done():
		t.Fatal("boot retry was not accepted", ctx.Err())
	}
}

// gatedBootChip holds PowerOff open so a test controls how long the DPU reset
// stays pending, like a slow guest shutdown.
type gatedBootChip struct {
	*bootChip
	release chan struct{}
}

func (c *gatedBootChip) PowerOff(ctx context.Context) error {
	if err := c.bootChip.PowerOff(ctx); err != nil {
		return err
	}
	select {
	case <-c.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func bfbRecord(id byte, payload []byte) []byte {
	raw := make([]byte, 24+(len(payload)+7)&^7)
	copy(raw[24:], payload)
	binary.LittleEndian.PutUint64(raw, 0x13026642|1<<32|2<<36|3<<52|uint64(id)<<56)
	binary.LittleEndian.PutUint64(raw[8:], uint64(len(payload))|uint64(crc32.ChecksumIEEE(raw[24:]))<<32)
	return raw
}

func expectWarning(t *testing.T, ctx context.Context, warnings <-chan error) error {
	t.Helper()
	select {
	case err := <-warnings:
		return err
	case <-ctx.Done():
		t.Fatal("boot stream was not validated", ctx.Err())
		return nil
	}
}

// The BFB upload begins while the DPU reset is still pending.
// The stream must reach validation complete, not end empty at byte zero.
func TestBootStreamStartedDuringPendingResetIsReceivedInFull(t *testing.T) {
	board := model.New("boot")
	chip := &gatedBootChip{bootChip: &bootChip{controlledChip: &controlledChip{state: device.ChipState{Power: "on", Generation: "first"}, peers: make(chan net.Conn, 1)}, poweredOff: make(chan struct{}, 2), booted: make(chan device.BootMedia, 1)}, release: make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	storage := bootFilesystem(t)
	done := make(chan error, 1)
	warnings := make(chan error, 4)
	go func() {
		done <- (Transport{Board: board, FS: storage, Warn: func(err error) { warnings <- err }}).Control(ctx, chip)
	}()
	defer func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	console := waitConsole(t, chip.controlledChip)
	defer func() {
		if err := console.Close(); err != nil {
			t.Error(err)
		}
	}()
	// A framed, CRC-checked BFB record: one DMA chunk plus legacy FIFO words.
	payload := make([]byte, 20000)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	stream := bfbRecord(62, payload)
	const chunk = 16 << 10
	if err := board.Write(model.BootControl, 0, 8); err != nil {
		t.Fatal(err)
	}
	if err := board.Write(model.ResetControl, model.ResetKey, 8); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chip.poweredOff:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if state, err := board.Read(model.ResetControl, 8); err != nil || state != model.ResetPending {
		t.Fatalf("reset state=%#x %v", state, err)
	}
	if err := board.SendBootDMA(board.Session(), stream[:chunk]); err != nil {
		t.Fatalf("first chunk during pending reset: %v", err)
	}
	for offset := chunk; offset < len(stream); offset += 8 {
		if err := board.Write(model.BootFIFOData, binary.LittleEndian.Uint64(stream[offset:]), 8); err != nil {
			t.Fatalf("FIFO word at %d during pending reset: %v", offset, err)
		}
	}
	close(chip.release)
	if err := board.Write(model.BootControl, 1, 8); err != nil {
		t.Fatal(err)
	}
	// The full record passed framing and CRC; only the missing initramfs
	// record prevents media construction.
	err := expectWarning(t, ctx, warnings)
	var detail *diagnostic.Error
	if !errors.As(err, &detail) || detail.Code != diagnostic.CodeInvalidInput || !strings.Contains(err.Error(), "initramfs image 63 are required") {
		t.Fatalf("stream was not received in full: %v", err)
	}
	select {
	case <-chip.booted:
		t.Fatal("incomplete BFB started guest")
	default:
	}
}

// An upload that ends before any byte arrives is reported as an empty stream,
// not a resource limit, and the attachment accepts the next boot request.
func TestEmptyBootStreamIsInvalidAndRestartable(t *testing.T) {
	board := model.New("boot")
	chip := &bootChip{controlledChip: &controlledChip{state: device.ChipState{Power: "on", Generation: "first"}, peers: make(chan net.Conn, 1)}, poweredOff: make(chan struct{}, 2), booted: make(chan device.BootMedia, 1)}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	storage := bootFilesystem(t)
	done := make(chan error, 1)
	warnings := make(chan error, 4)
	go func() {
		done <- (Transport{Board: board, FS: storage, Warn: func(err error) { warnings <- err }}).Control(ctx, chip)
	}()
	defer func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	console := waitConsole(t, chip.controlledChip)
	defer func() {
		if err := console.Close(); err != nil {
			t.Error(err)
		}
	}()
	for attempt := range 2 {
		if err := board.Write(model.BootControl, 0, 8); err != nil {
			t.Fatal(err)
		}
		if err := board.Write(model.ResetControl, model.ResetKey, 8); err != nil {
			t.Fatal(err)
		}
		select {
		case <-chip.poweredOff:
		case <-ctx.Done():
			t.Fatal("boot request was not accepted", attempt, ctx.Err())
		}
		if err := board.Write(model.BootControl, 1, 8); err != nil {
			t.Fatal(err)
		}
		err := expectWarning(t, ctx, warnings)
		var detail *diagnostic.Error
		if !errors.Is(err, bootstream.ErrFormat) || errors.Is(err, bootstream.ErrLimit) || !errors.As(err, &detail) || detail.Code != diagnostic.CodeInvalidInput || !strings.Contains(err.Error(), "stream is empty") {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
	}
}
