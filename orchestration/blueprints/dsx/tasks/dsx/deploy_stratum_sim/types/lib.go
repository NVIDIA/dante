// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_stratum_sim

import (
	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	stratumsim "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/types"
)

type Config struct {
	BuilderDesign             string                    `yaml:"builder_design" helptext:"Seed this named StratumSIM Builder design on first use and export its verified first revision to the workspace"`
	DatabaseStorageClass      string                    `yaml:"database_storage_class" helptext:"Delete-reclaim storage class for the simulator SQLite volume. Empty selects memory storage."`
	RestoreImage              string                    `yaml:"restore_image" helptext:"Devlab image containing the simulator startup helper. Required with database_storage_class."`
	RedfishCompatibilityProxy *bool                     `yaml:"redfish_compatibility_proxy" default:"false" helptext:"Project unsupported switch/shelf serial overrides out of the upstream runtime payload; requires the Go Scout fleet Redfish proxy to present authored identities to NICo"`
	RuntimeBinary             string                    `yaml:"runtime_binary" default:"/stratumsim" helptext:"Upstream executable: /stratumsim for legacy sources or /infrasim for renamed sources; controls matching environment names"`
	BootReceiptAuthSecret     string                    `yaml:"boot_receipt_auth_secret" helptext:"Existing Secret in the simulator namespace with key token for authenticated host boot receipt reads; mounted as a file"`
	ImageRegistry             cachetypes.Config         `yaml:"image_registry" helptext:"Shared image repository, tag, and per-image overrides; inherits global.image_registry"`
	InitialUEFIPasswordSecret string                    `yaml:"initial_uefi_password_secret" helptext:"Existing Secret in the simulator namespace with key password for the BlueField initial UEFI password; omitted leaves the image default"`
	RedfishSerialFormat       string                    `yaml:"redfish_serial_format" default:"legacy" helptext:"legacy or compact32; compact32 requires a Stratum image supporting the serial format setting"`
	Skip                      *bool                     `yaml:"skip" default:"false" helptext:"Skip the simulator deployment"`
	Namespace                 string                    `yaml:"namespace" default:"stratumsim" helptext:"Namespace for this isolated simulator instance"`
	Name                      string                    `yaml:"name" default:"stratumsim" helptext:"Instance name, a DNS label of at most 40 characters"`
	EndpointMode              string                    `yaml:"endpoint_mode" default:"services" helptext:"services publishes stable per-device ClusterIPs; pod-ports publishes current Pod IP and native ports for large inventory labs, requiring refresh after Pod replacement; metadata records observed device protocols and leaves the simulator running after handoff"`
	Image                     string                    `yaml:"image" helptext:"Caller-supplied StratumSIM runtime image with an explicit version or sha256 digest; ignored when build.enabled is true"`
	BuildImage                *bool                     `yaml:"build_image" default:"false" helptext:"Build StratumSIM locally from source on the runner and publish it through the deployment target instead of using a caller-supplied image"`
	Build                     buildtypes.StratumOptions `yaml:"build" helptext:"Required when build_image is true: Stratum source repository, pinned revision, and destination registry"`
	DatasetFile               string                    `yaml:"dataset_file" path:"true" helptext:"Local YAML or JSON equipment dataset; relative paths resolve against the workspace"`
	Racks                     []string                  `yaml:"racks" helptext:"Rack labels to start; defaults to the first rack; use ['*'] to start all racks"`
	ImagePullSecrets          []string                  `yaml:"image_pull_secrets" helptext:"Existing image-pull Secret names; empty automatically prepares dante-dsx-registry for an NVCR image when ngc.api_key is set"`
	CPURequest                string                    `yaml:"cpu_request" default:"250m" helptext:"Simulator container CPU request"`
	CPULimit                  string                    `yaml:"cpu_limit" default:"4" helptext:"Simulator container CPU limit"`
	MemoryRequest             string                    `yaml:"memory_request" default:"512Mi" helptext:"Simulator container memory request"`
	MemoryLimit               string                    `yaml:"memory_limit" default:"8Gi" helptext:"Simulator container memory limit"`
	TimeoutSeconds            int                       `yaml:"timeout_seconds" default:"600" helptext:"Overall deployment, API, and endpoint-readiness timeout"`
}

type Result = stratumsim.Result
