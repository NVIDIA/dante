// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
)

const Root = "/var/lib/dsx-mirage-management/"

type Build struct {
	Ubuntu           string `yaml:"ubuntu_image" json:"UBUNTU_IMAGE" helptext:"Digest-pinned Ubuntu 24.04 ARM64 base"`
	Snapshot         string `yaml:"apt_snapshot" json:"APT_SNAPSHOT" helptext:"Ubuntu package snapshot timestamp"`
	Base             string `yaml:"base_snap" json:"BASE_SNAP" helptext:"Base snap required by the selected MicroK8s revision"`
	BaseRevision     string `yaml:"base_revision" json:"BASE_REVISION" helptext:"Exact ARM64 base snap revision"`
	Microk8sRevision string `yaml:"microk8s_revision" json:"MICROK8S_REVISION" helptext:"Exact ARM64 MicroK8s revision"`
}

type Config struct {
	EthernetSubnet  string `yaml:"ethernet_subnet,omitempty" json:"ethernet_subnet,omitempty" helptext:"Aligned IPv4 /28 reserved for the management Ethernet link."`
	BlueFieldImage  string `yaml:"bluefield_image,omitempty" json:"bluefield_image,omitempty" helptext:"Legacy workspace field. Management Ethernet requires no companion image."`
	BlueFieldSubnet string `yaml:"bluefield_subnet,omitempty" json:"bluefield_subnet,omitempty" helptext:"Legacy alias of ethernet_subnet."`
	Build           Build  `yaml:"image_build,omitempty" json:"build,omitzero" helptext:"Build or reuse this pinned recipe instead of supplying an Incus fingerprint"`
	RegistryHosts   string `yaml:"registry_hosts_directory,omitempty" json:"registry_hosts,omitempty" helptext:"Optional root-owned Spark directory containing private containerd registry hosts.toml and CA files"`
	DeploymentID    string `yaml:"deployment_id" json:"id" helptext:"Stable UUID of the management deployment shared by deploy, resume and destroy"`
	Image           string `yaml:"image_fingerprint" json:"image" helptext:"Exact fingerprint of an ARM64 management system image in the default Incus project"`
	Pool            string `yaml:"storage_pool" json:"pool" default:"default" helptext:"Existing Incus storage pool for the management root and state volume"`
}

type Selection struct {
	Phase        string `yaml:"phase" json:"phase"`
	Mode         string `yaml:"mode" json:"mode"`
	Host         string `yaml:"host" json:"host"`
	HostID       string `yaml:"host_id" json:"host_id"`
	DeploymentID string `yaml:"deployment_id" json:"id"`
	Project      string `yaml:"project" json:"project"`
	Instance     string `yaml:"instance" json:"instance"`
	InstanceID   string `yaml:"instance_id" json:"instance_id"`
	Image        string `yaml:"image" json:"image"`
	Volume       string `yaml:"volume" json:"volume"`
	Pool         string `yaml:"storage_pool" json:"pool"`
	RemoteConfig string `yaml:"remote_kubeconfig" json:"remote_config"`
	ClusterID    string `yaml:"cluster_uid" json:"cluster_uid"`
	Endpoint     string `yaml:"endpoint" json:"endpoint"`
}

var UUIDPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
var ubuntuDigest = regexp.MustCompile(`^[a-zA-Z0-9./:_-]+@sha256:[a-f0-9]{64}$`)
var snapshotTime = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z$`)
var snapBase = regexp.MustCompile(`^core[0-9]+$`)
var digits = regexp.MustCompile("^[0-9]+$")
var digest = regexp.MustCompile("^[a-f0-9]{64}$")
var poolName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$")

func (c Config) Path() string { return Root + c.DeploymentID + "/kubeconfig" }

func (c Config) HasBuild() bool { return c.Build != (Build{}) }

// Configured ignores default-initialized empty fields in legacy workspaces.
func (c Config) Configured() bool {
	return c.EthernetSubnet != "" || c.BlueFieldImage != "" || c.BlueFieldSubnet != "" || c.DeploymentID != "" || c.Image != "" || c.HasBuild() || c.RegistryHosts != "" || (c.Pool != "" && c.Pool != "default")
}

func (c Config) Validate(path string) error {
	if !UUIDPattern.MatchString(c.DeploymentID) || (!digest.MatchString(c.Image) && !c.HasBuild()) || (c.Image != "" && c.HasBuild()) || !poolName.MatchString(c.Pool) {
		return fmt.Errorf("management placement requires deployment_id (UUID), one pinned image or image_build, and storage_pool")
	}
	if c.BlueFieldImage != "" && !digest.MatchString(c.BlueFieldImage) {
		return fmt.Errorf("bluefield_image must be an Incus fingerprint")
	}
	if c.BlueFieldSubnet != "" && c.EthernetSubnet != "" && c.BlueFieldSubnet != c.EthernetSubnet {
		return fmt.Errorf("conflicting management Ethernet subnets")
	}
	for _, subnet := range []string{c.EthernetSubnet, c.BlueFieldSubnet} {
		if subnet == "" {
			continue
		}
		p, err := netip.ParsePrefix(subnet)
		if err != nil || !p.Addr().Is4() || p.Bits() != 28 || p != p.Masked() {
			return fmt.Errorf("management Ethernet requires an aligned IPv4 /28")
		}
	}
	if c.HasBuild() {
		b := c.Build
		if !ubuntuDigest.MatchString(b.Ubuntu) || !snapshotTime.MatchString(b.Snapshot) || !snapBase.MatchString(b.Base) || !digits.MatchString(b.BaseRevision) || !digits.MatchString(b.Microk8sRevision) {
			return fmt.Errorf("invalid management image build pins")
		}
	}
	if c.RegistryHosts != "" && (!filepath.IsAbs(c.RegistryHosts) || filepath.Clean(c.RegistryHosts) != c.RegistryHosts || c.RegistryHosts == "/") {
		return fmt.Errorf("invalid registry_hosts_directory")
	}
	if path != c.Path() {
		return fmt.Errorf("management placement requires remote k8s.kubeconfig_path %s", c.Path())
	}
	return nil
}

// SkipApplications identifies phases before API publication or after application teardown.
func (s Selection) SkipApplications() bool {
	return s.Phase == "removed" || s.Phase == "retained" || s.Phase == "removing" || (s.Phase == "creating" && s.ClusterID == "")
}
