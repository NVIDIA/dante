// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package lab owns compatibility changes applied only to simulator lab copies.
package lab

import (
	_ "embed"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/lab/config"
	"strconv"
)

type Config = config.Config

//go:embed stress_resources.py
var initialStressResources string

//go:embed nvl72-rack-profile.toml
var nvl72RackProfile string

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
	if conf.DevlabRackProfile != "" {
		if conf.DevlabRackProfile != "nvl72" {
			return req, fmt.Errorf("unknown Devlab rack profile %q", conf.DevlabRackProfile)
		}
		// Add the workshop profile to the generated Helm values before the shared Core starts.
		req.AdditionalPatches = append(req.AdditionalPatches, "workshop_profile = "+strconv.Quote(nvl72RackProfile)+"\nprofile_header = "+strconv.Quote("[rack_profiles.DEVLAB_NVL72_NVIDIA]")+`
values = root / 'helm-prereqs/values/nico-core.yaml'
lines = values.read_text().splitlines(keepends=True)
markers = [i for i, line in enumerate(lines) if line.strip() == 'nicoApiSiteConfig: |']
if len(markers) != 1:
    raise RuntimeError('expected one NICo site TOML block for the workshop rack profile')
start = markers[0] + 1
indent = len(lines[start - 1]) - len(lines[start - 1].lstrip()) + 2
end = next((i for i in range(start, len(lines)) if lines[i].strip() and len(lines[i]) - len(lines[i].lstrip()) < indent), len(lines))
if profile_header in ''.join(lines[start:end]):
    raise RuntimeError('workshop rack profile is already defined in the supplied Helm values')
lines.insert(end, '\n' + ''.join(' ' * indent + line + '\n' for line in workshop_profile.splitlines()))
values.write_text(''.join(lines))
`)
		if !stress {
			req.AdditionalPatches = append(req.AdditionalPatches, initialStressResources+"\napply_nvl72_postgres_cpu(root)\n")
		}
	}
	if !host && !proxy {
		return req, nil
	}
	req.AdditionalPatches = append(req.AdditionalPatches,
		stratumSIMBMCProxyCompatibility(proxy), stratumSIMHostLifecycleCompatibility(host),
		nico_lab.HardwareHealthCheckCompatibility(host && !req.DPFEnabled), stratumSIMARM64PrerequisitesCompatibility(true))
	if stress {
		req.AdditionalPatches = append(req.AdditionalPatches, initialStressResources+"\napply_initial_stress_resources(root)\n")
	}
	return req, nil
}
