// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"bytes"
	"context"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const stratumSIMNativeNetwork = "dante-host-inband"
const stratumSIMBootInterface = "host-boot"

//go:embed stratumsim_network.py
var stratumSIMNetworkScript string

// ErrStratumSIMNativeRelayBound identifies the native relay runtime retaining
// its UDP socket after a failed exchange. A task retry alone cannot release it.
var ErrStratumSIMNativeRelayBound = errors.New("native StratumSIM DHCP relay socket is still bound")

var errStratumSIMNativeLeaseExpired = errors.New("native StratumSIM DHCP lease expired")

// RestartStratumSIMNativeRelay replaces only the owned simulator pod. It does
// not change network configuration or delete any NICo machine or interface.
// The next integration attempt restores the empty native profile normally.
func (c Client) RestartStratumSIMNativeRelay(namespace, service string) error {
	if !validKubernetesName(namespace) || !validKubernetesName(service) {
		return fmt.Errorf("native relay recovery requires exact Kubernetes identities")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico restart owned StratumSIM DHCP relay", map[string]any{"namespace": namespace, "service": service})
	}
	if !c.remote {
		return fmt.Errorf("native relay recovery requires the remote Spark client")
	}
	config, _ := json.Marshal(map[string]any{"action": "restart-relay", "namespace": namespace, "service": service})
	_, err := c.RemoteScriptCapture(c.WithRemoteKubeconfig("python3 -c "+nico.ShellQuote(stratumSIMNetworkScript)+" "+nico.ShellQuote(string(config))), nil)
	return err
}

// EnsureStratumSIMRedfishProfile restores only an empty simulator after a pod
// replacement. Never overwrite a native lease catalog or foreign equipment.
func (c Client) EnsureStratumSIMRedfishProfile(endpoint, label string, port int) error {
	if !validKubernetesName(label) || port < 1 || port > 65535 {
		return fmt.Errorf("invalid StratumSIM Redfish profile identity")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico reconcile empty StratumSIM Redfish profile", map[string]any{"label": label})
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var simulators struct {
		Simulators []struct {
			Label string `json:"label"`
		} `json:"simulators"`
		Total int `json:"total_simulators"`
	}
	if err := stratumSIMNativeRead(ctx, endpoint, "/api/v1/simulators", &simulators); err != nil {
		return err
	}
	if len(simulators.Simulators) != 0 || simulators.Total != 0 {
		if len(simulators.Simulators) != 1 || simulators.Total != 1 || simulators.Simulators[0].Label != label {
			return fmt.Errorf("refusing to change a foreign StratumSIM equipment catalog")
		}
		return nil
	}
	var catalog struct {
		Networks []json.RawMessage `json:"networks"`
	}
	if err := stratumSIMNativeRead(ctx, endpoint, "/api/v1/management-networks", &catalog); err != nil {
		return err
	}
	if len(catalog.Networks) != 0 {
		return fmt.Errorf("refusing to replace an existing native StratumSIM network catalog")
	}
	configuration, err := stratumSIMNICoConfiguration(StratumSIMRequest{EnableRedfish: true, RedfishLabel: label, RedfishType: defaultStratumSIMRedfishType, RedfishPort: port})
	if err != nil {
		return err
	}
	if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodPost, "/api/v1/config/load", json.RawMessage(configuration), nil); err != nil {
		return err
	}
	return stratumSIMNativeJSON(ctx, endpoint, http.MethodPost, "/api/v1/deployments/current/start", nil, nil)
}

// A Service port-forward can still target the old pod after rollout completes.
// Retry only observations while its monitor reconnects; POSTs are never replayed.
func stratumSIMNativeRead(ctx context.Context, endpoint, path string, target any) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		err := stratumSIMNativeJSON(ctx, endpoint, http.MethodGet, path, nil, target)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for native StratumSIM API after rollout (%v): %w", err, ctx.Err())
		case <-ticker.C:
		}
	}
}

