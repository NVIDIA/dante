// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nvke creates an NVKE common-services cluster (CSC) on a simulated
// site's csc-host guest with `nvkectl bootstrap site`, the path production
// CSCs use instead of Tier-0. The workflow's SSH target is the outer host; the
// guest is reached through the site's vm CLI, inside the dsx-site host
// container when the site runs in one.
package nvke

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	nvke_types "github.com/nvidia/dante/src/dante/pkg/dsx/nvke/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/pinned"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

//go:embed provision.sh
var provisionSource string

// provisionScript is the script with the pinned-download helpers.
var provisionScript = pinned.With(provisionSource)

type (
	ProvisionResult = nvke_types.ProvisionResult
	DestroyResult   = nvke_types.DestroyResult
	Tool            = nvke_types.Tool
)

// States that Report returns.
const (
	StatePresent = nvke_types.StatePresent
	StateAbsent  = nvke_types.StateAbsent
)

const (
	// DefaultK8sVersion and DefaultCNIVersion are the versions the NVKE node
	// image v0.22.0 carries.
	DefaultK8sVersion = "1.36.3"
	DefaultCNIName    = "ovn-kubernetes"
	DefaultCNIVersion = "2.4.2"
	// maxOIDCProviders is the limit nvkectl's site spec accepts.
	maxOIDCProviders = 5
	// waitSlice is how long one wait call holds an SSH session.
	waitSlice = 600
)

var (
	dnsLabel     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	k8sVersion   = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	sha256Hex    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	imageRef     = regexp.MustCompile(`^[a-z0-9][a-z0-9.:_/-]*[a-z0-9]((:[A-Za-z0-9_][A-Za-z0-9._-]{0,127})|(@sha256:[0-9a-f]{64})|(:[A-Za-z0-9_][A-Za-z0-9._-]{0,127}@sha256:[0-9a-f]{64}))$`)
	memoryQty    = regexp.MustCompile(`^[0-9]+(Ki|Mi|Gi|Ti)?$`)
	toolName     = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,63}$`)
	envName      = regexp.MustCompile(`^NVKECTL_[A-Z0-9_]+$`)
	containerRef = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	userName     = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)
)

// requiredTools must be on the guest's PATH (the staged bin/ first) before
// the bootstrap starts.
var requiredTools = []string{"nvkectl", "kind", "clusterctl", "nerdctl", "helm", "kubectl"}

// ProvisionRequest describes the cluster and how to reach its one node.
type ProvisionRequest struct {
	// HostContainer is the dsx-site host container's name; empty when the
	// site's userland runs on the host itself.
	HostContainer string
	Operator      string
	Guest         string
	GuestDir      string
	Dir           string

	ClusterName          string
	NodeName             string
	NodeIP               string
	K8sVersion           string
	CNIName              string
	CNIVersion           string
	PodCIDR              string
	ServiceCIDR          string
	EtcdEncryption       bool
	SystemReservedMemory string
	TrustDomain          string
	OIDCProviders        []map[string]any

	MaxPods    int
	DataVolume bool

	NVKEControllerImage      string
	ProvisionedProviderImage string
	// ArtifactsDir is a directory on the target with nvke.json (schema
	// dsx-site-nvke-artifacts/v1, written by deploy-dsx-site with
	// csc_host_image nvke): nvkectl and the controller and provider images
	// as docker archives. The images are loaded into the guest and
	// side-loaded by nvkectl; they fill the image settings that are empty.
	ArtifactsDir  string
	Tools         []Tool
	RegistryHost  string
	RegistryUser  string
	RegistryToken string
	Env           map[string]string

	TimeoutMinutes       int
	KeepBootstrapCluster bool
	RetryFailed          bool

	// HostRoutes are site CIDRs that the target routes through the host
	// container's address, so host-side clients reach the cluster's API. They
	// need HostContainer.
	HostRoutes []string
}

// KubeconfigPath is where the admin kubeconfig lands on the target.
func (r ProvisionRequest) KubeconfigPath() string {
	return path.Join(r.Dir, r.ClusterName+".kubeconfig")
}

// CAPath is where the cluster's root CA lands on the target.
func (r ProvisionRequest) CAPath() string { return path.Join(r.Dir, r.ClusterName+"-ca.crt") }

// EncryptionKeyPath is where a copy of the etcd encryption key lands on the target.
func (r ProvisionRequest) EncryptionKeyPath() string {
	return path.Join(r.Dir, r.ClusterName+"-etcd-encryption-key.json")
}

func validDir(label, dir string) error {
	if !path.IsAbs(dir) || path.Clean(dir) != dir || dir == "/" || strings.ContainsAny(dir, " \t\r\n\x00'\"$`\\") {
		return fmt.Errorf("%s must be a clean absolute path without spaces or shell metacharacters", label)
	}
	return nil
}

