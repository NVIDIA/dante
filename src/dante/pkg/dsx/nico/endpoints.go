// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	defaultNICoRESTForwardPort                = 18388
	defaultTemporalForwardPort                = 18088
	defaultKeycloakForwardPort                = 18082
	defaultEndpointForwardRestartInitialDelay = time.Second
	defaultEndpointForwardRestartMaxDelay     = 30 * time.Second
	defaultEndpointForwardStableDuration      = 30 * time.Second
)

var errEndpointForwardStopped = errors.New("NICo endpoint forward supervision stopped")

type endpointForwardSpec struct {
	name        string
	localPort   int
	namespace   string
	resource    string
	servicePort int
	healthPath  string
}

type endpointForwardSupervisorConfig struct {
	restartInitialDelay time.Duration
	restartMaxDelay     time.Duration
	stableDuration      time.Duration
}

type endpointForwardSupervisorHandle struct {
	cancel context.CancelFunc
}

var endpointForwardSupervisors = struct {
	sync.Mutex
	handles map[string]*endpointForwardSupervisorHandle
}{handles: make(map[string]*endpointForwardSupervisorHandle)}

// StartRESTEndpointForwards creates Spark-loopback-only forwards to the NICo
// REST platform services. DANTE adds a second, private SSH forwarding layer;
// no Kubernetes NodePort or Spark public listener is required. Each remote
// kubectl process is supervised and restarted after an unexpected exit.
func (c Client) StartRESTEndpointForwards(req RESTEndpointForwardRequest) error {
	if !c.remote {
		return fmt.Errorf("NICo REST endpoint forwarding requires a remote client")
	}
	req = normalizeRESTEndpointForwardRequest(req)
	specs := restEndpointForwardSpecs(req)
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

	for _, spec := range specs {
		cancelEndpointForwardSupervisor(c, spec)
	}
	var script strings.Builder
	for _, spec := range specs {
		script.WriteString(endpointForwardStartShell(spec, true))
	}
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script.String()), nil); err != nil {
		return fmt.Errorf("start NICo REST endpoint forwards on remote host: %w", err)
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return nil
	}
	for _, spec := range specs {
		startEndpointForwardSupervisor(c, spec)
	}
	return nil
}

