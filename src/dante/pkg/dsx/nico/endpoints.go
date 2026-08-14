// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	defaultNICoRESTForwardPort = 18388
	defaultTemporalForwardPort = 18088
	defaultKeycloakForwardPort = 18082
)

// StartRESTEndpointForwards creates Spark-loopback-only forwards to the NICo
// REST platform services. DANTE adds a second, private SSH forwarding layer;
// no Kubernetes NodePort or Spark public listener is required.
func (c Client) StartRESTEndpointForwards(req RESTEndpointForwardRequest) error {
	if !c.remote {
		return fmt.Errorf("NICo REST endpoint forwarding requires a remote client")
	}
	req = normalizeRESTEndpointForwardRequest(req)
	for name, port := range map[string]int{
		"REST": req.RESTPort, "Temporal": req.TemporalPort, "Keycloak": req.KeycloakPort,
	} {
		if port < 1 || port > 65535 {
			return fmt.Errorf("NICo %s endpoint forward port must be between 1 and 65535", name)
		}
	}
	for name, endpoint := range map[string]struct {
		namespace string
		service   string
		port      int
	}{
		"REST":     {req.RESTNamespace, req.RESTService, req.RESTServicePort},
		"Temporal": {req.TemporalNamespace, req.TemporalService, req.TemporalServicePort},
		"Keycloak": {req.KeycloakNamespace, req.KeycloakService, req.KeycloakServicePort},
	} {
		if strings.TrimSpace(endpoint.namespace) == "" || strings.TrimSpace(endpoint.service) == "" {
			return fmt.Errorf("NICo %s endpoint namespace and service must be non-empty", name)
		}
		if endpoint.port < 1 || endpoint.port > 65535 {
			return fmt.Errorf("NICo %s Kubernetes service port must be between 1 and 65535", name)
		}
	}

	script := endpointForwardShell("nico-rest", req.RESTPort, req.RESTNamespace, "svc/"+req.RESTService, req.RESTServicePort) +
		endpointForwardShell("temporal", req.TemporalPort, req.TemporalNamespace, "svc/"+req.TemporalService, req.TemporalServicePort)
	if req.KeycloakEnabled {
		script += endpointForwardShell("keycloak", req.KeycloakPort, req.KeycloakNamespace, "svc/"+req.KeycloakService, req.KeycloakServicePort)
	}
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), nil); err != nil {
		return fmt.Errorf("start NICo REST endpoint forwards on remote host: %w", err)
	}
	return nil
}

// StopRESTEndpointForwards stops only port-forward processes recorded in
// DANTE-owned PID files whose command lines still match the expected service.
func (c Client) StopRESTEndpointForwards() error {
	if !c.remote {
		return fmt.Errorf("NICo REST endpoint cleanup requires a remote client")
	}
	script := `
stop_forward() {
  name="$1"
  resource="$2"
  pid_file="/tmp/dante-nico-endpoint-${name}.pid"
  [ -f "${pid_file}" ] || return 0
  pid="$(cat "${pid_file}" 2>/dev/null || true)"
  case "${pid}" in
    ''|*[!0-9]*) rm -f "${pid_file}"; return 0 ;;
  esac
  if kill -0 "${pid}" 2>/dev/null; then
    cmdline="$(tr '\000' ' ' < "/proc/${pid}/cmdline" 2>/dev/null || true)"
    case "${cmdline}" in
      *"kubectl"*"port-forward"*"${resource}"*) kill -- "-${pid}" 2>/dev/null || kill "${pid}" 2>/dev/null || true ;;
      *) echo "refusing to stop PID ${pid}: it is not the DANTE ${name} forward" >&2; return 1 ;;
    esac
  fi
  rm -f "${pid_file}"
}
stop_forward nico-rest svc/nico-rest-api
stop_forward temporal svc/temporal-web
stop_forward keycloak svc/keycloak
`
	if _, err := c.remoteScript(script, nil); err != nil {
		return fmt.Errorf("stop NICo REST endpoint forwards on remote host: %w", err)
	}
	return nil
}

func normalizeRESTEndpointForwardRequest(req RESTEndpointForwardRequest) RESTEndpointForwardRequest {
	if req.RESTPort == 0 {
		req.RESTPort = defaultNICoRESTForwardPort
	}
	if req.TemporalPort == 0 {
		req.TemporalPort = defaultTemporalForwardPort
	}
	if req.KeycloakPort == 0 {
		req.KeycloakPort = defaultKeycloakForwardPort
	}
	if strings.TrimSpace(req.RESTNamespace) == "" {
		req.RESTNamespace = "nico-rest"
	}
	if strings.TrimSpace(req.RESTService) == "" {
		req.RESTService = "nico-rest-api"
	}
	if req.RESTServicePort == 0 {
		req.RESTServicePort = 8388
	}
	if strings.TrimSpace(req.TemporalNamespace) == "" {
		req.TemporalNamespace = "temporal"
	}
	if strings.TrimSpace(req.TemporalService) == "" {
		req.TemporalService = "temporal-web"
	}
	if req.TemporalServicePort == 0 {
		req.TemporalServicePort = 8080
	}
	if strings.TrimSpace(req.KeycloakNamespace) == "" {
		req.KeycloakNamespace = "nico-rest"
	}
	if strings.TrimSpace(req.KeycloakService) == "" {
		req.KeycloakService = "keycloak"
	}
	if req.KeycloakServicePort == 0 {
		req.KeycloakServicePort = 8082
	}
	return req
}

func endpointForwardShell(name string, localPort int, namespace, resource string, servicePort int) string {
	return fmt.Sprintf(`
name=%s
namespace=%s
resource=%s
local_port=%s
service_port=%s
pid_file="/tmp/dante-nico-endpoint-${name}.pid"
log_file="/tmp/dante-nico-endpoint-${name}.log"
if [ -f "${pid_file}" ]; then
  old_pid="$(cat "${pid_file}" 2>/dev/null || true)"
  case "${old_pid}" in
    ''|*[!0-9]*) rm -f "${pid_file}" ;;
    *)
      if kill -0 "${old_pid}" 2>/dev/null; then
        cmdline="$(tr '\000' ' ' < "/proc/${old_pid}/cmdline" 2>/dev/null || true)"
        case "${cmdline}" in
          *"kubectl"*"port-forward"*"${resource}"*) kill -- "-${old_pid}" 2>/dev/null || kill "${old_pid}" 2>/dev/null || true ;;
          *) echo "refusing to replace PID ${old_pid}: it is not the DANTE ${name} forward" >&2; exit 1 ;;
        esac
      fi
      rm -f "${pid_file}"
      ;;
  esac
fi
nohup setsid microk8s kubectl --namespace "${namespace}" port-forward --address 127.0.0.1 "${resource}" "${local_port}:${service_port}" >"${log_file}" 2>&1 &
forward_pid=$!
printf '%%s\n' "${forward_pid}" > "${pid_file}"
ready=false
for _ in $(seq 1 30); do
  if curl --silent --show-error --max-time 2 --output /dev/null "http://127.0.0.1:${local_port}/"; then
    ready=true
    break
  fi
  if ! kill -0 "${forward_pid}" 2>/dev/null; then
    break
  fi
  sleep 1
done
if [ "${ready}" != true ]; then
  cat "${log_file}" >&2 || true
  kill -- "-${forward_pid}" 2>/dev/null || kill "${forward_pid}" 2>/dev/null || true
  rm -f "${pid_file}"
  exit 1
fi
`, shellQuote(name), shellQuote(namespace), shellQuote(resource), shellQuote(strconv.Itoa(localPort)), shellQuote(strconv.Itoa(servicePort)))
}
