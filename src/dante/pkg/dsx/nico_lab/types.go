// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

type SourceCheckoutRequest struct {
	Repository        string
	Revision          string
	SourcePath        string
	Update            bool
	IncludeSubmodules bool
}

type SourceCheckoutResult struct {
	Repository string
	Revision   string
	SourcePath string
}

type BuildHostRequest struct {
	SourcePath     string
	MinimumDiskGB  int
	RequireLinux   bool
	Commands       []string
	InstallMissing bool
}

type BuildHostResult struct {
	OperatingSystem string
	Architecture    string
	FreeDiskGB      uint64
	Commands        []string
}

type RegistryRequest struct {
	Name       string
	Image      string
	Address    string
	Port       int
	DataVolume string
}

type RegistryResult struct {
	Name     string
	Endpoint string
	Created  bool
}

type RegistryValidationRequest struct {
	Endpoint string
	Scheme   string
	Images   []string
	Tag      string
}

type RegistryValidationResult struct {
	Endpoint       string
	Reachable      bool
	VerifiedImages []string
}

type BuildImagesRequest struct {
	BuildCache buildhost.Config

	// SinglePlatform publishes runnable containers only for Architecture. Guest payloads retain their target architecture.
	SinglePlatform       bool
	SourceRevision       string
	ChartRegistry        charttypes.Config `yaml:"chart_registry" helptext:"Published Helm chart cache; inherits global chart_registry"`
	ImageRegistry        cachetypes.Config `yaml:"image_registry" helptext:"Published container cache; inherits global image_registry and supports per-image repository, path and tag overrides"`
	SourcePath           string
	Registry             string
	Tag                  string
	Target               string
	Architecture         string
	BuilderName          string
	PackagingBuilderName string
	BFBKernelVersion     string
	ReuseBuilder         bool
	RegistryInsecure     bool
	IncludeMachineATron  bool
	DPFEnabled           bool
	DPFChartVersion      string
	DPFBuildVersion      string
	Timeout              int
}

type BuildImagesResult struct {
	SourcePath   string
	Registry     string
	Tag          string
	Target       string
	Architecture string
	Images       []string
	DPFEnabled   bool
	DPFCharts    []string
}

type RegistryTrustRequest struct {
	Endpoint   string
	Insecure   bool
	CAFile     string
	TargetPath string
	UseSudo    bool
	RestartK3s bool
}

type RegistryTrustResult struct {
	Endpoint   string
	TargetPath string
	Restarted  bool
}

type K3sRequest struct {
	Role              string
	ServerURL         string
	TokenFile         string
	NodeIP            string
	Version           string
	InstallScriptURL  string
	InstallScriptPath string
	Disable           []string
	UseSudo           bool
	KubeconfigOutput  string
}

type K3sResult struct {
	Role           string
	ServerURL      string
	KubeconfigPath string
	TokenFile      string
}

type Microk8sRequest struct {
	SudoPassword        string
	InstallIfMissing    bool
	Channel             string
	RestartExisting     bool
	BridgeNetfilter     bool
	ProxyMode           string
	EnableDNS           bool
	EnableHostpath      bool
	EnsureSchedulable   bool
	RaiseIPAMBlockLimit bool
	InsecureRegistries  []string
	KubeconfigPath      string
	WaitTimeoutSeconds  int
}

type Microk8sResult struct {
	CalicoAutodetectionMethod string
	CalicoNodeIP              string
	Channel                   string
	ContainerRuntime          string
	KubeconfigPath            string
	Status                    string
}

type KubeconfigExportRequest struct {
	SudoPassword string
	OutputPath   string
}

type KubeconfigExportResult struct {
	OutputPath     string
	CurrentContext string
	Server         string
}

type LabConfigRequest struct {
	ChartRegistry charttypes.Config `yaml:"chart_registry" helptext:"Published Helm chart cache; inherits global chart_registry"`
	RMSAPIURL     string
	RMSEnforceTLS bool
	// AdditionalPatches are trusted in-process extensions applied to the lab
	// copy, never to the authoritative source checkout.
	AdditionalPatches             []string
	SkipMachineATronCompatibility bool
	DPFEnabled                    bool
	DPFServiceRegistry            string
	DPFHelmRepository             string
	DPFImageTag                   string
	DPFChartVersion               string
	DPFBFBURL                     string
	SourcePath                    string
	OutputPath                    string
	ReplaceExisting               bool
	SiteName                      string
	MetalLBInternalRange          string
	MetalLBExternalRange          string
	LabAdminCIDR                  string
	LabOOBCIDR                    string
	SchedulableNodes              int
	PostgresReplicas              int
	VaultReplicas                 int
}

type LabConfigResult struct {
	RMSAPIURL            string
	RMSEnforceTLS        bool
	DPFEnabled           bool
	SourcePath           string
	SiteName             string
	MetalLBInternalRange string
	MetalLBExternalRange string
	LabAdminCIDR         string
	LabOOBCIDR           string
	SchedulableNodes     int
	PostgresReplicas     int
	VaultReplicas        int
}

type APIRequest struct {
	URL                string
	ExpectedStatus     int
	TimeoutSeconds     int
	InsecureSkipVerify bool
}

type APIResult struct {
	URL        string
	StatusCode int
	DurationMS int64
}

type HardwareCheck struct {
	Name    string
	Address string
	Timeout int
}

type HardwareCheckResult struct {
	Name       string
	Address    string
	Reachable  bool
	DurationMS int64
}

type DestroyRequest struct {
	Confirm               bool
	CleanNICo             bool
	SourcePath            string
	LabSourcePath         string
	RemoveSource          bool
	RemoveImages          bool
	ImageRepositoryPrefix string
	RemoveBuildCache      bool
	BuildCacheBuilder     string
	BuildCacheFilter      string
	SudoPassword          string
	UninstallK3s          bool
	K3sRole               string
	RemoveRegistry        bool
	RegistryName          string
	UseSudo               bool
}

type DestroyResult struct {
	CleanedNICo      bool
	RemovedLabSource bool
	RemovedSource    bool
	RemovedImages    int
	PrunedBuildCache bool
	UninstalledK3s   bool
	RemovedRegistry  bool
}

type DestroyMicrok8sRequest struct {
	SudoPassword string
	Confirm      bool
	Reset        bool
	RemoveSnap   bool
}

type DestroyMicrok8sResult struct {
	Reset       bool
	SnapRemoved bool
}

type DestroyRegistryRequest struct {
	Confirm          bool
	Name             string
	DataVolume       string
	RemoveDataVolume bool
}

type DestroyRegistryResult struct {
	Name              string
	Removed           bool
	DataVolume        string
	DataVolumeRemoved bool
}

type SystemSnapshotRequest struct {
	RegistryName string
}

type SystemSnapshotResult struct {
	Hostname             string
	OperatingSystem      string
	Architecture         string
	Kernel               string
	CPUCount             int
	MemoryTotalBytes     uint64
	MemoryAvailableBytes uint64
	DiskFreeBytes        uint64
	DockerVersion        string
	ClusterRuntime       string
	ClusterStatus        string
	RegistryName         string
	RegistryPresent      bool
	KubernetesReachable  bool
}

type SystemArtifactsResult struct {
	Files map[string][]byte
}
