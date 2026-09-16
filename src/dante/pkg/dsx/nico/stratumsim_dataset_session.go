// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type stratumSIMDatasetSession struct {
	certificate *ClientCertificate
	target      forgeAdminTarget
	connection  *grpc.ClientConn
	service     protoreflect.ServiceDescriptor
}

// OpenStratumSIMDatasetSession returns a scoped client that reuses one Forge
// connection for bounded concurrent dataset reconciliation. Other clients retain their
// existing per-call connection behavior. The caller closes it before revoking
// the certificate; session state and credentials never enter task reports.
func (c Client) OpenStratumSIMDatasetSession(ctx context.Context, certificate *ClientCertificate) (Client, func(), error) {
	noop := func() {}
	if certificate == nil {
		return c, noop, fmt.Errorf("dataset session requires a certificate")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return c, noop, dante_exec.RecordActionEvent("nico plan scoped dataset Forge session", nil)
	}
	if !c.remote || c.datasetSession != nil {
		return c, noop, fmt.Errorf("dataset session requires an unbound remote client")
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return c, noop, err
	}
	identity, err := tls.X509KeyPair(certificate.certificatePEM, certificate.privateKeyPEM)
	if err != nil {
		return c, noop, fmt.Errorf("invalid dataset client certificate")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certificate.issuingCAPEM) {
		return c, noop, fmt.Errorf("invalid dataset issuing CA")
	}
	host, err := c.resolveServiceClusterIP(target.namespace, target.serviceName)
	if err != nil {
		return c, noop, err
	}
	forward, err := dante_ssh.StartLocalForward(c.sshClient, dante_ssh.LocalForwardRequest{LocalHost: "127.0.0.1", RemoteHost: host, RemotePort: target.servicePort})
	if err != nil {
		return c, noop, err
	}
	conn, err := grpc.NewClient(forward.LocalAddr(), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(32<<20)), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{identity}, RootCAs: roots, ServerName: target.serverName, MinVersion: tls.VersionTLS12})))
	if err != nil {
		forward.Close()
		return c, noop, err
	}
	cleanup := func() {
		certificate.stratumSIMHostsMu.Lock()
		for _, host := range certificate.stratumSIMHosts {
			if host.connection != nil {
				host.connection.Close()
				host.connection = nil
			}
		}
		certificate.stratumSIMHostsMu.Unlock()
		conn.Close()
		forward.Close()
	}
	callCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	files, err := loadReflectionFiles(callCtx, conn, string(forgeServiceName))
	if err != nil {
		cleanup()
		return c, noop, err
	}
	service, err := reflectedService(files, forgeServiceName)
	if err != nil {
		cleanup()
		return c, noop, err
	}
	if err = invokeDynamicUnary(callCtx, conn, service, forgeAdminReadMethod, nil); err != nil {
		cleanup()
		return c, noop, err
	}
	c.datasetSession = &stratumSIMDatasetSession{certificate: certificate, target: target, connection: conn, service: service}
	return c, cleanup, nil
}
