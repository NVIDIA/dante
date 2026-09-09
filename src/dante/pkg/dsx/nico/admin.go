// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	reflectionv1alpha "google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

const (
	defaultClientCertificateCommonName = "dante-nico-vm"
	defaultClientCertificateTTL        = time.Hour
	defaultNICoNamespace               = "nico-system"
	defaultVaultNamespace              = "vault"
	defaultVaultPod                    = "vault-0"
	defaultVaultTokenSecret            = "nico-vault-token"
	defaultVaultPKIMount               = "nicoca"
	defaultVaultKVMount                = "secrets"
	defaultVaultClientRole             = "nico-cli-client"
	defaultForgeService                = "nico-api"
	defaultForgeServicePort            = 1079
	defaultForgeServerName             = "nico-api.nico-system.svc.cluster.local"
	forgeServiceName                   = protoreflect.FullName("forge.Forge")
	forgeCreateCredentialMethod        = protoreflect.Name("CreateCredential")
	forgeAdminReadMethod               = protoreflect.Name("GetRouteServers")
	forgeSetDynamicConfigMethod        = protoreflect.Name("SetDynamicConfig")
	forgeDiscoverMachineMethod         = protoreflect.Name("DiscoverMachine")
	forgeGetExpectedMachineLinksMethod = protoreflect.Name("GetAllExpectedMachinesLinked")
	forgeIdentifyMACMethod             = protoreflect.Name("IdentifyMac")
	forgeSetMachineBootOverrideMethod  = protoreflect.Name("SetMachineBootOverride")
	forgeFindMachinesByIDsMethod       = protoreflect.Name("FindMachinesByIds")
	forgeAddExpectedMachineMethod      = protoreflect.Name("AddExpectedMachine")
	forgeUpdateExpectedMachineMethod   = protoreflect.Name("UpdateExpectedMachine")
	forgeDeleteExpectedMachineMethod   = protoreflect.Name("DeleteExpectedMachine")
	forgeAdminForceDeleteMachineMethod = protoreflect.Name("AdminForceDeleteMachine")
	forgeClearSiteExplorationMethod    = protoreflect.Name("ClearSiteExplorationError")
	forgeLockdownMethod                = protoreflect.Name("Lockdown")
	rootBMCByMACCredentialType         = protoreflect.Name("RootBmcByMacAddress")
	createMachinesConfigSetting        = protoreflect.Name("CREATE_MACHINES")
	bmcProxyConfigSetting              = protoreflect.Name("BMC_PROXY")
	noDPUMode                          = protoreflect.Name("NO_DPU")
	fixedBMCIPAllocation               = protoreflect.Name("BMC_IP_ALLOCATION_TYPE_FIXED")
	dpuAgentDiscoveryReporter          = protoreflect.Name("MACHINE_DISCOVERY_REPORTER_DPU_AGENT")
	aarch64MachineArchitecture         = protoreflect.Name("AARCH64")
	forgeEnableLockdownAction          = protoreflect.Name("ENABLE")
)

var (
	vaultPathComponentPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	vaultSerialPattern        = regexp.MustCompile(`^[A-Fa-f0-9:-]+$`)
	macAddressPattern         = regexp.MustCompile(`^(?i:[0-9a-f]{2})(?::(?i:[0-9a-f]{2})){5}$`)
)

type vaultIssueResponse struct {
	Data struct {
		Certificate  string `json:"certificate"`
		PrivateKey   string `json:"private_key"`
		IssuingCA    string `json:"issuing_ca"`
		SerialNumber string `json:"serial_number"`
	} `json:"data"`
}

// DeleteForgeExpectedMachine removes one exactly identified Core Expected
// Machine. It is used only to migrate a legacy DANTE registration that was
// created directly through Forge before REST owned the onboarding workflow.
func (c Client) DeleteForgeExpectedMachine(ctx context.Context, certificate *ClientCertificate, expectedMachineID string) error {
	expectedMachineID = strings.TrimSpace(expectedMachineID)
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if _, err := uuid.Parse(expectedMachineID); err != nil {
		return errors.New("NICo Expected Machine id must be a UUID")
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico forge delete legacy StratumSIM Expected Machine", map[string]any{"expected_machine_id": expectedMachineID})
	}
	return c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		values := map[protoreflect.Name]any{"id": map[protoreflect.Name]any{"value": expectedMachineID}}
		if err := invokeDynamicUnary(callCtx, connection, service, forgeDeleteExpectedMachineMethod, values); err != nil {
			return fmt.Errorf("delete legacy NICo StratumSIM Expected Machine: Forge RPC returned %s: %w", status.Code(err), err)
		}
		return nil
	})
}

// ReconcileSiteExplorerCredentials writes the site-wide BMC rotation target
// and non-empty UEFI defaults that Site Explorer validates before every run.
// Credential payloads are streamed through SSH and kubectl stdin and are never
// placed in a command argument, task log, or task result.
func (c Client) ReconcileSiteExplorerCredentials(req SiteExplorerCredentialsRequest) error {
	req, err := normalizeSiteExplorerCredentialsRequest(req)
	if err != nil {
		return err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico reconcile Site Explorer credentials", map[string]any{
			"paths": []string{
				"machines/bmc/site/root",
				"machines/all_dpus/site_default/uefi-metadata-items/auth",
				"machines/all_hosts/site_default/uefi-metadata-items/auth",
			},
		})
	}
	if !c.remote {
		return errors.New("NICo Site Explorer credential reconciliation requires a remote client")
	}
	payload := func(username, password string) (string, error) {
		encoded, err := json.Marshal(map[string]any{"UsernamePassword": map[string]string{
			"username": username, "password": password,
		}})
		if err != nil {
			return "", err
		}
		return base64.StdEncoding.EncodeToString(encoded), nil
	}
	siteRoot, err := payload(req.SiteRootUsername, req.SiteRootPassword)
	if err != nil {
		return fmt.Errorf("encode NICo site-root credential: %w", err)
	}
	dpuUEFI, err := payload(req.UEFIUsername, req.DPUUEFIPassword)
	if err != nil {
		return fmt.Errorf("encode NICo DPU UEFI credential: %w", err)
	}
	hostUEFI, err := payload(req.UEFIUsername, req.HostUEFIPassword)
	if err != nil {
		return fmt.Errorf("encode NICo host UEFI credential: %w", err)
	}
	script := c.withRemoteKubeconfig(fmt.Sprintf(`
token_data="$(KUBE_FEATURE_WatchListClient=false kubectl get secret %s -n %s -o jsonpath='{.data.token}')"
[ -n "${token_data}" ] || { echo 'NICo Vault token is empty' >&2; exit 1; }
vault_token="$(printf '%%s' "${token_data}" | base64 -d)"
{
  printf '%%s\n' "${vault_token}"
  printf '%%s\n' "${DANTE_NICO_SITE_ROOT_B64}"
  printf '%%s\n' "${DANTE_NICO_DPU_UEFI_B64}"
  printf '%%s\n' "${DANTE_NICO_HOST_UEFI_B64}"
} | KUBE_FEATURE_WatchListClient=false kubectl exec -i -n %s %s -c vault -- sh -eu -c '
  IFS= read -r VAULT_TOKEN
  IFS= read -r site_root
  IFS= read -r dpu_uefi
  IFS= read -r host_uefi
  VAULT_ADDR=https://127.0.0.1:8200
  VAULT_SKIP_VERIFY=true
  export VAULT_TOKEN VAULT_ADDR VAULT_SKIP_VERIFY
  put_credential() {
    printf "%%s" "$1" | base64 -d | vault kv put "$2/$3" - >/dev/null
  }
  put_credential "${site_root}" "$1" machines/bmc/site/root
  put_credential "${dpu_uefi}" "$1" machines/all_dpus/site_default/uefi-metadata-items/auth
  put_credential "${host_uefi}" "$1" machines/all_hosts/site_default/uefi-metadata-items/auth
' sh %s
`, shellQuote(req.TokenSecretName), shellQuote(req.TokenSecretNamespace),
		shellQuote(req.VaultNamespace), shellQuote(req.VaultPod), shellQuote(req.KVMount)))
	if _, err := c.remoteScriptCapture(script, map[string]string{
		"DANTE_NICO_SITE_ROOT_B64": siteRoot,
		"DANTE_NICO_DPU_UEFI_B64":  dpuUEFI,
		"DANTE_NICO_HOST_UEFI_B64": hostUEFI,
	}); err != nil {
		return fmt.Errorf("reconcile NICo Site Explorer credentials: %w", err)
	}
	return nil
}

