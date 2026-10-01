// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	imagetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog/types"
)

type Source = imagetypes.Source

type RemoteChart struct {
	Name       string `yaml:"name" json:"name" helptext:"Original Chart.yaml name"`
	Version    string `yaml:"version" json:"version" helptext:"Exact upstream chart version"`
	Repository string `yaml:"repository" json:"repository" helptext:"HTTPS Helm repository or OCI parent repository, without the chart name"`
}

type Config struct {
	NGCLaunchlayerAPIKey string            `yaml:"ngc_launchlayer_api_key" json:"-" envalias:"NGC_LAUNCHLAYER_API_KEY" secret:"true" helptext:"Optional key authorized for original Launch Layer and VMaaS chart repository downloads"`
	NGCExchangeAPIKey    string            `yaml:"ngc_exchange_api_key" json:"-" envalias:"NGC_EXCHANGE_API_KEY" secret:"true" helptext:"Optional key authorized for original Exchange chart repository downloads"`
	ChartRegistry        cachetypes.Config `yaml:"chart_registry" helptext:"OCI destination and per-chart overrides; inherits global.chart_registry"`
	WorkDir              string            `yaml:"work_dir" default:"/var/tmp/dante-dsx-charts" path:"true" helptext:"Dedicated workspace for pristine source checkouts, packages and publication.json"`
	Groups               []string          `yaml:"groups" helptext:"Chart groups: launch-layer, exchange, vmaas, nico, nico-dpf, rms; empty selects all"`
	Sources              map[string]Source `yaml:"sources" helptext:"Pinned Git source overrides: nico, nico-ci, rms, rms-release, doca-platform and exchange"`
	ExtraCharts          []RemoteChart     `yaml:"extra_charts" helptext:"Additional exact upstream chart versions, for example an existing Vault release"`
	InventoryOnly        *bool             `yaml:"inventory_only" default:"false" helptext:"Acquire pristine charts and resolve dependency closure without publishing"`
}

type Chart struct {
	Dependency    bool     `json:"dependency,omitempty" yaml:"dependency,omitempty"`
	Name          string   `json:"name" yaml:"name"`
	Version       string   `json:"version" yaml:"version"`
	SourceVersion string   `json:"source_version,omitempty" yaml:"source_version,omitempty"`
	SourceDigest  string   `json:"source_digest,omitempty" yaml:"source_digest,omitempty"`
	Reference     string   `json:"reference" yaml:"reference"`
	Groups        []string `json:"groups" yaml:"groups"`
	Origins       []string `json:"origins" yaml:"origins"`
	Archive       string   `json:"archive,omitempty" yaml:"archive,omitempty"`
	Status        string   `json:"status" yaml:"status"`
}

type Result struct {
	Excluded []string          `json:"excluded,omitempty" yaml:"excluded,omitempty"`
	Charts   []Chart           `json:"charts" yaml:"charts"`
	Complete bool              `json:"complete" yaml:"complete"`
	Planned  bool              `json:"planned" yaml:"planned"`
	Failures map[string]string `json:"failures,omitempty" yaml:"failures,omitempty"`
}
