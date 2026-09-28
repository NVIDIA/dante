// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico_factory connects an explicitly selected simulator site using
// observed Stratum endpoints, supported NICo APIs, and Pod-local networking.
package nico_factory

import (
	"context"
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
	Kube   Kubernetes
	HTTP   *http.Client
	RPC    nico.SimulatorRPC
	DryRun bool
}

type device struct {
	Label, Kind, Serial, MAC, IP, HostMAC, HostIP string
	Port                                          int
	Current                                       map[string]any
	Update                                        string
}

type plan struct {
	Devices     []device
	Simulator   stratumsim.Result
	Fingerprint string
}

func obj(x any) map[string]any {
	if m, ok := x.(map[string]any); ok && m != nil {
		return m
	}
	return map[string]any{}
}
func array(x any) []any { a, _ := x.([]any); return a }
func str(x any) string  { s, _ := x.(string); return s }
