// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"crypto/sha256"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

const (
	defaultStratumSIMNamespace         = "stratumsim"
	defaultStratumSIMName              = "stratumsim"
	defaultStratumSIMAPIPort           = 8088
	defaultStratumSIMWebTransportPort  = 8089
	defaultStratumSIMRedfishPort       = 10000
	defaultStratumSIMRedfishProxyPort  = 10001
	defaultStratumSIMRedfishLabel      = "nico-dgx-h100"
	defaultStratumSIMRedfishType       = "dgx-h100"
	defaultStratumSIMRemoteForwardPort = 18089
	nicoExpectedMachineSerialMaxLength = 32
	stratumSIMManagedByLabel           = "app.kubernetes.io/managed-by"
	stratumSIMManagedByValue           = "DANTE"
)

// StratumSIMHostMACAddress is the deterministic host data interface exposed by
// the DANTE-owned DGX Redfish compatibility profile. It is also declared on
// the NICo Expected Machine so zero-DPU onboarding has a primary boot NIC
// before an in-band DHCP lease exists.
const StratumSIMHostMACAddress = "02:00:00:00:20:01"

// ResolveStratumSIMRedfishProxyImage selects an explicit override or the runtime
// image produced by build-nico-images. Resolution performs no I/O in either mode.
func ResolveStratumSIMRedfishProxyImage(override, registry, tag, architecture string) (string, error) {
	image := strings.TrimSpace(override)
	if image == "" {
		registry = strings.TrimRight(strings.TrimSpace(registry), "/")
		tag = strings.TrimSpace(tag)
		if registry == "" || tag == "" || architecture == "" {
			return "", fmt.Errorf("StratumSIM Redfish proxy image requires a completed build-nico-images result or an explicit redfish_proxy_image for standalone runs")
		}
		if strings.Contains(registry, "://") || strings.ContainsAny(registry, " \t\r\n") || strings.ContainsAny(tag, "/:@ \t\r\n") || tag == "latest" {
			return "", fmt.Errorf("StratumSIM Redfish proxy image requires a valid build registry and versioned tag")
		}
		// The build client deliberately does not probe the host during dry-run.
		unresolvedDryRun := dante_exec.DefaultExecMode == "dry-run" && architecture == "remote"
		if architecture != "arm64" && architecture != "amd64" && !unresolvedDryRun {
			return "", fmt.Errorf("StratumSIM Redfish proxy image requires a supported build architecture, got %q", architecture)
		}
		image = registry + "/nico-runtime-container:" + tag + "-" + architecture
	}
	if strings.Contains(image, "://") {
		return "", fmt.Errorf("invalid StratumSIM redfish_proxy_image: use an image reference without a URL scheme")
	}
	if _, _, err := stratumSIMManifestURL(image, false); err != nil {
		return "", fmt.Errorf("invalid StratumSIM redfish_proxy_image: %w", err)
	}
	return image, nil
}

// ResolveStratumSIMCachedRedfishProxyImage derives the companion runtime image
// from a registry-verified NICo core image and the independently detected host
// architecture. It does not infer a revision from workspace names or defaults.
func ResolveStratumSIMCachedRedfishProxyImage(endpoint string, verifiedImages []string, architecture string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("cached StratumSIM proxy requires a validated registry endpoint")
	}
	var selected string
	for _, image := range verifiedImages {
		repository, tag, ok := strings.Cut(image, ":")
		if !ok || !strings.HasSuffix(repository, "/nico") {
			continue
		}
		candidate, err := ResolveStratumSIMRedfishProxyImage("", u.Host+"/"+strings.TrimSuffix(repository, "/nico"), tag, architecture)
		if err != nil {
			return "", err
		}
		if selected != "" && selected != candidate {
			return "", fmt.Errorf("cached StratumSIM proxy has ambiguous verified NICo revisions")
		}
		selected = candidate
	}
	if selected == "" {
		return "", fmt.Errorf("cached StratumSIM proxy requires a registry-verified NICo core image")
	}
	return selected, nil
}

// CheckStratumSIMProxyImage validates the resolved companion image before a
// long dataset scan or deployment mutation. The caller supplies registry trust.
func (c Client) CheckStratumSIMProxyImage(image string, insecure bool) error {
	manifest, host, err := stratumSIMManifestURL(image, insecure)
	if err != nil {
		return err
	}
	_, err = c.RemoteScript(fmt.Sprintf(`status="$(curl --max-time 30 --silent --show-error --noproxy %s --output /dev/null --write-out '%%{http_code}' --header 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' %s)"
[ "${status}" = 200 ] || { echo "StratumSIM proxy image manifest unavailable: http_status=${status}" >&2; exit 1; }
`, nico.ShellQuote(host), nico.ShellQuote(manifest)), nil)
	return err
}

