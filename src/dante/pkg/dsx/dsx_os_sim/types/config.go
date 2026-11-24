// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types defines the dsx-site host settings shared by the dsx-site tasks.
package types

import (
	"fmt"
	"regexp"
	"strings"
)

// Site selects the host directories, artifact repository, mirrors and inputs for one dsx-site simulator.
// The target host itself comes from the workflow's ssh settings.
type Site struct {
	WorkDir                   string        `yaml:"work_dir" default:"/var/lib/dsx-site" helptext:"Directory on the host for the simulator's state, catalog cache and outputs"`
	Operator                  string        `yaml:"operator" default:"ubuntu" helptext:"Existing non-root host user that owns the VM daemon and the guests. Must be ubuntu when host_container.enabled is true"`
	HostKind                  string        `yaml:"host_kind" default:"host" helptext:"host for an ordinary machine; container for a privileged systemd container whose large data must live under work_dir"`
	Registry                  string        `yaml:"registry" helptext:"OCI repository prefix for dsx-site artifacts, for example registry.example.com/team/dsx-site; empty builds every artifact on the host"`
	RegistryUser              string        `yaml:"registry_user" envalias:"DSX_SITE_REGISTRY_USER" helptext:"Registry user name"`
	RegistryToken             string        `yaml:"registry_token" envalias:"DSX_SITE_REGISTRY_TOKEN" secret:"true" helptext:"Registry token or password"`
	RegistryTLSVerify         *bool         `yaml:"registry_tls_verify" default:"true" helptext:"Verify the registry's TLS certificate; false for a plain-HTTP local registry"`
	ArtifactPublish           *bool         `yaml:"artifact_publish" default:"false" helptext:"Push artifacts this run builds to the registry"`
	GitToken                  string        `yaml:"git_token" envalias:"DSX_SITE_GIT_TOKEN" secret:"true" helptext:"HTTPS token for private source repositories that a build needs"`
	StratumRepository         string        `yaml:"stratum_repository" helptext:"InfraSim (formerly StratumSim) source repository (HTTPS) for the rack and DS9 image build; required when the registry does not have the InfraSim image; the commit comes from the dsx-site InfraSim lock"`
	StratumGitToken           string        `yaml:"stratum_git_token" envalias:"DSX_SITE_STRATUM_GIT_TOKEN" secret:"true" helptext:"HTTPS token that can read the InfraSim repository and its private Cargo dependencies; needed only when the registry does not have the InfraSim image"`
	UbuntuSnapshotURL         string        `yaml:"ubuntu_snapshot_url" default:"https://snapshot.ubuntu.com/ubuntu" helptext:"Ubuntu snapshot service base URL (apt mirror for the host)"`
	UbuntuArchiveURL          string        `yaml:"ubuntu_archive_url" default:"http://archive.ubuntu.com/ubuntu" helptext:"Ubuntu archive base URL (apt mirror for amd64 guest images)"`
	UbuntuPortsURL            string        `yaml:"ubuntu_ports_url" default:"http://ports.ubuntu.com/ubuntu-ports" helptext:"Ubuntu ports archive base URL (apt mirror for arm64 guest images, and single packages)"`
	DebianURL                 string        `yaml:"debian_url" default:"http://deb.debian.org/debian" helptext:"Debian archive base URL (the DPU router image, the BMC container build and the arm64 iPXE package)"`
	InfraControllerArchiveURL string        `yaml:"infra_controller_archive_url" default:"https://github.com/dsx-ai-factory/infra-controller/archive" helptext:"Base URL of infra-controller source archives (<url>/<commit>.tar.gz) for the BMC container build"`
	GoProxy                   string        `yaml:"goproxy" default:"https://proxy.golang.org" helptext:"Go module proxy for the Go toolchain and Go builds"`
	CloudImageURL             string        `yaml:"cloud_image_url" default:"https://cloud-images.ubuntu.com/releases/jammy/release-20261020/ubuntu-22.04-server-cloudimg-arm64.img" helptext:"Ubuntu 22.04 arm64 cloud image (qcow2) that the guest images are built from"`
	CloudImageSHA256          string        `yaml:"cloud_image_sha256" default:"e720ae083f93baae47ac9b76a096243fe1027f60998cf1127a47a74c880f64ed" helptext:"SHA-256 of cloud_image_url"`
	VmctlRepository           string        `yaml:"vmctl_repository" default:"https://github.com/NVIDIA/vmctl.git" helptext:"vmctl source repository"`
	LibraryRepository         string        `yaml:"vmctl_library_repository" default:"https://github.com/NVIDIA/vmctl-library.git" helptext:"vmctl-library source repository"`
	RedfishPassword           string        `yaml:"redfish_password" envalias:"DSX_SITE_REDFISH_PASSWORD" secret:"true" helptext:"64 hexadecimal characters for the site BMCs; empty generates one per simulator"`
	TPMCAKeyFile              string        `yaml:"tpm_ca_key_file" path:"true" helptext:"TPM manufacturer CA signing key (PEM); used only with tpm_ca_cert_file, otherwise the simulator makes its own CA"`
	TPMCACertFile             string        `yaml:"tpm_ca_cert_file" path:"true" helptext:"TPM manufacturer CA certificate (PEM) that matches tpm_ca_key_file; it signs the hosts' EK and platform certificates"`
	HostContainer             HostContainer `yaml:"host_container" helptext:"Run the dsx-site userland (Ubuntu 22.04) in a privileged systemd container on the host"`
	CSCHostImage              string        `yaml:"csc_host_image" default:"generic" helptext:"Image csc-host boots: generic, the site's node image; nvke, the NVKE node image built from the NVKE source (see nvke), for a CSC that the NVKE bootstrap brings up. nvke also stages nvkectl and the NVKE bootstrap images"`
	NVKE                      NVKE          `yaml:"nvke" helptext:"NVKE source for csc_host_image nvke: the node image, nvkectl and the bootstrap images, each from the catalog or built from source"`
}