func validCIDR(label, value string) error {
	for _, part := range strings.Split(value, ",") {
		if _, err := netip.ParsePrefix(strings.TrimSpace(part)); err != nil {
			return fmt.Errorf("%s %q is not a CIDR", label, value)
		}
	}
	return nil
}

// ValidateProvision checks a request without connecting to the host. nvkectl
// validates the full site spec again with --dry-run before it starts.
func ValidateProvision(req ProvisionRequest) error {
	if req.HostContainer != "" && !containerRef.MatchString(req.HostContainer) {
		return fmt.Errorf("host container %q is not a container name", req.HostContainer)
	}
	if req.Operator == "root" || !userName.MatchString(req.Operator) {
		return fmt.Errorf("operator %q is not a non-root user name", req.Operator)
	}
	if !dnsLabel.MatchString(req.Guest) {
		return fmt.Errorf("guest %q is not a VM name", req.Guest)
	}
	if err := validDir("guest_dir", req.GuestDir); err != nil {
		return err
	}
	if err := validDir("dir", req.Dir); err != nil {
		return err
	}
	if !dnsLabel.MatchString(req.ClusterName) || len(req.ClusterName) > 63 {
		return fmt.Errorf("cluster name %q is not a DNS label", req.ClusterName)
	}
	if req.NodeName != "" && !dnsLabel.MatchString(req.NodeName) {
		return fmt.Errorf("node name %q is not a DNS label", req.NodeName)
	}
	if a, err := netip.ParseAddr(req.NodeIP); err != nil || !a.Is4() {
		return fmt.Errorf("node IP %q is not an IPv4 address", req.NodeIP)
	}
	if !k8sVersion.MatchString(req.K8sVersion) {
		return fmt.Errorf("k8s version %q must be a plain version such as %s", req.K8sVersion, DefaultK8sVersion)
	}
	if req.CNIName != "" && req.CNIName != DefaultCNIName {
		return fmt.Errorf("cni name %q is not supported; nvkectl installs %s", req.CNIName, DefaultCNIName)
	}
	if err := validCIDR("pod CIDR", req.PodCIDR); err != nil {
		return err
	}
	if err := validCIDR("service CIDR", req.ServiceCIDR); err != nil {
		return err
	}
	if req.TrustDomain != "" && (!regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`).MatchString(req.TrustDomain) || len(req.TrustDomain) > 253) {
		return fmt.Errorf("trust domain %q is not a DNS name", req.TrustDomain)
	}
	if req.CNIVersion != "" && !k8sVersion.MatchString(req.CNIVersion) {
		return fmt.Errorf("cni version %q must be a plain version such as %s", req.CNIVersion, DefaultCNIVersion)
	}
	if req.SystemReservedMemory != "" && !memoryQty.MatchString(req.SystemReservedMemory) {
		return fmt.Errorf("system reserved memory %q is not a quantity such as 4Gi", req.SystemReservedMemory)
	}
	if req.MaxPods < 0 || req.MaxPods > 1000 {
		return fmt.Errorf("max pods must be 0 (kubelet's default) to 1000")
	}
	if err := validateOIDC(req); err != nil {
		return err
	}
	if req.ArtifactsDir != "" {
		if err := validDir("artifacts_dir", req.ArtifactsDir); err != nil {
			return err
		}
	}
	for label, ref := range map[string]string{"nvke_controller_image": req.NVKEControllerImage, "provisioned_provider_image": req.ProvisionedProviderImage} {
		if strings.TrimSpace(ref) == "" {
			if req.ArtifactsDir != "" {
				continue
			}
			return fmt.Errorf("%s is required unless artifacts_dir names deploy-dsx-site's NVKE artifacts", label)
		}
		if !imageRef.MatchString(ref) {
			return fmt.Errorf("%s %q is not an image reference with a tag or digest", label, ref)
		}
	}
	seen := map[string]bool{}
	for i, tool := range req.Tools {
		if !toolName.MatchString(tool.Name) || seen[tool.Name] {
			return fmt.Errorf("tools[%d]: name %q is invalid or repeated", i, tool.Name)
		}
		seen[tool.Name] = true
		if u, err := url.Parse(tool.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "file") || u.Path == "" || u.User != nil {
			return fmt.Errorf("tools[%d] %s: url must be http(s) or file://, without credentials", i, tool.Name)
		}
		if !sha256Hex.MatchString(tool.SHA256) {
			return fmt.Errorf("tools[%d] %s: sha256 must be 64 lowercase hex digits", i, tool.Name)
		}
		switch tool.Archive {
		case "", "nerdctl-full":
		case "tar":
			if tool.Member == "" || strings.HasPrefix(tool.Member, "/") || strings.Contains(tool.Member, "..") {
				return fmt.Errorf("tools[%d] %s: archive tar needs a relative member", i, tool.Name)
			}
		default:
			return fmt.Errorf("tools[%d] %s: archive must be empty, nerdctl-full or tar", i, tool.Name)
		}
	}
	if (req.RegistryUser == "") != (req.RegistryToken == "") || (req.RegistryUser != "" && req.RegistryHost == "") {
		return fmt.Errorf("registry login needs registry_host, registry_user and registry_token together")
	}
	if strings.ContainsAny(req.RegistryHost+req.RegistryUser, " \t\r\n'\"$`\\") {
		return fmt.Errorf("registry host and user must not contain spaces or shell metacharacters")
	}
	for name := range req.Env {
		if !envName.MatchString(name) {
			return fmt.Errorf("env %q: only NVKECTL_* variables are passed to nvkectl", name)
		}
	}
	if req.TimeoutMinutes < 5 || req.TimeoutMinutes > 240 {
		return fmt.Errorf("timeout must be 5 to 240 minutes")
	}
	return validateRoutes(req.HostContainer, req.HostRoutes)
}

