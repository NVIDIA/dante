// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package lab owns compatibility changes applied only to simulator lab copies.
package lab

import (
	_ "embed"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/lab/config"
)

type Config = config.Config

//go:embed stress_resources.py
var initialStressResources string

func Apply(req nico_lab.LabConfigRequest, conf Config) (nico_lab.LabConfigRequest, error) {
	host := conf.StratumSIMHostLifecycle != nil && *conf.StratumSIMHostLifecycle
	proxy := conf.StratumSIMBMCProxy != nil && *conf.StratumSIMBMCProxy
	stress := conf.StratumSIMDatasetPerformanceProfile == "stress"
	if conf.StratumSIMDatasetPerformanceProfile != "" && conf.StratumSIMDatasetPerformanceProfile != "standard" && !stress {
		return req, fmt.Errorf("unknown StratumSIM dataset performance profile %q", conf.StratumSIMDatasetPerformanceProfile)
	}
	if stress && (!host || !proxy) {
		return req, fmt.Errorf("StratumSIM stress resources require the dedicated host lifecycle and BMC proxy options")
	}
	if !host && !proxy {
		return req, nil
	}
	req.SkipMachineATronCompatibility = true
	req.AdditionalPatches = append(req.AdditionalPatches,
		stratumSIMBMCProxyCompatibility(proxy), stratumSIMHostLifecycleCompatibility(host),
		stratumSIMHealthCheckCompatibility(host), stratumSIMARM64PrerequisitesCompatibility(true))
	if stress {
		req.AdditionalPatches = append(req.AdditionalPatches, initialStressResources+"\napply_initial_stress_resources(root)\n")
	}
	return req, nil
}
