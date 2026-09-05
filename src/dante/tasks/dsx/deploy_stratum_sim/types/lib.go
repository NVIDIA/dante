// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	Skip               *bool  `yaml:"skip" default:"false" helptext:"If true, skip StratumSIM deployment"`
	Image              string `yaml:"image" helptext:"Existing StratumSIM image in the target Spark registry, including immutable tag or digest"`
	Namespace          string `yaml:"namespace" default:"stratumsim" helptext:"Dedicated Kubernetes namespace owned by DANTE StratumSIM"`
	Name               string `yaml:"name" default:"stratumsim" helptext:"Kubernetes Deployment and Service name"`
	APIHost            string `yaml:"api_host" default:"0.0.0.0" helptext:"Address StratumSIM binds inside its pod"`
	APIPort            int    `yaml:"api_port" default:"8088" helptext:"StratumSIM control API service port"`
	WebTransportPort   int    `yaml:"webtransport_port" default:"8089" helptext:"StratumSIM WebTransport UDP service port"`
	DatabaseMode       string `yaml:"database_mode" default:"memory" helptext:"Single-instance StratumSIM database mode"`
	RunAsUser          int64  `yaml:"run_as_user" default:"10001" helptext:"Non-root UID used by the StratumSIM container"`
	RegistryInsecure   *bool  `yaml:"registry_insecure" default:"true" helptext:"Use HTTP for the target Spark registry manifest preflight"`
	RemoteForwardPort  int    `yaml:"remote_forward_port" default:"18089" helptext:"Spark-loopback port forwarded to the StratumSIM ClusterIP Service"`
	WaitTimeoutSeconds int    `yaml:"wait_timeout_seconds" default:"300" helptext:"Maximum wait for the StratumSIM Deployment rollout"`
}

type Result struct {
	Namespace         string `yaml:"namespace"`
	Name              string `yaml:"name"`
	Service           string `yaml:"service"`
	Image             string `yaml:"image"`
	InClusterEndpoint string `yaml:"in_cluster_endpoint"`
	PrivateEndpoint   string `yaml:"private_endpoint"`
	URL               string `yaml:"url"`
}