// CreateClientCertificate issues a short-lived, client-only identity from the
// dedicated NICo CLI PKI role. The Vault token and issued key never appear in
// a command argument, task log, or task result.
func (c Client) CreateClientCertificate(req ClientCertificateRequest) (*ClientCertificate, error) {
	req, err := normalizeClientCertificateRequest(req)
	if err != nil {
		return nil, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("nico create client certificate", map[string]any{
			"common_name": req.CommonName,
			"ttl":         req.TTL.String(),
			"role":        req.Role,
		}); err != nil {
			return nil, err
		}
		return &ClientCertificate{request: req, dryRun: true}, nil
	}
	if !c.remote {
		return nil, errors.New("NICo client certificate issuance requires a remote client")
	}

	script := c.withRemoteKubeconfig(fmt.Sprintf(`
token_data="$(KUBE_FEATURE_WatchListClient=false kubectl get secret %s -n %s -o jsonpath='{.data.token}')"
[ -n "${token_data}" ] || { echo 'NICo Vault token is empty' >&2; exit 1; }
vault_token="$(printf '%%s' "${token_data}" | base64 -d)"
{
  printf '%%s\n' "${vault_token}"
} | KUBE_FEATURE_WatchListClient=false kubectl exec -i -n %s %s -c vault -- sh -eu -c '
  IFS= read -r VAULT_TOKEN
  VAULT_ADDR=https://127.0.0.1:8200
  VAULT_SKIP_VERIFY=true
  export VAULT_TOKEN VAULT_ADDR VAULT_SKIP_VERIFY
  exec "$@"
' sh vault write -format=json %s %s %s
`, shellQuote(req.TokenSecretName), shellQuote(req.TokenSecretNamespace),
		shellQuote(req.VaultNamespace), shellQuote(req.VaultPod),
		shellQuote(req.PKIMount+"/issue/"+req.Role),
		shellQuote("common_name="+req.CommonName), shellQuote("ttl="+strconv.FormatInt(int64(req.TTL/time.Second), 10)+"s")))
	output, err := c.remoteScriptCapture(script, nil)
	if err != nil {
		return nil, fmt.Errorf("issue NICo client certificate: %w", err)
	}
	var response vaultIssueResponse
	if err := json.Unmarshal([]byte(output), &response); err != nil {
		return nil, errors.New("issue NICo client certificate: Vault returned an invalid response")
	}
	certificate := &ClientCertificate{
		certificatePEM: []byte(response.Data.Certificate),
		privateKeyPEM:  []byte(response.Data.PrivateKey),
		issuingCAPEM:   []byte(response.Data.IssuingCA),
		serialNumber:   strings.TrimSpace(response.Data.SerialNumber),
		request:        req,
	}
	if err := validateIssuedClientCertificate(certificate); err != nil {
		certificate.clear()
		return nil, err
	}
	return certificate, nil
}

// RevokeClientCertificate revokes an identity created by
// CreateClientCertificate and clears its in-memory key material.
func (c Client) RevokeClientCertificate(certificate *ClientCertificate) error {
	if certificate == nil {
		return nil
	}
	defer certificate.clear()
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico revoke client certificate", map[string]any{
			"common_name": certificate.request.CommonName,
			"role":        certificate.request.Role,
		})
	}
	if certificate.serialNumber == "" && len(certificate.privateKeyPEM) == 0 {
		return nil
	}
	if !c.remote {
		return errors.New("NICo client certificate revocation requires a remote client")
	}
	if !vaultSerialPattern.MatchString(certificate.serialNumber) {
		return errors.New("NICo client certificate has an invalid Vault serial number")
	}
	req := certificate.request
	script := c.withRemoteKubeconfig(fmt.Sprintf(`
token_data="$(KUBE_FEATURE_WatchListClient=false kubectl get secret %s -n %s -o jsonpath='{.data.token}')"
[ -n "${token_data}" ] || { echo 'NICo Vault token is empty' >&2; exit 1; }
vault_token="$(printf '%%s' "${token_data}" | base64 -d)"
{
  printf '%%s\n' "${vault_token}"
} | KUBE_FEATURE_WatchListClient=false kubectl exec -i -n %s %s -c vault -- sh -eu -c '
  IFS= read -r VAULT_TOKEN
  VAULT_ADDR=https://127.0.0.1:8200
  VAULT_SKIP_VERIFY=true
  export VAULT_TOKEN VAULT_ADDR VAULT_SKIP_VERIFY
  exec "$@"
' sh vault write -format=json %s %s >/dev/null
`, shellQuote(req.TokenSecretName), shellQuote(req.TokenSecretNamespace),
		shellQuote(req.VaultNamespace), shellQuote(req.VaultPod),
		shellQuote(req.PKIMount+"/revoke"), shellQuote("serial_number="+certificate.serialNumber)))
	if _, err := c.remoteScriptCapture(script, nil); err != nil {
		return fmt.Errorf("revoke NICo client certificate: %w", err)
	}
	return nil
}

// ReconcileBMCRootCredentials validates Forge-admin authorization with a
// read-only call, then writes each root BMC credential through Forge's gRPC API.
func (c Client) ReconcileBMCRootCredentials(ctx context.Context, certificate *ClientCertificate, req ForgeAdminRequest) error {
	req, err := normalizeForgeAdminRequest(req)
	if err != nil {
		return err
	}
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		for _, credential := range req.Credentials {
			if err := dante_exec.RecordActionEvent("nico forge create BMC credential", map[string]any{
				"mac_address": credential.MACAddress,
				"username":    credential.Username,
			}); err != nil {
				return err
			}
		}
		return nil
	}
	target := forgeAdminTarget{namespace: req.Namespace, serviceName: req.ServiceName, servicePort: req.ServicePort, serverName: req.ServerName}
	return c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		for _, credential := range req.Credentials {
			values := map[protoreflect.Name]any{
				"credential_type": rootBMCByMACCredentialType,
				"username":        credential.Username,
				"password":        credential.Password,
				"mac_address":     credential.MACAddress,
			}
			if err := invokeDynamicUnary(callCtx, connection, service, forgeCreateCredentialMethod, values); err != nil {
				return fmt.Errorf("reconcile NICo DPU BMC credential for %s: Forge RPC returned %s", credential.MACAddress, status.Code(err))
			}
		}
		return nil
	})
}

// SetSiteExplorerMachineCreation persists and switches the live NICo Machine
// creation mode after the two DANTE VM populations cross their registration
// boundary. The snapshotted configuration is restored by destroy-nico-vms.
func (c Client) SetSiteExplorerMachineCreation(ctx context.Context, certificate *ClientCertificate, enabled bool) error {
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico set Site Explorer machine creation", map[string]any{"enabled": enabled, "persistent": true})
	}
	if err := c.persistSiteExplorerMachineCreation(enabled); err != nil {
		return fmt.Errorf("persist NICo Site Explorer machine creation to %t: %w", enabled, err)
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	return c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		values := map[protoreflect.Name]any{
			"setting": createMachinesConfigSetting,
			"value":   strconv.FormatBool(enabled),
			"expiry":  "60h",
		}
		if err := invokeDynamicUnary(callCtx, connection, service, forgeSetDynamicConfigMethod, values); err != nil {
			return fmt.Errorf("set NICo Site Explorer machine creation to %t: Forge RPC returned %s", enabled, status.Code(err))
		}
		return nil
	})
}

// IsRetryableForgeReadError identifies transient transport failures for
// task-owned, bounded polling of read-only Forge RPCs. It must not be used to
// replay mutations, whose outcome may be unknown after a transport failure.
func IsRetryableForgeReadError(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded || status.Code(err) == codes.Unavailable
}

