// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import "github.com/nvidia/dante/src/dante/pkg/dsx/dpf"

// Compatibility adapters keep the existing NICo build API while DPF owns its recipes.
var dpfServiceImages = dpf.ServiceImages
var dpfServiceCharts = dpf.ServiceCharts
var dpfServicesDockerfile = dpf.ServicesDockerfile
var dpfAgentChartAdapter = dpf.AgentChartAdapter
var dpfBuildxRetryScript = dpf.BuildxRetryScript

func dpfBuildRequest(req BuildImagesRequest) dpf.BuildRequest {
	architecture := ""
	if req.SinglePlatform {
		architecture = req.Architecture
	}
	return dpf.BuildRequest{RuntimeArchitecture: architecture, SourcePath: req.SourcePath, SourceRevision: req.SourceRevision,
		Registry: req.Registry, Tag: req.Tag, BuilderName: req.BuilderName,
		RegistryInsecure: req.RegistryInsecure, DPFChartVersion: req.DPFChartVersion,
		DPFBuildVersion: req.DPFBuildVersion, ChartRegistry: req.ChartRegistry}
}
func normalizeDPFBuild(req *BuildImagesRequest) error {
	if !req.DPFEnabled {
		return nil
	}
	build := dpfBuildRequest(*req)
	if err := dpf.NormalizeBuild(&build); err != nil {
		return err
	}
	req.DPFChartVersion, req.DPFBuildVersion = build.DPFChartVersion, build.DPFBuildVersion
	return nil
}
func renderDPFBuildPreflight() string { return dpf.BuildPreflight() }
func renderDPFBuildCommands(req BuildImagesRequest, architecture string) string {
	return dpf.BuildCommands(dpfBuildRequest(req), architecture)
}
func renderDPFChartCommands(req BuildImagesRequest) string {
	return dpf.ChartCommands(dpfBuildRequest(req))
}
