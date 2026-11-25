// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package control

import (
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
	"github.com/nvidia/dante/src/vm/pkg/device"
)

const (
	BARSize    = 4096
	Identity   = 0x00
	State      = 0x08
	Doorbell   = 0x10
	Caller     = 0x18
	Result     = 0x20
	Attachment = 0x28
	Input      = 0x100
	Output     = 0x200
	Signature  = 0x000000014d4c5835

	Idle        = 0
	Busy        = 1
	Ready       = 2
	Fault       = 3
	Submit      = 1
	Acknowledge = 2
	Abandon     = 3
)

// Mailbox is a polling control BAR backed by the primary DPU authority.
// Each mailbox has one outstanding operation and bounded peer polling; no
// callback waits for network, guest software, or persistent storage.
type Mailbox struct {
	role          Role
	peers         device.Peers
	state         uint64
	result        device.SendResult
	peer          device.PeerID
	request       Request
	input, output [WireSize]byte
}

func NewMailbox(port string, peers device.Peers) (*Mailbox, error) {
	role := portRole(port)
	if role == 0 || peers == nil {
		return nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "Device control mailbox requires a host, dpu, or dpu-b port and peer membership"}
	}
	return &Mailbox{role: role, peers: peers}, nil
}

func portRole(port string) Role {
	switch port {
	case "host":
		return Host
	case "dpu", "dpu-b":
		return DPU
	default:
		return 0
	}
}

func (m *Mailbox) Read(offset uint64, size uint32) uint64 {
	if !access(offset, size) {
		return 0
	}
	if size == 8 {
		switch offset {
		case Identity:
			return Signature
		case Attachment:
			return uint64(m.role)
		case State:
			m.poll()
			return m.state
		case Caller:
			return uint64(m.role)
		case Result:
			return uint64(m.result)
		}
	}
	var value uint64
	for i := uint64(0); i < uint64(size); i++ {
		if offset+i >= Input && offset+i < Input+WireSize {
			value |= uint64(m.input[offset+i-Input]) << (8 * i)
		}
		if offset+i >= Output && offset+i < Output+WireSize {
			value |= uint64(m.output[offset+i-Output]) << (8 * i)
		}
	}
	return value
}

func access(offset uint64, size uint32) bool {
	return (size == 1 || size == 2 || size == 4 || size == 8) && offset%uint64(size) == 0 && offset < BARSize && uint64(size) <= BARSize-offset
}

func (m *Mailbox) Write(offset, value uint64, size uint32) {
	if !access(offset, size) {
		return
	}
	if offset == Doorbell && size == 8 {
		switch value {
		case Submit:
			m.submit()
		case Acknowledge:
			if m.state == Ready || m.state == Fault {
				m.Reset()
			}
		case Abandon:
			m.Reset()
		}
		return
	}
	start := uint64(Input)
	buffer := &m.input
	if m.state != Idle {
		return
	}
	if offset < start || offset+uint64(size) > start+WireSize {
		return
	}
	for i := uint64(0); i < uint64(size); i++ {
		buffer[offset+i-start] = byte((value >> (8 * i)) & 0xff)
	}
}

func (m *Mailbox) submit() {
	if m.state != Idle {
		return
	}
	request, valid := DecodeRequest(m.input[:])
	if !valid {
		m.state, m.result = Fault, device.SendInvalid
		return
	}
	var authority device.PeerID
	for _, peer := range m.peers.List() {
		if peer.Port == "dpu" {
			if authority != "" {
				m.state, m.result = Fault, device.SendUnauthorized
				return
			}
			authority = peer.ID
		}
	}
	if authority == "" {
		m.state, m.result = Fault, device.SendDisconnected
		return
	}
	m.result = m.peers.TrySend(authority, m.input[:])
	if m.result != device.SendQueued {
		m.state = Fault
		return
	}
	m.request, m.peer, m.state = request, authority, Busy
}

func (m *Mailbox) poll() {
	if m.state != Busy {
		return
	}
	for range 64 {
		message, ok := m.peers.TryReceive()
		if !ok {
			return
		}
		if message.From != m.peer {
			continue
		}
		reply, valid := DecodeResponse(message.Data)
		if !valid || reply.ID != m.request.ID || reply.Operation != m.request.Operation {
			continue
		}
		copy(m.output[:], message.Data)
		m.state = Ready
		return
	}
}

// Reset clears only this attachment's volatile command state. Late responses
// are matched by the caller's unique request ID, never accepted as a new ACK.
func (m *Mailbox) Reset() {
	m.state, m.result, m.peer = Idle, device.SendInvalid, ""
	m.request = Request{}
	clear(m.input[:])
	clear(m.output[:])
}