// StopRESTEndpointForwards stops only port-forward processes recorded in
// DANTE-owned PID files whose command lines still match the expected service.
// Stop markers prevent a concurrent supervisor from recreating a forward.
func (c Client) StopRESTEndpointForwards() error {
	if !c.remote {
		return fmt.Errorf("NICo REST endpoint cleanup requires a remote client")
	}
	for _, spec := range restEndpointForwardSpecs(normalizeRESTEndpointForwardRequest(RESTEndpointForwardRequest{KeycloakEnabled: true})) {
		cancelEndpointForwardSupervisor(c, spec)
	}
	script := `
stop_forward() {
  name="$1"
  resource="$2"
  for pid_file in "/tmp/dante-nico-endpoint-${name}.pid" /tmp/dante-nico-endpoint-${name}-*.pid; do
    [ -f "${pid_file}" ] || continue
    stop_file="${pid_file%.pid}.stop"
    : > "${stop_file}"
    pid="$(cat "${pid_file}" 2>/dev/null || true)"
    case "${pid}" in
      ''|*[!0-9]*) rm -f "${pid_file}"; continue ;;
    esac
    if kill -0 "${pid}" 2>/dev/null; then
      cmdline="$(tr '\000' ' ' < "/proc/${pid}/cmdline" 2>/dev/null || true)"
      case "${cmdline}" in
        *"kubectl"*"port-forward"*"${resource}"*) kill -- "-${pid}" 2>/dev/null || kill "${pid}" 2>/dev/null || true ;;
        *) echo "refusing to stop PID ${pid}: it is not the DANTE ${name} forward" >&2; return 1 ;;
      esac
    fi
    rm -f "${pid_file}"
  done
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

// StopRESTEndpointForwardSupervision stops this client's in-process monitor
// goroutines without removing the remote port forwards they supervise. Tasks
// call this before closing their shared SSH client so expected shutdown is not
// reported as an endpoint failure.
func (c Client) StopRESTEndpointForwardSupervision() {
	cancelEndpointForwardSupervisors(c)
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

func restEndpointForwardSpecs(req RESTEndpointForwardRequest) []endpointForwardSpec {
	specs := []endpointForwardSpec{
		{
			name:        "nico-rest",
			localPort:   req.RESTPort,
			namespace:   req.RESTNamespace,
			resource:    "svc/" + req.RESTService,
			servicePort: req.RESTServicePort,
		},
		{
			name:        "temporal",
			localPort:   req.TemporalPort,
			namespace:   req.TemporalNamespace,
			resource:    "svc/" + req.TemporalService,
			servicePort: req.TemporalServicePort,
		},
	}
	if req.KeycloakEnabled {
		specs = append(specs, endpointForwardSpec{
			name:        "keycloak",
			localPort:   req.KeycloakPort,
			namespace:   req.KeycloakNamespace,
			resource:    "svc/" + req.KeycloakService,
			servicePort: req.KeycloakServicePort,
		})
	}
	return specs
}

func endpointForwardShell(name string, localPort int, namespace, resource string, servicePort int) string {
	return endpointForwardStartShell(endpointForwardSpec{
		name:        name,
		localPort:   localPort,
		namespace:   namespace,
		resource:    resource,
		servicePort: servicePort,
	}, true)
}

func endpointForwardStartShell(spec endpointForwardSpec, clearStopMarker bool) string {
	healthPath := strings.TrimSpace(spec.healthPath)
	if healthPath == "" {
		healthPath = "/"
	}
	stopMarkerSetup := `[ -f "${stop_file}" ] && { printf 'DANTE_NICO_ENDPOINT_FORWARD_STOPPED=%s\n' "${name}"; exit 0; }`
	if clearStopMarker {
		stopMarkerSetup = `rm -f "${stop_file}"`
	}
	return fmt.Sprintf(`
name=%s
namespace=%s
resource=%s
local_port=%s
service_port=%s
health_path=%s
pid_file="/tmp/dante-nico-endpoint-${name}-${local_port}.pid"
log_file="/tmp/dante-nico-endpoint-${name}-${local_port}.log"
stop_file="/tmp/dante-nico-endpoint-${name}-${local_port}.stop"
%s
stop_matching_forwards() {
  for cmdline_file in /proc/[0-9]*/cmdline; do
    [ -r "${cmdline_file}" ] || continue
    candidate_pid="${cmdline_file#/proc/}"
    candidate_pid="${candidate_pid%%/*}"
    cmdline="$(tr '\000' ' ' < "${cmdline_file}" 2>/dev/null || true)"
    case "${cmdline}" in
      *"kubectl"*"port-forward"*"${resource}"*"${local_port}:${service_port}"*)
        kill -- "-${candidate_pid}" 2>/dev/null || kill "${candidate_pid}" 2>/dev/null || true
        ;;
    esac
  done
}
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
# A canceled supervisor can still have a remote waiter unwinding. If that
# waiter removed the replacement PID file, recover by stopping only processes
# whose full command line matches this DANTE-owned forward exactly.
stop_matching_forwards
nohup setsid microk8s kubectl --namespace "${namespace}" port-forward --address 127.0.0.1 "${resource}" "${local_port}:${service_port}" >"${log_file}" 2>&1 &
forward_pid=$!
printf '%%s\n' "${forward_pid}" > "${pid_file}"
ready=false
for _ in $(seq 1 30); do
  if [ -f "${stop_file}" ]; then
    kill -- "-${forward_pid}" 2>/dev/null || kill "${forward_pid}" 2>/dev/null || true
    rm -f "${pid_file}"
    printf 'DANTE_NICO_ENDPOINT_FORWARD_STOPPED=%%s\n' "${name}"
    exit 0
  fi
  # These browser services do not share a health route. Any HTTP response,
  # including a root-path 404, proves that the Service accepted the forwarded
  # connection; curl still fails for connection and transport errors.
  if curl --silent --show-error --max-time 2 --output /dev/null "http://127.0.0.1:${local_port}${health_path}"; then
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
printf 'DANTE_NICO_ENDPOINT_FORWARD_READY=%%s\n' "${name}"
`, shellQuote(spec.name), shellQuote(spec.namespace), shellQuote(spec.resource), shellQuote(strconv.Itoa(spec.localPort)), shellQuote(strconv.Itoa(spec.servicePort)), shellQuote(healthPath), stopMarkerSetup)
}

func endpointForwardWaitShell(spec endpointForwardSpec) string {
	return fmt.Sprintf(`
