// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

// StratumSIMRequest describes one registry-backed StratumSIM deployment.
type StratumSIMRequest struct {
	Image            string
	Namespace        string
	Name             string
	APIHost          string
	APIPort          int
	WebTransportPort int
	DatabaseMode     string
	RunAsUser        int64
	RegistryInsecure bool
	TimeoutSeconds   int
}

// StratumSIMResult identifies the single in-cluster simulator instance.
type StratumSIMResult struct {
	Namespace         string
	Name              string
	Service           string
	Image             string
	InClusterEndpoint string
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