// DeployStratumSIM deploys one DANTE-owned StratumSIM instance into MicroK8s.
func (c Client) DeployStratumSIM(req StratumSIMRequest) (StratumSIMResult, error) {
	if !c.remote {
		return StratumSIMResult{}, fmt.Errorf("StratumSIM deployment requires a remote client")
	}
	req = normalizeStratumSIMRequest(req)
	if err := validateStratumSIMRequest(req); err != nil {
		return StratumSIMResult{}, err
	}
	manifestURL, registryHost, err := stratumSIMManifestURL(req.Image, req.RegistryInsecure)
	if err != nil {
		return StratumSIMResult{}, err
	}
	manifest, err := stratumSIMManifest(req)
	if err != nil {
		return StratumSIMResult{}, err
	}
	configuration, err := stratumSIMNICoConfiguration(req)
	if err != nil {
		return StratumSIMResult{}, err
	}
	timeout := req.TimeoutSeconds
	script := fmt.Sprintf(`
namespace=%s
name=%s
manifest_url=%s
registry_host=%s
timeout=%s
status="$(curl --silent --show-error --location --noproxy "${registry_host}" --output /dev/null --write-out '%%{http_code}' --header 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' "${manifest_url}")"
[ "${status}" = 200 ] || { echo "StratumSIM registry manifest preflight failed: url=${manifest_url} http_status=${status}" >&2; exit 1; }
if microk8s kubectl get namespace "${namespace}" >/dev/null 2>&1; then
  existing_owner="$(microk8s kubectl get namespace "${namespace}" -o jsonpath='{.metadata.labels.app\.kubernetes\.io/managed-by}' 2>/dev/null || true)"
	  [ "${existing_owner}" = %s ] || { echo "refusing to manage namespace ${namespace}: expected %s=%s, found '${existing_owner}'" >&2; exit 1; }
fi
if microk8s kubectl --namespace "${namespace}" get deployment "${name}" >/dev/null 2>&1; then
  dataset_owner="$(microk8s kubectl --namespace "${namespace}" get deployment "${name}" -o jsonpath='{.metadata.annotations.dante\.nvidia\.com/dataset-sha256}')"
  [ "${dataset_owner}" = "${DANTE_STRATUMSIM_DATASET_SHA256}" ] || { echo "refusing to switch an existing StratumSIM deployment between datasets or single-host mode; use a separate deployment or an explicitly approved teardown" >&2; exit 1; }
fi
printf '%%s' "${DANTE_STRATUMSIM_MANIFEST_BASE64}" | base64 --decode | microk8s kubectl apply -f -
if ! microk8s kubectl --namespace "${namespace}" rollout status "deployment/${name}" --timeout "${timeout}s"; then
  microk8s kubectl --namespace "${namespace}" get deployment,pods,service,endpoints,endpointslices -o wide >&2 || true
  microk8s kubectl --namespace "${namespace}" describe "deployment/${name}" >&2 || true
  microk8s kubectl --namespace "${namespace}" get events --sort-by=.lastTimestamp >&2 || true
  microk8s kubectl --namespace "${namespace}" logs "deployment/${name}" --tail=100 >&2 || true
  exit 1
fi
ready_endpoints="$(microk8s kubectl --namespace "${namespace}" get endpoints "${name}" -o jsonpath='{range .subsets[*].addresses[*]}{.ip}{"\n"}{end}' 2>/dev/null | sed '/^$/d' | wc -l | tr -d ' ')"
[ "${ready_endpoints}" = 1 ] || { echo "StratumSIM service expected one ready endpoint, found ${ready_endpoints}" >&2; exit 1; }
if [ -n "${DANTE_STRATUMSIM_CONFIG_BASE64:-}" ]; then
  config_file="$(mktemp)"
  trap 'rm -f "${config_file}"' EXIT
  printf '%%s' "${DANTE_STRATUMSIM_CONFIG_BASE64}" | base64 --decode > "${config_file}"
  service_ip="$(microk8s kubectl --namespace "${namespace}" get service "${name}" -o jsonpath='{.spec.clusterIP}')"
  [ -n "${service_ip}" ] || { echo "StratumSIM Service has no ClusterIP" >&2; exit 1; }
  api="http://${service_ip}:%d"
  redfish="https://${service_ip}:%d/redfish/v1"
  elapsed=0
  last_state="StratumSIM API was not ready"
  while [ "${elapsed}" -lt "${timeout}" ]; do
    if curl --fail --silent --show-error --insecure "${redfish}" >/dev/null 2>&1; then
      last_state=""
      break
    fi
    current="$(curl --fail --silent --show-error "${api}/api/v1/config/current" 2>/dev/null || true)"
    if ! printf '%%s' "${current}" | tr -d '[:space:]' | grep -q '"loaded":true'; then
      load_response="$(curl --fail --silent --show-error --header 'Content-Type: application/json' --data-binary "@${config_file}" "${api}/api/v1/config/load" 2>&1 || true)"
      if ! printf '%%s' "${load_response}" | tr -d '[:space:]' | grep -q '"success":true'; then
        last_state="StratumSIM configuration load not yet successful: ${load_response}"
        sleep 1
        elapsed=$((elapsed + 1))
        continue
      fi
    fi
    start_response="$(curl --fail --silent --show-error --request POST "${api}/api/v1/deployments/current/start" 2>&1 || true)"
    if ! printf '%%s' "${start_response}" | tr -d '[:space:]' | grep -q '"success":true'; then
      last_state="StratumSIM simulator start not yet successful: ${start_response}"
    fi
    sleep 1
    elapsed=$((elapsed + 1))
  done
  [ -z "${last_state}" ] || { echo "${last_state}" >&2; exit 1; }
fi
printf 'DANTE_STRATUMSIM_NAMESPACE=%%s\n' "${namespace}"
printf 'DANTE_STRATUMSIM_NAME=%%s\n' "${name}"
printf 'DANTE_STRATUMSIM_IMAGE=%%s\n' %s
`, nico.ShellQuote(req.Namespace), nico.ShellQuote(req.Name), nico.ShellQuote(manifestURL), nico.ShellQuote(registryHost), nico.ShellQuote(strconv.Itoa(timeout)),
		nico.ShellQuote(stratumSIMManagedByValue), nico.ShellQuote(stratumSIMManagedByLabel), nico.ShellQuote(stratumSIMManagedByValue), req.APIPort, req.RedfishPort, nico.ShellQuote(req.Image))
	output, err := c.RemoteScript(c.WithRemoteKubeconfig(script), map[string]string{
		"DANTE_STRATUMSIM_MANIFEST_BASE64": base64.StdEncoding.EncodeToString(manifest),
		"DANTE_STRATUMSIM_CONFIG_BASE64":   base64.StdEncoding.EncodeToString(configuration),
		"DANTE_STRATUMSIM_DATASET_SHA256":  req.DatasetSHA256,
	})
	if err != nil {
		return StratumSIMResult{}, fmt.Errorf("deploy StratumSIM in MicroK8s: %w", err)
	}
	result := StratumSIMResult{
		Namespace: nico.RemoteMarker(output, "DANTE_STRATUMSIM_NAMESPACE"),
		Name:      nico.RemoteMarker(output, "DANTE_STRATUMSIM_NAME"),
		Image:     nico.RemoteMarker(output, "DANTE_STRATUMSIM_IMAGE"),
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Namespace = req.Namespace
		result.Name = req.Name
		result.Image = req.Image
	}
	result.Service = req.Name
	if req.DatasetSHA256 != "" {
		result.RedfishProxyImage = req.RedfishProxyImage
	}
	result.InClusterEndpoint = fmt.Sprintf("http://%s.%s.svc.cluster.local:%d", req.Name, req.Namespace, req.APIPort)
	if req.EnableRedfish {
		result.RedfishProxyImage = req.RedfishProxyImage
		result.RedfishEndpoint = fmt.Sprintf("https://%s.%s.svc.cluster.local:%d", req.Name, req.Namespace, req.RedfishPort)
		result.RedfishLabel = req.RedfishLabel
	}
	return result, nil
}

