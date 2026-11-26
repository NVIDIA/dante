// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_gateway_routes

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nvcf_gateway_routes/types"
)

const (
	TaskName    = "deploy-nvcf-gateway-routes"
	Description = "Deploys Gateway routes for NVCF"

	// Namespace constants - these are standard Envoy Gateway conventions
	gatewayNamespace     = "envoy-gateway-system"
	gatewayName          = "nvcf-gateway"
	envoyProxyConfigName = "nvcf-proxy-config"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-nvcf-gateway-routes")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployNvcfGatewayRoutes,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: deploy-nvcf-gateway-routes skipped")
		return r, nil
	}

	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kube client: %w", err)
	}

	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))

	// Step 1: Install Gateway API CRDs
	if err := t.installGatewayAPICRDs(k); err != nil {
		return r, fmt.Errorf("failed to install Gateway API CRDs: %w", err)
	}

	// Step 2: Install Envoy Gateway
	if err := t.installEnvoyGateway(k, h); err != nil {
		return r, fmt.Errorf("failed to install Envoy Gateway: %w", err)
	}

	// Step 3: Create EnvoyProxy config for public NLB
	if err := t.createEnvoyProxy(k); err != nil {
		return r, fmt.Errorf("failed to create EnvoyProxy config: %w", err)
	}

	// Step 4: Create GatewayClass resource (references EnvoyProxy)
	if err := t.createGatewayClass(k); err != nil {
		return r, fmt.Errorf("failed to create GatewayClass: %w", err)
	}

	// Step 5: Label platform namespaces for cross-namespace routes
	if err := t.labelPlatformNamespaces(k); err != nil {
		return r, fmt.Errorf("failed to label platform namespaces: %w", err)
	}

	// Step 6: Create Gateway resource
	if err := t.createGateway(k); err != nil {
		return r, fmt.Errorf("failed to create Gateway: %w", err)
	}

	// Step 7: Verify Gateway and get NLB address
	nlbAddress, err := t.verifyGateway(k)
	if err != nil {
		return r, fmt.Errorf("failed to verify Gateway: %w", err)
	}

	// Step 8: Install Gateway Routes (HTTPRoute for API, TCPRoute for gRPC)
	if err := t.installGatewayRoutes(k, nlbAddress); err != nil {
		return r, fmt.Errorf("failed to install Gateway routes: %w", err)
	}

	// Step 9: Verify DNS resolution for NLB address
	if err := t.verifyDNS(nlbAddress); err != nil {
		return r, fmt.Errorf("failed to verify DNS resolution: %w", err)
	}

	// TODO: Step 10: Configure custom DNS using external-dns with Route53

	// TODO: Step 11: Configure TLS/HTTPS support

	log.Notice("OK: NVCF Gateway deployed successfully", "nlb_address", nlbAddress)

	r.DeployNvcfGatewayRoutes = &types.Result{
		GatewayAddress: nlbAddress,
	}
	return r, nil
}

// installGatewayAPICRDs installs the Gateway API CRDs (standard and experimental)
func (t Task) installGatewayAPICRDs(k kubectl.Client) error {
	log.Notice("Installing Gateway API CRDs", "version", t.conf.GatewayAPIVersion)

	// Build URLs from version
	standardURL := fmt.Sprintf("https://github.com/kubernetes-sigs/gateway-api/releases/download/%s/standard-install.yaml", t.conf.GatewayAPIVersion)
	experimentalURL := fmt.Sprintf("https://github.com/kubernetes-sigs/gateway-api/releases/download/%s/experimental-install.yaml", t.conf.GatewayAPIVersion)

	// Install standard Gateway API CRDs
	log.Info("Applying standard Gateway API CRDs", "url", standardURL)
	if err := k.ApplyByManifest(kubectl.ApplyByManifestRequest{
		ManifestPath: standardURL,
		ServerSide:   true,
	}); err != nil {
		return fmt.Errorf("failed to apply standard Gateway API CRDs: %w", err)
	}

	// Install experimental Gateway API CRDs (needed for TCPRoute)
	log.Info("Applying experimental Gateway API CRDs", "url", experimentalURL)
	if err := k.ApplyByManifest(kubectl.ApplyByManifestRequest{
		ManifestPath: experimentalURL,
		ServerSide:   true,
	}); err != nil {
		return fmt.Errorf("failed to apply experimental Gateway API CRDs: %w", err)
	}

	log.Notice("OK: Gateway API CRDs installed", "version", t.conf.GatewayAPIVersion)
	return nil
}

