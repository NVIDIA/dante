// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runner"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	config := runner.Config{
		Group:             os.Getenv("RMS_TEST_GROUP"),
		TopologyPath:      "/automation/configs/vr_nvl72_42_racks.yaml",
		RackLabel:         envOrDefault("RMS_TEST_RACK_LABEL", "lab-vera-rubin-rack-01"),
		RackID:            envOrDefault("RMS_TEST_RACK_ID", "00000000-0000-4000-8000-000000000001"),
		PrimaryTarget:     envOrDefault("RMS_TEST_RMS_TARGET", "127.0.0.1:8801"),
		SecureTarget:      envOrDefault("RMS_TEST_SECURE_SWITCH_RMS_TARGET", "127.0.0.1:8802"),
		FirmwareDir:       envOrDefault("RMS_TEST_RMS_FIRMWARE_DIR", "/var/lib/rack-management/firmware"),
		SecureFirmwareDir: envOrDefault("RMS_TEST_SECURE_SWITCH_FIRMWARE_DIR", "/var/lib/rack-management/secure-switch-firmware"),
		RequestTimeout:    5 * time.Minute,
	}
	flag.StringVar(&config.ProcedurePath, "procedure", "", "RMS test procedure JSON path")
	flag.StringVar(&config.Group, "group", config.Group, "RMS test group ID")
	flag.StringVar(&config.TopologyPath, "topology", config.TopologyPath, "VR NVL72 management topology path")
	flag.DurationVar(&config.RequestTimeout, "request-timeout", config.RequestTimeout, "maximum duration for one RMS request")
	flag.Parse()

	if strings.TrimSpace(config.ProcedurePath) == "" {
		return fmt.Errorf("--procedure is required")
	}

	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flag.Args())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return runner.Run(ctx, config)
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}

	return fallback
}
