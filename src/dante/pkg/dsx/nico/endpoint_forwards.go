// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"net"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

// EndpointForwarder starts the managed-host Kubernetes service forwards used
// as the remote side of controller-local SSH forwards.
type EndpointForwarder interface {
	StartRESTEndpointForwards(RESTEndpointForwardRequest) error
}

// LocalEndpoint identifies one controller-local endpoint required by a NICo client.
type LocalEndpoint struct {
	Name       string
	Host       string
	Port       int
	RemotePort int
}

// EnsureLocalEndpointForwards starts only the missing remote and SSH forwards.
// Its returned cleanup closes only the temporary SSH handles created here.
func EnsureLocalEndpointForwards(sshClient dante_ssh.Client, client EndpointForwarder, request RESTEndpointForwardRequest, endpoints []LocalEndpoint) (func(), error) {
	if dante_exec.DefaultExecMode == "dry-run" {
		return func() {}, nil
	}
	missing := make([]LocalEndpoint, 0, len(endpoints))
	for _, endpoint := range endpoints {
		if !localEndpointReachable(endpoint.Host, endpoint.Port) {
			missing = append(missing, endpoint)
		}
	}
	if len(missing) == 0 {
		return func() {}, nil
	}
	if client == nil {
		return func() {}, fmt.Errorf("prepare NICo API endpoints: remote NICo client is unavailable")
	}
	if err := client.StartRESTEndpointForwards(request); err != nil {
		return func() {}, fmt.Errorf("prepare NICo API endpoints on managed host: %w", err)
	}
	forwards := make([]*dante_ssh.LocalForward, 0, len(missing))
	cleanup := func() {
		for _, forward := range forwards {
			_ = forward.Close()
		}
	}
	for _, endpoint := range missing {
		remotePort := endpoint.RemotePort
		if remotePort == 0 {
			remotePort = endpoint.Port
		}
		forward, err := dante_ssh.StartLocalForward(sshClient, dante_ssh.LocalForwardRequest{
			LocalHost: endpoint.Host, LocalPort: endpoint.Port,
			RemoteHost: "127.0.0.1", RemotePort: remotePort,
		})
		if err != nil {
			cleanup()
			return func() {}, fmt.Errorf("start temporary %s SSH forward for NICo API: %w", endpoint.Name, err)
		}
		forwards = append(forwards, forward)
	}
	return cleanup, nil
}

func localEndpointReachable(host string, port int) bool {
	connection, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprint(port)), 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = connection.Close()
	return true
}
