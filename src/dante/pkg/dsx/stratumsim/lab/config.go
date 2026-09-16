// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package lab owns compatibility changes applied only to simulator lab copies.
package lab

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/lab/config"
)

type Config = config.Config

func Apply(req nico_lab.LabConfigRequest, conf Config) nico_lab.LabConfigRequest {
	host := conf.StratumSIMHostLifecycle != nil && *conf.StratumSIMHostLifecycle
	proxy := conf.StratumSIMBMCProxy != nil && *conf.StratumSIMBMCProxy
	if !host && !proxy {
		return req
	}
	req.SkipMachineATronCompatibility = true
	req.AdditionalPatches = append(req.AdditionalPatches,
		stratumSIMBMCProxyCompatibility(proxy), stratumSIMHostLifecycleCompatibility(host),
		stratumSIMHealthCheckCompatibility(host), stratumSIMARM64PrerequisitesCompatibility(true))
	return req
}