// SetSiteExplorerBMCProxy points NICo's live Redfish client at a simulator
// proxy. The target is supplied by workspace configuration and never inferred
// from an unrelated task result.
func (c Client) SetSiteExplorerBMCProxy(ctx context.Context, certificate *ClientCertificate, target string) error {
	target = strings.TrimSpace(target)
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if target == "" || strings.ContainsAny(target, " \t\r\n/;") {
		return errors.New("NICo Site Explorer BMC proxy must be a host:port value")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico set Site Explorer BMC proxy", map[string]any{"target": target})
	}
	targetConfig, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	return c.withForgeAdmin(ctx, certificate, targetConfig, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		values := map[protoreflect.Name]any{
			"setting": bmcProxyConfigSetting,
			"value":   target,
			"expiry":  "60h",
		}
		if err := invokeDynamicUnary(callCtx, connection, service, forgeSetDynamicConfigMethod, values); err != nil {
			return fmt.Errorf("set NICo Site Explorer BMC proxy: Forge RPC returned %s: %w", status.Code(err), err)
		}
		return nil
	})
}

// ClearSiteExplorerError resets a failed preingestion state for one BMC after
// its simulator compatibility or credentials have been reconciled.
func (c Client) ClearSiteExplorerError(ctx context.Context, certificate *ClientCertificate, ipAddress string) error {
	ipAddress = strings.TrimSpace(ipAddress)
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if net.ParseIP(ipAddress) == nil {
		return errors.New("NICo Site Explorer error reset requires a valid BMC IP address")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico clear Site Explorer error", map[string]any{"ip_address": ipAddress})
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	return c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		if err := invokeDynamicUnary(callCtx, connection, service, forgeClearSiteExplorationMethod, map[protoreflect.Name]any{"ip_address": ipAddress}); err != nil {
			return fmt.Errorf("clear NICo Site Explorer error for %s: Forge RPC returned %s: %w", ipAddress, status.Code(err), err)
		}
		return nil
	})
}

// EnableSiteExplorerEndpointLockdown asks NICo Forge to bring one discovered
// BMC into the setup state required before Site Explorer will link a Machine.
// The operation is performed through NICo; DANTE does not mutate simulator
// state or NICo persistence directly.
func (c Client) EnableSiteExplorerEndpointLockdown(ctx context.Context, certificate *ClientCertificate, ipAddress string) error {
	ipAddress = strings.TrimSpace(ipAddress)
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if net.ParseIP(ipAddress) == nil {
		return errors.New("NICo Site Explorer lockdown requires a valid BMC IP address")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico enable Site Explorer endpoint lockdown", map[string]any{"ip_address": ipAddress})
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	return c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		values := map[protoreflect.Name]any{
			"bmc_endpoint_request": map[protoreflect.Name]any{"ip_address": ipAddress},
			"action":               forgeEnableLockdownAction,
		}
		if err := invokeDynamicUnary(callCtx, connection, service, forgeLockdownMethod, values); err != nil {
			return fmt.Errorf("enable NICo Site Explorer lockdown for %s: Forge RPC returned %s: %w", ipAddress, status.Code(err), err)
		}
		return nil
	})
}

// EnsureForgeExpectedMachine reconciles an exact Core identity or creates a
// static BMC-backed Expected Machine. It returns only secret-free linkage metadata.
func (c Client) EnsureForgeExpectedMachine(ctx context.Context, certificate *ClientCertificate, req ForgeExpectedMachineRequest) (ExpectedMachineLinkIdentity, bool, error) {
	req.BMCMACAddress = strings.ToLower(strings.TrimSpace(req.BMCMACAddress))
	req.BMCIPAddress = strings.TrimSpace(req.BMCIPAddress)
	req.BMCUsername = strings.TrimSpace(req.BMCUsername)
	req.ChassisSerialNumber = strings.TrimSpace(req.ChassisSerialNumber)
	if certificate == nil {
		return ExpectedMachineLinkIdentity{}, false, errors.New("NICo client certificate is required")
	}
	if !macAddressPattern.MatchString(req.BMCMACAddress) || net.ParseIP(req.BMCIPAddress) == nil || req.BMCUsername == "" || req.BMCPassword == "" || req.ChassisSerialNumber == "" {
		return ExpectedMachineLinkIdentity{}, false, errors.New("NICo Expected Machine requires valid BMC MAC, IP, credentials, and chassis serial")
	}
	target, err := normalizeForgeAdminTarget(req.Namespace, req.ServiceName, req.ServicePort, req.ServerName)
	if err != nil {
		return ExpectedMachineLinkIdentity{}, false, err
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("nico forge ensure StratumSIM Expected Machine", map[string]any{
			"bmc_mac_address": req.BMCMACAddress, "bmc_ip_address": req.BMCIPAddress, "chassis_serial_number": req.ChassisSerialNumber,
		}); err != nil {
			return ExpectedMachineLinkIdentity{}, false, err
		}
		return ExpectedMachineLinkIdentity{ExpectedMachineID: "dry-run-stratumsim-expected", BMCMACAddress: req.BMCMACAddress, ChassisSerialNumber: req.ChassisSerialNumber}, true, nil
	}
	find := func() (ExpectedMachineLinkIdentity, bool, error) {
		links, err := c.GetExpectedMachineLinks(ctx, certificate, ExpectedMachineLinksRequest{
			Namespace: target.namespace, ServiceName: target.serviceName, ServicePort: target.servicePort, ServerName: target.serverName,
		})
		if err != nil {
			return ExpectedMachineLinkIdentity{}, false, err
		}
		matches := make([]LinkedExpectedMachine, 0, 1)
		for _, link := range links {
			if strings.EqualFold(link.BMCMACAddress, req.BMCMACAddress) || link.ChassisSerialNumber == req.ChassisSerialNumber {
				matches = append(matches, link)
			}
		}
		if len(matches) > 1 {
			return ExpectedMachineLinkIdentity{}, false, fmt.Errorf("StratumSIM identity matched %d NICo Expected Machines", len(matches))
		}
		if len(matches) == 0 {
			return ExpectedMachineLinkIdentity{}, false, nil
		}
		match := matches[0]
		if !strings.EqualFold(match.BMCMACAddress, req.BMCMACAddress) || match.ChassisSerialNumber != req.ChassisSerialNumber {
			return ExpectedMachineLinkIdentity{}, false, errors.New("existing NICo Expected Machine does not exactly match the StratumSIM identity")
		}
		return ExpectedMachineLinkIdentity{ExpectedMachineID: match.ExpectedMachineID, BMCMACAddress: match.BMCMACAddress, ChassisSerialNumber: match.ChassisSerialNumber}, true, nil
	}
	if existing, found, err := find(); err != nil {
		return ExpectedMachineLinkIdentity{}, false, err
	} else if found {
		err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
			values := forgeExpectedMachineValues(req)
			values["id"] = map[protoreflect.Name]any{"value": existing.ExpectedMachineID}
			if err := invokeDynamicUnary(callCtx, connection, service, forgeUpdateExpectedMachineMethod, values); err != nil {
				return fmt.Errorf("reconcile NICo StratumSIM Expected Machine: Forge RPC returned %s: %w", status.Code(err), err)
			}
			return nil
		})
		return existing, false, err
	}
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		values := forgeExpectedMachineValues(req)
		if err := invokeDynamicUnary(callCtx, connection, service, forgeAddExpectedMachineMethod, values); err != nil {
			return fmt.Errorf("create NICo StratumSIM Expected Machine: Forge RPC returned %s: %w", status.Code(err), err)
		}
		return nil
	})
	if err != nil {
		return ExpectedMachineLinkIdentity{}, false, err
	}
	created, found, err := find()
	if err != nil {
		return ExpectedMachineLinkIdentity{}, false, err
	}
	if !found || created.ExpectedMachineID == "" {
		return ExpectedMachineLinkIdentity{}, false, errors.New("created NICo StratumSIM Expected Machine was not observable through Forge")
	}
	return created, true, nil
}