func validateRoutes(hostContainer string, routes []string) error {
	if len(routes) > 0 && hostContainer == "" {
		return fmt.Errorf("host_routes needs host_container: the routes point at the host container's address")
	}
	for _, r := range routes {
		p, err := netip.ParsePrefix(r)
		if err != nil || !p.Addr().Is4() || p.Masked() != p || p.Bits() < 8 {
			return fmt.Errorf("host route %q is not an IPv4 network CIDR of /8 or longer", r)
		}
	}
	return nil
}

func validateOIDC(req ProvisionRequest) error {
	if len(req.OIDCProviders) > maxOIDCProviders {
		return fmt.Errorf("at most %d OIDC providers are allowed", maxOIDCProviders)
	}
	for i, p := range req.OIDCProviders {
		for _, key := range []string{"name", "issuerURL", "usernameClaim", "caBundle"} {
			if s, _ := p[key].(string); strings.TrimSpace(s) == "" {
				return fmt.Errorf("oidc_providers[%d]: %s is required", i, key)
			}
		}
		if _, ok := p["usernamePrefix"]; !ok {
			return fmt.Errorf("oidc_providers[%d]: usernamePrefix is required (\"\" keeps the claim unchanged)", i)
		}
		if a, ok := p["audiences"].([]any); !ok || len(a) == 0 {
			return fmt.Errorf("oidc_providers[%d]: audiences must be a non-empty list", i)
		}
		if u, err := url.Parse(p["issuerURL"].(string)); err != nil || u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("oidc_providers[%d]: issuerURL must be an https URL", i)
		}
	}
	return nil
}

