// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_lab_config

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"

	charttypes "github.com/nvidia/dante/src/dante/pkg/chartcache/types"
	lab "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/lab/config"
)

type Config struct {
	ChartRegistry          charttypes.Config `yaml:"chart_registry" helptext:"Published Helm chart cache; hydrate pristine charts before generating lab values"`
	RequiredChartSelection string            `yaml:"-" json:"-" ignored:"true"`
	lab.Config             `yaml:",inline"`
	Skip                   *bool     `yaml:"skip" default:"false" helptext:"If true, skip NICo lab worktree generation"`
	SourcePath             string    `yaml:"source_path" path:"true" helptext:"Path to the authoritative unified NVIDIA infra-controller checkout"`
	OutputPath             string    `yaml:"output_path" path:"true" helptext:"Detached git worktree containing the explicit lab-only configuration"`
	ReplaceExisting        *bool     `yaml:"replace_existing" default:"false" helptext:"Replace output only when it is a registered worktree of source_path"`
	DPF                    DPFConfig `yaml:"dpf" helptext:"DPF configuration; enabled by default"`
	RMS                    RMSConfig `yaml:"rms" helptext:"Optional separately deployed RMS connection; empty api_url preserves the source values"`
	SiteName               string    `yaml:"site_name" helptext:"Lowercase site identifier written to NICo prerequisite values"`
	MetalLBInternalRange   string    `yaml:"metallb_internal_range" helptext:"IPv4 CIDR or range for internal NICo service VIPs"`
	MetalLBExternalRange   string    `yaml:"metallb_external_range" helptext:"IPv4 CIDR or range for external NICo service VIPs"`
	LabAdminCIDR           string    `yaml:"lab_admin_cidr" default:"192.168.176.0/24" helptext:"Isolated IPv4 CIDR for the generated NICo admin network"`
	LabOOBCIDR             string    `yaml:"lab_oob_cidr" default:"10.96.64.0/24" helptext:"Isolated IPv4 CIDR for the generated NICo OOB underlay network"`
	SchedulableNodes       int       `yaml:"schedulable_nodes" default:"2" helptext:"Minimum schedulable nodes required by the generated lab preflight"`
	PostgresReplicas       int       `yaml:"postgres_replicas" default:"1" helptext:"PostgreSQL replicas in the non-HA lab"`
	VaultReplicas          int       `yaml:"vault_replicas" default:"1" helptext:"Vault replicas in the non-HA lab"`
}

type Result struct {
	ChartSelection       string `yaml:"chart_selection,omitempty"`
	RMSAPIURL            string `yaml:"rms_api_url,omitempty"`
	RMSEnforceTLS        bool   `yaml:"rms_enforce_tls"`
	DPFEnabled           bool   `yaml:"dpf_enabled"`
	SourcePath           string `yaml:"source_path"`
	SiteName             string `yaml:"site_name"`
	MetalLBInternalRange string `yaml:"metallb_internal_range"`
	MetalLBExternalRange string `yaml:"metallb_external_range"`
	LabAdminCIDR         string `yaml:"lab_admin_cidr"`
	LabOOBCIDR           string `yaml:"lab_oob_cidr"`
	SchedulableNodes     int    `yaml:"schedulable_nodes"`
	PostgresReplicas     int    `yaml:"postgres_replicas"`
	VaultReplicas        int    `yaml:"vault_replicas"`
}

// ChartSelectionFingerprint identifies preparation choices without persisting
// credentials. It allows selected-stage reruns to reuse a matching worktree.
func (c Config) ChartSelectionFingerprint() string {
	payload, _ := json.Marshal(struct {
		Registry       charttypes.Config
		Source, Output string
	}{c.ChartRegistry, filepath.Clean(c.SourcePath), filepath.Clean(c.OutputPath)})
	return fmt.Sprintf("%x", sha256.Sum256(payload))
}

func (c Config) ValidateSkippedChartSelection(prior *Result) error {
	if c.Skip != nil && *c.Skip && c.RequiredChartSelection != "" && (prior == nil || prior.ChartSelection != c.RequiredChartSelection) {
		return fmt.Errorf("release chart_registry selection requires prepare-nico-lab-config.skip: false before deploying; the retained preparation result does not match this selection")
	}
	return nil
}

// RMSConfig configures the upstream NICo chart's RMS client before Core starts.
type RMSConfig struct {
	APIURL     string `yaml:"api_url" helptext:"Explicit HTTP(S) RMS service URL; empty preserves NICo chart defaults"`
	EnforceTLS *bool  `yaml:"enforce_tls" default:"true" helptext:"Require HTTPS for RMS; false is an explicit isolated-lab opt-in"`
}

// DPFConfig contains the task-owned DPF options.
type DPFConfig struct {
	Enabled              *bool  `yaml:"enabled" default:"true" helptext:"Enable NICo Core DPF provisioning and secure discovery in generated lab values; requires an installed DPF stack"`
	ServiceRegistry      string `yaml:"service_registry" helptext:"Registry/repository prefix reachable by DPU nodes; defaults to the DPF build result"`
	HelmRepository       string `yaml:"helm_repository" helptext:"OCI Helm repository reachable by DPF controllers; defaults to the DPF build result"`
	BootstrapCAConfigMap string `yaml:"bootstrap_ca_config_map" helptext:"Mount the site trust bundle from this ConfigMap in the DPF tenant cluster"`
	ImageTag             string `yaml:"image_tag" helptext:"DPF service image tag; defaults to the DPF build result"`
	ChartVersion         string `yaml:"chart_version" helptext:"DPF service chart version; defaults to the DPF build result"`
	BFBURL               string `yaml:"bfb_url" helptext:"Published DPU OS/BFB URL selected by NICo for BlueField-3 provisioning"`
}
