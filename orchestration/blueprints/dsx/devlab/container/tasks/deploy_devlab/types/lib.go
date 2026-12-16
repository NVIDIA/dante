// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import (
	f "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	inventory "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/import_nico_expected_inventory/types"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
)

type Config struct {
	Rack                     string               `yaml:"rack,omitempty" helptext:"Bundled deployment topology selected in the Devlab workspace profile: nvl72"`
	InitialUEFISecret        string               `yaml:"initial_uefi_secret,omitempty" helptext:"Optional existing Secret with the initial UEFI password for a static rack"`
	UEFISecretNamespace      string               `yaml:"uefi_secret_namespace,omitempty" helptext:"Namespace of initial_uefi_secret"`
	RackImages               *types.RackImages    `yaml:"rack_images,omitempty" helptext:"Build, publish and import the four chassis images on the selected build host before deploying the fleet"`
	ConnectXAddresses        map[string]string    `yaml:"connectx_addresses,omitempty" helptext:"Compute tray label to static IPv4 CIDR on the isolated Incus scale-out Ethernet network."`
	HostSSHPublicKey         string               `yaml:"host_ssh_public_key,omitempty" helptext:"Workshop host login public key. Enables per-chassis Incus BMCs and a Linux host alongside each router worker."`
	InitializeSiteCredential *bool                `yaml:"initialize_site_credential" default:"false" helptext:"Initialize missing Site Explorer BMC and UEFI rotation credentials on a fresh Devlab site"`
	ChartRegistry            types.ChartRegistry  `yaml:"chart_registry,omitempty" helptext:"Optional HTTPS chart metadata reader for a private HTTP registry"`
	TenantEndpoint           types.TenantEndpoint `yaml:"tenant_endpoint,omitempty" helptext:"Optional guestless Kamaji API NodePort binding"`
	Router                   types.Router         `yaml:"router" helptext:"Optional independent Incus top-of-rack router"`
	Inventory                inventory.Config     `yaml:"inventory" helptext:"Optional expected inventory import after site preparation; enable with inventory_file"`
	Site                     SiteConfig           `yaml:"site" helptext:"NICo site preparation settings"`
	Fleet                    FleetConfig          `yaml:"fleet" helptext:"Simulator fleet connection and readiness settings"`
	Skip                     *bool                `yaml:"skip" default:"false" helptext:"Skip Devlab deployment"`
}
type Result struct {
	RuntimeImage   string                     `yaml:"runtime_image,omitempty" json:"runtime_image,omitempty"`
	RackImages     map[string]types.RackImage `yaml:"rack_images,omitempty" json:"rack_images,omitempty"`
	ChartNamespace string                     `json:"chart_namespace,omitempty" yaml:"chart_namespace,omitempty"`
	Router         types.Router               `yaml:"router" json:"router"`
	RouterReady    bool                       `yaml:"router_ready" json:"router_ready"`
	Inventory      *inventory.Result          `json:"inventory,omitempty" yaml:"inventory,omitempty"`
	Site           *f.SiteResult              `json:"site,omitempty" yaml:"site,omitempty"`
	Fleet          *f.Result                  `json:"fleet,omitempty" yaml:"fleet,omitempty"`
	Target         types.Target               `json:"target" yaml:"target"`
}