type specNode struct {
	Name            string `json:"name"`
	IP              string `json:"ip"`
	TPMEKThumbprint string `json:"tpmEkThumbprint,omitempty"`
}

type specKubelet struct {
	SystemReservedMemory string `json:"systemReservedMemory,omitempty"`
}

type specCluster struct {
	Nodes          []specNode       `json:"nodes"`
	K8sVersion     string           `json:"k8sVersion"`
	CNIName        string           `json:"cniName"`
	CNIVersion     string           `json:"cniVersion,omitempty"`
	PodCIDR        string           `json:"podCidr"`
	ServiceCIDR    string           `json:"serviceCidr"`
	EtcdEncryption bool             `json:"etcdEncryption"`
	KubeletConfig  *specKubelet     `json:"kubeletConfig,omitempty"`
	OIDCProviders  []map[string]any `json:"oidcProviders,omitempty"`
}

type specSpire struct {
	TrustDomain string `json:"trustDomain,omitempty"`
	UpstreamCA  bool   `json:"upstreamCA"`
}

type siteSpec struct {
	ClusterName string      `json:"clusterName"`
	Cluster     specCluster `json:"cluster"`
	Spire       specSpire   `json:"spire"`
}

// SiteSpec renders nvkectl's site spec (JSON, which its YAML loader reads) for
// a one-node provisioned-provider cluster. The SPIRE server chains to an
// upstream CA that the bootstrap creates in the guest unless one is there.
func SiteSpec(req ProvisionRequest, nodeName, tpmEK string) ([]byte, error) {
	if !dnsLabel.MatchString(nodeName) {
		return nil, fmt.Errorf("node name %q is not a DNS label", nodeName)
	}
	if tpmEK != "" && !sha256Hex.MatchString(tpmEK) {
		return nil, fmt.Errorf("TPM endorsement key thumbprint %q is not 64 lowercase hex digits", tpmEK)
	}
	cni := req.CNIName
	if cni == "" {
		cni = DefaultCNIName
	}
	spec := siteSpec{
		ClusterName: req.ClusterName,
		Cluster: specCluster{
			Nodes:      []specNode{{Name: nodeName, IP: req.NodeIP, TPMEKThumbprint: tpmEK}},
			K8sVersion: req.K8sVersion, CNIName: cni, CNIVersion: req.CNIVersion,
			PodCIDR: req.PodCIDR, ServiceCIDR: req.ServiceCIDR, EtcdEncryption: req.EtcdEncryption,
			OIDCProviders: req.OIDCProviders,
		},
		Spire: specSpire{TrustDomain: req.TrustDomain, UpstreamCA: true},
	}
	if req.SystemReservedMemory != "" {
		spec.Cluster.KubeletConfig = &specKubelet{SystemReservedMemory: req.SystemReservedMemory}
	}
	return json.MarshalIndent(spec, "", "  ")
}

// Placeholders the start phase replaces with the side-loaded image names
// when the images come from artifacts_dir.
const (
	controllerPlaceholder = "@artifacts:controller@"
	providerPlaceholder   = "@artifacts:capiProvisioned@"
)

// EffectiveTrustDomain is trust_domain, or <cluster>.nvke.local. nvkectl's
// own default would not match the nodes' SPIRE agents.
func EffectiveTrustDomain(req ProvisionRequest) string {
	if req.TrustDomain != "" {
		return req.TrustDomain
	}
	return req.ClusterName + ".nvke.local"
}

