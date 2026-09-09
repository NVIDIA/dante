// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import "sync"

var retainedEndpointTunnelCleanups = struct {
	sync.Mutex
	cleanups map[string]func()
}{cleanups: make(map[string]func())}

// RetainEndpointTunnelCleanup keeps task-created UI endpoint tunnels alive for
// the Visualizer and replaces only a prior DANTE-owned group with the same key.
func RetainEndpointTunnelCleanup(key string, cleanup func()) {
	if cleanup == nil {
		cleanup = func() {}
	}
	retainedEndpointTunnelCleanups.Lock()
	previous := retainedEndpointTunnelCleanups.cleanups[key]
	retainedEndpointTunnelCleanups.cleanups[key] = cleanup
	retainedEndpointTunnelCleanups.Unlock()
	if previous != nil {
		previous()
	}
}

// StopRetainedEndpointTunnelCleanup closes one process-local tunnel group.
func StopRetainedEndpointTunnelCleanup(key string) {
	retainedEndpointTunnelCleanups.Lock()
	cleanup := retainedEndpointTunnelCleanups.cleanups[key]
	delete(retainedEndpointTunnelCleanups.cleanups, key)
	retainedEndpointTunnelCleanups.Unlock()
	if cleanup != nil {
		cleanup()
	}
}
