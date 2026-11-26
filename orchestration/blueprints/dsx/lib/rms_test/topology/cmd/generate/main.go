// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Command generate writes a deterministic VR NVL72 test topology.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/topology"
)

func main() {
	output := flag.String("output", "vr_nvl72_42_racks.yaml", "generated YAML output path")
	racks := flag.Int("racks", 42, "number of VR NVL72 racks")
	flag.Parse()

	contents, err := topology.GenerateVRNVL72(*racks)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*output, contents, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write VR NVL72 topology: %s\n", err)
		os.Exit(1)
	}
}