func forgeExpectedMachineValues(req ForgeExpectedMachineRequest) map[protoreflect.Name]any {
	return map[protoreflect.Name]any{
		"bmc_mac_address":        req.BMCMACAddress,
		"bmc_username":           req.BMCUsername,
		"bmc_password":           req.BMCPassword,
		"chassis_serial_number":  req.ChassisSerialNumber,
		"dpf_enabled":            false,
		"is_dpf_enabled":         false,
		"bmc_ip_address":         req.BMCIPAddress,
		"bmc_retain_credentials": true,
		"dpu_mode":               noDPUMode,
		"host_nics": []map[protoreflect.Name]any{{
			"mac_address":   StratumSIMHostMACAddress,
			"primary":       true,
			"role":          protoreflect.Name("EXPECTED_INTERFACE_ROLE_HOST"),
			"ip_allocation": protoreflect.Name("EXPECTED_INTERFACE_IP_ALLOCATION_DYNAMIC"),
		}},
		"replace_host_nics":      true,
		"host_lifecycle_profile": map[protoreflect.Name]any{"disable_lockdown": false},
		"bmc_ip_allocation":      fixedBMCIPAllocation,
	}
}

// ForceDeleteForgeMachine removes one verified stale Machine collision through
// NICo Core while preserving BMC interfaces, credentials, and suppressions.
func (c Client) ForceDeleteForgeMachine(ctx context.Context, certificate *ClientCertificate, machineID string) error {
	machineID = strings.TrimSpace(machineID)
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if machineID == "" {
		return errors.New("NICo Machine id is required")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico forge force-delete stale Machine collision", map[string]any{"machine_id": machineID})
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	return c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		values := map[protoreflect.Name]any{
			"host_query": machineID, "delete_interfaces": true,
			"delete_bmc_interfaces": false, "delete_bmc_credentials": false,
			"allow_delete_with_orphaned_dpf_crds": false,
			"delete_bmc_suppressions":             false,
			"delete_retained_boot_interfaces":     false,
		}
		if err := invokeDynamicUnary(callCtx, connection, service, forgeAdminForceDeleteMachineMethod, values); err != nil {
			return fmt.Errorf("force-delete stale NICo Machine %s: Forge RPC returned %s: %w", machineID, status.Code(err), err)
		}
		return nil
	})
}

// GetForgeMachineState returns the current Core lifecycle state for one exact
// Machine. Predicted zero-DPU hosts are intentionally queried by ID because
// they are omitted from Forge's default Machine collection.
func (c Client) GetForgeMachineState(ctx context.Context, certificate *ClientCertificate, machineID string) (string, bool, error) {
	machineID = strings.TrimSpace(machineID)
	if certificate == nil {
		return "", false, errors.New("NICo client certificate is required")
	}
	if machineID == "" {
		return "", false, errors.New("NICo Machine id is required")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("nico forge observe Machine state", map[string]any{"machine_id": machineID}); err != nil {
			return "", false, err
		}
		return "Ready", true, nil
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return "", false, err
	}
	var state string
	var found bool
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		response, callErr := invokeDynamicUnaryResponse(callCtx, connection, service, forgeFindMachinesByIDsMethod, map[protoreflect.Name]any{
			"machine_ids":     []map[protoreflect.Name]any{{"id": machineID}},
			"include_history": false,
		})
		if callErr != nil {
			return fmt.Errorf("observe NICo Machine %s: Forge RPC returned %s: %w", machineID, status.Code(callErr), callErr)
		}
		state, found, callErr = forgeMachineStateFromDynamic(response, machineID)
		return callErr
	})
	return state, found, err
}

// GetExpectedMachineLinks performs one read-only observation of NICo Core's
// Expected Machine linkage table through Forge. When identities are supplied,
// unrelated Core records are omitted from the result.
func (c Client) GetExpectedMachineLinks(ctx context.Context, certificate *ClientCertificate, req ExpectedMachineLinksRequest) ([]LinkedExpectedMachine, error) {
	req, target, err := normalizeExpectedMachineLinksRequest(req)
	if err != nil {
		return nil, err
	}
	if certificate == nil {
		return nil, errors.New("NICo client certificate is required")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		links := make([]LinkedExpectedMachine, 0, len(req.ExpectedMachines))
		for index, expected := range req.ExpectedMachines {
			if err := dante_exec.RecordActionEvent("nico forge observe Expected Machine link", map[string]any{
				"expected_machine_id": expected.ExpectedMachineID,
				"bmc_mac_address":     expected.BMCMACAddress,
			}); err != nil {
				return nil, err
			}
			links = append(links, LinkedExpectedMachine{
				ExpectedMachineID:   expected.ExpectedMachineID,
				MachineID:           fmt.Sprintf("dry-run-core-machine-%d", index+1),
				BMCMACAddress:       expected.BMCMACAddress,
				ChassisSerialNumber: expected.ChassisSerialNumber,
			})
		}
		return links, nil
	}

	var links []LinkedExpectedMachine
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		response, err := invokeDynamicUnaryResponse(callCtx, connection, service, forgeGetExpectedMachineLinksMethod, nil)
		if err != nil {
			return fmt.Errorf("observe NICo Expected Machine links: Forge RPC returned %s: %w", status.Code(err), err)
		}
		links, err = linkedExpectedMachinesFromDynamic(response)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(req.ExpectedMachines) == 0 {
		return links, nil
	}
	requested := make(map[string]struct{}, len(req.ExpectedMachines))
	for _, expected := range req.ExpectedMachines {
		requested[expected.ExpectedMachineID] = struct{}{}
	}
	filtered := make([]LinkedExpectedMachine, 0, len(req.ExpectedMachines))
	for _, link := range links {
		if _, exists := requested[link.ExpectedMachineID]; exists {
			filtered = append(filtered, link)
		}
	}
	return filtered, nil
}

