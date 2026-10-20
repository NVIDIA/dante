// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"

// BuildRequest describes the DPF service artifacts independently of an orchestrator.
type BuildRequest struct {
	// RuntimeArchitecture defaults to arm64; the cross compiler always retains ARM guest support.
	RuntimeArchitecture string
	SourcePath          string
	SourceRevision      string
	Registry            string
	Tag                 string
	BuilderName         string
	RegistryInsecure    bool
	DPFChartVersion     string
	DPFBuildVersion     string
	ChartRegistry       charttypes.Config
}
