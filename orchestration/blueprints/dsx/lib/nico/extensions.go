// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// adminSession is an explicitly scoped transport. The owner joins operations
// and closes the connection before revoking its certificate.
type adminSession struct {
	certificate *ClientCertificate
	target      forgeAdminTarget
	connection  grpc.ClientConnInterface
	service     protoreflect.ServiceDescriptor
}

// WithAdminConnection binds a copy of the client to an already authenticated
// Forge connection. Ordinary clients retain per-call transport lifetimes.
func (c Client) WithAdminConnection(certificate *ClientCertificate, req ForgeAdminRequest, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) (Client, error) {
	target, err := normalizeForgeAdminTarget(req.Namespace, req.ServiceName, req.ServicePort, req.ServerName)
	if err != nil {
		return c, err
	}
	if certificate == nil || connection == nil || service == nil {
		return c, fmt.Errorf("creating a Forge session requires identity, connection and service")
	}
	c.adminSession = &adminSession{certificate, target, connection, service}
	return c, nil
}

// WithForgeAdmin runs a bounded operation with the client's administrative
// transport. Dry-run records the intent without invoking the callback.
func (c Client) WithForgeAdmin(ctx context.Context, certificate *ClientCertificate, req ForgeAdminRequest, operation func(context.Context, grpc.ClientConnInterface, protoreflect.ServiceDescriptor) error) error {
	if certificate == nil || operation == nil {
		return fmt.Errorf("running a Forge operation requires identity and callback")
	}
	target, err := normalizeForgeAdminTarget(req.Namespace, req.ServiceName, req.ServicePort, req.ServerName)
	if err != nil {
		return err
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico plan Forge extension operation", nil)
	}
	return c.withForgeAdmin(ctx, certificate, target, operation)
}

// NormalizeForgeTarget validates transport settings without requiring a BMC
// credential payload.
func NormalizeForgeTarget(req ForgeAdminRequest) (ForgeAdminRequest, error) {
	target, err := normalizeForgeAdminTarget(req.Namespace, req.ServiceName, req.ServicePort, req.ServerName)
	if err == nil {
		req.Namespace, req.ServiceName, req.ServicePort, req.ServerName = target.namespace, target.serviceName, target.servicePort, target.serverName
	}
	return req, err
}

// TLSConfig returns transport configuration without exposing PEM fields on a
// serializable credential type. Disabling client identity supports enrollment.
func (certificate *ClientCertificate) TLSConfig(serverName string, includeIdentity bool) (*tls.Config, error) {
	if certificate == nil {
		return nil, fmt.Errorf("NICo client certificate is required")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certificate.issuingCAPEM) {
		return nil, fmt.Errorf("invalid NICo issuing CA")
	}
	config := &tls.Config{RootCAs: roots, ServerName: serverName, MinVersion: tls.VersionTLS12}
	if includeIdentity {
		identity, err := tls.X509KeyPair(certificate.certificatePEM, certificate.privateKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("invalid NICo client identity")
		}
		config.Certificates = []tls.Certificate{identity}
	}
	return config, nil
}

func (certificate *ClientCertificate) IsDryRun() bool {
	return certificate != nil && certificate.dryRun
}

// EnableTokenRefresh opts a long-running session into serialized proactive
// reauthentication. It never retries an API mutation.
func (s *MachineFlowSession) EnableTokenRefresh() {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if !s.dryRun {
		s.tokenRefresh = time.Now().Add(time.Minute)
	}
}

// RequestMetadata returns only the non-secret fields needed to validate an
// extension's API contract and resource ownership.
func (s *MachineFlowSession) RequestMetadata() LifecycleRequest {
	return LifecycleRequest{Organization: s.req.Organization, OpenAPISpec: s.req.OpenAPISpec, OpenAPISource: s.req.OpenAPISource, OpenAPIRevision: s.req.OpenAPIRevision}
}

func (s *MachineFlowSession) IsDryRun() bool { return s.dryRun }

// DoJSON executes one contract-specific operation using the existing session's
// authentication, bounded transport, error classification and dry-run support.
func (s *MachineFlowSession) DoJSON(ctx context.Context, name, method, requestPath, evidencePath string, payload any, statuses []int, output any) (LifecycleOperationResult, error) {
	if s.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dryRunMachineFlowOperation(name, method, evidencePath, "", ""), nil
	}
	return s.doJSON(ctx, name, method, requestPath, evidencePath, payload, statuses, output)
}

// ServiceForwardSpec describes an owned, loopback-only Kubernetes port forward.
type ServiceForwardSpec struct {
	Name, Namespace, Resource, HealthPath string
	LocalPort, ServicePort                int
}

func (s ServiceForwardSpec) internal() endpointForwardSpec {
	return endpointForwardSpec{name: s.Name, namespace: s.Namespace, resource: s.Resource, healthPath: s.HealthPath, localPort: s.LocalPort, servicePort: s.ServicePort}
}
func ServiceForwardStartScript(s ServiceForwardSpec, clearStopMarker bool) string {
	return endpointForwardStartShell(s.internal(), clearStopMarker)
}
func (c Client) StartServiceForwardSupervisor(s ServiceForwardSpec) {
	startEndpointForwardSupervisor(c, s.internal())
}
func (c Client) CancelServiceForwardSupervisor(s ServiceForwardSpec) {
	cancelEndpointForwardSupervisor(c, s.internal())
}