// ObserveStratumSIMNICoIdentity reads the secret-free hardware identity that
// NICo uses to match an Expected Machine. The endpoint must remain loopback.
func (c Client) ObserveStratumSIMNICoIdentity(endpoint, label string, timeout time.Duration) (StratumSIMNICoIdentity, error) {
	base, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return StratumSIMNICoIdentity{}, fmt.Errorf("StratumSIM endpoint must be an absolute HTTP URL")
	}
	host := base.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return StratumSIMNICoIdentity{}, fmt.Errorf("StratumSIM identity endpoint must use a loopback host")
	}
	if !validKubernetesName(label) {
		return StratumSIMNICoIdentity{}, fmt.Errorf("StratumSIM simulator label must be a valid Kubernetes name")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("observe StratumSIM NICo identity", map[string]any{"endpoint": endpoint, "label": label}); err != nil {
			return StratumSIMNICoIdentity{}, err
		}
		return StratumSIMNICoIdentity{SystemUUID: "00000000-0000-4000-8000-000000000001", BMCMACAddress: "AA:BB:CC:DD:EE:01", ChassisSerialNumber: "STRATUMSIM-DRY-RUN", ExpectedSerialNumber: "STRATUMSIM-DRY-RUN"}, nil
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	read := func(path string, target any) error {
		requestURL := *base
		requestURL.Path = "/api/v1/simulators/" + label + "/redfish-proxy"
		query := requestURL.Query()
		query.Set("path", path)
		requestURL.RawQuery = query.Encode()
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
		if err != nil {
			return err
		}
		resp, err := (&http.Client{Timeout: timeout}).Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("StratumSIM Redfish proxy returned HTTP %d", resp.StatusCode)
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(target); err != nil {
			return fmt.Errorf("decode StratumSIM Redfish response: %w", err)
		}
		return nil
	}
	var ethernet struct {
		MACAddress string `json:"MACAddress"`
	}
	if err := read("/redfish/v1/Managers/bmc/EthernetInterfaces/eth0", &ethernet); err != nil {
		return StratumSIMNICoIdentity{}, err
	}
	// The unmodified simulator can project a boot lease onto Redfish eth0.
	// Once native networking exists, observe the authoritative BMC lease.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var catalog struct {
		Networks []struct {
			Label string `json:"label"`
		} `json:"networks"`
	}
	if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodGet, "/api/v1/management-networks", nil, &catalog); err != nil {
		return StratumSIMNICoIdentity{}, err
	}
	if len(catalog.Networks) > 0 {
		var leases struct {
			Leases []StratumSIMNativeLease `json:"leases"`
		}
		if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodGet, "/api/v1/management-networks/dante-bmc/leases", nil, &leases); err != nil {
			return StratumSIMNICoIdentity{}, err
		}
		matches := 0
		for _, lease := range leases.Leases {
			if lease.Equipment == label && lease.Interface == "bmc" && lease.Network == "dante-bmc" && lease.Source == "static" && lease.State == "static_bound" {
				ethernet.MACAddress = lease.MAC
				matches++
			}
		}
		if matches != 1 {
			return StratumSIMNICoIdentity{}, fmt.Errorf("expected exactly one bound native StratumSIM BMC lease")
		}
	}
	var system struct {
		UUID         string `json:"UUID"`
		SerialNumber string `json:"SerialNumber"`
	}
	if err := read("/redfish/v1/Systems/DGX", &system); err != nil {
		return StratumSIMNICoIdentity{}, err
	}
	identity := StratumSIMNICoIdentity{SystemUUID: strings.TrimSpace(system.UUID), BMCMACAddress: strings.TrimSpace(ethernet.MACAddress), ChassisSerialNumber: strings.TrimSpace(system.SerialNumber)}
	if !nico.ValidMACAddress(identity.BMCMACAddress) || identity.ChassisSerialNumber == "" {
		return StratumSIMNICoIdentity{}, fmt.Errorf("StratumSIM Redfish identity is incomplete")
	}
	identity.ExpectedSerialNumber = nicoExpectedMachineSerial(identity.ChassisSerialNumber)
	return identity, nil
}

// nicoExpectedMachineSerial preserves short Redfish identities and derives a
// stable alias for longer StratumSIM serials. NICo's Expected Machine schema
// accepts at most 32 characters; Site Explorer still reads and records the
// simulator's full serial while matching this declaration by its fixed BMC IP.
func nicoExpectedMachineSerial(serial string) string {
	serial = strings.TrimSpace(serial)
	if len(serial) <= nicoExpectedMachineSerialMaxLength {
		return serial
	}
	digest := sha256.Sum256([]byte(serial))
	return fmt.Sprintf("DANTE-STRATUM-%x", digest[:8])
}

