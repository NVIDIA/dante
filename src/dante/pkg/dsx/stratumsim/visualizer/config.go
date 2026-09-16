// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package visualizer

import "fmt"

const DefaultPath = "/proxy/stratumsim/"
const DefaultPort = 18089
const DocumentationPath = "/docs/"

func ValidateHost(enabled bool, host string) error {
	if enabled && host != "127.0.0.1" {
		return fmt.Errorf("StratumSIM proxy local host must be 127.0.0.1")
	}
	return nil
}
