// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
)

// Both entry points run against the same read-only Kubernetes Secret. Startup
// restores the upstream deployment generation before starting selected listeners.
func simulatorStartup(mode string, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("missing simulator startup arguments")
	}
	d, err := api.ReadDataset("/inventory", "inventory.yaml")
	if err != nil {
		return err
	}
	if d.SHA256 != args[0] {
		return fmt.Errorf("startup inventory differs from deployment digest")
	}
	if mode == "prepare-simulator" {
		proxy, err := strconv.ParseBool(args[1])
		if err != nil {
			return err
		}
		if proxy {
			d, err = d.ForRedfishProxy()
			if err != nil {
				return err
			}
		}
		return os.WriteFile("/bootstrap/runtime.yaml", d.Payload(), 0600)
	}
	timeout, err := strconv.Atoi(args[1])
	if err != nil || timeout < 1 || timeout > 7200 {
		return fmt.Errorf("invalid simulator startup timeout")
	}
	bound := time.Duration(timeout) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), bound)
	defer cancel()
	selected, err := api.SelectRacks(d, args[2:])
	if err != nil {
		return err
	}
	client, err := api.NewClient("http://127.0.0.1:8088", nil, api.Options{ReadyTimeout: bound})
	if err != nil {
		return err
	}
	if err = client.WaitHealthy(ctx); err != nil {
		return err
	}
	_, err = client.Start(ctx, d, selected)
	return err
}

// readHardware is the initialization input for the Incus provisioner.
func readHardware(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("read-hardware requires a StratumSIM API origin and the selected dataset SHA-256")
	}
	client, err := api.NewClient(args[0], nil, api.Options{})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	snapshot, err := client.ReadHardware(ctx, args[1])
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(snapshot)
}