// DiscoverDPUMachines creates the supplied DPUs through Forge's direct
// discovery contract. The response's Machine certificate is deliberately not
// exposed: the real DPU agent immediately repeats discovery against the now
// authorized interface and obtains its own identity.
func (c Client) DiscoverDPUMachines(ctx context.Context, certificate *ClientCertificate, req DPUMachineDiscoveryRequest) ([]DPUMachineDiscoveryResult, error) {
	req, target, err := normalizeDPUMachineDiscoveryRequest(req)
	if err != nil {
		return nil, err
	}
	if certificate == nil {
		return nil, errors.New("NICo client certificate is required")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		results := make([]DPUMachineDiscoveryResult, 0, len(req.Machines))
		for index, machine := range req.Machines {
			if err := dante_exec.RecordActionEvent("nico forge discover DPU Machine", map[string]any{
				"machine_interface_id": machine.MachineInterfaceID,
				"product_serial":       machine.ProductSerial,
				"factory_mac_address":  machine.FactoryMACAddress,
				"create_machine":       true,
			}); err != nil {
				return nil, err
			}
			results = append(results, DPUMachineDiscoveryResult{
				MachineInterfaceID: machine.MachineInterfaceID,
				MachineID:          fmt.Sprintf("dry-run-dpu-machine-%d", index+1),
			})
		}
		return results, nil
	}

	results := make([]DPUMachineDiscoveryResult, 0, len(req.Machines))
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		for _, machine := range req.Machines {
			response, err := invokeDynamicUnaryResponse(callCtx, connection, service, forgeDiscoverMachineMethod, dpuMachineDiscoveryValues(machine))
			if err != nil {
				return fmt.Errorf("discover NICo DPU Machine for interface %s: Forge RPC returned %s: %w", machine.MachineInterfaceID, status.Code(err), err)
			}
			machineID, err := dynamicNestedString(response, "machine_id", "id")
			if err != nil {
				return fmt.Errorf("discover NICo DPU Machine for interface %s: %w", machine.MachineInterfaceID, err)
			}
			interfaceID, err := dynamicNestedString(response, "machine_interface_id", "value")
			if err != nil {
				return fmt.Errorf("discover NICo DPU Machine for interface %s: %w", machine.MachineInterfaceID, err)
			}
			if interfaceID != machine.MachineInterfaceID {
				return fmt.Errorf("discover NICo DPU Machine for interface %s: Forge returned interface %s", machine.MachineInterfaceID, interfaceID)
			}
			results = append(results, DPUMachineDiscoveryResult{MachineInterfaceID: interfaceID, MachineID: machineID})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

// SetMachineBootOverrides resolves each MAC through Forge, then sets the
// supplied iPXE instructions on the corresponding Machine interface.
func (c Client) SetMachineBootOverrides(ctx context.Context, certificate *ClientCertificate, req MachineBootOverrideRequest) error {
	macAddresses, customPXE, err := normalizeMachineBootOverrideRequest(req)
	if err != nil {
		return err
	}
	if certificate == nil {
		return errors.New("NICo client certificate is required")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		for _, macAddress := range macAddresses {
			if err := dante_exec.RecordActionEvent("nico set Machine boot override", map[string]any{"mac_address": macAddress}); err != nil {
				return err
			}
		}
		return nil
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	return c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		for _, macAddress := range macAddresses {
			response, err := invokeDynamicUnaryResponse(callCtx, connection, service, forgeIdentifyMACMethod, map[protoreflect.Name]any{"mac_address": macAddress})
			if err != nil {
				return fmt.Errorf("resolve NICo Machine interface for %s: Forge RPC returned %s: %w", macAddress, status.Code(err), err)
			}
			interfaceID := dynamicOptionalString(response, "primary_key")
			if interfaceID == "" {
				return fmt.Errorf("resolve NICo Machine interface for %s: Forge returned an empty id", macAddress)
			}
			values := map[protoreflect.Name]any{
				"machine_interface_id": map[protoreflect.Name]any{"value": interfaceID},
				"custom_pxe":           customPXE,
			}
			if err := invokeDynamicUnary(callCtx, connection, service, forgeSetMachineBootOverrideMethod, values); err != nil {
				return fmt.Errorf("set NICo DPU boot override for interface %s: Forge RPC returned %s: %w", interfaceID, status.Code(err), err)
			}
		}
		return nil
	})
}

func normalizeMachineBootOverrideRequest(req MachineBootOverrideRequest) ([]string, string, error) {
	customPXE := strings.TrimSpace(req.CustomPXE)
	if customPXE == "" {
		return nil, "", errors.New("NICo boot override requires custom iPXE instructions")
	}
	macAddresses := make([]string, 0, len(req.MACAddresses))
	seen := make(map[string]struct{}, len(req.MACAddresses))
	for _, value := range req.MACAddresses {
		macAddress := strings.ToLower(strings.TrimSpace(value))
		if !macAddressPattern.MatchString(macAddress) {
			return nil, "", errors.New("invalid NICo boot override MAC address")
		}
		if _, exists := seen[macAddress]; exists {
			return nil, "", fmt.Errorf("duplicate NICo boot override MAC address %s", macAddress)
		}
		seen[macAddress] = struct{}{}
		macAddresses = append(macAddresses, macAddress)
	}
	if len(macAddresses) == 0 {
		return nil, "", errors.New("NICo boot override requires at least one MAC address")
	}
	return macAddresses, customPXE, nil
}

func normalizeDPUMachineDiscoveryRequest(req DPUMachineDiscoveryRequest) (DPUMachineDiscoveryRequest, forgeAdminTarget, error) {
	target, err := normalizeForgeAdminTarget(req.Namespace, req.ServiceName, req.ServicePort, req.ServerName)
	if err != nil {
		return req, target, err
	}
	req.Namespace, req.ServiceName, req.ServicePort, req.ServerName = target.namespace, target.serviceName, target.servicePort, target.serverName
	if len(req.Machines) == 0 {
		return req, target, errors.New("at least one NICo DPU Machine discovery is required")
	}
	seenInterfaces := make(map[string]struct{}, len(req.Machines))
	seenSerials := make(map[string]struct{}, len(req.Machines))
	for index := range req.Machines {
		machine := &req.Machines[index]
		machine.MachineInterfaceID = strings.ToLower(strings.TrimSpace(machine.MachineInterfaceID))
		machine.ProductSerial = strings.TrimSpace(machine.ProductSerial)
		machine.BoardSerial = strings.TrimSpace(machine.BoardSerial)
		machine.ChassisSerial = strings.TrimSpace(machine.ChassisSerial)
		machine.FactoryMACAddress = strings.ToLower(strings.TrimSpace(machine.FactoryMACAddress))
		if _, err := uuid.Parse(machine.MachineInterfaceID); err != nil {
			return req, target, errors.New("invalid NICo DPU Machine interface ID")
		}
		if machine.ProductSerial == "" && machine.BoardSerial == "" && machine.ChassisSerial == "" {
			return req, target, errors.New("NICo DPU Machine discovery requires at least one DMI serial")
		}
		if !macAddressPattern.MatchString(machine.FactoryMACAddress) {
			return req, target, errors.New("invalid NICo DPU factory MAC address")
		}
		if _, exists := seenInterfaces[machine.MachineInterfaceID]; exists {
			return req, target, fmt.Errorf("duplicate NICo DPU Machine interface %s", machine.MachineInterfaceID)
		}
		if _, exists := seenSerials[machine.ProductSerial]; machine.ProductSerial != "" && exists {
			return req, target, fmt.Errorf("duplicate NICo DPU product serial %s", machine.ProductSerial)
		}
		seenInterfaces[machine.MachineInterfaceID] = struct{}{}
		seenSerials[machine.ProductSerial] = struct{}{}
	}
	return req, target, nil
}

func normalizeExpectedMachineLinksRequest(req ExpectedMachineLinksRequest) (ExpectedMachineLinksRequest, forgeAdminTarget, error) {
	target, err := normalizeForgeAdminTarget(req.Namespace, req.ServiceName, req.ServicePort, req.ServerName)
	if err != nil {
		return req, target, err
	}
	req.Namespace, req.ServiceName, req.ServicePort, req.ServerName = target.namespace, target.serviceName, target.servicePort, target.serverName
	seen := make(map[string]struct{}, len(req.ExpectedMachines))
	for index := range req.ExpectedMachines {
		expected := &req.ExpectedMachines[index]
		expected.ExpectedMachineID = strings.TrimSpace(expected.ExpectedMachineID)
		expected.BMCMACAddress = strings.ToLower(strings.TrimSpace(expected.BMCMACAddress))
		expected.ChassisSerialNumber = strings.TrimSpace(expected.ChassisSerialNumber)
		if expected.ExpectedMachineID == "" {
			return req, target, errors.New("NICo Expected Machine link observation requires an Expected Machine id")
		}
		if expected.BMCMACAddress != "" && !macAddressPattern.MatchString(expected.BMCMACAddress) {
			return req, target, errors.New("invalid NICo Expected Machine BMC MAC address")
		}
		if _, exists := seen[expected.ExpectedMachineID]; exists {
			return req, target, fmt.Errorf("duplicate NICo Expected Machine id %s", expected.ExpectedMachineID)
		}
		seen[expected.ExpectedMachineID] = struct{}{}
	}
	return req, target, nil
}

func dpuMachineDiscoveryValues(machine DPUMachineDiscovery) map[protoreflect.Name]any {
	return map[protoreflect.Name]any{
		"machine_interface_id": map[protoreflect.Name]any{"value": machine.MachineInterfaceID},
		"info": map[protoreflect.Name]any{
			"machine_type": "aarch64",
			"dmi_data": map[protoreflect.Name]any{
				"board_name": "BlueField-3 DPU", "board_version": "virt-8.2",
				"product_serial": machine.ProductSerial, "board_serial": machine.BoardSerial,
				"chassis_serial": machine.ChassisSerial, "product_name": "BlueField-3 DPU", "sys_vendor": "Nvidia",
			},
			"dpu_info": map[protoreflect.Name]any{
				"part_number": "VM-NICO-DPU", "part_description": "BlueField-3 DPU",
				"product_version": "BlueField-3 DPU", "factory_mac_address": machine.FactoryMACAddress,
				"firmware_version": "32.47.2682", "firmware_date": "2026-01-01",
			},
			"machine_arch": aarch64MachineArchitecture,
			"cpu_info": []map[protoreflect.Name]any{{
				"model": "-", "vendor": "ARM", "sockets": uint32(1), "cores": uint32(4), "threads": uint32(4),
			}},
			"memory_device_groups": []map[protoreflect.Name]any{{
				"size_mb": uint32(4096), "mem_type": "RAM", "count": uint32(1),
			}},
		},
		"create_machine":     true,
		"discovery_reporter": dpuAgentDiscoveryReporter,
	}
}

type forgeAdminTarget struct {
	namespace   string
	serviceName string
	servicePort int
	serverName  string
}

func (c Client) withForgeAdmin(ctx context.Context, certificate *ClientCertificate, target forgeAdminTarget, operation func(context.Context, grpc.ClientConnInterface, protoreflect.ServiceDescriptor) error) error {
	return c.withForgeAdminDeadline(ctx, certificate, target, time.Minute, operation)
}

func (c Client) withForgeAdminDeadline(ctx context.Context, certificate *ClientCertificate, target forgeAdminTarget, timeout time.Duration, operation func(context.Context, grpc.ClientConnInterface, protoreflect.ServiceDescriptor) error) error {
	if !c.remote {
		return errors.New("NICo Forge administration requires a remote client")
	}
	if len(certificate.certificatePEM) == 0 || len(certificate.privateKeyPEM) == 0 || len(certificate.issuingCAPEM) == 0 {
		return errors.New("NICo client certificate is empty or has already been revoked")
	}

	remoteHost, err := c.resolveServiceClusterIP(target.namespace, target.serviceName)
	if err != nil {
		return err
	}
	forward, err := dante_ssh.StartLocalForward(c.sshClient, dante_ssh.LocalForwardRequest{
		LocalHost: "127.0.0.1", LocalPort: 0, RemoteHost: remoteHost, RemotePort: target.servicePort,
	})
	if err != nil {
		return fmt.Errorf("start NICo Forge API forward: %w", err)
	}
	defer forward.Close()

	tlsCertificate, err := tls.X509KeyPair(certificate.certificatePEM, certificate.privateKeyPEM)
	if err != nil {
		return errors.New("load NICo client certificate: invalid certificate or private key")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certificate.issuingCAPEM) {
		return errors.New("load NICo client certificate: invalid issuing CA")
	}
	connection, err := grpc.NewClient(forward.LocalAddr(), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{tlsCertificate},
		RootCAs:      roots,
		ServerName:   target.serverName,
		MinVersion:   tls.VersionTLS12,
	})))
	if err != nil {
		return fmt.Errorf("create NICo Forge API client: %w", err)
	}
	defer connection.Close()

	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	files, err := loadReflectionFiles(callCtx, connection, string(forgeServiceName))
	if err != nil {
		return fmt.Errorf("inspect NICo Forge API: %w", err)
	}
	service, err := reflectedService(files, forgeServiceName)
	if err != nil {
		return err
	}
	if err := invokeDynamicUnary(callCtx, connection, service, forgeAdminReadMethod, nil); err != nil {
		return fmt.Errorf("validate NICo Forge-admin access: %w", err)
	}
	return operation(callCtx, connection, service)
}

