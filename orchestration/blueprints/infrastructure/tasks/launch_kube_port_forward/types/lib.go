// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launch_kube_port_forward

import (
	"time"
)

// PortForward defines a single port forward configuration
type PortForward struct {
	Target      string `yaml:"target" helptext:"Kubernetes resource name (e.g., 'pod/my-pod' or 'service/my-service')"`
	Namespace   string `yaml:"namespace" default:"default" helptext:"Kubernetes namespace where the service is located"`
	LocalPort   uint16 `yaml:"local_port" helptext:"Local port to forward from"`
	ServicePort uint16 `yaml:"service_port" helptext:"Service port to forward to"`
}

// Config contains configuration for the launch-kube-port-forward task
type Config struct {
	Skip         bool                   `yaml:"skip" default:"false" helptext:"If true, skip launching port forwards"`
	PortForwards map[string]PortForward `yaml:"port_forwards" helptext:"Map of port forward names to configurations"`
	WaitDuration time.Duration          `yaml:"wait_duration" default:"5s" helptext:"How long to wait after issues port-forward command. Useful before DANTE supports healthchecks on launched ports"`
}

// Result contains the results of the launch-kube-port-forward task
type Result struct {
	ActiveForwards map[string]uint16 `yaml:"active_forwards" helptext:"Map of port forward names to local ports"`
}
