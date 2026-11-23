// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// EnsureBMCRootCredentials preserves credentials already readable by Forge.
// Its status API conflates absent credentials and backend errors, so a false
// response permits no write until the configured credential authenticates at
// the inventoried BMC. Forge has no atomic create-if-absent operation; a second
// status read avoids replacing a credential discovered during authentication.
func (c Client) EnsureBMCRootCredentials(ctx context.Context, certificate *ClientCertificate, req ForgeAdminRequest) error {
	req, err := normalizeForgeAdminRequest(req)
	if err != nil {
		return err
	}
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if certificate.dryRun || danteexec.DefaultExecMode == "dry-run" {
		for _, credential := range req.Credentials {
			if err := danteexec.RecordActionEvent("nico ensure BMC credential without replacing existing credentials", map[string]any{"mac_address": credential.MACAddress, "username": credential.Username}); err != nil {
				return err
			}
		}
		return nil
	}
	target := forgeAdminTarget{namespace: req.Namespace, serviceName: req.ServiceName, servicePort: req.ServicePort, serverName: req.ServerName}
	timeout := 15 * time.Minute
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
	}
	return c.withForgeAdminDeadline(ctx, certificate, target, timeout, func(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		return ensureBMCRootCredentials(ctx, connection, service, req.Credentials, c.verifyBMCCredential)
	})
}

func ensureBMCRootCredentials(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, credentials []BMCRootCredential, verify func(context.Context, string, BMCRootCredential) error) error {
	addresses, err := waitForBMCInterfaces(ctx, connection, service, credentials)
	if err != nil {
		return err
	}
	for i, credential := range credentials {
		values := map[protoreflect.Name]any{"ip_address": addresses[i], "mac_address": credential.MACAddress}
		have, err := haveBMCCredential(ctx, connection, service, values)
		if err != nil {
			return err
		}
		if have {
			continue
		}
		if err := verify(ctx, addresses[i], credential); err != nil {
			// Site Explorer rotates the root password of a BMC it has no
			// credential for, and then stores the new one. The configured
			// credential stops authenticating from that moment on.
			rotated, statusErr := waitForRotatedBMCCredential(ctx, connection, service, values)
			if statusErr != nil {
				return statusErr
			}
			if rotated {
				continue
			}
			return fmt.Errorf("BMC credential for %s was not changed: configured credential could not be verified; check BMC access and Forge credential storage", credential.MACAddress)
		}
		have, err = haveBMCCredential(ctx, connection, service, values)
		if err != nil {
			return err
		}
		if have {
			continue
		}
		if err := invokeDynamicUnary(ctx, connection, service, forgeCreateCredentialMethod, map[protoreflect.Name]any{
			"credential_type": rootBMCByMACCredentialType, "mac_address": credential.MACAddress,
			"username": credential.Username, "password": credential.Password,
		}); err != nil {
			return fmt.Errorf("ensure verified BMC credential for %s: Forge RPC returned %s", credential.MACAddress, status.Code(err))
		}
	}
	return nil
}

// bmcCredentialRotationWait bounds the wait for Forge to store a credential
// that Site Explorer rotated while the configured one was being verified.
var bmcCredentialRotationWait = time.Minute

// bmcCredentialStatusTimeout bounds one status request during that wait, so a
// request Forge does not answer cannot outlast it by more than this.
var bmcCredentialStatusTimeout = 10 * time.Second