// StratumSIMNativeNetworkRequest configures only the dedicated simulator lab.
// Native DHCP owns address acquisition; DANTE does not manufacture leases.
type StratumSIMNativeNetworkRequest struct {
	SystemUUID         string   `json:"system_uuid"`
	Endpoint           string   `json:"-"`
	Namespace          string   `json:"namespace"`
	Service            string   `json:"service"`
	Label              string   `json:"label"`
	CIDR               string   `json:"cidr"`
	Gateway            string   `json:"gateway"`
	TransitCIDR        string   `json:"transit_cidr"`
	BMCIPAddress       string   `json:"bmc_ip"`
	BMCMACAddress      string   `json:"bmc_mac"`
	RedfishPort        int      `json:"redfish_port"`
	NetworkName        string   `json:"network_name,omitempty"`
	DomainBMCIPAddress string   `json:"-"`
	DatasetSHA256      string   `json:"dataset_sha256,omitempty"`
	HostMACs           []string `json:"host_macs,omitempty"`
	DHCPProxyScript    string   `json:"dhcp_proxy_script,omitempty"`
}

func stratumSIMNetworkName(req StratumSIMNativeNetworkRequest) string {
	if req.NetworkName != "" {
		return req.NetworkName
	}
	return stratumSIMNativeNetwork
}

type StratumSIMNativeLease struct {
	Equipment string `json:"equipment"`
	Interface string `json:"interface"`
	Network   string `json:"network"`
	MAC       string `json:"mac"`
	Address   string `json:"address"`
	State     string `json:"state"`
	Source    string `json:"source"`
	ExpiresAt string `json:"expires_at"`
}

func validateStratumSIMNativeNetwork(req StratumSIMNativeNetworkRequest) error {
	if _, err := uuid.Parse(req.SystemUUID); err != nil {
		return fmt.Errorf("native StratumSIM PXE requires the observed system UUID")
	}
	endpoint, err := url.Parse(req.Endpoint)
	if err != nil || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		(endpoint.Hostname() != "127.0.0.1" && endpoint.Hostname() != "localhost" && endpoint.Hostname() != "::1") {
		return fmt.Errorf("native simulator API must use the private loopback endpoint")
	}
	for _, value := range []string{req.Namespace, req.Service, req.Label} {
		if !validKubernetesName(value) {
			return fmt.Errorf("native StratumSIM network requires exact Kubernetes identities")
		}
	}
	prefix, err := netip.ParsePrefix(req.CIDR)
	if err != nil || !prefix.Addr().Is4() || prefix != prefix.Masked() || prefix.Bits() < 20 || prefix.Bits() > 28 {
		return fmt.Errorf("native StratumSIM host CIDR must be a canonical IPv4 /20 through /28")
	}
	gateway, err := netip.ParseAddr(req.Gateway)
	if err != nil || gateway != prefix.Addr().Next() {
		return fmt.Errorf("native StratumSIM gateway must be the first usable host address")
	}
	transit, err := netip.ParsePrefix(req.TransitCIDR)
	if err != nil || !transit.Addr().Is4() || !transit.Addr().IsLinkLocalUnicast() || transit != transit.Masked() || transit.Bits() != 30 || transit.Overlaps(prefix) {
		return fmt.Errorf("native StratumSIM transit must be a disjoint canonical link-local IPv4 /30 to avoid MicroK8s certificate-triggered restarts")
	}
	bmc, err := netip.ParseAddr(req.BMCIPAddress)
	if err != nil || !bmc.Is4() || prefix.Contains(bmc) || transit.Contains(bmc) || !nico.ValidMACAddress(req.BMCMACAddress) {
		return fmt.Errorf("native StratumSIM network must preserve a distinct BMC identity")
	}
	if req.RedfishPort < 1 || req.RedfishPort > 65535 {
		return fmt.Errorf("invalid native Redfish port")
	}
	return nil
}

