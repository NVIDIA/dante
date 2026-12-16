// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package stratumsim deploys an isolated StratumSIM development runtime and
// publishes its observed device listeners as stable Kubernetes Services.
package stratumsim

import (
	"context"
	"net"
	"net/http"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	resulttypes "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/types"
)

// Kubernetes is the small remote-cluster contract used by this lifecycle.
type Kubernetes interface {
	Get(context.Context, string, string, string) (map[string]any, error)
	Apply(context.Context, map[string]any) error
	Delete(context.Context, string, string, string) error
	EnsureNamespace(context.Context, string) error
	WaitDeployment(context.Context, string, string) error
	Kubectl(context.Context, []byte, ...string) ([]byte, error)
	Diagnostics(context.Context, string, string) string
	DialContext(context.Context, string, string) (net.Conn, error)
}

type Request struct {
	BuilderDesign             string
	DatabaseStorageClass      string
	RestoreImage              string
	RedfishCompatibilityProxy bool
	RuntimeBinary             string
	Workspace                 string
	Namespace                 string
	Name                      string
	Image                     string
	DatasetFile               string
	Racks                     []string
	ImagePullSecrets          []string
	CPURequest                string
	CPULimit                  string
	MemoryRequest             string
	MemoryLimit               string
	TimeoutSeconds            int
	InitialUEFIPasswordSecret string
	BootReceiptAuthSecret     string
	RedfishSerialFormat       string
	EndpointMode              string
}

type DestroyRequest struct {
	Namespace string
	Name      string
	Confirm   bool
}

type Port = resulttypes.Port
type Endpoint = resulttypes.Endpoint
type Device = resulttypes.Device
type Result = resulttypes.Result
type DestroyResult = resulttypes.DestroyResult

type simulator interface {
	InitialBuilderRevision(context.Context, string, []byte) (api.BuilderRevision, error)
	WaitHealthy(context.Context) error
	EnsureLoaded(context.Context, *api.Dataset) (api.LoadResult, error)
	Start(context.Context, *api.Dataset, []api.Equipment) ([]api.Device, error)
}

type EquipmentClient struct {
	kube   Kubernetes
	http   *http.Client
	dryRun bool
	newAPI func(string, api.Options) (simulator, error)
}

// NewEquipmentClient makes dry-run behavior explicit; no cluster or HTTP calls are made
// by a dry-run lifecycle, including discovery and ownership reads.
func NewEquipmentClient(kubernetes Kubernetes, httpClient *http.Client, dryRun bool) *EquipmentClient {
	c := &EquipmentClient{kube: kubernetes, http: httpClient, dryRun: dryRun}
	c.newAPI = func(endpoint string, options api.Options) (simulator, error) {
		return api.NewClient(endpoint, c.http, options)
	}
	return c
}