// BootstrapArgs is the nvkectl command line, without the site spec path.
func BootstrapArgs(req ProvisionRequest) []string {
	controller, provider := req.NVKEControllerImage, req.ProvisionedProviderImage
	if controller == "" {
		controller = controllerPlaceholder
	}
	if provider == "" {
		provider = providerPlaceholder
	}
	args := []string{
		"--nvke-controller-image", controller,
		"--provisioned-provider-image", provider,
		"--timeout", strconv.Itoa(req.TimeoutMinutes) + "m",
	}
	if req.KeepBootstrapCluster {
		args = append(args, "--keep-bootstrap-cluster")
	}
	return args
}

// PlannedProvision returns the paths a request produces.
func PlannedProvision(req ProvisionRequest) ProvisionResult {
	return ProvisionResult{
		ClusterName: req.ClusterName, KubeconfigPath: req.KubeconfigPath(), CAPath: req.CAPath(),
		APIEndpoint: "https://" + req.NodeIP + ":6443", NodeName: req.NodeName, NodeIP: req.NodeIP,
		EncryptionKeyPath: req.EncryptionKeyPath(), SiteSpecPath: path.Join(req.GuestDir, "site.yaml"),
		HostRoutes: append([]string(nil), req.HostRoutes...),
	}
}

// Remote runs a script on the target host. Each call may use a new SSH
// session, so a dropped connection costs one call, not the bootstrap.
type Remote interface {
	Run(ctx context.Context, script string, env map[string]string) ([]byte, error)
}

// Dialer opens an SSH session to the target and returns a closer.
type Dialer func() (dante_ssh.Client, func(), error)

type dialingRemote struct{ dial Dialer }

func (r dialingRemote) Run(ctx context.Context, script string, env map[string]string) ([]byte, error) {
	client, closeFn, err := r.dial()
	if err != nil {
		return nil, err
	}
	defer closeFn()
	return dante_ssh.RunSupervisedScriptStreamingWithEnv(ctx, client, script, env)
}

// Client provisions NVKE clusters through one target host.
type Client struct {
	DryRun bool
	remote Remote
	// sleep and maxTransportRetries are replaceable in tests.
	sleep               func(time.Duration)
	maxTransportRetries int
}

// NewClient dials a fresh SSH session for every remote step. Dry-run follows
// the process execution mode.
func NewClient(dial Dialer) Client {
	return Client{DryRun: dante_exec.DefaultExecMode == "dry-run", remote: dialingRemote{dial: dial}, sleep: time.Sleep, maxTransportRetries: 5}
}

func (c Client) baseEnv(req ProvisionRequest, phase string) map[string]string {
	return map[string]string{
		"PHASE": phase, "HOST_CONTAINER": req.HostContainer, "OPERATOR": req.Operator, "GUEST": req.Guest,
		"GUEST_DIR": req.GuestDir, "NVKE_DIR": req.Dir, "CLUSTER_NAME": req.ClusterName,
	}
}

func (c Client) phase(ctx context.Context, req ProvisionRequest, phase string, extra map[string]string, marker string, out any) error {
	env := c.baseEnv(req, phase)
	for k, v := range extra {
		env[k] = v
	}
	output, err := c.remote.Run(ctx, provisionScript, env)
	if err != nil {
		return fmt.Errorf("nvke %s: %w", phase, err)
	}
	return decodeMarker(output, marker, out)
}

type prepareResult struct {
	Hostname        string `json:"hostname"`
	TPMEKThumbprint string `json:"tpm_ek_thumbprint"`
	Kubeadm         string `json:"kubeadm"`
}

type waitResult struct {
	State string `json:"state"`
}

type routeResult struct {
	Routes []string `json:"routes"`
}

