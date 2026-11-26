// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import (
	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
)

type Config struct {
	ImageRegistry      cachetypes.Config         `yaml:"image_registry" helptext:"Shared image repository, tag, and per-image overrides; inherits global.image_registry"`
	DatasetFile        string                    `yaml:"dataset_file,omitempty" path:"true" helptext:"Optional equipment YAML inside the workspace; suppresses the H100 fixture and loads the dataset without starting it"`
	Skip               *bool                     `yaml:"skip" default:"false" helptext:"If true, skip StratumSIM deployment"`
	BuildImage         *bool                     `yaml:"build_image" default:"false" helptext:"Build StratumSIM locally on the runner (native architecture, inside Stratum's own published toolchain container) and push it, instead of using an existing image"`
	Build              buildtypes.StratumOptions `yaml:"build" helptext:"Configuration for the local StratumSIM build; used only when build_image is true"`
	Image              string                    `yaml:"image" helptext:"Existing StratumSIM image in the target Spark registry, including immutable tag or digest; ignored when build_image is true"`
	ImagePullSecrets   []string                  `yaml:"image_pull_secrets" helptext:"Existing image-pull Secret names; empty automatically prepares dante-dsx-registry for an NVCR image when ngc.api_key is set"`
	Namespace          string                    `yaml:"namespace" default:"stratumsim" helptext:"Dedicated Kubernetes namespace owned by DANTE StratumSIM"`
	Name               string                    `yaml:"name" default:"stratumsim" helptext:"Kubernetes Deployment and Service name"`
	APIHost            string                    `yaml:"api_host" default:"0.0.0.0" helptext:"Address StratumSIM binds inside its pod"`
	APIPort            int                       `yaml:"api_port" default:"8088" helptext:"StratumSIM control API service port"`
	WebTransportPort   int                       `yaml:"webtransport_port" default:"8089" helptext:"StratumSIM WebTransport UDP service port"`
	RedfishEnabled     *bool                     `yaml:"redfish_enabled" default:"true" helptext:"Load and start the DANTE-owned DGX H100 Redfish fixture for NICo"`
	RedfishPort        int                       `yaml:"redfish_port" default:"10000" helptext:"In-cluster HTTPS port for the NICo-facing StratumSIM Redfish listener"`
	RedfishProxyImage  string                    `yaml:"redfish_proxy_image" helptext:"Optional versioned image override containing nginx, openssl, and python3; defaults to the NICo runtime image from build results or verified cached registry and host results"`
	RedfishLabel       string                    `yaml:"redfish_label" default:"nico-dgx-h100" helptext:"Stable simulator label used for NICo identity observation"`
	RedfishType        string                    `yaml:"redfish_type" default:"dgx-h100" helptext:"StratumSIM equipment type used for the NICo Redfish fixture"`
	DatabaseMode       string                    `yaml:"database_mode" default:"memory" helptext:"Single-instance StratumSIM database mode"`
	RunAsUser          int64                     `yaml:"run_as_user" default:"10001" helptext:"Non-root UID used by the StratumSIM container"`
	RegistryInsecure   *bool                     `yaml:"registry_insecure" default:"true" helptext:"Use HTTP for the target Spark registry manifest preflight"`
	RemoteForwardPort  int                       `yaml:"remote_forward_port" default:"18089" helptext:"Spark-loopback port forwarded to the StratumSIM ClusterIP Service"`
	WaitTimeoutSeconds int                       `yaml:"wait_timeout_seconds" default:"300" helptext:"Maximum wait for the StratumSIM Deployment rollout"`
}

type Result struct {
	Namespace         string `yaml:"namespace"`
	Name              string `yaml:"name"`
	Service           string `yaml:"service"`
	Image             string `yaml:"image"`
	InClusterEndpoint string `yaml:"in_cluster_endpoint"`
	RedfishEndpoint   string `yaml:"redfish_endpoint"`
	RedfishProxyImage string `yaml:"redfish_proxy_image"`
	RedfishLabel      string `yaml:"redfish_label"`
	PrivateEndpoint   string `yaml:"private_endpoint"`
	RemoteForwardPort int    `yaml:"remote_forward_port"`
	URL               string `yaml:"url"`

	Dataset *dataset.Result `yaml:"dataset,omitempty"`
}