// NVKE selects the NVKE source the nvke catalog entries build from. Each ref is a tag, a branch or a full commit; an
// empty ref builds the commit in the dsx-site NVKE lock (site/nvke/nvke-arm64.lock.json).
type NVKE struct {
	Repository         string `yaml:"repository" default:"https://github.com/dsx-ai-factory/nvke.git" helptext:"NVKE source repository (HTTPS)"`
	NodeRef            string `yaml:"node_ref" helptext:"Source of the NVKE node image (os-image/); empty: the lock's commit (v0.22.0)"`
	NvkectlRef         string `yaml:"nvkectl_ref" helptext:"Source of nvkectl (cli/); empty: the lock's commit (cli/v0.3.0-rc.2)"`
	ControllerRef      string `yaml:"controller_ref" helptext:"Source of the NVKE controller image (controller/); empty: the lock's commit (v0.2.0-23-g229df843)"`
	CAPIProvisionedRef string `yaml:"capi_provisioned_ref" helptext:"Source of the provisioned-provider image (cluster-api-provider-provisioned/); empty: the lock's commit (cluster-api-provider-provisioned/v0.3.0)"`
}

// Refs returns the component refs by the environment variable dsx-site.sh reads them from.
func (n NVKE) Refs() map[string]string {
	return map[string]string{
		"DSX_SITE_NVKE_NODE_REF":             n.NodeRef,
		"DSX_SITE_NVKE_NVKECTL_REF":          n.NvkectlRef,
		"DSX_SITE_NVKE_CONTROLLER_REF":       n.ControllerRef,
		"DSX_SITE_NVKE_CAPI_PROVISIONED_REF": n.CAPIProvisionedRef,
	}
}

// HostContainer runs dsx-site's Ubuntu 22.04 userland in a privileged systemd container on the SSH target host.
// Use it when the host runs another Ubuntu release, for example 24.04 with a kernel that has arm64 nested KVM.
// work_dir is bind-mounted into the container at the same path, so staged assets and state live on the host disk.
type HostContainer struct {
	Enabled   *bool  `yaml:"enabled" default:"false" helptext:"Run every dsx-site stage inside the host container"`
	Name      string `yaml:"name" default:"dsx-site-host" helptext:"Container name on the host"`
	Image     string `yaml:"image" default:"localhost/dsx-site-host:22.04" helptext:"Image tag the host builds from the embedded Containerfile"`
	BaseImage string `yaml:"base_image" default:"docker.io/library/ubuntu:22.04@sha256:076e7bf82319619f28dd0aa9c02ab34b055ad37100395b4f49a2ffba04fb5e11" helptext:"Ubuntu 22.04 base image for the build, pinned by digest (the multi-architecture index of docker.io/library/ubuntu:22.04 on 2026-11-04)"`
}

// ContainerEnabled reports whether stages run inside the host container.
func (s Site) ContainerEnabled() bool {
	return s.HostContainer.Enabled != nil && *s.HostContainer.Enabled
}

var operatorName = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)

// nvkeRef is a git tag, branch or full commit, as build-nvke.sh accepts it.
var nvkeRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// CSCHostImageOrDefault returns csc_host_image, generic when unset.
func (s Site) CSCHostImageOrDefault() string {
	if s.CSCHostImage == "" {
		return "generic"
	}
	return s.CSCHostImage
}

// Validate rejects settings the simulator cannot honor. The host container image creates one user, ubuntu, so the
// operator cannot be another user there.
func (s Site) Validate() error {
	operator := s.Operator
	if operator == "" {
		operator = "ubuntu"
	}
	if operator == "root" || !operatorName.MatchString(operator) {
		return fmt.Errorf("operator %q is not a non-root user name", s.Operator)
	}
	if s.ContainerEnabled() && operator != "ubuntu" {
		return fmt.Errorf("operator %q is not supported with host_container.enabled: the host container provides only the user ubuntu", s.Operator)
	}
	switch s.CSCHostImageOrDefault() {
	case "generic", "nvke":
	default:
		return fmt.Errorf("csc_host_image %q is not generic or nvke", s.CSCHostImage)
	}
	if r := s.NVKE.Repository; r != "" && !strings.HasPrefix(r, "https://") {
		return fmt.Errorf("nvke.repository %q is not an HTTPS URL", r)
	}
	for name, ref := range s.NVKE.Refs() {
		if ref != "" && !nvkeRef.MatchString(ref) {
			return fmt.Errorf("NVKE ref %q (%s) is not a tag, branch or commit", ref, name)
		}
	}
	return nil
}