name=%s
resource=%s
local_port=%s
pid_file="/tmp/dante-nico-endpoint-${name}-${local_port}.pid"
stop_file="/tmp/dante-nico-endpoint-${name}-${local_port}.stop"
clear_pid_file_if_owned() {
  [ "$(cat "${pid_file}" 2>/dev/null || true)" = "${forward_pid}" ] && rm -f "${pid_file}"
}
if [ -f "${stop_file}" ]; then
  printf 'DANTE_NICO_ENDPOINT_FORWARD_STOPPED=%%s\n' "${name}"
  exit 0
fi
if [ ! -f "${pid_file}" ]; then
  printf 'DANTE_NICO_ENDPOINT_FORWARD_EXITED=%%s\n' "${name}"
  exit 0
fi
forward_pid="$(cat "${pid_file}" 2>/dev/null || true)"
case "${forward_pid}" in
  ''|*[!0-9]*)
    clear_pid_file_if_owned
    printf 'DANTE_NICO_ENDPOINT_FORWARD_EXITED=%%s\n' "${name}"
    exit 0
    ;;
esac
cmdline="$(tr '\000' ' ' < "/proc/${forward_pid}/cmdline" 2>/dev/null || true)"
case "${cmdline}" in
  *"kubectl"*"port-forward"*"${resource}"*) ;;
  *)
    clear_pid_file_if_owned
    printf 'DANTE_NICO_ENDPOINT_FORWARD_EXITED=%%s\n' "${name}"
    exit 0
    ;;
esac
while kill -0 "${forward_pid}" 2>/dev/null; do
  if [ -f "${stop_file}" ]; then
    printf 'DANTE_NICO_ENDPOINT_FORWARD_STOPPED=%%s\n' "${name}"
    exit 0
  fi
  sleep 1
