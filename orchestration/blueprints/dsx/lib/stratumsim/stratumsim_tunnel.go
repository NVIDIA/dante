// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"fmt"
	"sync"

	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

type stratumSIMTunnelHandle struct {
	forward  *dante_ssh.LocalForward
	closeSSH func()
}

var stratumSIMTunnels = struct {
	sync.Mutex
	handles map[string]stratumSIMTunnelHandle
}{handles: make(map[string]stratumSIMTunnelHandle)}

// RetainStratumSIMTunnel records the task-owned local forward and SSH cleanup.
// Replacing the same endpoint closes only the earlier DANTE-owned handle.
func RetainStratumSIMTunnel(localHost string, localPort int, forward *dante_ssh.LocalForward, closeSSH func()) error {
	key := fmt.Sprintf("%s:%d", localHost, localPort)
	if closeSSH == nil {
		closeSSH = func() {}
	}
	stratumSIMTunnels.Lock()
	defer stratumSIMTunnels.Unlock()
	previous, exists := stratumSIMTunnels.handles[key]
	if exists && previous.forward != nil {
		if err := previous.forward.Close(); err != nil {
			previous.closeSSH()
			return fmt.Errorf("close prior StratumSIM SSH forward: %w", err)
		}
	}
	if exists {
		previous.closeSSH()
	}
	stratumSIMTunnels.handles[key] = stratumSIMTunnelHandle{forward: forward, closeSSH: closeSSH}
	return nil
}

// StopRetainedStratumSIMTunnel closes a process-local DANTE-owned tunnel.
func StopRetainedStratumSIMTunnel(localHost string, localPort int) error {
	key := fmt.Sprintf("%s:%d", localHost, localPort)
	stratumSIMTunnels.Lock()
	handle, exists := stratumSIMTunnels.handles[key]
	if exists {
		delete(stratumSIMTunnels.handles, key)
	}
	stratumSIMTunnels.Unlock()
	if !exists {
		return nil
	}
	var err error
	if handle.forward != nil {
		err = handle.forward.Close()
	}
	handle.closeSSH()
	if err != nil {
		return fmt.Errorf("stop StratumSIM SSH forward: %w", err)
	}
	return nil
}
