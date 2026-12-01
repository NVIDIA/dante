// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import (
	f "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	inventory "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/import_nico_expected_inventory/types"

	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
)

type Config struct {
	InitializeSiteCredential *bool                `yaml:"initialize_site_credential" default:"false" helptext:"Initialize missing Site Explorer BMC and UEFI rotation credentials on a fresh Mirage site"`
	ChartRegistry            types.ChartRegistry  `yaml:"chart_registry,omitempty" helptext:"Optional HTTPS chart metadata reader for a private HTTP registry"`
	TenantEndpoint           types.TenantEndpoint `yaml:"tenant_endpoint,omitempty" helptext:"Optional guestless Kamaji API NodePort binding"`
	Router                   types.Router         `yaml:"router" helptext:"Optional independent Incus top-of-rack router"`
	Inventory                inventory.Config     `yaml:"inventory" helptext:"Optional expected inventory import after site preparation; enable with inventory_file"`
	Site                     SiteConfig           `yaml:"site" helptext:"NICo site preparation settings"`
	Fleet                    FleetConfig          `yaml:"fleet" helptext:"Simulator fleet connection and readiness settings"`
	Skip                     *bool                `yaml:"skip" default:"false" helptext:"Skip Mirage deployment"`
}
type Result struct {
	ChartNamespace string            `json:"chart_namespace,omitempty" yaml:"chart_namespace,omitempty"`
	Router         types.Router      `yaml:"router" json:"router"`
	RouterReady    bool              `yaml:"router_ready" json:"router_ready"`
	Inventory      *inventory.Result `json:"inventory,omitempty" yaml:"inventory,omitempty"`
	Site           *f.SiteResult     `json:"site,omitempty" yaml:"site,omitempty"`
	Fleet          *f.Result         `json:"fleet,omitempty" yaml:"fleet,omitempty"`
	Target         types.Target      `json:"target" yaml:"target"`
}
