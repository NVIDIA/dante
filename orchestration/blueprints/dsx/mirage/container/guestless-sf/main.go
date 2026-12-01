// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// The guestless device plugin advertises local software SF representors to kubelet.
package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	api "k8s.io/kubelet/pkg/apis/deviceplugin/v1beta1"
)

const endpoint = "dsx-guestless-sf.sock"
const resource = "nvidia.com/bf_sf"

type pool struct {
	api.UnimplementedDevicePluginServer
}

func devices() ([]*api.Device, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	links := map[string]bool{}
	for _, link := range ifaces {
		links[link.Name] = link.Flags&net.FlagUp != 0
	}
	result := make([]*api.Device, 33)
	for i := range result {
		health := api.Unhealthy
		if links[fmt.Sprintf("dsxrep%02d", i)] {
			health = api.Healthy
		}
		result[i] = &api.Device{ID: fmt.Sprintf("dsxsf%02d", i), Health: health}
	}
	return result, nil
}

func (pool) GetDevicePluginOptions(context.Context, *api.Empty) (*api.DevicePluginOptions, error) {
	return &api.DevicePluginOptions{}, nil
}
func (pool) ListAndWatch(_ *api.Empty, stream api.DevicePlugin_ListAndWatchServer) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var prior []*api.Device
	for {
		current, err := devices()
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, prior) {
			if err := stream.Send(&api.ListAndWatchResponse{Devices: current}); err != nil {
				return err
			}
			prior = current
		}
		select {
		case <-stream.Context().Done():
			return stream.Context().Err()
		case <-ticker.C:
		}
	}
}
func (pool) Allocate(_ context.Context, request *api.AllocateRequest) (*api.AllocateResponse, error) {
	current, err := devices()
	if err != nil {
		return nil, err
	}
	healthy := map[string]bool{}
	for _, d := range current {
		healthy[d.ID] = d.Health == api.Healthy
	}
	result := &api.AllocateResponse{}
	for _, container := range request.ContainerRequests {
		for _, id := range container.DevicesIDs {
			if !healthy[id] {
				return nil, fmt.Errorf("unavailable SF %q", id)
			}
			delete(healthy, id)
		}
		result.ContainerResponses = append(result.ContainerResponses, &api.ContainerAllocateResponse{})
	}
	return result, nil
}

func serve() error {
	path := filepath.Join(api.DevicePluginPath, endpoint)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	socket, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer socket.Close()
	server := grpc.NewServer()
	api.RegisterDevicePluginServer(server, &pool{})
	defer server.Stop()
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(socket) }()
	conn, err := grpc.NewClient("unix://"+api.KubeletSocket, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = api.NewRegistrationClient(conn).Register(ctx, &api.RegisterRequest{Version: api.Version, Endpoint: endpoint, ResourceName: resource})
	if err != nil {
		return err
	}
	log.Printf("registered %s", resource)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-failed:
			return err
		case <-ticker.C:
			if _, err := os.Lstat(path); err != nil {
				return err
			}
		}
	}
}
func main() {
	var err error
	switch {
	case os.Args[0] == nicoDiscoveryPlugin:
		err = serveRackDiscovery()
	case os.Args[0] == kubeProxyPlugin:
		err = serveKubeProxyProjection()
	case len(os.Args) == 1:
		err = serve()
	case len(os.Args) == 3 && os.Args[1] == "hardware-projection":
		err = serveProjection(os.Args[2])
	default:
		log.Fatal("expected no arguments or hardware-projection NAMESPACE")
	}
	if err != nil {
		log.Fatal(err)
	}
}
