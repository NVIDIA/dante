// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types defines the dsx-site host settings shared by the dsx-site tasks.
package types

import (
	"fmt"
	"net/url"
	"regexp"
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
	StratumRepository         string        `yaml:"stratum_repository" helptext:"InfraSim (formerly StratumSim) source repository (HTTPS) for the rack and DS9 image build; required when the registry does not have the InfraSim image; the commit is infrasim_commit, or the one in the dsx-site InfraSim lock"`
	StratumGitToken           string        `yaml:"stratum_git_token" envalias:"DSX_SITE_STRATUM_GIT_TOKEN" secret:"true" helptext:"HTTPS token that can read the InfraSim repository and its private Cargo dependencies; needed only when the registry does not have the InfraSim image"`
	UbuntuSnapshotURL         string        `yaml:"ubuntu_snapshot_url" default:"https://snapshot.ubuntu.com/ubuntu" helptext:"Ubuntu snapshot service base URL (apt mirror for the host)"`
	UbuntuArchiveURL          string        `yaml:"ubuntu_archive_url" default:"http://archive.ubuntu.com/ubuntu" helptext:"Ubuntu archive base URL (apt mirror for amd64 guest images)"`
	UbuntuPortsURL            string        `yaml:"ubuntu_ports_url" default:"http://ports.ubuntu.com/ubuntu-ports" helptext:"Ubuntu ports archive base URL (apt mirror for arm64 guest images, and single packages)"`
	DebianURL                 string        `yaml:"debian_url" default:"http://deb.debian.org/debian" helptext:"Debian archive base URL (the BMC container build and the arm64 iPXE package)"`
	DebianSnapshotURL         string        `yaml:"debian_snapshot_url" default:"https://snapshot.debian.org/archive/debian" helptext:"Debian snapshot service base URL (apt mirror for the DPU router image)"`
	InfraControllerArchiveURL string        `yaml:"infra_controller_archive_url" default:"https://github.com/dsx-ai-factory/infra-controller/archive" helptext:"Base URL of infra-controller source archives (<url>/<commit>.tar.gz) for the BMC container build"`
	GoProxy                   string        `yaml:"goproxy" default:"https://proxy.golang.org" helptext:"Go module proxy for the Go toolchain and Go builds"`
	CloudImageURL             string        `yaml:"cloud_image_url" default:"https://cloud-images.ubuntu.com/releases/jammy/release-20261020/ubuntu-22.04-server-cloudimg-arm64.img" helptext:"Ubuntu 22.04 arm64 cloud image (qcow2) that the guest images are built from"`
	CloudImageSHA256          string        `yaml:"cloud_image_sha256" default:"e720ae083f93baae47ac9b76a096243fe1027f60998cf1127a47a74c880f64ed" helptext:"SHA-256 of cloud_image_url"`
	VmctlRepository           string        `yaml:"vmctl_repository" default:"https://github.com/NVIDIA/vmctl.git" helptext:"vmctl source repository"`
	LibraryRepository         string        `yaml:"vmctl_library_repository" default:"https://github.com/NVIDIA/vmctl-library.git" helptext:"vmctl-library source repository"`
	VmctlRevision             string        `yaml:"vmctl_revision" helptext:"Full 40-character lowercase commit SHA of vmctl_repository for the VM source; empty uses the dsx-site pin"`
	VmctlLibraryRevision      string        `yaml:"vmctl_library_revision" helptext:"Full 40-character lowercase commit SHA of vmctl_library_repository for the device models; empty uses the dsx-site pin"`
	InfraSimCommit            string        `yaml:"infrasim_commit" helptext:"Full 40-character lowercase commit SHA of stratum_repository for the InfraSim image; empty uses the commit in the dsx-site InfraSim lock"`
	RedfishPassword           string        `yaml:"redfish_password" envalias:"DSX_SITE_REDFISH_PASSWORD" secret:"true" helptext:"64 hexadecimal characters for the site BMCs; empty generates one per simulator"`
	TPMCAKeyFile              string        `yaml:"tpm_ca_key_file" path:"true" helptext:"TPM manufacturer CA signing key (PEM); used only with tpm_ca_cert_file, otherwise the simulator makes its own CA"`
	TPMCACertFile             string        `yaml:"tpm_ca_cert_file" path:"true" helptext:"TPM manufacturer CA certificate (PEM) that matches tpm_ca_key_file; it signs the hosts' EK and platform certificates"`
	HostKSM                   *bool         `yaml:"host_ksm" default:"false" helptext:"Turn Linux KSM (kernel same-page merging) on for the host after the site is accepted, and start the guests that use nested virtualization with mem-merge=off. Trades scanner CPU time for guest memory; takes effect on a fresh deploy"`
	SiteNTPServer             *bool         `yaml:"site_ntp_server" default:"false" helptext:"Serve the simulator host's clock over NTP on the site's admin and OOB gateways, for site machines without a clock of their own. Does not adjust the host's clock"`
	CSCHostOS                 string        `yaml:"csc_host_os" default:"ubuntu" helptext:"OS image of csc-host: ubuntu (the default: the site's node image) or nvke (the NVKE node OS image, built from the source pinned in the dsx-site NVKE lock, with a static management address, the node name dsx-sim-csc, a Kubernetes data volume and a kubelet pod limit of 220, for the nkectl CSC bootstrap)"`
	NVKERepository            string        `yaml:"nvke_repository" helptext:"NVKE source repository (HTTPS) for the csc_host_os nvke image build; empty uses the repository in the dsx-site NVKE lock. No user name or token in the URL; use git_token. Not valid with csc_host_os ubuntu"`
	HostContainer             HostContainer `yaml:"host_container" helptext:"Run the dsx-site userland (Ubuntu 24.04) in a privileged systemd container on the host"`
}

