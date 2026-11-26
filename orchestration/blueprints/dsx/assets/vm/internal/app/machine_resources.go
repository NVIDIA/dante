// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"

	"github.com/nvidia/dante/src/vm/internal/backend"
	"github.com/nvidia/dante/src/vm/internal/device"
	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/firmwarepackage"
	"github.com/nvidia/dante/src/vm/internal/lifecycle"
	"github.com/nvidia/dante/src/vm/internal/network"
	"github.com/nvidia/dante/src/vm/internal/state"
	"github.com/nvidia/dante/src/vm/internal/vmdconfig"
)

func newMachineResources(store *state.Store, disk lifecycle.MachineDisk, runtime backend.VM, networks network.Manager, config vmdconfig.VMDConfig, devices *device.Service, version device.QEMUVersionReader, firmware *firmwarepackage.Service, media lifecycle.MediaCleaner, emit EmitEvent) lifecycle.MachineService {
	deps := lifecycle.MachineDependencies{Store: store, Disk: disk, Backend: runtime, Network: networks, Config: config, Media: media}
	deps.BeforeStart = func(ctx context.Context, machine domain.Machine) error {
		if err := firmware.CheckMachine(ctx, machine); err != nil {
			return err
		}
		if version != nil {
			return deviceStartCheck(devices, version, emit)(ctx, machine)
		}
		return nil
	}
	return lifecycle.NewMachineServiceWithDependencies(deps)
}
