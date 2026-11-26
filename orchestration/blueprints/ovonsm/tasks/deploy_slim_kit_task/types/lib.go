// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_slim_kit_task

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var (
	domainNamePattern = regexp.MustCompile(`^(\*\.)?([A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,}$`)
	ipv4Pattern       = regexp.MustCompile(`^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$`)
)

type InstancePorts struct {
	Name          string `yaml:"name"`
	MediaPort     int    `yaml:"media_port"`
	SignalingPort int    `yaml:"signaling_port"`
}

type Result struct {
	Namespace    string          `yaml:"namespace"`
	ManifestPath string          `yaml:"manifest_path"`
	NodeIP       string          `yaml:"node_ip"`
	NodePorts    []InstancePorts `yaml:"node_ports"`
}

// Config is intentionally simple: render a YAML template and apply it.
type Config struct {
	Skip bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Namespace       string   `yaml:"namespace" default:"omni-streaming" helptext:"Target namespace for generated resources"`
	Image           string   `yaml:"image" default:"" helptext:"Container image for the kit-app container"`
	HelmReleaseName string   `yaml:"helm_release_name" default:"slim-kit" helptext:"Helm release name used to install the slim-kit chart"`
	EnableEnvoyTLS  bool     `yaml:"enable_envoy_tls" default:"false" helptext:"If true, generate a self-signed TLS cert for the Envoy signaling listener and mount it from a Secret"`
	DomainNames     []string `yaml:"domain_names" default:"[]" helptext:"DNS names to include in the self-signed Envoy TLS certificate"`
	IPAddresses     []string `yaml:"ip_addresses" default:"[]" helptext:"IP addresses to include in the self-signed Envoy TLS certificate"`

	Replicas               int               `yaml:"replicas" default:"1" helptext:"Number of Kit workload copies to generate"`
	StartIndex             int               `yaml:"start_index" default:"0" helptext:"Starting index for generated names (kit-<index>)"`
	EnableClusterIPService bool              `yaml:"enable_clusterip_service" default:"true" helptext:"If true, render the ClusterIP service"`
	EnableNodePortService  bool              `yaml:"enable_nodeport_service" default:"true" helptext:"If true, render the NodePort service"`
	KitMemory              string            `yaml:"kit_memory" default:"24Gi" helptext:"Memory request/limit for the kit-app container"`
	GPUResourceName        string            `yaml:"gpu_resource_name" default:"nvidia.com/gpu" helptext:"Kubernetes GPU resource to request, e.g. nvidia.com/gpu or nvidia.com/mig-1g.24gb"`
	GPUResourceQuantity    string            `yaml:"gpu_resource_quantity" default:"1" helptext:"Quantity for gpu_resource_name"`
	NodeSelector           map[string]string `yaml:"node_selector" default:"" helptext:"Optional nodeSelector for kit-app scheduling"`

	WorkDir string `yaml:"work_dir" default:"slim-kit-helm-chart" path:"true" helptext:"Directory for generated Helm artifacts"`

	ExtraEnv map[string]string `yaml:"extra_env" default:"" helptext:"Additional environment variables to set on the kit-app container"`
}

func (c Config) Validate() error {
	if c.Image == "" {
		return errors.New("image field is required but was empty")
	}
	if c.Replicas < 1 {
		return errors.New("replicas must be greater than or equal to 1")
	}
	if c.StartIndex < 0 {
		return errors.New("start_index must be greater than or equal to 0")
	}
	if strings.TrimSpace(c.KitMemory) == "" {
		return errors.New("kit_memory must not be empty")
	}
	if strings.TrimSpace(c.GPUResourceName) == "" {
		return errors.New("gpu_resource_name must not be empty")
	}
	if strings.TrimSpace(c.GPUResourceQuantity) == "" {
		return errors.New("gpu_resource_quantity must not be empty")
	}
	if strings.TrimSpace(c.WorkDir) == "" {
		return errors.New("work_dir must not be empty")
	}
	if c.EnableEnvoyTLS {
		hasDomain := false
		for _, domainName := range c.DomainNames {
			domainName = strings.TrimSpace(domainName)
			if domainName == "" {
				continue
			}
			if !domainNamePattern.MatchString(domainName) {
				return errors.New("invalid domain_names entry " + strconv.Quote(domainName) + " when enable_envoy_tls is true")
			}
			hasDomain = true
		}
		hasIP := false
		if len(c.IPAddresses) == 0 {
			if !hasDomain {
				return errors.New("at least one domain_names or ip_addresses entry is required when enable_envoy_tls is true")
			}
		} else {
			for _, ipAddress := range c.IPAddresses {
				ipAddress = strings.TrimSpace(ipAddress)
				if ipAddress == "" {
					continue
				}
				if !ipv4Pattern.MatchString(ipAddress) {
					return errors.New("invalid ip_addresses entry " + strconv.Quote(ipAddress) + " when enable_envoy_tls is true")
				}
				hasIP = true
			}
		}
		if !hasDomain && !hasIP {
			return errors.New("at least one domain_names or ip_addresses entry is required when enable_envoy_tls is true")
		}
	}
	return nil
}
