// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
)

const defaultKubernetesStatusProxyPort = 18001

// StartKubernetesStatusProxy starts a Spark-loopback-only, method- and
// path-restricted Kubernetes API proxy for the NICo UI status view.
func (c Client) StartKubernetesStatusProxy(req KubernetesStatusProxyRequest) error {
	if !c.remote {
		return fmt.Errorf("NICo Kubernetes status proxy requires a remote client")
	}
	if req.Port == 0 {
		req.Port = defaultKubernetesStatusProxyPort
	}
	if req.Port < 1 || req.Port > 65535 {
		return fmt.Errorf("NICo Kubernetes status proxy port must be between 1 and 65535")
	}
	script := fmt.Sprintf(`
port=%d
pid_file=/tmp/dante-nico-kubernetes-status.pid
log_file=/tmp/dante-nico-kubernetes-status.log
wait_for_exit() {
  wait_pid="$1"
  for _ in $(seq 1 20); do
    kill -0 "${wait_pid}" 2>/dev/null || return 0
    sleep 0.1
  done
  return 1
}
stop_proxy() {
  stop_pid="$1"
  kill -0 "${stop_pid}" 2>/dev/null || return 0
  cmdline="$(tr '\000' ' ' < "/proc/${stop_pid}/cmdline" 2>/dev/null || true)"
  case "${cmdline}" in
    *"kubectl"*"proxy"*"--port=${port}"*) ;;
    *) echo "refusing to stop PID ${stop_pid}: it is not the DANTE NICo Kubernetes status proxy on port ${port}" >&2; return 1 ;;
  esac
  kill -TERM -- "-${stop_pid}" 2>/dev/null || kill "${stop_pid}" 2>/dev/null || true
  if ! wait_for_exit "${stop_pid}"; then
    kill -KILL -- "-${stop_pid}" 2>/dev/null || kill -KILL "${stop_pid}" 2>/dev/null || true
    wait_for_exit "${stop_pid}" || true
  fi
}
if [ -f "${pid_file}" ]; then
  old_pid="$(cat "${pid_file}" 2>/dev/null || true)"
  case "${old_pid}" in
    ''|*[!0-9]*) rm -f "${pid_file}" ;;
    *)
      if kill -0 "${old_pid}" 2>/dev/null; then
        stop_proxy "${old_pid}" || exit 1
      fi
      rm -f "${pid_file}"
      ;;
  esac
fi
# Recover proxies orphaned by an interrupted or older DANTE run. Match both
# the MicroK8s wrapper and kubectl child, but only for this exact proxy port.
for proc_dir in /proc/[0-9]*; do
  orphan_pid="${proc_dir#/proc/}"
  orphan_cmdline="$(tr '\000' ' ' < "${proc_dir}/cmdline" 2>/dev/null || true)"
  case "${orphan_cmdline}" in
    *"kubectl"*"proxy"*"--port=${port}"*) kill "${orphan_pid}" 2>/dev/null || true ;;
  esac
done
for _ in $(seq 1 20); do
  port_busy=false
  for proc_dir in /proc/[0-9]*; do
    orphan_cmdline="$(tr '\000' ' ' < "${proc_dir}/cmdline" 2>/dev/null || true)"
    case "${orphan_cmdline}" in
      *"kubectl"*"proxy"*"--port=${port}"*) port_busy=true; break ;;
    esac
  done
  [ "${port_busy}" = false ] && break
  sleep 0.1
done
if [ "${port_busy}" != false ]; then
  echo "timed out stopping the prior DANTE NICo Kubernetes status proxy on port ${port}" >&2
  exit 1
fi
nohup setsid microk8s kubectl proxy --address=127.0.0.1 --port="${port}" --accept-hosts='^.*$' --accept-paths='^/(version|api/v1/pods|apis/apps/v1/(deployments|statefulsets|daemonsets)|apis/batch/v1/jobs)$' --reject-methods='POST|PUT|PATCH|DELETE' \
  >"${log_file}" 2>&1 &
proxy_pid=$!
printf '%%s\n' "${proxy_pid}" >"${pid_file}"
ready=false
for _ in $(seq 1 30); do
  if curl --fail --silent "http://127.0.0.1:${port}/version" >/dev/null; then
    ready=true
    break
  fi
  if ! kill -0 "${proxy_pid}" 2>/dev/null; then
    break
  fi
  sleep 1
done
if [ "${ready}" != true ]; then
  cat "${log_file}" >&2 || true
  stop_proxy "${proxy_pid}" || true
  rm -f "${pid_file}"
  exit 1
fi
`, req.Port)
	if _, err := c.remoteScript(script, nil); err != nil {
		return fmt.Errorf("start NICo Kubernetes status proxy on remote host: %w", err)
	}
	return nil
}

// StopKubernetesStatusProxy stops only the process recorded in DANTE's owned
// PID file and verifies its command line before sending a signal.
func (c Client) StopKubernetesStatusProxy(req KubernetesStatusProxyRequest) error {
	if !c.remote {
		return fmt.Errorf("NICo Kubernetes status proxy cleanup requires a remote client")
	}
	if req.Port == 0 {
		req.Port = defaultKubernetesStatusProxyPort
	}
	if req.Port < 1 || req.Port > 65535 {
		return fmt.Errorf("NICo Kubernetes status proxy port must be between 1 and 65535")
	}
	script := kubernetesStatusProxyStopScript(req.Port)
	if _, err := c.remoteScript(script, nil); err != nil {
		return fmt.Errorf("stop NICo Kubernetes status proxy on remote host: %w", err)
	}
	return nil
}

func kubernetesStatusProxyStopScript(port int) string {
	return `
port=` + fmt.Sprint(port) + `
pid_file=/tmp/dante-nico-kubernetes-status.pid
[ -f "${pid_file}" ] || exit 0
pid="$(cat "${pid_file}" 2>/dev/null || true)"
case "${pid}" in
  ''|*[!0-9]*) rm -f "${pid_file}"; exit 0 ;;
esac
if kill -0 "${pid}" 2>/dev/null; then
  cmdline="$(tr '\000' ' ' < "/proc/${pid}/cmdline" 2>/dev/null || true)"
  case "${cmdline}" in
    *"kubectl"*"proxy"*"--port=${port}"*)
      kill -TERM -- "-${pid}" 2>/dev/null || kill "${pid}" 2>/dev/null || true
      for _ in $(seq 1 20); do
        kill -0 "${pid}" 2>/dev/null || break
        sleep 0.1
      done
      ;;
    *) echo "refusing to stop PID ${pid}: it is not the DANTE NICo Kubernetes status proxy" >&2; exit 1 ;;
  esac
fi
rm -f "${pid_file}"
`
}