func waitForRotatedBMCCredential(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, values map[protoreflect.Name]any) (bool, error) {
	deadline := time.Now().Add(bmcCredentialRotationWait)
	for {
		request, cancel := context.WithTimeout(ctx, bmcCredentialStatusTimeout)
		have, err := haveBMCCredential(request, connection, service, values)
		unanswered := err != nil && request.Err() != nil && ctx.Err() == nil
		cancel()
		if have || (err != nil && !unanswered) {
			return have, err
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

var errBMCInventoryPending = errors.New("BMC interface inventory is not ready")

func waitForBMCInterfaces(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, credentials []BMCRootCredential) ([]string, error) {
	// Honor the caller's discovery budget; retain a bounded default for callers
	// without a deadline.
	if _, bounded := ctx.Deadline(); !bounded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
	}
	for {
		interfaces, err := invokeDynamicUnaryResponse(ctx, connection, service, forgeFindInterfacesMethod, nil)
		if err != nil {
			return nil, fmt.Errorf("resolve BMC interfaces: Forge RPC returned %s", status.Code(err))
		}
		addresses := make([]string, len(credentials))
		pending := false
		for i, credential := range credentials {
			addresses[i], err = bmcInterfaceAddress(interfaces, credential.MACAddress)
			if errors.Is(err, errBMCInventoryPending) {
				pending = true
			} else if err != nil {
				return nil, err
			}
		}
		if !pending {
			return addresses, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: DHCP discovery did not provide every configured BMC address within the deadline", errBMCInventoryPending)
		case <-time.After(time.Second):
		}
	}
}

func haveBMCCredential(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, values map[protoreflect.Name]any) (bool, error) {
	response, err := invokeDynamicUnaryResponse(ctx, connection, service, "BmcCredentialStatus", values)
	if err != nil {
		return false, fmt.Errorf("read BMC credential status: Forge RPC returned %s", status.Code(err))
	}
	field := response.Descriptor().Fields().ByName("have_credentials")
	if field == nil || field.IsList() || field.Kind() != protoreflect.BoolKind {
		return false, errors.New("invalid Forge BMC credential status response")
	}
	return response.Get(field).Bool(), nil
}

func bmcInterfaceAddress(response protoreflect.Message, mac string) (string, error) {
	field := response.Descriptor().Fields().ByName("interfaces")
	if field == nil || !field.IsList() || field.Kind() != protoreflect.MessageKind {
		return "", errors.New("invalid Forge interface response")
	}
	var addresses []string
	matches := 0
	items := response.Get(field).List()
	for i := 0; i < items.Len(); i++ {
		item := items.Get(i).Message()
		if !strings.EqualFold(dynamicOptionalString(item, "mac_address"), mac) {
			continue
		}
		matches++
		field := item.Descriptor().Fields().ByName("address")
		if field == nil || !field.IsList() || field.Kind() != protoreflect.StringKind {
			return "", errors.New("invalid Forge BMC interface address response")
		}
		values := item.Get(field).List()
		for j := 0; j < values.Len(); j++ {
			ip := net.ParseIP(values.Get(j).String())
			if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				return "", fmt.Errorf("BMC %s has an invalid inventoried address", mac)
			}
			addresses = append(addresses, ip.String())
		}
	}
	if matches == 0 || matches == 1 && len(addresses) == 0 {
		return "", fmt.Errorf("%w for %s", errBMCInventoryPending, mac)
	}
	if matches != 1 || len(addresses) != 1 {
		return "", fmt.Errorf("BMC %s requires exactly one inventoried interface and IP address", mac)
	}
	return addresses[0], nil
}

func (c Client) verifyBMCCredential(ctx context.Context, address string, credential BMCRootCredential) error {
	if c.remote && c.sshClient == nil {
		return errors.New("BMC verification requires the configured SSH connection")
	}
	transport := &http.Transport{
		// The inventoried BMC uses its factory self-signed certificate. Dialing
		// is confined to that exact IP through the configured management host;
		// no proxy, redirects, shell command or credential file is involved.
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}, // #nosec G402 -- factory BMC certificate, inventoried endpoint
		TLSHandshakeTimeout: 10 * time.Second,
	}
	if c.remote {
		forward, err := dantessh.StartLocalForward(c.sshClient, dantessh.LocalForwardRequest{LocalHost: "127.0.0.1", RemoteHost: address, RemotePort: 443})
		if err != nil {
			return errors.New("start BMC verification forward")
		}
		defer forward.Close()
		transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, forward.LocalAddr())
		}
	} else {
		transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	origin := "https://" + net.JoinHostPort(address, "443")
	if err := waitForBMCService(ctx, client, origin); err != nil {
		return err
	}
	return verifyBMCSession(ctx, client, origin, credential)
}

// waitForBMCService tolerates a management proxy starting before its backend.
// Readiness probes contain no credentials; session authentication is not retried.
func waitForBMCService(ctx context.Context, client *http.Client, origin string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/redfish/v1", nil)
		if err != nil {
			return errors.New("create BMC readiness request")
		}
		response, err := client.Do(request)
		if err == nil {
			io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
			response.Body.Close()
			switch response.StatusCode {
			case http.StatusOK, http.StatusUnauthorized, http.StatusForbidden:
				return nil
			case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
				// The proxy can accept connections while the BMC is starting.
			default:
				return fmt.Errorf("BMC readiness returned HTTP %d", response.StatusCode)
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("BMC Redfish service did not become ready before the deadline")
		case <-time.After(time.Second):
		}
	}
}

func verifyBMCSession(ctx context.Context, client *http.Client, origin string, credential BMCRootCredential) (err error) {
	const collection = "/redfish/v1/SessionService/Sessions"
	body, err := json.Marshal(map[string]string{"UserName": credential.Username, "Password": credential.Password})
	if err != nil {
		return errors.New("encode BMC session request")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+collection, bytes.NewReader(body))
	if err != nil {
		return errors.New("create BMC session request")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return errors.New("BMC session creation failed")
	}
	response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		return fmt.Errorf("BMC session creation returned HTTP %d", response.StatusCode)
	}
	token := response.Header.Get("X-Auth-Token")
	base, _ := url.Parse(origin)
	location, parseErr := url.Parse(response.Header.Get("Location"))
	if parseErr != nil || location == nil {
		return errors.New("invalid BMC session location")
	}
	location = base.ResolveReference(location)
	sessionID := strings.TrimPrefix(location.Path, collection+"/")
	if location.Scheme != base.Scheme || location.Host != base.Host || location.User != nil || location.RawQuery != "" || location.Fragment != "" || location.RawPath != "" || !strings.HasPrefix(location.Path, collection+"/") || strings.ContainsAny(sessionID, "/\\\x00\r\n") || sessionID == "" || sessionID == "." || sessionID == ".." || token == "" || len(token) > 8192 || strings.ContainsAny(token, "\r\n") {
		return errors.New("invalid BMC session response")
	}
	sessionRequest := func(ctx context.Context, method string) error {
		request, err := http.NewRequestWithContext(ctx, method, location.String(), nil)
		if err != nil {
			return errors.New("create BMC session validation request")
		}
		request.Header.Set("X-Auth-Token", token)
		response, err := client.Do(request)
		if err != nil {
			return errors.New("BMC session validation request failed")
		}
		io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		response.Body.Close()
		if method == http.MethodGet && response.StatusCode != http.StatusOK || method == http.MethodDelete && response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent {
			return fmt.Errorf("BMC session %s returned HTTP %d", method, response.StatusCode)
		}
		return nil
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		err = errors.Join(err, sessionRequest(cleanupCtx, http.MethodDelete))
	}()
	return sessionRequest(ctx, http.MethodGet)
}
