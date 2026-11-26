// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package runner executes RMS northbound API test procedures.
package runner

import "time"

// Config identifies the procedure, RMS endpoints, and selected VR NVL72 rack.
type Config struct {
	ProcedurePath     string
	Group             string
	TopologyPath      string
	RackLabel         string
	RackID            string
	PrimaryTarget     string
	SecureTarget      string
	FirmwareDir       string
	SecureFirmwareDir string
	RequestTimeout    time.Duration
}