// Report returns the cluster that provision-nvke-csc's record on the target
// describes, without reaching the guest and without changing anything:
// state present with the kubeconfig and CA paths, or state absent when there
// is no record (destroy-nvke-csc removed it, or the cluster was never made).
// Teardown workflows use it, so they can run again once the site is gone.
func (c Client) Report(ctx context.Context, req ProvisionRequest) (ProvisionResult, error) {
	if err := ValidateProvision(req); err != nil {
		return ProvisionResult{}, err
	}
	planned := PlannedProvision(req)
	planned.State = StatePresent
	if c.DryRun {
		planned.Validation = "dry-run"
		return planned, nil
	}
	if c.remote == nil {
		return planned, fmt.Errorf("NVKE client is not connected")
	}
	var report struct {
		State          string `json:"state"`
		KubeconfigPath string `json:"kubeconfig_path"`
		CAPath         string `json:"ca_path"`
	}
	if err := c.phase(ctx, req, "report", map[string]string{"KUBECONFIG_PATH": req.KubeconfigPath(), "CA_PATH": req.CAPath()},
		"NVKE_REPORT_RESULT ", &report); err != nil {
		return ProvisionResult{}, err
	}
	switch report.State {
	case StateAbsent:
		return ProvisionResult{ClusterName: req.ClusterName, State: StateAbsent, Validation: "absent"}, nil
	case StatePresent:
		return ProvisionResult{ClusterName: req.ClusterName, State: StatePresent, KubeconfigPath: report.KubeconfigPath,
			CAPath: report.CAPath, NodeIP: req.NodeIP, Validation: "reported"}, nil
	}
	return ProvisionResult{}, fmt.Errorf("nvke report: unknown state %q", report.State)
}

// Provision prepares the guest, stages the bootstrap clients, starts
// `nvkectl bootstrap site` detached in the guest, waits for it in slices, and
// copies the kubeconfig, CA and etcd encryption key to the target. A rerun
// after success only collects; a rerun while the bootstrap runs only waits.
func (c Client) Provision(ctx context.Context, req ProvisionRequest) (ProvisionResult, error) {
	if err := ValidateProvision(req); err != nil {
		return ProvisionResult{}, err
	}
	planned := PlannedProvision(req)
	if c.DryRun {
		planned.Validation = "dry-run"
		return planned, nil
	}
	if c.remote == nil {
		return planned, fmt.Errorf("NVKE client is not connected")
	}

	// The trust domain must be the same in the nodes' SPIRE agents and the site spec, so it is always explicit.
	req.TrustDomain = EffectiveTrustDomain(req)
	cniVersion := req.CNIVersion
	if cniVersion == "" {
		cniVersion = DefaultCNIVersion
	}
	var prep prepareResult
	maxPods := strconv.Itoa(req.MaxPods)
	if err := c.phase(ctx, req, "prepare", map[string]string{"MAX_PODS": maxPods, "DATA_VOLUME": strconv.FormatBool(req.DataVolume),
		"K8S_VERSION": req.K8sVersion, "CNI_VERSION": cniVersion, "NODE_IP": req.NodeIP, "TRUST_DOMAIN": req.TrustDomain},
		"NVKE_PREPARE_RESULT ", &prep); err != nil {
		return planned, err
	}
	nodeName := req.NodeName
	if nodeName == "" {
		nodeName = prep.Hostname
	}
	spec, err := SiteSpec(req, nodeName, prep.TPMEKThumbprint)
	if err != nil {
		return planned, err
	}
	tools, err := json.Marshal(req.Tools)
	if err != nil {
		return planned, err
	}
	envJSON, err := json.Marshal(req.Env)
	if err != nil {
		return planned, err
	}
	args, err := json.Marshal(BootstrapArgs(req))
	if err != nil {
		return planned, err
	}
	var started waitResult
	if err := c.phase(ctx, req, "start", map[string]string{
		"SITE_SPEC": string(spec), "TOOLS_JSON": string(tools), "NVKECTL_ENV_JSON": string(envJSON), "BOOTSTRAP_ARGS_JSON": string(args),
		"REQUIRED_TOOLS": strings.Join(requiredTools, " "), "REGISTRY_HOST": req.RegistryHost, "REGISTRY_USER": req.RegistryUser,
		"REGISTRY_TOKEN": req.RegistryToken, "RETRY_FAILED": strconv.FormatBool(req.RetryFailed),
		"ARTIFACTS_DIR": req.ArtifactsDir,
	}, "NVKE_START_RESULT ", &started); err != nil {
		return planned, err
	}
	log.Info("nvkectl bootstrap site", "state", started.State, "cluster", req.ClusterName, "guest", req.Guest)

	if err := c.wait(ctx, req, started.State); err != nil {
		return planned, err
	}
	var routes routeResult
	if len(req.HostRoutes) > 0 {
		if err := c.phase(ctx, req, "route", map[string]string{"HOST_ROUTES": strings.Join(req.HostRoutes, " ")}, "NVKE_ROUTE_RESULT ", &routes); err != nil {
			return planned, err
		}
	}
	var result ProvisionResult
	if err := c.phase(ctx, req, "collect", map[string]string{
		"KUBECONFIG_PATH": req.KubeconfigPath(), "CA_PATH": req.CAPath(), "ENCRYPTION_KEY_PATH": req.EncryptionKeyPath(),
	}, "NVKE_PROVISION_RESULT ", &result); err != nil {
		return planned, err
	}
	result.ClusterName, result.NodeIP, result.TPMEKThumbprint = req.ClusterName, req.NodeIP, prep.TPMEKThumbprint
	result.SiteSpecPath = path.Join(req.GuestDir, "site.yaml")
	result.HostRoutes = routes.Routes
	result.Validation = "provisioned"
	if !result.APIReachable {
		log.Warn("the target host cannot reach the NVKE API server; deploy-ncpdk needs a route to it (host_routes)",
			"api_endpoint", result.APIEndpoint)
	}
	return result, nil
}

