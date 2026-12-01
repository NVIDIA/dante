// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico_factory connects an explicitly selected simulator site using
// observed Stratum endpoints, supported NICo APIs, and Pod-local networking.
package nico_factory

import (
	"context"
	miragetypes "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"net/http"
)

type Request = types.Request
type Result = types.Result

type Kubernetes interface {
	Get(context.Context, string, string, string) (map[string]any, error)
	Apply(context.Context, map[string]any) error
	Kubectl(context.Context, []byte, ...string) ([]byte, error)
	WaitDeployment(context.Context, string, string) error
}

type Client struct {
	StartHostScouts         func(context.Context, string, string, []miragetypes.ScoutBoot) error
	PrepareChassis          func(context.Context, []miragetypes.Chassis, []miragetypes.RackDevice) (map[string]string, error)
	AlignDPUCredential      func(context.Context, string, string, int) error
	ReconcileBMCCredentials func(context.Context, []nico.BMCRootCredential) error
	Kube                    Kubernetes
	HTTP                    *http.Client
	RPC                     nico.SimulatorRPC
	WithFreshRPC            func(context.Context, func(nico.SimulatorRPC) error) error
	DryRun                  bool
}

type device struct {
	ProductName                                   string
	Label, Kind, Serial, MAC, IP, HostMAC, HostIP string
	Port                                          int
	NVOSMAC, NVOSIP                               string
	NVUEPort, SSHPort, NMXCPort                   int
	Current                                       map[string]any
	Update                                        string
	Parent                                        string
}

type plan struct {
	LocalRedfish  map[string]bool
	Fabric        map[string]chassisFabric
	ChassisRelays map[string]string
	EndpointPorts map[int]int
	Devices       []device
	Simulator     stratumsim.Result
	Fingerprint   string
}

func obj(x any) map[string]any {
	if m, ok := x.(map[string]any); ok && m != nil {
		return m
	}
	return map[string]any{}
}
func array(x any) []any { a, _ := x.([]any); return a }
func str(x any) string  { s, _ := x.(string); return s }

func (p plan) bmcAddress(label string) string {
	for _, endpoint := range p.Simulator.Devices {
		if endpoint.Label == label && endpoint.BMC != nil {
			return endpoint.BMC.Address
		}
	}
	return ""
}