// installEnvoyGateway installs Envoy Gateway using Helm
func (t Task) installEnvoyGateway(k kubectl.Client, h helm.Client) error {
	log.Notice("Installing Envoy Gateway", "version", t.conf.EnvoyGatewayVersion, "namespace", gatewayNamespace)

	// Create namespace
	log.Info("Creating namespace", "namespace", gatewayNamespace)
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{
		Namespace: gatewayNamespace,
	}); err != nil {
		return fmt.Errorf("failed to create namespace: %w", err)
	}

	// Install Envoy Gateway via Helm
	log.Info("Installing Envoy Gateway Helm chart", "chart", t.conf.EnvoyGatewayChart, "version", t.conf.EnvoyGatewayVersion)

	if err := h.Install(helm.InstallRequest{
		Name:      t.conf.EnvoyGatewayName,
		RepoPath:  t.conf.EnvoyGatewayChart,
		Namespace: gatewayNamespace,
		Version:   t.conf.EnvoyGatewayVersion,
	}); err != nil {
		return fmt.Errorf("failed to install Envoy Gateway: %w", err)
	}

	log.Notice("OK: Envoy Gateway installed", "version", t.conf.EnvoyGatewayVersion)
	return nil
}

// createEnvoyProxy creates an EnvoyProxy resource to configure the data-plane Service for public NLB
func (t Task) createEnvoyProxy(k kubectl.Client) error {
	log.Notice("Creating EnvoyProxy config for public NLB", "name", envoyProxyConfigName)

	// Build annotations for internet-facing NLB with cross-AZ support
	annotations := `          service.beta.kubernetes.io/aws-load-balancer-type: "external"
          service.beta.kubernetes.io/aws-load-balancer-scheme: "internet-facing"
          service.beta.kubernetes.io/aws-load-balancer-nlb-target-type: "ip"
          service.beta.kubernetes.io/aws-load-balancer-cross-zone-load-balancing-enabled: "true"`

	// Add CIDR restrictions for NLB if configured
	loadBalancerSourceRanges := ""
	if len(t.conf.AllowedCIDRs) > 0 {
		loadBalancerSourceRanges = "\n        loadBalancerSourceRanges:"
		for _, cidr := range t.conf.AllowedCIDRs {
			loadBalancerSourceRanges += fmt.Sprintf("\n          - %s", cidr)
		}
	}

	envoyProxyManifest := fmt.Sprintf(`apiVersion: gateway.envoyproxy.io/v1alpha1
kind: EnvoyProxy
metadata:
  name: %s
  namespace: %s
spec:
  provider:
    type: Kubernetes
    kubernetes:
      envoyService:
        type: LoadBalancer
        annotations:
%s%s
`, envoyProxyConfigName, gatewayNamespace, annotations, loadBalancerSourceRanges)

	log.Info("Applying EnvoyProxy manifest")
	if _, _, err := k.ExecWithStdin(strings.NewReader(envoyProxyManifest), "apply", "-f", "-"); err != nil {
		return fmt.Errorf("failed to apply EnvoyProxy: %w", err)
	}

	log.Notice("OK: EnvoyProxy config created")
	return nil
}

// createGatewayClass creates the GatewayClass resource with reference to EnvoyProxy config
func (t Task) createGatewayClass(k kubectl.Client) error {
	log.Notice("Creating GatewayClass resource", "name", t.conf.EnvoyGatewayName)

	gatewayClassManifest := fmt.Sprintf(`apiVersion: gateway.networking.k8s.io/v1
kind: GatewayClass
metadata:
  name: %s
spec:
  controllerName: gateway.envoyproxy.io/gatewayclass-controller
  parametersRef:
    group: gateway.envoyproxy.io
    kind: EnvoyProxy
    name: %s
    namespace: %s
`, t.conf.EnvoyGatewayName, envoyProxyConfigName, gatewayNamespace)

	log.Info("Applying GatewayClass manifest")
	if _, _, err := k.ExecWithStdin(strings.NewReader(gatewayClassManifest), "apply", "-f", "-"); err != nil {
		return fmt.Errorf("failed to apply GatewayClass: %w", err)
	}

	log.Notice("OK: GatewayClass created")
	return nil
}

// labelPlatformNamespaces labels platform namespaces to enable cross-namespace gateway routes
func (t Task) labelPlatformNamespaces(k kubectl.Client) error {
	log.Notice("Labeling platform namespaces for cross-namespace routes")

	// List of platform namespaces that should be allowed to attach routes to the gateway
	platformNamespaces := []string{
		gatewayNamespace, // envoy-gateway
		"api-keys",
		"nvcf",
		"ess",
		"sis",
	}

	maxRetries := 5
	retryInterval := 10 * time.Second

	for _, ns := range platformNamespaces {
		log.Info("Labeling namespace", "namespace", ns, "label", "nvcf/platform=true")

		var lastErr error
		for attempt := 1; attempt <= maxRetries; attempt++ {
			// First check if namespace exists
			if _, _, err := k.Exec("get", "namespace", ns); err != nil {
				log.Info("Namespace does not exist yet, waiting...", "namespace", ns, "attempt", attempt, "max_retries", maxRetries)
				time.Sleep(retryInterval)
				lastErr = fmt.Errorf("namespace %s does not exist: %w", ns, err)
				continue
			}

			// Namespace exists, try to label it
			if _, _, err := k.Exec("label", "namespace", ns, "nvcf/platform=true", "--overwrite"); err != nil {
				log.Info("Failed to label namespace, retrying...", "namespace", ns, "attempt", attempt, "max_retries", maxRetries, "error", err)
				time.Sleep(retryInterval)
				lastErr = fmt.Errorf("failed to label namespace %s: %w", ns, err)
				continue
			}

			// Success
			lastErr = nil
			break
		}

		if lastErr != nil {
			return lastErr
		}
	}

	log.Notice("OK: Platform namespaces labeled")
	return nil
}