// PrepareStratumSIMNativeNetworking preserves the primary CNI network, adds a
// scoped Multus transit, and declares the host network through Forge's API.
func (c Client) PrepareStratumSIMNativeNetworking(ctx context.Context, certificate *ClientCertificate, req StratumSIMNativeNetworkRequest) error {
	if err := validateStratumSIMNativeNetwork(req); err != nil {
		return err
	}
	if certificate == nil {
		return fmt.Errorf("native networking requires a Forge certificate")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico prepare native StratumSIM networking", map[string]any{"namespace": req.Namespace, "cidr": req.CIDR, "transit_cidr": req.TransitCIDR})
	}
	if !c.remote {
		return fmt.Errorf("native networking requires the remote Spark client")
	}
	// Reject conflicts in NICo's logical networks before changing any simulator
	// resources, including networks that are not routed on this host.
	observed, err := c.GetForgeNetworkSegments(ctx, certificate)
	if err != nil {
		return err
	}
	var inventory map[string]json.RawMessage
	if err = json.Unmarshal(observed, &inventory); err != nil {
		return err
	}
	if _, err = stratumSIMNetworkExists(inventory["network_segments"], req); err != nil {
		return err
	}
	config, _ := json.Marshal(req)
	output, err := c.RemoteScriptCapture(c.WithRemoteKubeconfig("python3 -c "+nico.ShellQuote(stratumSIMNetworkScript)+" "+nico.ShellQuote(string(config))), nil)
	if err != nil {
		return fmt.Errorf("prepare native simulator transit: %w", err)
	}
	var endpoints struct {
		DHCP string `json:"dhcp"`
		PXE  string `json:"pxe"`
	}
	if err = json.Unmarshal([]byte(strings.TrimSpace(output)), &endpoints); err != nil {
		return fmt.Errorf("decode native simulator endpoints: %w", err)
	}
	if net.ParseIP(endpoints.DHCP) == nil || net.ParseIP(endpoints.PXE) == nil {
		return fmt.Errorf("native simulator endpoints must be IP addresses")
	}
	if err = c.ensureStratumSIMForgeNetwork(ctx, certificate, req); err != nil {
		return err
	}
	profile := stratumSIMNativeProfile(req, endpoints.DHCP, endpoints.PXE)
	// Native catalog presence is checked before loading: never reset a healthy
	// lease/session on ordinary polling or a matching rerun.
	var catalog struct {
		Networks []struct {
			Label string `json:"label"`
			CIDR  string `json:"cidr"`
		} `json:"networks"`
	}
	if err = stratumSIMNativeRead(ctx, req.Endpoint, "/api/v1/management-networks", &catalog); err != nil {
		return err
	}
	for _, network := range catalog.Networks {
		if network.Label == stratumSIMNativeNetwork {
			if network.CIDR != req.CIDR {
				return fmt.Errorf("existing native host network CIDR differs; refusing to reload")
			}
			return nil
		}
	}
	if len(catalog.Networks) != 0 {
		return fmt.Errorf("refusing to replace a nonempty foreign StratumSIM network catalog")
	}
	if err = stratumSIMNativeJSON(ctx, req.Endpoint, http.MethodPost, "/api/v1/config/load", profile, nil); err != nil {
		return err
	}
	return stratumSIMNativeJSON(ctx, req.Endpoint, http.MethodPost, "/api/v1/deployments/current/start", nil, nil)
}

func stratumSIMNativeProfile(req StratumSIMNativeNetworkRequest, _ string, pxe string) map[string]any {
	return map[string]any{"name": "nico-redfish", "version": "0.2", "description": "DANTE-owned NICo native network and Redfish simulation",
		"management_networks": []any{
			map[string]any{"label": "dante-bmc", "cidr": req.BMCIPAddress + "/32", "family": "ipv4", "host_network": map[string]any{"mode": "disabled"}},
			map[string]any{"label": stratumSIMNativeNetwork, "cidr": req.CIDR, "gateway": req.Gateway, "family": "ipv4", "mtu": 1500,
				"host_network": map[string]any{"mode": "managed", "linux": map[string]any{"backend": "rtnetlink_local_route", "route_device": "lo", "apply_on_startup": true, "cleanup_on_shutdown": true}},
				"dhcp_service": map[string]any{"type": "external", "backend": map[string]any{"type": "udp_relay", "server_address": "127.0.0.1", "server_port": 1067, "giaddr": req.Gateway, "relay_bind": net.JoinHostPort(req.Gateway, "67"), "response_timeout_ms": 3000, "retries": 3, "max_concurrent": 1, "rate_limit_per_sec": 1}, "safety": map[string]any{"enabled": true, "allow_server_addresses": []string{"127.0.0.1"}, "dry_run": false}}},
		},
		"equipment": []any{map[string]any{"label": req.Label, "name": "NICo StratumSIM DGX H100", "type": "dgx-h100",
			"management_interfaces": []any{
				map[string]any{"id": "bmc", "kind": "bmc", "network": "dante-bmc", "mac": req.BMCMACAddress, "assignment": map[string]any{"type": "static", "address": req.BMCIPAddress, "prefix": 32}},
				map[string]any{"id": stratumSIMBootInterface, "kind": "boot", "network": stratumSIMNativeNetwork, "mac": StratumSIMHostMACAddress, "assignment": map[string]any{"type": "dhcp", "vendor_class": "HTTPClient:Arch:00016:UNDI:003001"}, "pxe": map[string]any{"enabled": true, "uuid": req.SystemUUID, "boot_method": "http", "architecture_code": 16, "buildarch": "x86_64", "undi_major": 3, "undi_minor": 1, "boot_script_url_template": "http://" + net.JoinHostPort(pxe, "8080") + "/api/v0/pxe/boot?buildarch={buildarch}", "client_ip_source": "assigned_ip"}},
			}, "protocols": []any{map[string]any{"type": "Redfish", "address": "0.0.0.0", "port": req.RedfishPort, "management_interface": "bmc"}},
		}}}
}

