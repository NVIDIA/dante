// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

// StratumSIMRequest describes one registry-backed StratumSIM deployment.
type StratumSIMRequest struct {
	DatasetSHA256     string
	Image             string
	ImagePullSecrets  []string
	Namespace         string
	Name              string
	APIHost           string
	APIPort           int
	WebTransportPort  int
	RedfishPort       int
	RedfishProxyImage string
	RedfishLabel      string
	RedfishType       string
	EnableRedfish     bool
	DatabaseMode      string
	RunAsUser         int64
	RegistryInsecure  bool
	TimeoutSeconds    int
}

// StratumSIMResult identifies the single in-cluster simulator instance.
type StratumSIMResult struct {
	Namespace         string
	Name              string
	Service           string
	Image             string
	InClusterEndpoint string
	RedfishEndpoint   string
	RedfishProxyImage string
	RedfishLabel      string
}

// StratumSIMNICoIdentity is the BMC identity exposed by one simulated system.
type StratumSIMNICoIdentity struct {
	SystemUUID           string
	BMCMACAddress        string
	ChassisSerialNumber  string
	ExpectedSerialNumber string
	HostMACAddress       string
	MachineArchitecture  string
	ProductName          string
}

// StratumSIMEndpointForwardRequest describes the Spark-loopback service forward.
type StratumSIMEndpointForwardRequest struct {
	Namespace   string
	Service     string
	LocalPort   int
	ServicePort int
}

// DestroyStratumSIMRequest describes ownership-safe simulator cleanup.
type DestroyStratumSIMRequest struct {
	Confirm            bool
	Namespace          string
	WaitTimeoutSeconds int
}

// StratumSIMDestroyResult reports whether the owned namespace was removed.
type StratumSIMDestroyResult struct {
	Namespace string
	Removed   bool
}