// createGateway creates the Gateway resource with NLB annotations and cross-namespace route support
func (t Task) createGateway(k kubectl.Client) error {
	log.Notice("Creating Gateway resource", "name", gatewayName, "namespace", gatewayNamespace)

	// Create namespace
	log.Info("Creating namespace", "namespace", gatewayNamespace)
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{
		Namespace: gatewayNamespace,
	}); err != nil {
		return fmt.Errorf("failed to create namespace: %w", err)
	}

	gatewayManifest := fmt.Sprintf(`apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: %s
  namespace: %s
  annotations:
    service.beta.kubernetes.io/aws-load-balancer-type: "external"
    service.beta.kubernetes.io/aws-load-balancer-scheme: "internet-facing"
spec:
  gatewayClassName: %s
  listeners:
  - name: http
    protocol: HTTP
    port: %d
    allowedRoutes:
      namespaces:
        from: Selector
        selector:
          matchLabels:
            nvcf/platform: "true"
  - name: tcp
    protocol: TCP
    port: %d
    allowedRoutes:
      namespaces:
        from: Selector
        selector:
          matchLabels:
            nvcf/platform: "true"
`, gatewayName, gatewayNamespace, t.conf.EnvoyGatewayName, t.conf.GatewayListenerHTTP, t.conf.GatewayListenerTCP)

	log.Info("Applying Gateway manifest")
	if _, _, err := k.ExecWithStdin(strings.NewReader(gatewayManifest), "apply", "-f", "-"); err != nil {
		return fmt.Errorf("failed to apply Gateway: %w", err)
	}

	log.Notice("OK: Gateway created")
	return nil
}

// installGatewayRoutes installs the API and gRPC routes using kubectl apply
func (t Task) installGatewayRoutes(k kubectl.Client, nlbAddress string) error {
	log.Notice("Installing NVCF Gateway Routes")

	// Create ReferenceGrant to allow routes to reference services in nvcf namespace
	if err := t.createReferenceGrant(k); err != nil {
		return fmt.Errorf("failed to create ReferenceGrant: %w", err)
	}

	// Create HTTPRoute for API service
	if err := t.createAPIRoute(k); err != nil {
		return fmt.Errorf("failed to create API HTTPRoute: %w", err)
	}

	// Create TCPRoute for gRPC service
	if err := t.createGRPCRoute(k); err != nil {
		return fmt.Errorf("failed to create gRPC TCPRoute: %w", err)
	}

	log.Notice("OK: NVCF Gateway Routes installed", "api_port", t.conf.GatewayListenerHTTP, "grpc_port", t.conf.GatewayListenerTCP)
	return nil
}

// createReferenceGrant creates a ReferenceGrant to allow routes to reference services in nvcf namespace
func (t Task) createReferenceGrant(k kubectl.Client) error {
	log.Notice("Creating ReferenceGrant for cross-namespace routing")

	manifest := fmt.Sprintf(`apiVersion: gateway.networking.k8s.io/v1beta1
kind: ReferenceGrant
metadata:
  name: allow-routes-to-nvcf
  namespace: nvcf
spec:
  from:
    - group: gateway.networking.k8s.io
      kind: HTTPRoute
      namespace: %s
    - group: gateway.networking.k8s.io
      kind: TCPRoute
      namespace: %s
  to:
    - group: ""
      kind: Service
`, gatewayNamespace, gatewayNamespace)

	log.Info("Applying ReferenceGrant manifest")
	if _, _, err := k.ExecWithStdin(strings.NewReader(manifest), "apply", "-f", "-"); err != nil {
		return fmt.Errorf("failed to apply ReferenceGrant: %w", err)
	}

	log.Notice("OK: ReferenceGrant created")
	return nil
}

