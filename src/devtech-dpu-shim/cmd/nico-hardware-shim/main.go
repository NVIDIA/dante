// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/nvidia/dante/src/devtech-dpu-shim/internal/shim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "nico-hardware-shim: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	config, err := shim.ConfigFromEnvironment(os.Getenv)
	if err != nil {
		return err
	}
	logger := log.New(os.Stderr, "nico-hardware-shim: ", log.LstdFlags|log.LUTC)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return shim.NewService(config, logger).Run(ctx)
}