func normalizeClientCertificateRequest(req ClientCertificateRequest) (ClientCertificateRequest, error) {
	if req.CommonName = strings.TrimSpace(req.CommonName); req.CommonName == "" {
		req.CommonName = defaultClientCertificateCommonName
	}
	if req.TTL == 0 {
		req.TTL = defaultClientCertificateTTL
	}
	if req.TokenSecretName = strings.TrimSpace(req.TokenSecretName); req.TokenSecretName == "" {
		req.TokenSecretName = defaultVaultTokenSecret
	}
	if req.TokenSecretNamespace = strings.TrimSpace(req.TokenSecretNamespace); req.TokenSecretNamespace == "" {
		req.TokenSecretNamespace = defaultNICoNamespace
	}
	if req.VaultNamespace = strings.TrimSpace(req.VaultNamespace); req.VaultNamespace == "" {
		req.VaultNamespace = defaultVaultNamespace
	}
	if req.VaultPod = strings.TrimSpace(req.VaultPod); req.VaultPod == "" {
		req.VaultPod = defaultVaultPod
	}
	if req.PKIMount = strings.TrimSpace(req.PKIMount); req.PKIMount == "" {
		req.PKIMount = defaultVaultPKIMount
	}
	if req.Role = strings.TrimSpace(req.Role); req.Role == "" {
		req.Role = defaultVaultClientRole
	}
	if req.TTL < time.Minute || req.TTL > 12*time.Hour {
		return req, errors.New("NICo client certificate TTL must be between one minute and 12 hours")
	}
	for name, value := range map[string]string{
		"common name": req.CommonName, "token secret name": req.TokenSecretName,
		"token secret namespace": req.TokenSecretNamespace, "Vault namespace": req.VaultNamespace,
		"Vault pod": req.VaultPod, "Vault PKI mount": req.PKIMount, "Vault role": req.Role,
	} {
		pattern := vaultPathComponentPattern
		if name == "token secret name" || strings.Contains(strings.ToLower(name), "namespace") || name == "Vault pod" {
			pattern = kubernetesNamePattern
		}
		if !pattern.MatchString(value) {
			return req, fmt.Errorf("invalid NICo client certificate %s", name)
		}
	}
	return req, nil
}

func normalizeSiteExplorerCredentialsRequest(req SiteExplorerCredentialsRequest) (SiteExplorerCredentialsRequest, error) {
	if req.TokenSecretName = strings.TrimSpace(req.TokenSecretName); req.TokenSecretName == "" {
		req.TokenSecretName = defaultVaultTokenSecret
	}
	if req.TokenSecretNamespace = strings.TrimSpace(req.TokenSecretNamespace); req.TokenSecretNamespace == "" {
		req.TokenSecretNamespace = defaultNICoNamespace
	}
	if req.VaultNamespace = strings.TrimSpace(req.VaultNamespace); req.VaultNamespace == "" {
		req.VaultNamespace = defaultVaultNamespace
	}
	if req.VaultPod = strings.TrimSpace(req.VaultPod); req.VaultPod == "" {
		req.VaultPod = defaultVaultPod
	}
	if req.KVMount = strings.TrimSpace(req.KVMount); req.KVMount == "" {
		req.KVMount = defaultVaultKVMount
	}
	for name, value := range map[string]string{
		"token secret name": req.TokenSecretName, "token secret namespace": req.TokenSecretNamespace,
		"Vault namespace": req.VaultNamespace, "Vault pod": req.VaultPod,
	} {
		if !kubernetesNamePattern.MatchString(value) {
			return req, fmt.Errorf("invalid NICo Site Explorer credential %s", name)
		}
	}
	if !vaultPathComponentPattern.MatchString(req.KVMount) {
		return req, errors.New("invalid NICo Site Explorer credential Vault KV mount")
	}
	req.SiteRootUsername = strings.TrimSpace(req.SiteRootUsername)
	req.UEFIUsername = strings.TrimSpace(req.UEFIUsername)
	if req.SiteRootUsername == "" || req.SiteRootPassword == "" || req.UEFIUsername == "" || req.DPUUEFIPassword == "" || req.HostUEFIPassword == "" {
		return req, errors.New("NICo Site Explorer credentials require non-empty usernames and passwords")
	}
	return req, nil
}

func normalizeForgeAdminRequest(req ForgeAdminRequest) (ForgeAdminRequest, error) {
	target, err := normalizeForgeAdminTarget(req.Namespace, req.ServiceName, req.ServicePort, req.ServerName)
	if err != nil {
		return req, err
	}
	req.Namespace, req.ServiceName, req.ServicePort, req.ServerName = target.namespace, target.serviceName, target.servicePort, target.serverName
	if len(req.Credentials) == 0 {
		return req, errors.New("at least one NICo BMC credential is required")
	}
	seen := make(map[string]struct{}, len(req.Credentials))
	for index := range req.Credentials {
		credential := &req.Credentials[index]
		credential.MACAddress = strings.ToLower(strings.TrimSpace(credential.MACAddress))
		credential.Username = strings.TrimSpace(credential.Username)
		if !macAddressPattern.MatchString(credential.MACAddress) {
			return req, errors.New("invalid NICo BMC credential MAC address")
		}
		if credential.Username == "" || credential.Password == "" {
			return req, fmt.Errorf("NICo BMC credential for %s requires a username and password", credential.MACAddress)
		}
		if _, exists := seen[credential.MACAddress]; exists {
			return req, fmt.Errorf("duplicate NICo BMC credential for %s", credential.MACAddress)
		}
		seen[credential.MACAddress] = struct{}{}
	}
	return req, nil
}