func (c Client) ensureStratumSIMForgeNetwork(ctx context.Context, cert *ClientCertificate, req StratumSIMNativeNetworkRequest) error {
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	return c.withForgeAdmin(ctx, cert, target, func(ctx context.Context, conn grpc.ClientConnInterface, svc protoreflect.ServiceDescriptor) error {
		ids, err := invokeStratumSIMHostJSON(ctx, conn, svc, "FindNetworkSegmentIds", map[string]any{})
		if err != nil {
			return err
		}
		all, err := invokeStratumSIMHostJSON(ctx, conn, svc, "FindNetworkSegmentsByIds", ids)
		if err != nil {
			return err
		}
		exists, err := stratumSIMNetworkExists(all["network_segments"], req)
		if err != nil || exists {
			return err
		}
		domainAddress := req.BMCIPAddress
		if req.DomainBMCIPAddress != "" {
			domainAddress = req.DomainBMCIPAddress
		}
		domainID, err := stratumSIMBMCNetworkDomain(all["network_segments"], domainAddress)
		if err != nil {
			return err
		}
		domains, err := invokeStratumSIMHostJSON(ctx, conn, svc, "FindDomain", map[string]any{"id": map[string]any{"value": domainID}})
		if err != nil {
			return err
		}
		request, err := stratumSIMForgeNetworkCreation(domains["domains"], req)
		if err != nil {
			return err
		}
		if request["subdomain_id"].(map[string]any)["value"] != domainID {
			return fmt.Errorf("NICo domain lookup returned an unexpected identity")
		}
		_, err = invokeStratumSIMHostJSON(ctx, conn, svc, "CreateNetworkSegment", request)
		return err
	})
}

// Reuse the exact BMC network's domain, not a reverse-DNS zone or an arbitrary
// first domain. NICo can legitimately have several domains in one lab.
func stratumSIMBMCNetworkDomain(data json.RawMessage, bmcIP string) (string, error) {
	address, err := netip.ParseAddr(bmcIP)
	if err != nil {
		return "", err
	}
	var networks []struct {
		Config struct {
			SubdomainID struct {
				Value string `json:"value"`
			} `json:"subdomain_id"`
			Prefixes []struct {
				Prefix string `json:"prefix"`
			} `json:"prefixes"`
		} `json:"config"`
	}
	if err = json.Unmarshal(data, &networks); err != nil {
		return "", err
	}
	var domains []string
	for _, network := range networks {
		for _, value := range network.Config.Prefixes {
			prefix, err := netip.ParsePrefix(value.Prefix)
			if err != nil {
				return "", err
			}
			if prefix.Contains(address) {
				domains = append(domains, network.Config.SubdomainID.Value)
				break
			}
		}
	}
	if len(domains) != 1 {
		return "", fmt.Errorf("native StratumSIM network requires exactly one NICo network containing the BMC address, found %d", len(domains))
	}
	if _, err = uuid.Parse(domains[0]); err != nil {
		return "", fmt.Errorf("NICo BMC network has no valid domain link")
	}
	return domains[0], nil
}

// NICo's DHCP record view requires a domain link even for a host-inband
// segment. Require an exact, live domain lookup before creating the segment.
func stratumSIMForgeNetworkCreation(data json.RawMessage, req StratumSIMNativeNetworkRequest) (map[string]any, error) {
	var domains []struct {
		ID struct {
			Value string `json:"value"`
		} `json:"id"`
	}
	if err := json.Unmarshal(data, &domains); err != nil {
		return nil, err
	}
	if len(domains) != 1 {
		return nil, fmt.Errorf("native StratumSIM host network requires exactly one NICo domain, found %d", len(domains))
	}
	if _, err := uuid.Parse(domains[0].ID.Value); err != nil {
		return nil, fmt.Errorf("native StratumSIM host network domain has no valid ID")
	}
	return map[string]any{"name": stratumSIMNetworkName(req), "segment_type": "HOST_INBAND", "subdomain_id": map[string]any{"value": domains[0].ID.Value}, "mtu": 1500, "prefixes": []any{map[string]any{"prefix": req.CIDR, "gateway": req.Gateway, "reserve_first": 5}}}, nil
}