// DestroyStratumSIM removes only the dedicated namespace owned by DANTE.
func (c Client) DestroyStratumSIM(req DestroyStratumSIMRequest) (StratumSIMDestroyResult, error) {
	if !c.remote {
		return StratumSIMDestroyResult{}, fmt.Errorf("StratumSIM cleanup requires a remote client")
	}
	if !req.Confirm {
		return StratumSIMDestroyResult{}, fmt.Errorf("StratumSIM cleanup requires confirmation")
	}
	if strings.TrimSpace(req.Namespace) == "" {
		req.Namespace = defaultStratumSIMNamespace
	}
	if !validKubernetesName(req.Namespace) {
		return StratumSIMDestroyResult{}, fmt.Errorf("StratumSIM namespace must be a valid Kubernetes name")
	}
	if req.WaitTimeoutSeconds <= 0 {
		req.WaitTimeoutSeconds = 300
	}
	config, _ := json.Marshal(map[string]any{"action": "destroy", "namespace": req.Namespace, "timeout": req.WaitTimeoutSeconds})
	script := "python3 -c " + nico.ShellQuote(stratumSIMNetworkScript) + " " + nico.ShellQuote(string(config))
	output, err := c.RemoteScript(c.WithRemoteKubeconfig(script), nil)
	if err != nil {
		return StratumSIMDestroyResult{}, fmt.Errorf("destroy StratumSIM from MicroK8s: %w", err)
	}
	return StratumSIMDestroyResult{
		Namespace: req.Namespace,
		Removed:   nico.RemoteMarker(output, "DANTE_STRATUMSIM_REMOVED") == "true" || dante_exec.DefaultExecMode == "dry-run",
	}, nil
}

// StartStratumSIMEndpointForward publishes the ClusterIP service only on Spark loopback.
func (c Client) StartStratumSIMEndpointForward(req StratumSIMEndpointForwardRequest) error {
	if !c.remote {
		return fmt.Errorf("StratumSIM endpoint forwarding requires a remote client")
	}
	req = normalizeStratumSIMEndpointForwardRequest(req)
	if err := validateStratumSIMEndpointForwardRequest(req); err != nil {
		return err
	}
	spec := stratumSIMEndpointForwardSpec(req)
	cancelEndpointForwardSupervisor(c, spec)
	if _, err := c.RemoteScript(c.WithRemoteKubeconfig(endpointForwardStartShell(spec, true)), nil); err != nil {
		return fmt.Errorf("start StratumSIM endpoint forward on remote host: %w", err)
	}
	if dante_exec.DefaultExecMode != "dry-run" {
		startEndpointForwardSupervisor(c, spec)
	}
	return nil
}

// StopStratumSIMEndpointForward stops only the DANTE-owned StratumSIM port-forward.
func (c Client) StopStratumSIMEndpointForward(req StratumSIMEndpointForwardRequest) error {
	if !c.remote {
		return fmt.Errorf("StratumSIM endpoint cleanup requires a remote client")
	}
	req = normalizeStratumSIMEndpointForwardRequest(req)
	if err := validateStratumSIMEndpointForwardRequest(req); err != nil {
		return err
	}
	spec := stratumSIMEndpointForwardSpec(req)
	cancelEndpointForwardSupervisor(c, spec)
	script := fmt.Sprintf(`
name=%s
resource=%s
local_port=%s
pid_file="/tmp/dante-nico-endpoint-${name}-${local_port}.pid"
stop_file="/tmp/dante-nico-endpoint-${name}-${local_port}.stop"
: > "${stop_file}"
if [ -f "${pid_file}" ]; then
  pid="$(cat "${pid_file}" 2>/dev/null || true)"
  case "${pid}" in
    ''|*[!0-9]*) rm -f "${pid_file}" ;;
    *)
      if kill -0 "${pid}" 2>/dev/null; then
        cmdline="$(tr '\000' ' ' < "/proc/${pid}/cmdline" 2>/dev/null || true)"
        case "${cmdline}" in
          *"kubectl"*"port-forward"*"${resource}"*) kill -- "-${pid}" 2>/dev/null || kill "${pid}" 2>/dev/null || true ;;
          *) echo "refusing to stop PID ${pid}: it is not the DANTE ${name} forward" >&2; exit 1 ;;
        esac
      fi
      rm -f "${pid_file}"
      ;;
  esac
fi
`, nico.ShellQuote(spec.name), nico.ShellQuote(spec.resource), nico.ShellQuote(strconv.Itoa(spec.localPort)))
	if _, err := c.RemoteScript(script, nil); err != nil {
		return fmt.Errorf("stop StratumSIM endpoint forward on remote host: %w", err)
	}
	return nil
}