// createAPIRoute creates an HTTPRoute for the NVCF API service
func (t Task) createAPIRoute(k kubectl.Client) error {
	log.Notice("Creating HTTPRoute for API service")

	// For self-managed deployments, we don't require hostname matching
	// All HTTP traffic on the Gateway's HTTP port goes to the API service
	manifest := fmt.Sprintf(`apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: nvcf-api
  namespace: %s
spec:
  parentRefs:
    - name: %s
      namespace: %s
      sectionName: http
  rules:
    - matches:
        - path:
            type: PathPrefix
            value: /
      backendRefs:
        - name: api
          namespace: nvcf
          port: 8080
`, gatewayNamespace, gatewayName, gatewayNamespace)

	log.Info("Applying API HTTPRoute manifest")
	if _, _, err := k.ExecWithStdin(strings.NewReader(manifest), "apply", "-f", "-"); err != nil {
		return fmt.Errorf("failed to apply API HTTPRoute: %w", err)
	}

	log.Notice("OK: API HTTPRoute created")
	return nil
}

// createGRPCRoute creates a TCPRoute for the NVCF gRPC service
func (t Task) createGRPCRoute(k kubectl.Client) error {
	log.Notice("Creating TCPRoute for gRPC service")

	manifest := fmt.Sprintf(`apiVersion: gateway.networking.k8s.io/v1alpha2
kind: TCPRoute
metadata:
  name: grpc
  namespace: %s
spec:
  parentRefs:
    - name: %s
      namespace: %s
      sectionName: tcp
  rules:
    - backendRefs:
        - name: grpc
          namespace: nvcf
          port: 10081
`, gatewayNamespace, gatewayName, gatewayNamespace)

	log.Info("Applying gRPC TCPRoute manifest")
	if _, _, err := k.ExecWithStdin(strings.NewReader(manifest), "apply", "-f", "-"); err != nil {
		return fmt.Errorf("failed to apply gRPC TCPRoute: %w", err)
	}

	log.Notice("OK: gRPC TCPRoute created")
	return nil
}

// verifyGateway waits for the Gateway to be ready and returns the NLB address
func (t Task) verifyGateway(k kubectl.Client) (string, error) {
	log.Notice("Verifying Gateway status", "name", gatewayName, "namespace", gatewayNamespace)

	// Wait for Gateway to be programmed (up to 5 minutes)
	log.Info("Waiting for Gateway to be programmed (timeout: 300s)")
	if _, _, err := k.Exec("wait", "--for=condition=Programmed", fmt.Sprintf("gateway/%s", gatewayName), "-n", gatewayNamespace, "--timeout=300s"); err != nil {
		return "", fmt.Errorf("failed to wait for Gateway to be programmed: %w", err)
	}

	// Get the Gateway address
	log.Info("Retrieving Gateway address")
	maxRetries := 30
	var gatewayAddress string

	for i := 0; i < maxRetries; i++ {
		stdout, _, err := k.Exec("get", "gateway", gatewayName, "-n", gatewayNamespace, "-o", "jsonpath={.status.addresses[0].value}")
		if err != nil {
			return "", fmt.Errorf("failed to get Gateway address: %w", err)
		}

		address := strings.TrimSpace(string(stdout))
		if address != "" {
			gatewayAddress = address
			break
		}

		log.Info("Waiting for Gateway address to be assigned", "retry", i+1, "max_retries", maxRetries)
		time.Sleep(5 * time.Second)
	}

	if gatewayAddress == "" {
		return "", fmt.Errorf("timeout waiting for Gateway address to be assigned")
	}

	log.Notice("OK: Gateway is ready", "address", gatewayAddress)
	return gatewayAddress, nil
}

// verifyDNS performs DNS lookups on the NLB address until it resolves to valid IP addresses
func (t Task) verifyDNS(nlbAddress string) error {
	if t.conf.DNSVerifyTimeout == 0 {
		log.Notice("Skipping DNS verification (dns_verify_timeout=0)")
		return nil
	}

	log.Notice("Verifying DNS resolution for NLB address", "address", nlbAddress, "timeout", t.conf.DNSVerifyTimeout)

	deadline := time.Now().Add(t.conf.DNSVerifyTimeout)
	pollInterval := 10 * time.Second

	for time.Now().Before(deadline) {
		ips, err := net.LookupIP(nlbAddress)
		if err == nil && len(ips) > 0 {
			ipStrings := make([]string, len(ips))
			for i, ip := range ips {
				ipStrings[i] = ip.String()
			}
			log.Notice("OK: DNS resolution successful", "address", nlbAddress, "ips", strings.Join(ipStrings, ", "))
			return nil
		}

		if err != nil {
			log.Info("DNS lookup not ready yet", "address", nlbAddress, "error", err, "retrying_in", pollInterval)
		} else {
			log.Info("DNS lookup returned no IPs", "address", nlbAddress, "retrying_in", pollInterval)
		}

		time.Sleep(pollInterval)
	}

	return fmt.Errorf("timeout waiting for DNS resolution of %s after %s", nlbAddress, t.conf.DNSVerifyTimeout)
}
