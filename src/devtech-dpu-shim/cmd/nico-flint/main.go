// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"log"
	"os"

	"github.com/nvidia/dante/src/devtech-dpu-shim/internal/bf3profile"
)

func run(output io.Writer, getenv func(string) string) error {
	query, err := bf3profile.FlintQuery(getenv("DPU_FACTORY_MAC"))
	if err != nil {
		return err
	}
	if _, err := io.WriteString(output, query); err != nil {
		return fmt.Errorf("write flint query: %w", err)
	}
	return nil
}

func main() {
	if err := run(os.Stdout, os.Getenv); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