done
clear_pid_file_if_owned
printf 'DANTE_NICO_ENDPOINT_FORWARD_EXITED=%%s\n' "${name}"
`, shellQuote(spec.name), shellQuote(spec.resource), shellQuote(strconv.Itoa(spec.localPort)))
}

func startEndpointForwardSupervisor(c Client, spec endpointForwardSpec) {
	key := endpointForwardSupervisorKey(c, spec)
	ctx, cancel := context.WithCancel(context.Background())
	handle := &endpointForwardSupervisorHandle{cancel: cancel}

	endpointForwardSupervisors.Lock()
	if existing := endpointForwardSupervisors.handles[key]; existing != nil {
		existing.cancel()
	}
	endpointForwardSupervisors.handles[key] = handle
	endpointForwardSupervisors.Unlock()

	waitForExit := func() error {
		output, err := c.remoteScriptCapture(endpointForwardWaitShell(spec), nil)
		if strings.Contains(output, "DANTE_NICO_ENDPOINT_FORWARD_STOPPED=") {
			return errEndpointForwardStopped
		}
		if isTerminalEndpointForwardError(err) {
			return errEndpointForwardStopped
		}
		return err
	}
	restart := func() error {
		output, err := c.remoteScriptCapture(c.withRemoteKubeconfig(endpointForwardStartShell(spec, false)), nil)
		if strings.Contains(output, "DANTE_NICO_ENDPOINT_FORWARD_STOPPED=") {
			return errEndpointForwardStopped
		}
		if isTerminalEndpointForwardError(err) {
			return errEndpointForwardStopped
		}
		return err
	}

	go func() {
		defer func() {
			endpointForwardSupervisors.Lock()
			if endpointForwardSupervisors.handles[key] == handle {
				delete(endpointForwardSupervisors.handles, key)
			}
			endpointForwardSupervisors.Unlock()
		}()
		superviseEndpointForward(ctx, spec, waitForExit, restart, endpointForwardSupervisorConfig{
			restartInitialDelay: defaultEndpointForwardRestartInitialDelay,
			restartMaxDelay:     defaultEndpointForwardRestartMaxDelay,
			stableDuration:      defaultEndpointForwardStableDuration,
		})
	}()
}

func isTerminalEndpointForwardError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "ssh client is closed") || strings.Contains(message, "use of closed network connection")
}

func cancelEndpointForwardSupervisors(c Client) {
	prefix := endpointForwardSupervisorScope(c) + "/"
	endpointForwardSupervisors.Lock()
	for key, handle := range endpointForwardSupervisors.handles {
		if strings.HasPrefix(key, prefix) {
			handle.cancel()
			delete(endpointForwardSupervisors.handles, key)
		}
	}
	endpointForwardSupervisors.Unlock()
}

func cancelEndpointForwardSupervisor(c Client, spec endpointForwardSpec) {
	key := endpointForwardSupervisorKey(c, spec)
	endpointForwardSupervisors.Lock()
	if handle := endpointForwardSupervisors.handles[key]; handle != nil {
		handle.cancel()
		delete(endpointForwardSupervisors.handles, key)
	}
	endpointForwardSupervisors.Unlock()
}

func endpointForwardSupervisorKey(c Client, spec endpointForwardSpec) string {
	return fmt.Sprintf("%s/%s/%d", endpointForwardSupervisorScope(c), spec.name, spec.localPort)
}

func endpointForwardSupervisorScope(c Client) string {
	if c.sshClient == nil {
		return "dry-run"
	}
	if remote := c.sshClient.RemoteAddr(); remote != nil {
		return remote.String()
	}
	return fmt.Sprintf("ssh-client-%p", c.sshClient)
}

func superviseEndpointForward(
	ctx context.Context,
	spec endpointForwardSpec,
	waitForExit func() error,
	restart func() error,
	conf endpointForwardSupervisorConfig,
) {
	conf = normalizeEndpointForwardSupervisorConfig(conf)
	startedAt := time.Now()
	failureStreak := 0
	for {
		err := waitForExit()
		if ctx.Err() != nil || errors.Is(err, errEndpointForwardStopped) {
			return
		}
		failureStreak = endpointForwardFailureStreak(failureStreak, time.Since(startedAt), conf)
		if err != nil {
			log.Warn("NICo endpoint forward monitor failed", "name", spec.name, "local", spec.localPort, "error", err)
		} else {
			log.Warn("NICo endpoint forward exited; restarting", "name", spec.name, "local", spec.localPort, "remote", spec.servicePort)
		}

		for {
			delay := endpointForwardRestartDelay(failureStreak, conf)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}

			err = restart()
			if ctx.Err() != nil || errors.Is(err, errEndpointForwardStopped) {
				return
			}
			if err != nil {
				log.Warn("NICo endpoint forward restart failed", "name", spec.name, "local", spec.localPort, "remote", spec.servicePort, "attempt", failureStreak, "error", err)
				failureStreak++
				continue
			}

			startedAt = time.Now()
			log.Notice("NICo endpoint forward restarted", "name", spec.name, "local", spec.localPort, "remote", spec.servicePort)
			break
		}
	}
}

func normalizeEndpointForwardSupervisorConfig(conf endpointForwardSupervisorConfig) endpointForwardSupervisorConfig {
	if conf.restartInitialDelay <= 0 {
		conf.restartInitialDelay = defaultEndpointForwardRestartInitialDelay
	}
	if conf.restartMaxDelay <= 0 {
		conf.restartMaxDelay = defaultEndpointForwardRestartMaxDelay
	}
	if conf.restartMaxDelay < conf.restartInitialDelay {
		conf.restartMaxDelay = conf.restartInitialDelay
	}
	if conf.stableDuration <= 0 {
		conf.stableDuration = defaultEndpointForwardStableDuration
	}
	return conf
}

func endpointForwardFailureStreak(previous int, ranFor time.Duration, conf endpointForwardSupervisorConfig) int {
	conf = normalizeEndpointForwardSupervisorConfig(conf)
	if ranFor >= conf.stableDuration {
		previous = 0
	}
	return previous + 1
}

func endpointForwardRestartDelay(failureStreak int, conf endpointForwardSupervisorConfig) time.Duration {
	conf = normalizeEndpointForwardSupervisorConfig(conf)
	if failureStreak < 1 {
		failureStreak = 1
	}
	delay := conf.restartInitialDelay
	for i := 1; i < failureStreak && delay < conf.restartMaxDelay; i++ {
		if delay > conf.restartMaxDelay/2 {
			return conf.restartMaxDelay
		}
		delay *= 2
	}
	if delay > conf.restartMaxDelay {
		return conf.restartMaxDelay
	}
	return delay
}
