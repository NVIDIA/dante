// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package management implements the PCI management gateway and native DPU
// authority transport. All frontend callbacks are bounded and nonblocking.
package management

import (
	"bytes"
	"encoding/binary"

	"github.com/nvidia/dante/src/vm/pkg/device"
)

const (
	MailboxSize = 1024
	WireSize    = 24 + MailboxSize
)

var magic = []byte("MLX5REG1")

func IsMessage(b []byte) bool { return len(b) >= 8 && bytes.Equal(b[:8], magic) }

// Frame carries a complete ICMD register-access mailbox, without a caller role.
// Role comes from authenticated peer membership at the primary DPU attachment.
type Frame [WireSize]byte

func NewFrame(id uint64, payload []byte) Frame {
	var f Frame
	copy(f[:8], magic)
	binary.LittleEndian.PutUint64(f[8:16], id)
	copy(f[24:], payload)
	return f
}
func (f Frame) ID() uint64  { return binary.LittleEndian.Uint64(f[8:16]) }
func (f Frame) Reply() bool { return f[16] == 1 }
func (f *Frame) SetReply()  { f[16] = 1 }
func Decode(b []byte) (Frame, bool) {
	var f Frame
	if len(b) != WireSize || !IsMessage(b) {
		return f, false
	}
	copy(f[:], b)
	return f, f.ID() != 0 && f[16] <= 1 && bytes.Equal(f[17:24], make([]byte, 7))
}

func authorityPeer(peers device.Peers) device.PeerID {
	var found device.PeerID
	for _, p := range peers.List() {
		if p.Port == "dpu" {
			if found != "" {
				return ""
			}
			found = p.ID
		}
	}
	return found
}