// CheckStratumSIMHealth checks the control API without retaining response content.
func (c Client) CheckStratumSIMHealth(endpoint string, timeout time.Duration) error {
	base, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return fmt.Errorf("StratumSIM endpoint must be an absolute HTTP URL")
	}
	host := base.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return fmt.Errorf("StratumSIM health endpoint must use a loopback host")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("check StratumSIM health", map[string]interface{}{"endpoint": endpoint})
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	base.Path = "/api/v1/health"
	base.RawQuery = ""
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return fmt.Errorf("create StratumSIM health request: %w", err)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(httpReq)
	if err != nil {
		return fmt.Errorf("call StratumSIM health endpoint: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("StratumSIM health endpoint returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func normalizeStratumSIMRequest(req StratumSIMRequest) StratumSIMRequest {
	if strings.TrimSpace(req.Namespace) == "" {
		req.Namespace = defaultStratumSIMNamespace
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = defaultStratumSIMName
	}
	if strings.TrimSpace(req.APIHost) == "" {
		req.APIHost = "0.0.0.0"
	}
	if req.APIPort == 0 {
		req.APIPort = defaultStratumSIMAPIPort
	}
	if req.WebTransportPort == 0 {
		req.WebTransportPort = defaultStratumSIMWebTransportPort
	}
	if req.RedfishPort == 0 {
		req.RedfishPort = defaultStratumSIMRedfishPort
	}
	if strings.TrimSpace(req.RedfishLabel) == "" {
		req.RedfishLabel = defaultStratumSIMRedfishLabel
	}
	if strings.TrimSpace(req.RedfishType) == "" {
		req.RedfishType = defaultStratumSIMRedfishType
	}
	if strings.TrimSpace(req.DatabaseMode) == "" {
		req.DatabaseMode = "memory"
	}
	if req.RunAsUser == 0 {
		req.RunAsUser = 10001
	}
	if req.TimeoutSeconds <= 0 {
		req.TimeoutSeconds = 300
	}
	return req
}

func validateStratumSIMRequest(req StratumSIMRequest) error {
	if req.DatasetSHA256 != "" && (!regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(req.DatasetSHA256) || req.EnableRedfish) {
		return fmt.Errorf("dataset deployment requires a SHA256 fingerprint and must not load the H100 fixture")
	}
	if strings.TrimSpace(req.Image) == "" || strings.ContainsAny(req.Image, " \t\r\n") {
		return fmt.Errorf("StratumSIM image must be a non-empty registry reference without whitespace")
	}
	if !validKubernetesName(req.Namespace) || !validKubernetesName(req.Name) {
		return fmt.Errorf("StratumSIM namespace and name must be valid Kubernetes names")
	}
	if req.APIHost != "0.0.0.0" {
		return fmt.Errorf("StratumSIM API host must be 0.0.0.0 inside the pod")
	}
	if req.APIPort < 1 || req.APIPort > 65535 || req.WebTransportPort < 1 || req.WebTransportPort > 65535 {
		return fmt.Errorf("StratumSIM API and WebTransport ports must be between 1 and 65535")
	}
	if req.APIPort == req.WebTransportPort {
		return fmt.Errorf("StratumSIM API and WebTransport ports must be distinct")
	}
	if req.EnableRedfish {
		if req.RedfishPort < 1 || req.RedfishPort > 65535 || req.RedfishPort == req.APIPort || req.RedfishPort == req.WebTransportPort {
			return fmt.Errorf("StratumSIM Redfish port must be distinct and between 1 and 65535")
		}
		if strings.TrimSpace(req.RedfishProxyImage) == "" || strings.ContainsAny(req.RedfishProxyImage, " \t\r\n") {
			return fmt.Errorf("StratumSIM NICo Redfish simulation requires an immutable compatibility proxy image")
		}
		if !validKubernetesName(req.RedfishLabel) || req.RedfishType != defaultStratumSIMRedfishType {
			return fmt.Errorf("StratumSIM NICo Redfish simulation requires a valid label and equipment type %s", defaultStratumSIMRedfishType)
		}
	}
	if req.DatabaseMode != "memory" {
		return fmt.Errorf("StratumSIM database mode must be memory for this single-instance workflow")
	}
	if req.RunAsUser <= 0 {
		return fmt.Errorf("StratumSIM run-as user must be a positive non-root UID")
	}
	return nil
}

func normalizeStratumSIMEndpointForwardRequest(req StratumSIMEndpointForwardRequest) StratumSIMEndpointForwardRequest {
	if strings.TrimSpace(req.Namespace) == "" {
		req.Namespace = defaultStratumSIMNamespace
	}
	if strings.TrimSpace(req.Service) == "" {
		req.Service = defaultStratumSIMName
	}
	if req.LocalPort == 0 {
		req.LocalPort = defaultStratumSIMRemoteForwardPort
	}
	if req.ServicePort == 0 {
		req.ServicePort = defaultStratumSIMAPIPort
	}
	return req
}

func validateStratumSIMEndpointForwardRequest(req StratumSIMEndpointForwardRequest) error {
	if !validKubernetesName(req.Namespace) || !validKubernetesName(req.Service) {
		return fmt.Errorf("StratumSIM endpoint namespace and service must be valid Kubernetes names")
	}
	if req.LocalPort < 1 || req.LocalPort > 65535 || req.ServicePort < 1 || req.ServicePort > 65535 {
		return fmt.Errorf("StratumSIM endpoint forward ports must be between 1 and 65535")
	}
	return nil
}

func stratumSIMEndpointForwardSpec(req StratumSIMEndpointForwardRequest) endpointForwardSpec {
	return endpointForwardSpec{
		name:        "stratumsim",
		localPort:   req.LocalPort,
		namespace:   req.Namespace,
		resource:    "svc/" + req.Service,
		servicePort: req.ServicePort,
		healthPath:  "/api/v1/health",
	}
}

func validKubernetesName(value string) bool {
	return len(value) <= 63 && nico.ValidKubernetesName(value)
}

func stratumSIMManifestURL(image string, insecure bool) (string, string, error) {
	firstSlash := strings.Index(image, "/")
	if firstSlash <= 0 || firstSlash == len(image)-1 {
		return "", "", fmt.Errorf("StratumSIM image must include a registry host and repository")
	}
	registryHost := image[:firstSlash]
	repositoryAndRef := image[firstSlash+1:]
	reference := ""
	repository := repositoryAndRef
	if at := strings.LastIndex(repositoryAndRef, "@"); at > 0 {
		repository, reference = repositoryAndRef[:at], repositoryAndRef[at+1:]
	} else if colon := strings.LastIndex(repositoryAndRef, ":"); colon > strings.LastIndex(repositoryAndRef, "/") {
		repository, reference = repositoryAndRef[:colon], repositoryAndRef[colon+1:]
	}
	if repository == "" || reference == "" || strings.ContainsAny(repository+reference+registryHost, " \t\r\n") {
		return "", "", fmt.Errorf("StratumSIM image must include an immutable tag or digest")
	}
	if reference == "latest" {
		return "", "", fmt.Errorf("StratumSIM image must not use the mutable latest tag")
	}
	scheme := "https"
	if insecure {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s/v2/%s/manifests/%s", scheme, registryHost, repository, reference), registryHost, nil
}

//go:embed stratumsim_bmc_proxy.py
var stratumSIMBMCProxyScript string

//go:embed stratumsim_dhcp_proxy.py
var stratumSIMDHCPProxyScript string

func stratumSIMManifest(req StratumSIMRequest) ([]byte, error) {
	if req.EnableRedfish && (req.APIPort == 10002 || req.RedfishPort == 10002) {
		return nil, fmt.Errorf("port 10002 is reserved for the pod-local StratumSIM BMC adapter")
	}
	labels := map[string]string{
		"app.kubernetes.io/name":       req.Name,
		"app.kubernetes.io/managed-by": stratumSIMManagedByValue,
	}
	containerPorts := []map[string]interface{}{
		{"name": "api", "containerPort": req.APIPort, "protocol": "TCP"},
		{"name": "webtransport", "containerPort": req.WebTransportPort, "protocol": "UDP"},
	}
	servicePorts := []map[string]interface{}{
		{"name": "api", "port": req.APIPort, "targetPort": "api", "protocol": "TCP"},
		{"name": "webtransport", "port": req.WebTransportPort, "targetPort": "webtransport", "protocol": "UDP"},
	}
	if req.EnableRedfish {
		containerPorts = append(containerPorts, map[string]interface{}{"name": "redfish", "containerPort": req.RedfishPort, "protocol": "TCP"})
		servicePorts = append(servicePorts, map[string]interface{}{"name": "redfish", "port": req.RedfishPort, "targetPort": "redfish-proxy", "protocol": "TCP"})
	}
	containers := []map[string]interface{}{{
		"name": req.Name, "image": req.Image, "imagePullPolicy": "IfNotPresent", "workingDir": "/var/lib/stratumsim",
		"args":            []string{"--simulator-config", "/etc/stratumsim/config.yaml", "--db-mode", req.DatabaseMode},
		"ports":           containerPorts,
		"readinessProbe":  map[string]interface{}{"httpGet": map[string]interface{}{"path": "/api/v1/health", "port": "api"}},
		"securityContext": map[string]interface{}{"runAsUser": req.RunAsUser, "runAsNonRoot": true, "allowPrivilegeEscalation": false},
		"volumeMounts": []map[string]interface{}{
			{"name": "config", "mountPath": "/etc/stratumsim", "readOnly": true},
			{"name": "state", "mountPath": "/var/lib/stratumsim"},
		},
	}}
	if req.EnableRedfish {
		containers = append(containers, stratumSIMRedfishCompatibilityProxy(req))
		containers = append(containers, map[string]interface{}{
			"name": "bmc-identity-proxy", "image": req.RedfishProxyImage, "imagePullPolicy": "IfNotPresent",
			"command":         []string{"python3", "/etc/stratumsim/bmc-proxy.py", "--api-port", strconv.Itoa(req.APIPort), "--redfish-port", strconv.Itoa(req.RedfishPort), "--label", req.RedfishLabel},
			"securityContext": map[string]interface{}{"runAsUser": req.RunAsUser, "runAsNonRoot": true, "allowPrivilegeEscalation": false, "capabilities": map[string]interface{}{"drop": []string{"ALL"}}},
			"volumeMounts":    []map[string]interface{}{{"name": "config", "mountPath": "/etc/stratumsim", "readOnly": true}},
		})
	}
	documents := []map[string]interface{}{
		{
			"apiVersion": "v1", "kind": "Namespace",
			"metadata": map[string]interface{}{"name": req.Namespace, "labels": labels},
		},
		{
			"apiVersion": "v1", "kind": "ConfigMap",
			"metadata": map[string]interface{}{"name": req.Name + "-config", "namespace": req.Namespace, "labels": labels},
			"data":     map[string]string{"config.yaml": fmt.Sprintf("api:\n  host: %q\n  port: %d\nlogging:\n  format: %q\n", req.APIHost, req.APIPort, "json"), "bmc-proxy.py": stratumSIMBMCProxyScript, "dhcp-proxy.py": stratumSIMDHCPProxyScript},
		},
		{
			"apiVersion": "apps/v1", "kind": "Deployment",
			"metadata": map[string]interface{}{"name": req.Name, "namespace": req.Namespace, "labels": labels},
			"spec": map[string]interface{}{
				"replicas": 1,
				"selector": map[string]interface{}{"matchLabels": map[string]string{"app": req.Name}},
				"template": map[string]interface{}{
					"metadata": map[string]interface{}{"labels": map[string]string{"app": req.Name, stratumSIMManagedByLabel: stratumSIMManagedByValue}},
					"spec": map[string]interface{}{
						"securityContext": map[string]interface{}{"runAsUser": req.RunAsUser, "runAsNonRoot": true, "fsGroup": req.RunAsUser},
						"containers":      containers,
						"volumes": []map[string]interface{}{
							{"name": "config", "configMap": map[string]string{"name": req.Name + "-config"}},
							{"name": "state", "emptyDir": map[string]interface{}{}},
						},
					},
				},
			},
		},
		{
			"apiVersion": "v1", "kind": "Service",
			"metadata": map[string]interface{}{"name": req.Name, "namespace": req.Namespace, "labels": labels},
			"spec": map[string]interface{}{
				"selector": map[string]string{"app": req.Name},
				"ports":    servicePorts,
			},
		},
	}
	if req.DatasetSHA256 != "" {
		documents[2]["metadata"].(map[string]interface{})["annotations"] = map[string]string{"dante.nvidia.com/dataset-sha256": req.DatasetSHA256}
	}
	var output strings.Builder
	for index, document := range documents {
		encoded, err := yaml.Marshal(document)
		if err != nil {
			return nil, fmt.Errorf("encode StratumSIM Kubernetes manifest: %w", err)
		}
		if index > 0 {
			output.WriteString("---\n")
		}
		output.Write(encoded)
	}
	return []byte(output.String()), nil
}

func stratumSIMRedfishCompatibilityProxy(req StratumSIMRequest) map[string]interface{} {
	// Match StratumSIM's versioned serial catalog for this DGX profile. Keep
	// the full upstream identity in observation results; normalize only the
	// NICo-facing representation to its deployed 32-character schema.
	rawSerial := stratumSIMDGXSystemSerial(req.RedfishLabel)
	shortSerial := nicoExpectedMachineSerial(rawSerial)
	command := fmt.Sprintf(`set -eu
openssl req -x509 -newkey rsa:2048 -nodes -days 7 -subj /CN=stratumsim -keyout /tmp/redfish-proxy.key -out /tmp/redfish-proxy.crt >/dev/null 2>&1
mkdir -p /tmp/client-body /tmp/proxy /tmp/fastcgi /tmp/uwsgi /tmp/scgi
cat >/tmp/redfish-proxy.conf <<'EOF'
pid /tmp/nginx.pid;
events {}
http {
  access_log /dev/stdout;
  error_log /dev/stderr notice;
  client_body_temp_path /tmp/client-body;
  proxy_temp_path /tmp/proxy;
  fastcgi_temp_path /tmp/fastcgi;
  uwsgi_temp_path /tmp/uwsgi;
  scgi_temp_path /tmp/scgi;
  sub_filter_types application/json;
  sub_filter_once off;
  sub_filter '"Vendor":"ami"' '"Vendor":"AMI"';
  sub_filter '"FirmwareVersion":"1.0.0"' '"FirmwareVersion":"1.0.0","DateTime":"$time_iso8601","DateTimeLocalOffset":"+00:00"';
  # StratumSIM computes PATCH preconditions from the post-mutation response,
  # so a valid Redfish If-Match from NICo is rejected as stale. The simulator
  # permits unconditional lab writes; remove only this conditional header at
  # the compatibility boundary until StratumSIM validates the pre-write ETag.
  server {
    listen %d ssl;
    ssl_certificate /tmp/redfish-proxy.crt;
    ssl_certificate_key /tmp/redfish-proxy.key;
    # Correct BMC identity projection; native DHCP/PXE remain simulator-owned.
    # The adapter preserves upstream auth failures.
    location = /redfish/v1/Managers/bmc/EthernetInterfaces/eth0 {
      error_page 418 = @native_bmc_identity;
      if ($request_method = GET) { return 418; }
      proxy_ssl_verify off;
      proxy_set_header If-Match "";
      proxy_pass https://127.0.0.1:%d;
    }
    location @native_bmc_identity {
      proxy_pass http://127.0.0.1:10002;
    }
    # The native support-only profile rejects BIOS writes. DANTE owns the
    # explicit simulated BIOS/host-interface state and authenticates against
    # upstream Redfish before accepting a supported mutation.
    location = /redfish/v1/Systems/DGX/Bios/SD {
      proxy_pass http://127.0.0.1:10002;
    }
    location = /redfish/v1/Systems/DGX/Bios/Actions/Bios.ChangePassword {
      proxy_pass http://127.0.0.1:10002;
    }
    location = /redfish/v1/Systems/DGX/Bios {
      proxy_pass http://127.0.0.1:10002;
    }
    location = /redfish/v1/Systems/DGX/Bios/Settings {
      proxy_pass http://127.0.0.1:10002;
    }
    # The support-only simulator profile has no host Ethernet interfaces or
    # boot options. Supply one deterministic HTTP-boot-capable host NIC so
    # NICo can resolve and verify the primary boot interface for a zero-DPU
    # Expected Machine.
    location = /redfish/v1/Systems/DGX {
      proxy_ssl_verify off;
      proxy_set_header Accept-Encoding "";
      proxy_set_header If-Match "";
      sub_filter '"BootOptions":' '"EthernetInterfaces":{"@odata.id":"/redfish/v1/Systems/DGX/EthernetInterfaces"},"BootOptions":';
      sub_filter '"Boot":{' '"Boot":{"BootOptions":{"@odata.id":"/redfish/v1/Systems/DGX/BootOptions"},"BootOrder":["Boot0001"],';
      sub_filter '"SerialNumber":"%s"' '"SerialNumber":"%s"';
      proxy_pass https://127.0.0.1:%d;
    }
    location = /redfish/v1/Systems/DGX/EthernetInterfaces {
      default_type application/json;
      return 200 '{"@odata.id":"/redfish/v1/Systems/DGX/EthernetInterfaces","@odata.type":"#EthernetInterfaceCollection.EthernetInterfaceCollection","Name":"Host Ethernet Interfaces","Members":[{"@odata.id":"/redfish/v1/Systems/DGX/EthernetInterfaces/EthernetInterface0"}],"Members@odata.count":1}';
    }
    location = /redfish/v1/Systems/DGX/EthernetInterfaces/EthernetInterface0 {
      default_type application/json;
      return 200 '{"@odata.id":"/redfish/v1/Systems/DGX/EthernetInterfaces/EthernetInterface0","@odata.type":"#EthernetInterface.v1_6_2.EthernetInterface","Id":"EthernetInterface0","Name":"EthernetInterface0","EthernetInterfaceType":"Physical","InterfaceEnabled":true,"LinkStatus":"LinkUp","MACAddress":"%s","PermanentMACAddress":"%s","Status":{"Health":"OK","State":"Enabled"},"UefiDevicePath":"PciRoot(0x0)/Pci(0x1,0x0)"}';
    }
    location = /redfish/v1/Systems/DGX/BootOptions {
      default_type application/json;
      # NICo's AMI client reads expanded Members instead of following links.
      return 200 '{"@odata.id":"/redfish/v1/Systems/DGX/BootOptions","@odata.type":"#BootOptionCollection.BootOptionCollection","Name":"Boot Option Collection","Members":[{"@odata.id":"/redfish/v1/Systems/DGX/BootOptions/Boot0001","@odata.type":"#BootOption.v1_0_4.BootOption","BootOptionEnabled":true,"BootOptionReference":"Boot0001","Description":"DANTE StratumSIM HTTP boot interface","DisplayName":"UEFI HTTP IPv4 (MAC:%s)","Id":"Boot0001","Name":"Boot0001","UefiDevicePath":"PciRoot(0x0)/Pci(0x1,0x0)/MAC(020000002001,0x1)/IPv4(0.0.0.0,0x0,DHCP,0.0.0.0,0.0.0.0,0.0.0.0)/Uri()"}],"Members@odata.count":1}';
    }
    location = /redfish/v1/Systems/DGX/BootOptions/Boot0001 {
      default_type application/json;
      return 200 '{"@odata.id":"/redfish/v1/Systems/DGX/BootOptions/Boot0001","@odata.type":"#BootOption.v1_0_4.BootOption","BootOptionEnabled":true,"BootOptionReference":"Boot0001","Description":"DANTE StratumSIM HTTP boot interface","DisplayName":"UEFI HTTP IPv4 (MAC:%s)","Id":"Boot0001","Name":"Boot0001","UefiDevicePath":"PciRoot(0x0)/Pci(0x1,0x0)/MAC(020000002001,0x1)/IPv4(0.0.0.0,0x0,DHCP,0.0.0.0,0.0.0.0,0.0.0.0)/Uri()"}';
    }
    location = /redfish/v1/Managers/bmc/HostInterfaces/Self {
      proxy_pass http://127.0.0.1:10002;
    }
    # The support-only dgx-h100 profile intentionally rejects reset mutations.
    # Acknowledge only NICo's two lifecycle reset actions so pre-ingestion can
    # advance while inventory remains sourced from the simulator.
    location = /redfish/v1/Managers/bmc/Actions/Manager.Reset {
      if ($request_method = POST) { return 204; }
      return 405;
    }
    location = /redfish/v1/Systems/DGX/Actions/ComputerSystem.Reset {
      if ($request_method = POST) { return 204; }
      return 405;
    }
    location ~ ^(.+)/+$ {
      # Re-run location selection so trailing-slash requests receive the
      # same NICo compatibility fields as their canonical resource paths.
      rewrite ^(.+)/+$ $1 last;
    }
    location / {
      proxy_ssl_verify off;
      proxy_set_header Accept-Encoding "";
      proxy_set_header If-Match "";
      proxy_pass https://127.0.0.1:%d;
    }
  }
}
EOF
exec nginx -c /tmp/redfish-proxy.conf -g 'daemon off;'
`, defaultStratumSIMRedfishProxyPort, req.RedfishPort, rawSerial, shortSerial, req.RedfishPort, StratumSIMHostMACAddress, StratumSIMHostMACAddress, StratumSIMHostMACAddress, StratumSIMHostMACAddress, req.RedfishPort)
	return map[string]interface{}{
		"name": "redfish-path-proxy", "image": req.RedfishProxyImage, "imagePullPolicy": "IfNotPresent",
		"command":         []string{"/bin/sh", "-ec", command},
		"ports":           []map[string]interface{}{{"name": "redfish-proxy", "containerPort": defaultStratumSIMRedfishProxyPort, "protocol": "TCP"}},
		"readinessProbe":  map[string]interface{}{"tcpSocket": map[string]interface{}{"port": "redfish-proxy"}},
		"securityContext": map[string]interface{}{"runAsUser": req.RunAsUser, "runAsNonRoot": true, "allowPrivilegeEscalation": false},
	}
}

func stratumSIMDGXSystemSerial(label string) string {
	digest := sha256.Sum256([]byte(label + "\x00SYSTEM\x00DGX"))
	component := strings.ToUpper(regexp.MustCompile(`[^a-zA-Z0-9]+`).ReplaceAllString(label, "-"))
	component = strings.Trim(component, "-")
	if len(component) > 32 {
		component = strings.TrimRight(component[:32], "-")
	}
	if component == "" {
		component = "OPENBMC"
	}
	return fmt.Sprintf("STRATUMSIM-SYS-%s-DGX-%X", component, digest[:8])
}

func stratumSIMNICoConfiguration(req StratumSIMRequest) ([]byte, error) {
	if !req.EnableRedfish {
		return nil, nil
	}
	configuration := map[string]any{
		"name":        "nico-redfish",
		"version":     "0.2",
		"description": "DANTE-owned NICo Redfish integration fixture",
		"equipment": []map[string]any{{
			"label":     req.RedfishLabel,
			"name":      "NICo StratumSIM DGX H100",
			"type":      req.RedfishType,
			"protocols": []map[string]any{{"type": "Redfish", "address": "0.0.0.0", "port": req.RedfishPort}},
		}},
	}
	encoded, err := json.Marshal(configuration)
	if err != nil {
		return nil, fmt.Errorf("encode StratumSIM NICo configuration: %w", err)
	}
	return encoded, nil
}