func stratumSIMNetworkExists(data json.RawMessage, req StratumSIMNativeNetworkRequest) (bool, error) {
	var networks []struct {
		Name   string `json:"name"`
		Config struct {
			SubdomainID struct {
				Value string `json:"value"`
			} `json:"subdomain_id"`
			Type     string `json:"segment_type"`
			Prefixes []struct {
				Prefix  string `json:"prefix"`
				Gateway string `json:"gateway"`
			} `json:"prefixes"`
		} `json:"config"`
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &networks); err != nil {
			return false, err
		}
	}
	wanted, _ := netip.ParsePrefix(req.CIDR)
	for _, network := range networks {
		for _, p := range network.Config.Prefixes {
			existing, err := netip.ParsePrefix(p.Prefix)
			if err != nil {
				return false, err
			}
			if existing.Overlaps(wanted) {
				if network.Name == stratumSIMNetworkName(req) && network.Config.Type == "HOST_INBAND" && p.Prefix == req.CIDR && p.Gateway == req.Gateway && len(network.Config.Prefixes) == 1 {
					if _, err := uuid.Parse(network.Config.SubdomainID.Value); err != nil {
						return false, fmt.Errorf("existing DANTE host network has no valid NICo domain link; DHCP cannot work; supported lab recovery is required")
					}
					return true, nil
				}
				return false, fmt.Errorf("native host CIDR overlaps existing Forge network %q", network.Name)
			}
		}
		if network.Name == stratumSIMNetworkName(req) {
			return false, fmt.Errorf("existing DANTE host network has a different prefix")
		}
	}
	return false, nil
}

// EnsureStratumSIMNativeLease obtains evidence only from the native DHCP API.
func (c Client) EnsureStratumSIMNativeLease(ctx context.Context, endpoint, label, cidr string) (StratumSIMNativeLease, error) {
	return c.EnsureStratumSIMNativeHostLease(ctx, endpoint, label, cidr, stratumSIMNativeNetwork, StratumSIMHostMACAddress)
}

// EnsureStratumSIMNativeHostLease supports independent dataset hosts while
// requiring native DHCP evidence for the exact label, network and MAC.
func (c Client) EnsureStratumSIMNativeHostLease(ctx context.Context, endpoint, label, cidr, network, mac string) (StratumSIMNativeLease, error) {
	if !validKubernetesName(label) || !validKubernetesName(network) || !nico.ValidMACAddress(mac) {
		return StratumSIMNativeLease{}, fmt.Errorf("native DHCP requires an exact simulator label, network and host MAC")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return StratumSIMNativeLease{Equipment: label, Interface: stratumSIMBootInterface, Network: network, MAC: mac, Address: "198.18.0.5", State: "dhcp_bound", Source: "external_dhcp"}, dante_exec.RecordActionEvent("nico native StratumSIM DHCP", nil)
	}
	var leases struct {
		Leases []StratumSIMNativeLease `json:"leases"`
	}
	if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodGet, "/api/v1/management-networks/"+network+"/leases", nil, &leases); err != nil {
		return StratumSIMNativeLease{}, err
	}
	for _, lease := range leases.Leases {
		if lease.Equipment == label && lease.Interface == stratumSIMBootInterface && lease.State == "dhcp_bound" {
			err := validateStratumSIMNativeHostLease(lease, label, cidr, network, mac)
			if !errors.Is(err, errStratumSIMNativeLeaseExpired) {
				return lease, err
			}
		}
	}
	var renewed struct {
		Accepted bool                  `json:"accepted"`
		Lease    StratumSIMNativeLease `json:"lease"`
		Reason   string                `json:"reason"`
	}
	if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodPost, "/api/v1/simulators/"+label+"/management-interfaces/"+stratumSIMBootInterface+"/dhcp/renew", nil, &renewed); err != nil {
		return renewed.Lease, err
	}
	if !renewed.Accepted {
		if strings.Contains(renewed.Reason, "Address already in use (os error 98)") {
			return renewed.Lease, fmt.Errorf("%w: %s", ErrStratumSIMNativeRelayBound, renewed.Reason)
		}
		return renewed.Lease, fmt.Errorf("native StratumSIM DHCP failed: %s", renewed.Reason)
	}
	return renewed.Lease, validateStratumSIMNativeHostLease(renewed.Lease, label, cidr, network, mac)
}

