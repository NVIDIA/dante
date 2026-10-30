// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package packet

import (
	"github.com/nvidia/dante/src/vm/pkg/device"
	"testing"
)

type notificationCount struct{ calls int }

func (n *notificationCount) Notify() { n.calls++ }

func TestDemultiplexedVFPacketWakesOnlyItsFrontend(t *testing.T) {
	raw := &peers{members: []device.PeerInfo{{ID: "s", Port: "dpu"}}}
	f := NewFunctions(raw)
	pf, err := f.Open(0)
	if err != nil {
		t.Fatal(err)
	}
	vf, err := f.Open(1)
	if err != nil {
		t.Fatal(err)
	}
	pn, vn := &notificationCount{}, &notificationCount{}
	f.SetNotifier(0, pn)
	f.SetNotifier(1, vn)
	raw.rx = []device.Message{{From: "s", Data: encode(1, make([]byte, 60))}}
	if _, ok := pf.TryReceive(); ok {
		t.Fatal("PF consumed VF packet")
	}
	if vn.calls != 1 || pn.calls != 0 {
		t.Fatalf("wrong wake targets: PF=%d VF=%d", pn.calls, vn.calls)
	}
	if _, ok := vf.TryReceive(); !ok {
		t.Fatal("VF lost demultiplexed packet")
	}
	if _, ok := pf.TryReceive(); ok || pn.calls != 0 {
		t.Fatal("empty receive scheduled more work")
	}
}

func TestRouterSignalsPacketAfterWorkerDemultiplexesIt(t *testing.T) {
	raw := &peers{rx: []device.Message{{From: "host", Data: encode(0, make([]byte, 60))}}}
	r := NewRouter(raw)
	n := &notificationCount{}
	r.SetNotifier(n)
	if _, ok := r.Control().TryReceive(); ok {
		t.Fatal("worker consumed packet")
	}
	if n.calls != 1 {
		t.Fatalf("packet wakeups=%d", n.calls)
	}
	if _, ok := r.Packets().TryReceive(); !ok {
		t.Fatal("packet lost")
	}
	if _, ok := r.Packets().TryReceive(); ok || n.calls != 1 {
		t.Fatal("idle router scheduled itself")
	}
}