// HostContainer runs dsx-site's Ubuntu 24.04 userland in a privileged systemd container on the SSH target host.
// Use it on a later Ubuntu release, or to keep the site's packages off the host; dsx-site.sh runs directly on 24.04.
// work_dir is bind-mounted into the container at the same path, so staged assets and state live on the host disk.
type HostContainer struct {
	Enabled   *bool  `yaml:"enabled" default:"false" helptext:"Run every dsx-site stage inside the host container"`
	Name      string `yaml:"name" default:"dsx-site-host" helptext:"Container name on the host"`
	Image     string `yaml:"image" default:"localhost/dsx-site-host:24.04" helptext:"Image tag the host builds from the embedded Containerfile"`
	BaseImage string `yaml:"base_image" default:"docker.io/library/ubuntu:24.04@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391" helptext:"Ubuntu 24.04 base image for the build, pinned by digest (the multi-architecture index of docker.io/library/ubuntu:24.04 on 2026-12-04)"`
}

// KSMEnabled reports whether the deploy turns KSM on for the host.
func (s Site) KSMEnabled() bool {
	return s.HostKSM != nil && *s.HostKSM
}

// NTPServerEnabled reports whether the deploy serves the host's clock to the site over NTP.
func (s Site) NTPServerEnabled() bool {
	return s.SiteNTPServer != nil && *s.SiteNTPServer
}

// ContainerEnabled reports whether stages run inside the host container.
func (s Site) ContainerEnabled() bool {
	return s.HostContainer.Enabled != nil && *s.HostContainer.Enabled
}

// CSC host OS images.
const (
	CSCHostOSUbuntu = "ubuntu"
	CSCHostOSNVKE   = "nvke"
)

// CSCHostOSOrDefault returns csc_host_os, or ubuntu when it is empty.
func (s Site) CSCHostOSOrDefault() string {
	if s.CSCHostOS == "" {
		return CSCHostOSUbuntu
	}
	return s.CSCHostOS
}

var (
	operatorName = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)
	commitSHA    = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Validate rejects settings the simulator cannot honor. The host container image creates one user, ubuntu, so the
// operator cannot be another user there. A source revision is a pin: empty, or a full commit SHA.
func (s Site) Validate() error {
	for _, revision := range []struct{ name, value string }{
		{"vmctl_revision", s.VmctlRevision},
		{"vmctl_library_revision", s.VmctlLibraryRevision},
		{"infrasim_commit", s.InfraSimCommit},
	} {
		if revision.value != "" && !commitSHA.MatchString(revision.value) {
			return fmt.Errorf("%s %q is not a full 40-character lowercase commit SHA", revision.name, revision.value)
		}
	}
	switch s.CSCHostOSOrDefault() {
	case CSCHostOSUbuntu:
		if s.NVKERepository != "" {
			return fmt.Errorf("nvke_repository is set, but csc_host_os is %q; it applies only to csc_host_os %q", CSCHostOSUbuntu, CSCHostOSNVKE)
		}
	case CSCHostOSNVKE:
		if s.NVKERepository != "" {
			// The error never repeats the value: a URL with credentials in it must not reach the log.
			repository, err := url.Parse(s.NVKERepository)
			if err != nil || repository.Scheme != "https" || repository.Host == "" {
				return fmt.Errorf("nvke_repository is not an HTTPS URL")
			}
			if repository.User != nil {
				return fmt.Errorf("nvke_repository has a user name or token in its URL; give the token through git_token")
			}
		}
	default:
		return fmt.Errorf("csc_host_os %q is not %q or %q", s.CSCHostOS, CSCHostOSUbuntu, CSCHostOSNVKE)
	}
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
	return nil
}