func normalizeForgeAdminTarget(namespace, serviceName string, servicePort int, serverName string) (forgeAdminTarget, error) {
	if namespace = strings.TrimSpace(namespace); namespace == "" {
		namespace = defaultNICoNamespace
	}
	if serviceName = strings.TrimSpace(serviceName); serviceName == "" {
		serviceName = defaultForgeService
	}
	if servicePort == 0 {
		servicePort = defaultForgeServicePort
	}
	if serverName = strings.TrimSpace(serverName); serverName == "" {
		serverName = defaultForgeServerName
	}
	target := forgeAdminTarget{namespace: namespace, serviceName: serviceName, servicePort: servicePort, serverName: serverName}
	if !kubernetesNamePattern.MatchString(namespace) || !kubernetesNamePattern.MatchString(serviceName) {
		return target, errors.New("invalid NICo Forge service name or namespace")
	}
	if servicePort < 1 || servicePort > 65535 {
		return target, errors.New("NICo Forge service port must be between 1 and 65535")
	}
	if serverName == "" || strings.ContainsAny(serverName, " /\\") {
		return target, errors.New("invalid NICo Forge TLS server name")
	}
	return target, nil
}

func validateIssuedClientCertificate(certificate *ClientCertificate) error {
	if certificate == nil || len(certificate.certificatePEM) == 0 || len(certificate.privateKeyPEM) == 0 || len(certificate.issuingCAPEM) == 0 {
		return errors.New("issue NICo client certificate: Vault response omitted certificate material")
	}
	keyPair, err := tls.X509KeyPair(certificate.certificatePEM, certificate.privateKeyPEM)
	if err != nil || len(keyPair.Certificate) == 0 {
		return errors.New("issue NICo client certificate: Vault returned invalid certificate material")
	}
	leaf, err := x509.ParseCertificate(keyPair.Certificate[0])
	if err != nil {
		return errors.New("issue NICo client certificate: Vault returned an invalid leaf certificate")
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return errors.New("issue NICo client certificate: Vault returned a certificate outside its validity window")
	}
	if leaf.IsCA {
		return errors.New("issue NICo client certificate: Vault returned a CA certificate instead of a client identity")
	}
	if leaf.Subject.CommonName != certificate.request.CommonName {
		return errors.New("issue NICo client certificate: Vault returned an unexpected common name")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certificate.issuingCAPEM) {
		return errors.New("issue NICo client certificate: Vault returned an invalid issuing CA")
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return errors.New("issue NICo client certificate: certificate does not verify against the issuing CA")
	}
	clientAuthAllowed := len(leaf.ExtKeyUsage) == 0
	for _, usage := range leaf.ExtKeyUsage {
		if usage == x509.ExtKeyUsageClientAuth || usage == x509.ExtKeyUsageAny {
			clientAuthAllowed = true
		}
	}
	if !clientAuthAllowed {
		return errors.New("issue NICo client certificate: Vault certificate does not permit client authentication")
	}
	if !vaultSerialPattern.MatchString(certificate.serialNumber) {
		return errors.New("issue NICo client certificate: Vault returned an invalid serial number")
	}
	return nil
}

func (certificate *ClientCertificate) clear() {
	if certificate == nil {
		return
	}
	clear(certificate.certificatePEM)
	clear(certificate.privateKeyPEM)
	clear(certificate.issuingCAPEM)
	certificate.certificatePEM = nil
	certificate.privateKeyPEM = nil
	certificate.issuingCAPEM = nil
	certificate.serialNumber = ""
	if certificate.stratumSIMHost != nil {
		certificate.stratumSIMHost.certificate.clear()
		certificate.stratumSIMHost = nil
	}
}

func (c Client) resolveServiceClusterIP(namespace, service string) (string, error) {
	script := c.withRemoteKubeconfig(fmt.Sprintf(
		"KUBE_FEATURE_WatchListClient=false kubectl get service %s -n %s -o jsonpath='{.spec.clusterIP}'\n",
		shellQuote(service), shellQuote(namespace)))
	output, err := c.remoteScriptCapture(script, nil)
	if err != nil {
		return "", fmt.Errorf("resolve NICo Forge service: %w", err)
	}
	address := strings.TrimSpace(output)
	if address == "" || strings.EqualFold(address, "none") {
		return "", errors.New("resolve NICo Forge service: service has no routable ClusterIP")
	}
	return address, nil
}

func loadReflectionFiles(ctx context.Context, connection grpc.ClientConnInterface, symbol string) (*protoregistry.Files, error) {
	stream, err := reflectionv1alpha.NewServerReflectionClient(connection).ServerReflectionInfo(ctx)
	if err != nil {
		return nil, err
	}
	defer stream.CloseSend()

	files := make(map[string]*descriptorpb.FileDescriptorProto)
	pending := []reflectionQuery{{symbol: symbol}}
	queriedFiles := make(map[string]struct{})
	for len(pending) > 0 {
		query := pending[0]
		pending = pending[1:]
		request := &reflectionv1alpha.ServerReflectionRequest{}
		if query.symbol != "" {
			request.MessageRequest = &reflectionv1alpha.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: query.symbol}
		} else {
			if _, exists := queriedFiles[query.filename]; exists {
				continue
			}
			queriedFiles[query.filename] = struct{}{}
			request.MessageRequest = &reflectionv1alpha.ServerReflectionRequest_FileByFilename{FileByFilename: query.filename}
		}
		if err := stream.Send(request); err != nil {
			return nil, err
		}
		response, err := stream.Recv()
		if err != nil {
			return nil, err
		}
		if reflectionErr := response.GetErrorResponse(); reflectionErr != nil {
			return nil, fmt.Errorf("server reflection failed with code %d: %s", reflectionErr.ErrorCode, reflectionErr.ErrorMessage)
		}
		fileResponse := response.GetFileDescriptorResponse()
		if fileResponse == nil {
			return nil, errors.New("server reflection returned no file descriptors")
		}
		for _, encoded := range fileResponse.FileDescriptorProto {
			file := &descriptorpb.FileDescriptorProto{}
			if err := proto.Unmarshal(encoded, file); err != nil {
				return nil, errors.New("server reflection returned an invalid file descriptor")
			}
			if file.GetName() == "" {
				return nil, errors.New("server reflection returned an unnamed file descriptor")
			}
			files[file.GetName()] = file
		}
		for _, file := range files {
			for _, dependency := range file.Dependency {
				if _, exists := files[dependency]; !exists {
					pending = append(pending, reflectionQuery{filename: dependency})
				}
			}
		}
	}
	set := &descriptorpb.FileDescriptorSet{File: make([]*descriptorpb.FileDescriptorProto, 0, len(files))}
	for _, file := range files {
		set.File = append(set.File, file)
	}
	registry, err := protodesc.NewFiles(set)
	if err != nil {
		return nil, fmt.Errorf("link reflected protobuf descriptors: %w", err)
	}
	return registry, nil
}

type reflectionQuery struct {
	symbol   string
	filename string
}

func reflectedService(files *protoregistry.Files, name protoreflect.FullName) (protoreflect.ServiceDescriptor, error) {
	descriptor, err := files.FindDescriptorByName(name)
	if err != nil {
		return nil, fmt.Errorf("NICo Forge service is unavailable: %w", err)
	}
	service, ok := descriptor.(protoreflect.ServiceDescriptor)
	if !ok {
		return nil, errors.New("reflected NICo Forge symbol is not a service")
	}
	return service, nil
}

