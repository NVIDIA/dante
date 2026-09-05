// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	defaultStratumSIMRemoteForwardPort = 18089
	stratumSIMManagedByLabel           = "app.kubernetes.io/managed-by"
	stratumSIMManagedByValue           = "DANTE"
)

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
printf 'DANTE_STRATUMSIM_NAMESPACE=%%s\n' "${namespace}"
printf 'DANTE_STRATUMSIM_NAME=%%s\n' "${name}"
printf 'DANTE_STRATUMSIM_IMAGE=%%s\n' %s
`, shellQuote(req.Namespace), shellQuote(req.Name), shellQuote(manifestURL), shellQuote(registryHost), shellQuote(strconv.Itoa(timeout)),
		shellQuote(stratumSIMManagedByValue), shellQuote(stratumSIMManagedByLabel), shellQuote(stratumSIMManagedByValue), shellQuote(req.Image))
	output, err := c.remoteScript(c.withRemoteKubeconfig(script), map[string]string{
		"DANTE_STRATUMSIM_MANIFEST_BASE64": base64.StdEncoding.EncodeToString(manifest),
	})
	if err != nil {
		return StratumSIMResult{}, fmt.Errorf("deploy StratumSIM in MicroK8s: %w", err)
	}
	result := StratumSIMResult{
		Namespace: remoteMarker(output, "DANTE_STRATUMSIM_NAMESPACE"),
		Name:      remoteMarker(output, "DANTE_STRATUMSIM_NAME"),
		Image:     remoteMarker(output, "DANTE_STRATUMSIM_IMAGE"),
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Namespace = req.Namespace
		result.Name = req.Name
		result.Image = req.Image
	}
	result.Service = req.Name
	result.InClusterEndpoint = fmt.Sprintf("http://%s.%s.svc.cluster.local:%d", req.Name, req.Namespace, req.APIPort)
	return result, nil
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
	script := fmt.Sprintf(`
namespace=%s
timeout=%s
removed=false
if microk8s kubectl get namespace "${namespace}" >/dev/null 2>&1; then
  existing_owner="$(microk8s kubectl get namespace "${namespace}" -o jsonpath='{.metadata.labels.app\.kubernetes\.io/managed-by}' 2>/dev/null || true)"
  [ "${existing_owner}" = %s ] || { echo "refusing to remove namespace ${namespace}: it is not owned by DANTE StratumSIM" >&2; exit 1; }
  microk8s kubectl delete namespace "${namespace}" --wait=true --timeout "${timeout}s"
  removed=true
fi
printf 'DANTE_STRATUMSIM_REMOVED=%%s\n' "${removed}"
`, shellQuote(req.Namespace), shellQuote(strconv.Itoa(req.WaitTimeoutSeconds)), shellQuote(stratumSIMManagedByValue))
	output, err := c.remoteScript(c.withRemoteKubeconfig(script), nil)
	if err != nil {
		return StratumSIMDestroyResult{}, fmt.Errorf("destroy StratumSIM from MicroK8s: %w", err)
	}
	return StratumSIMDestroyResult{
		Namespace: req.Namespace,
		Removed:   remoteMarker(output, "DANTE_STRATUMSIM_REMOVED") == "true" || dante_exec.DefaultExecMode == "dry-run",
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
	if _, err := c.remoteScript(c.withRemoteKubeconfig(endpointForwardStartShell(spec, true)), nil); err != nil {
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
`, shellQuote(spec.name), shellQuote(spec.resource), shellQuote(strconv.Itoa(spec.localPort)))
	if _, err := c.remoteScript(script, nil); err != nil {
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
	return len(value) <= 63 && kubernetesNamePattern.MatchString(value)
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

func stratumSIMManifest(req StratumSIMRequest) ([]byte, error) {
	labels := map[string]string{
		"app.kubernetes.io/name":       req.Name,
		"app.kubernetes.io/managed-by": stratumSIMManagedByValue,
	}
	documents := []map[string]interface{}{
		{
			"apiVersion": "v1", "kind": "Namespace",
			"metadata": map[string]interface{}{"name": req.Namespace, "labels": labels},
		},
		{
			"apiVersion": "v1", "kind": "ConfigMap",
			"metadata": map[string]interface{}{"name": req.Name + "-config", "namespace": req.Namespace, "labels": labels},
			"data":     map[string]string{"config.yaml": fmt.Sprintf("api:\n  host: %q\n  port: %d\nlogging:\n  format: %q\n", req.APIHost, req.APIPort, "json")},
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
						"containers": []map[string]interface{}{{
							"name": req.Name, "image": req.Image, "imagePullPolicy": "IfNotPresent", "workingDir": "/var/lib/stratumsim",
							"args": []string{"--simulator-config", "/etc/stratumsim/config.yaml", "--db-mode", req.DatabaseMode},
							"ports": []map[string]interface{}{
								{"name": "api", "containerPort": req.APIPort, "protocol": "TCP"},
								{"name": "webtransport", "containerPort": req.WebTransportPort, "protocol": "UDP"},
							},
							"readinessProbe":  map[string]interface{}{"httpGet": map[string]interface{}{"path": "/api/v1/health", "port": "api"}},
							"securityContext": map[string]interface{}{"runAsUser": req.RunAsUser, "runAsNonRoot": true, "allowPrivilegeEscalation": false},
							"volumeMounts": []map[string]interface{}{
								{"name": "config", "mountPath": "/etc/stratumsim", "readOnly": true},
								{"name": "state", "mountPath": "/var/lib/stratumsim"},
							},
						}},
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
				"ports": []map[string]interface{}{
					{"name": "api", "port": req.APIPort, "targetPort": "api", "protocol": "TCP"},
					{"name": "webtransport", "port": req.WebTransportPort, "targetPort": "webtransport", "protocol": "UDP"},
				},
			},
		},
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
