// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package stratumsim owns the optional simulator integration. NICo transports
// are dependencies of this package, never consumers of simulator policy.
package stratumsim

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type Client struct {
	nico.Client
	sshClient        dante_ssh.Client
	remote           bool
	datasetSession   *stratumSIMDatasetSession
	datasetLinks     map[string]nico.LinkedExpectedMachine
	datasetSnapshots map[string]json.RawMessage
	datasetLeases    map[string]StratumSIMNativeLease
}

func NewClient(kubeconfigPath string) Client { return Client{Client: nico.NewClient(kubeconfigPath)} }
func NewRemoteClient(sshClient dante_ssh.Client, kubeconfigPath string) Client {
	return Client{Client: nico.NewRemoteClient(sshClient, kubeconfigPath), sshClient: sshClient, remote: true}
}

// ClientCertificate owns simulator Scout identities separately from the opaque
// NICo admin identity. No key material or session state enters task results.
type ClientCertificate struct {
	admin                                       *nico.ClientCertificate
	certificatePEM, privateKeyPEM, issuingCAPEM []byte
	dryRun                                      bool
	stratumSIMHostsMu                           sync.Mutex
	stratumSIMPassMu                            sync.Mutex
	stratumSIMHosts                             map[string]*stratumSIMScoutSession
}

func (cert *ClientCertificate) base() *nico.ClientCertificate {
	if cert == nil {
		return nil
	}
	return cert.admin
}

func (c Client) CreateClientCertificate(req nico.ClientCertificateRequest) (*ClientCertificate, error) {
	cert, err := c.Client.CreateClientCertificate(req)
	if err != nil {
		return nil, err
	}
	return &ClientCertificate{admin: cert, dryRun: cert.IsDryRun()}, nil
}
func (c Client) RevokeClientCertificate(cert *ClientCertificate) error {
	if cert == nil {
		return nil
	}
	defer cert.clear()
	return c.Client.RevokeClientCertificate(cert.admin)
}
func (cert *ClientCertificate) clear() {
	if cert == nil {
		return
	}
	cert.stratumSIMHostsMu.Lock()
	defer cert.stratumSIMHostsMu.Unlock()
	for _, s := range cert.stratumSIMHosts {
		if s.connection != nil {
			s.connection.Close()
			s.connection = nil
		}
		s.certificate.clear()
	}
	cert.stratumSIMHosts = nil
	cert.admin = nil
	clear(cert.certificatePEM)
	clear(cert.privateKeyPEM)
	clear(cert.issuingCAPEM)
	cert.certificatePEM = nil
	cert.privateKeyPEM = nil
	cert.issuingCAPEM = nil
}
func (cert *ClientCertificate) tlsConfig(serverName string, includeIdentity bool) (*tls.Config, error) {
	if cert == nil {
		return nil, fmt.Errorf("client certificate is required")
	}
	if cert.admin != nil {
		return cert.admin.TLSConfig(serverName, includeIdentity)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(cert.issuingCAPEM) {
		return nil, fmt.Errorf("invalid Forge trust root")
	}
	config := &tls.Config{RootCAs: roots, ServerName: serverName, MinVersion: tls.VersionTLS12}
	if includeIdentity {
		pair, err := tls.X509KeyPair(cert.certificatePEM, cert.privateKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("invalid enrolled scout certificate")
		}
		config.Certificates = []tls.Certificate{pair}
	}
	return config, nil
}

type forgeAdminTarget struct {
	namespace, serviceName string
	servicePort            int
	serverName             string
}

func (t forgeAdminTarget) request() nico.ForgeAdminRequest {
	return nico.ForgeAdminRequest{Namespace: t.namespace, ServiceName: t.serviceName, ServicePort: t.servicePort, ServerName: t.serverName}
}
func normalizeForgeAdminTarget(namespace, service string, port int, server string) (forgeAdminTarget, error) {
	req, err := nico.NormalizeForgeTarget(nico.ForgeAdminRequest{Namespace: namespace, ServiceName: service, ServicePort: port, ServerName: server})
	return forgeAdminTarget{req.Namespace, req.ServiceName, req.ServicePort, req.ServerName}, err
}
func (c Client) withForgeAdmin(ctx context.Context, cert *ClientCertificate, target forgeAdminTarget, operation func(context.Context, grpc.ClientConnInterface, protoreflect.ServiceDescriptor) error) error {
	if cert == nil {
		return fmt.Errorf("client certificate is required")
	}
	if s := c.datasetSession; s != nil {
		if s.certificate != cert || s.target != target || (cert.admin == nil && len(cert.privateKeyPEM) == 0) {
			return fmt.Errorf("dataset Forge session identity or target mismatch")
		}
		if ctx == nil {
			ctx = context.Background()
		}
		callCtx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		return operation(callCtx, s.connection, s.service)
	}
	return c.Client.WithForgeAdmin(ctx, cert.admin, target.request(), operation)
}

type endpointForwardSpec struct {
	name, namespace, resource, healthPath string
	localPort, servicePort                int
}

func (s endpointForwardSpec) shared() nico.ServiceForwardSpec {
	return nico.ServiceForwardSpec{Name: s.name, Namespace: s.namespace, Resource: s.resource, HealthPath: s.healthPath, LocalPort: s.localPort, ServicePort: s.servicePort}
}
func endpointForwardStartShell(s endpointForwardSpec, reset bool) string {
	return nico.ServiceForwardStartScript(s.shared(), reset)
}
func startEndpointForwardSupervisor(c Client, s endpointForwardSpec) {
	c.StartServiceForwardSupervisor(s.shared())
}
func cancelEndpointForwardSupervisor(c Client, s endpointForwardSpec) {
	c.CancelServiceForwardSupervisor(s.shared())
}