func invokeDynamicUnary(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, methodName protoreflect.Name, values map[protoreflect.Name]any) error {
	_, err := invokeDynamicUnaryResponse(ctx, connection, service, methodName, values)
	return err
}

func invokeDynamicUnaryResponse(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, methodName protoreflect.Name, values map[protoreflect.Name]any) (*dynamicpb.Message, error) {
	method := service.Methods().ByName(methodName)
	if method == nil {
		return nil, fmt.Errorf("NICo Forge method %s is unavailable", methodName)
	}
	request := dynamicpb.NewMessage(method.Input())
	if err := setDynamicMessageFields(request, values); err != nil {
		return nil, fmt.Errorf("build NICo Forge %s request: %w", methodName, err)
	}
	response := dynamicpb.NewMessage(method.Output())
	fullMethod := "/" + string(service.FullName()) + "/" + string(method.Name())
	if err := connection.Invoke(ctx, fullMethod, request, response); err != nil {
		return nil, err
	}
	return response, nil
}

func setDynamicMessageFields(message *dynamicpb.Message, values map[protoreflect.Name]any) error {
	for name, value := range values {
		field := message.Descriptor().Fields().ByName(name)
		if field == nil {
			return fmt.Errorf("message %s is missing field %s", message.Descriptor().FullName(), name)
		}
		if field.IsList() {
			items, ok := value.([]map[protoreflect.Name]any)
			if !ok || field.Kind() != protoreflect.MessageKind {
				return fmt.Errorf("field %s.%s requires a message list", message.Descriptor().FullName(), name)
			}
			list := message.Mutable(field).List()
			for _, item := range items {
				nested := dynamicpb.NewMessage(field.Message())
				if err := setDynamicMessageFields(nested, item); err != nil {
					return err
				}
				list.Append(protoreflect.ValueOfMessage(nested))
			}
			continue
		}
		switch typed := value.(type) {
		case protoreflect.Name:
			if field.Kind() != protoreflect.EnumKind {
				return fmt.Errorf("field %s.%s is not an enum", message.Descriptor().FullName(), name)
			}
			enumValue := field.Enum().Values().ByName(typed)
			if enumValue == nil {
				return fmt.Errorf("field %s.%s does not support enum value %s", message.Descriptor().FullName(), name, typed)
			}
			message.Set(field, protoreflect.ValueOfEnum(enumValue.Number()))
		case string:
			if field.Kind() != protoreflect.StringKind {
				return fmt.Errorf("field %s.%s is not a string", message.Descriptor().FullName(), name)
			}
			message.Set(field, protoreflect.ValueOfString(typed))
		case bool:
			if field.Kind() != protoreflect.BoolKind {
				return fmt.Errorf("field %s.%s is not a bool", message.Descriptor().FullName(), name)
			}
			message.Set(field, protoreflect.ValueOfBool(typed))
		case uint32:
			if field.Kind() != protoreflect.Uint32Kind {
				return fmt.Errorf("field %s.%s is not a uint32", message.Descriptor().FullName(), name)
			}
			message.Set(field, protoreflect.ValueOfUint32(typed))
		case map[protoreflect.Name]any:
			if field.Kind() != protoreflect.MessageKind {
				return fmt.Errorf("field %s.%s is not a message", message.Descriptor().FullName(), name)
			}
			nested := dynamicpb.NewMessage(field.Message())
			if err := setDynamicMessageFields(nested, typed); err != nil {
				return err
			}
			message.Set(field, protoreflect.ValueOfMessage(nested))
		default:
			return fmt.Errorf("field %s.%s has an unsupported value", message.Descriptor().FullName(), name)
		}
	}
	return nil
}

func dynamicNestedString(message *dynamicpb.Message, outerName, innerName protoreflect.Name) (string, error) {
	outer := message.Descriptor().Fields().ByName(outerName)
	if outer == nil || outer.Kind() != protoreflect.MessageKind || !message.Has(outer) {
		return "", fmt.Errorf("invalid Forge response: omitted %s", outerName)
	}
	nested := message.Get(outer).Message()
	inner := nested.Descriptor().Fields().ByName(innerName)
	if inner == nil || inner.Kind() != protoreflect.StringKind {
		return "", fmt.Errorf("invalid Forge response: field %s omitted %s", outerName, innerName)
	}
	value := strings.TrimSpace(nested.Get(inner).String())
	if value == "" {
		return "", fmt.Errorf("invalid Forge response: field %s.%s was empty", outerName, innerName)
	}
	return value, nil
}

func linkedExpectedMachinesFromDynamic(message *dynamicpb.Message) ([]LinkedExpectedMachine, error) {
	field := message.Descriptor().Fields().ByName("expected_machines")
	if field == nil || !field.IsList() || field.Kind() != protoreflect.MessageKind {
		return nil, errors.New("invalid Forge Expected Machine link response: omitted expected_machines")
	}
	list := message.Get(field).List()
	links := make([]LinkedExpectedMachine, 0, list.Len())
	seen := make(map[string]struct{}, list.Len())
	for index := 0; index < list.Len(); index++ {
		item := list.Get(index).Message()
		expectedMachineID, err := dynamicOptionalNestedString(item, "expected_machine_id", "value")
		if err != nil {
			return nil, err
		}
		machineID, err := dynamicOptionalNestedString(item, "machine_id", "id")
		if err != nil {
			return nil, err
		}
		if expectedMachineID != "" {
			if _, exists := seen[expectedMachineID]; exists {
				return nil, fmt.Errorf("duplicate Expected Machine link %s returned by Forge", expectedMachineID)
			}
			seen[expectedMachineID] = struct{}{}
		}
		links = append(links, LinkedExpectedMachine{
			ExpectedMachineID:       expectedMachineID,
			MachineID:               machineID,
			BMCMACAddress:           strings.ToLower(dynamicOptionalString(item, "bmc_mac_address")),
			ChassisSerialNumber:     dynamicOptionalString(item, "chassis_serial_number"),
			MachineInterfaceID:      dynamicOptionalString(item, "interface_id"),
			ExploredEndpointAddress: dynamicOptionalString(item, "explored_endpoint_address"),
		})
	}
	return links, nil
}

func forgeMachineStateFromDynamic(message *dynamicpb.Message, machineID string) (string, bool, error) {
	field := message.Descriptor().Fields().ByName("machines")
	if field == nil || !field.IsList() || field.Kind() != protoreflect.MessageKind {
		return "", false, errors.New("Forge Machine response omitted machines")
	}
	list := message.Get(field).List()
	if list.Len() == 0 {
		return "", false, nil
	}
	if list.Len() != 1 {
		return "", false, fmt.Errorf("Forge returned %d Machines for exact id %s", list.Len(), machineID)
	}
	machine := list.Get(0).Message()
	observedID, err := dynamicOptionalNestedString(machine, "id", "id")
	if err != nil {
		return "", false, err
	}
	if observedID != machineID {
		return "", false, fmt.Errorf("Forge returned Machine %s for exact id %s", observedID, machineID)
	}
	return dynamicOptionalString(machine, "state"), true, nil
}

func dynamicOptionalString(message protoreflect.Message, name protoreflect.Name) string {
	field := message.Descriptor().Fields().ByName(name)
	if field == nil || field.Kind() != protoreflect.StringKind || !message.Has(field) {
		return ""
	}
	return strings.TrimSpace(message.Get(field).String())
}

func dynamicOptionalNestedString(message protoreflect.Message, outerName, innerName protoreflect.Name) (string, error) {
	outer := message.Descriptor().Fields().ByName(outerName)
	if outer == nil {
		return "", nil
	}
	if outer.Kind() != protoreflect.MessageKind {
		return "", fmt.Errorf("invalid Forge response: field %s is not a message", outerName)
	}
	if !message.Has(outer) {
		return "", nil
	}
	nested := message.Get(outer).Message()
	inner := nested.Descriptor().Fields().ByName(innerName)
	if inner == nil || inner.Kind() != protoreflect.StringKind {
		return "", fmt.Errorf("invalid Forge response: field %s omitted %s", outerName, innerName)
	}
	return strings.TrimSpace(nested.Get(inner).String()), nil
}
