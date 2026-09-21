// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	Skip               *bool  `yaml:"skip" default:"false" helptext:"If true, skip StratumSIM cleanup"`
	Confirm            *bool  `yaml:"confirm" default:"false" helptext:"Required confirmation before removing the DANTE-owned StratumSIM namespace"`
	Namespace          string `yaml:"namespace" default:"stratumsim" helptext:"Dedicated DANTE-owned StratumSIM namespace to remove"`
	Service            string `yaml:"service" default:"stratumsim" helptext:"StratumSIM Service used by the owned target-host port-forward"`
	ServicePort        int    `yaml:"service_port" default:"8088" helptext:"StratumSIM control API Service port"`
	RemoteForwardPort  int    `yaml:"remote_forward_port" default:"18089" helptext:"Spark-loopback StratumSIM port-forward to stop"`
	WaitTimeoutSeconds int    `yaml:"wait_timeout_seconds" default:"300" helptext:"Maximum wait for namespace deletion"`
}

type Result struct {
	Namespace string `yaml:"namespace"`
	Removed   bool   `yaml:"removed"`
}