// wait polls the detached bootstrap until it succeeds or fails, or the
// configured timeout plus a margin passes. A failed SSH call is retried.
func (c Client) wait(ctx context.Context, req ProvisionRequest, state string) error {
	deadline := time.Now().Add(time.Duration(req.TimeoutMinutes+15) * time.Minute)
	failures := 0
	for state != "succeeded" {
		if state == "failed" {
			return fmt.Errorf("nvkectl bootstrap site failed in %s; see %s/run/bootstrap.log in the guest, and set retry_failed to start over",
				req.Guest, req.GuestDir)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("nvkectl bootstrap site still running after %d minutes", req.TimeoutMinutes+15)
		}
		var w waitResult
		err := c.phase(ctx, req, "wait", map[string]string{"WAIT_SECONDS": strconv.Itoa(waitSlice)}, "NVKE_WAIT_RESULT ", &w)
		if err != nil {
			failures++
			if failures > c.maxTransportRetries || ctx.Err() != nil {
				return err
			}
			log.Warn("waiting for nvkectl bootstrap site: retrying after an error", "attempt", failures, "error", err)
			c.sleep(15 * time.Second)
			continue
		}
		failures, state = 0, w.State
	}
	return nil
}

// decodeMarker reads the JSON object on the last output line that starts
// with marker.
func decodeMarker(output []byte, marker string, out any) error {
	var payload string
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for scanner.Scan() {
		if line := scanner.Text(); strings.HasPrefix(line, marker) {
			payload = strings.TrimPrefix(line, marker)
		}
	}
	if payload == "" {
		return fmt.Errorf("the remote script reported no %sline", marker)
	}
	if err := json.Unmarshal([]byte(payload), out); err != nil {
		return fmt.Errorf("decode %sline: %w", marker, err)
	}
	return nil
}