func validateStratumSIMNativeLease(lease StratumSIMNativeLease, label, cidr string) error {
	return validateStratumSIMNativeHostLease(lease, label, cidr, stratumSIMNativeNetwork, StratumSIMHostMACAddress)
}

func validateStratumSIMNativeHostLease(lease StratumSIMNativeLease, label, cidr, network, mac string) error {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return err
	}
	address, err := netip.ParseAddr(lease.Address)
	if err != nil || !prefix.Contains(address) || lease.Equipment != label || lease.Interface != stratumSIMBootInterface || lease.Network != network || !strings.EqualFold(lease.MAC, mac) || lease.State != "dhcp_bound" || lease.Source != "external_dhcp" {
		return fmt.Errorf("native DHCP lease does not match the exact simulator host/network")
	}
	expiry, err := time.Parse(time.RFC3339, lease.ExpiresAt)
	if err != nil {
		return fmt.Errorf("native DHCP lease has no valid expiry evidence")
	}
	if !expiry.After(time.Now()) {
		return errStratumSIMNativeLeaseExpired
	}
	return nil
}

// A validation rejection is distinct from transport/authentication failures.
// Dataset Scout can recheck Core state after this rejection, never after an
// arbitrary API error, because Core may have switched to tenant PXE meanwhile.
type stratumSIMNativePXERejection struct {
	state, reason string
}

func (e *stratumSIMNativePXERejection) Error() string {
	return fmt.Sprintf("native PXE did not validate: state=%q reason=%q", e.state, e.reason)
}

func (c Client) ValidateStratumSIMNativePXE(ctx context.Context, endpoint, label string) error {
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico native StratumSIM PXE validation", nil)
	}
	var response struct {
		Accepted bool `json:"accepted"`
		Boot     struct {
			State string `json:"state"`
		} `json:"boot"`
		Reason string `json:"reason"`
	}
	if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodPost, "/api/v1/simulators/"+label+"/management-interfaces/"+stratumSIMBootInterface+"/pxe/validate", nil, &response); err != nil {
		return err
	}
	if !response.Accepted || response.Boot.State != "boot_fetch_validated" {
		return &stratumSIMNativePXERejection{state: response.Boot.State, reason: response.Reason}
	}
	return nil
}

func stratumSIMNativeJSON(ctx context.Context, endpoint, method, path string, body, target any) error {
	for attempt := 0; ; attempt++ {
		err := stratumSIMNativeJSONWithLimits(ctx, endpoint, method, path, body, target, 30*time.Second, 4<<20)
		var networkError net.Error
		transient := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || (errors.As(err, &networkError) && networkError.Timeout())
		if err == nil || method != http.MethodGet || !transient || attempt >= 2 || ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 250 * time.Millisecond):
		}
	}
}

func stratumSIMNativeJSONWithLimits(ctx context.Context, endpoint, method, path string, body, target any, timeout time.Duration, responseLimit int64) error {
	base, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(endpoint, "/")+path, nil)
	if err != nil {
		return err
	}
	host := base.URL.Hostname()
	if (host != "127.0.0.1" && host != "localhost" && host != "::1") || (base.URL.Scheme != "http" && base.URL.Scheme != "https") || base.URL.User != nil {
		return fmt.Errorf("native simulator API must use the private loopback endpoint")
	}
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		base.Body = io.NopCloser(bytes.NewReader(data))
		base.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("native simulator API redirect refused") }}
	response, err := client.Do(base)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return &stratumSIMNativeHTTPError{method: method, path: path, status: response.StatusCode}
	}
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
		Error   json.RawMessage `json:"error"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, responseLimit)).Decode(&envelope); err != nil {
		return err
	}
	if !envelope.Success {
		return fmt.Errorf("native StratumSIM %s reported failure", path)
	}
	if target != nil {
		return json.Unmarshal(envelope.Data, target)
	}
	return nil
}

// Preserve the existing error text while allowing dataset reads to distinguish
// temporary service failures from authorization or invalid-resource responses.
type stratumSIMNativeHTTPError struct {
	method, path string
	status       int
}

func (e *stratumSIMNativeHTTPError) Error() string {
	return fmt.Sprintf("native StratumSIM %s %s returned HTTP %d", e.method, e.path, e.status)
}
