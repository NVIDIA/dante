// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_lab_config

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/prepare_nico_lab_config/types"
)

func applyDPFArtifactDefaults(request *nico_lab.LabConfigRequest, conf types.DPFConfig, results *stages.Results) error {
	if !request.DPFEnabled {
		return nil
	}
	request.DPFServiceRegistry = conf.ServiceRegistry
	request.DPFHelmRepository = conf.HelmRepository
	request.DPFBootstrapCAConfigMap = conf.BootstrapCAConfigMap
	request.DPFImageTag = conf.ImageTag
	request.DPFChartVersion = conf.ChartVersion
	request.DPFBFBURL = conf.BFBURL
	if build := results.BuildNicoImages; build != nil && build.DPFEnabled {
		if request.DPFServiceRegistry == "" {
			request.DPFServiceRegistry = build.Registry
		}
		if request.DPFImageTag == "" {
			request.DPFImageTag = build.Tag
		}
		for _, chart := range build.DPFCharts {
			prefix, version, found := strings.Cut(chart, "/nico-dpu-agent:")
			if found {
				if request.DPFHelmRepository == "" {
					request.DPFHelmRepository = prefix
				}
				if request.DPFChartVersion == "" {
					request.DPFChartVersion = strings.ReplaceAll(version, "_", "+")
				}
				break
			}
		}
	}
	fields := []string{request.DPFServiceRegistry, request.DPFHelmRepository, request.DPFImageTag, request.DPFChartVersion}
	configured := 0
	for _, field := range fields {
		if strings.TrimSpace(field) != "" {
			configured++
		}
	}
	if configured != 0 && configured != len(fields) {
		return fmt.Errorf("DPF service configuration requires dpf.service_registry, dpf.image_tag, dpf.helm_repository, and dpf.chart_version, or a complete build-nico-images DPF result")
	}
	return nil
}
