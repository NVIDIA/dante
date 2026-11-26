// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import "fmt"

const defaultKubernetesStatusProxyPort = 18001

// KubernetesStatusProxy owns the lifecycle of the Spark-loopback-only,
// method- and path-restricted Kubernetes API proxy used by the NICo UI.
type KubernetesStatusProxy struct {
	client Client
	port   int
}

// KubernetesStatusProxy returns a lifecycle manager for one configured proxy
// port. StartProxy and StopProxy perform port validation so construction stays
// side-effect free.
func (c Client) KubernetesStatusProxy(req KubernetesStatusProxyRequest) KubernetesStatusProxy {
	port := req.Port
	if port == 0 {
		port = defaultKubernetesStatusProxyPort
	}
	return KubernetesStatusProxy{client: c, port: port}
}

// StartProxy replaces only a verifiably DANTE-owned proxy and fails closed
// when an unowned process occupies the configured port.
func (p KubernetesStatusProxy) StartProxy() error {
	if !p.client.remote {
		return fmt.Errorf("NICo Kubernetes status proxy requires a remote client")
	}
	if err := validateKubernetesStatusProxyPort(p.port); err != nil {
		return err
	}
	if _, err := p.client.remoteScript(kubernetesStatusProxyStartScript(p.port), nil); err != nil {
		return fmt.Errorf("start NICo Kubernetes status proxy on remote host: %w", err)
	}
	return nil
}

// StopProxy stops only the process identified by DANTE's port-specific state.
// Stale, malformed, or mismatched state is removed without signaling a process.
func (p KubernetesStatusProxy) StopProxy() error {
	if !p.client.remote {
		return fmt.Errorf("NICo Kubernetes status proxy cleanup requires a remote client")
	}
	if err := validateKubernetesStatusProxyPort(p.port); err != nil {
		return err
	}
	if _, err := p.client.remoteScript(kubernetesStatusProxyStopScript(p.port), nil); err != nil {
		return fmt.Errorf("stop NICo Kubernetes status proxy on remote host: %w", err)
	}
	return nil
}

func validateKubernetesStatusProxyPort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("NICo Kubernetes status proxy port must be between 1 and 65535")
	}
	return nil
}

func kubernetesStatusProxyStateScript(port int) string {
	return fmt.Sprintf(`
port=%d
owner_uid="$(id -u)"
runtime_root="${XDG_RUNTIME_DIR:-/tmp}"
state_dir="${runtime_root}/dante"
state_file="${state_dir}/nico-kubernetes-status-proxy-${port}.state"
log_file="${state_dir}/nico-kubernetes-status-proxy-${port}.log"

prepare_state_dir() {
  umask 077
  if [ -e "${state_dir}" ] && [ ! -d "${state_dir}" ]; then
    echo "DANTE proxy state path is not a directory: ${state_dir}" >&2
    return 1
  fi
  mkdir -p "${state_dir}"
  if [ "$(stat -c '%%u' "${state_dir}")" != "${owner_uid}" ]; then
    echo "DANTE proxy state directory is not owned by UID ${owner_uid}: ${state_dir}" >&2
    return 1
  fi
  chmod 700 "${state_dir}"
}

process_identity() {
  identity_pid="$1"
  [ -r "/proc/${identity_pid}/stat" ] || return 1
  identity_stat="$(cat "/proc/${identity_pid}/stat" 2>/dev/null)" || return 1
  identity_tail="${identity_stat##*) }"
  set -- ${identity_tail}
  [ "$#" -ge 20 ] || return 1
  process_pgid="$3"
  process_start="${20}"
  process_uid="$(stat -c '%%u' "/proc/${identity_pid}" 2>/dev/null)" || return 1
}

process_is_owned() {
  owned_pid="$1"
  owned_start="$2"
  owned_nonce="$3"
  process_identity "${owned_pid}" || return 1
  [ "${process_start}" = "${owned_start}" ] || return 1
  [ "${process_uid}" = "${owner_uid}" ] || return 1
  [ "${process_pgid}" = "${owned_pid}" ] || return 1
  owned_cmdline="$(tr '\000' ' ' < "/proc/${owned_pid}/cmdline" 2>/dev/null)" || return 1
  case "${owned_cmdline}" in
    *"kubectl"*"proxy"*"--port=${port}"*) ;;
    *) return 1 ;;
  esac
  while IFS= read -r -d '' owned_environment; do
    [ "${owned_environment}" = "DANTE_NICO_PROXY_ID=${owned_nonce}" ] && return 0
  done < "/proc/${owned_pid}/environ"
  return 1
}

read_owned_state() {
  [ -f "${state_file}" ] && [ ! -L "${state_file}" ] || return 1
  [ "$(stat -c '%%u' "${state_file}" 2>/dev/null)" = "${owner_uid}" ] || return 1
  state_pid=''
  state_start=''
  state_nonce=''
  state_extra=''
  read -r state_pid state_start state_nonce state_extra < "${state_file}" || return 1
  case "${state_pid}" in ''|*[!0-9]*) return 1 ;; esac
  case "${state_start}" in ''|*[!0-9]*) return 1 ;; esac
  case "${state_nonce}" in ''|*[!0-9a-f]*) return 1 ;; esac
  [ "${#state_nonce}" -eq 32 ] || return 1
  [ -z "${state_extra}" ] || return 1
}

state_matches() {
  expected_pid="$1"
  expected_start="$2"
  expected_nonce="$3"
  read_owned_state || return 1
  [ "${state_pid}" = "${expected_pid}" ] &&
    [ "${state_start}" = "${expected_start}" ] &&
    [ "${state_nonce}" = "${expected_nonce}" ]
}

remove_matching_state() {
  remove_pid="$1"
  remove_start="$2"
  remove_nonce="$3"
  if state_matches "${remove_pid}" "${remove_start}" "${remove_nonce}"; then
    rm -f "${state_file}"
  fi
}

wait_for_exit() {
  wait_pid="$1"
  wait_start="$2"
  wait_nonce="$3"
  for _ in $(seq 1 20); do
    process_is_owned "${wait_pid}" "${wait_start}" "${wait_nonce}" || return 0
    sleep 0.1
  done
  return 1
}

stop_owned_proxy() {
  stop_pid="$1"
  stop_start="$2"
  stop_nonce="$3"
  if ! process_is_owned "${stop_pid}" "${stop_start}" "${stop_nonce}"; then
    [ ! -e "/proc/${stop_pid}" ] && return 0
    return 1
  fi
  kill -TERM -- "-${stop_pid}" 2>/dev/null || return 1
  if ! wait_for_exit "${stop_pid}" "${stop_start}" "${stop_nonce}"; then
    process_is_owned "${stop_pid}" "${stop_start}" "${stop_nonce}" || return 0
    kill -KILL -- "-${stop_pid}" 2>/dev/null || return 1
    wait_for_exit "${stop_pid}" "${stop_start}" "${stop_nonce}" || return 1
  fi
}
`, port)
}

func kubernetesStatusProxyStartScript(port int) string {
	return kubernetesStatusProxyStateScript(port) + `
prepare_state_dir

stopped_owned_proxy=false
if [ -e "${state_file}" ]; then
  if read_owned_state && process_is_owned "${state_pid}" "${state_start}" "${state_nonce}"; then
    stop_owned_proxy "${state_pid}" "${state_start}" "${state_nonce}" || {
      echo "failed to stop the DANTE-owned NICo Kubernetes status proxy on port ${port}" >&2
      exit 1
    }
    stopped_owned_proxy=true
  fi
  rm -f "${state_file}"
fi

if [ "${stopped_owned_proxy}" = true ]; then
  for _ in $(seq 1 20); do
    if ! (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
      break
    fi
    sleep 0.1
  done
fi

if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
  echo "refusing to start NICo Kubernetes status proxy: port ${port} is occupied by an unowned process" >&2
  exit 1
fi

nonce="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
case "${nonce}" in
  ????????????????????????????????) ;;
  *) echo "failed to generate NICo Kubernetes status proxy ownership nonce" >&2; exit 1 ;;
esac

proxy_pid=''
proxy_start=''
state_tmp=''
cleanup_new_proxy() {
  [ -z "${state_tmp}" ] || rm -f "${state_tmp}"
  if [ -n "${proxy_pid}" ] && [ -n "${proxy_start}" ]; then
    stop_owned_proxy "${proxy_pid}" "${proxy_start}" "${nonce}" || true
    remove_matching_state "${proxy_pid}" "${proxy_start}" "${nonce}"
  fi
}
trap cleanup_new_proxy EXIT
trap 'exit 1' HUP INT TERM

nohup env DANTE_NICO_PROXY_ID="${nonce}" setsid microk8s kubectl proxy --address=127.0.0.1 --port="${port}" --accept-hosts='^.*$' --accept-paths='^/(version|api/v1/pods|apis/apps/v1/(deployments|statefulsets|daemonsets)|apis/batch/v1/jobs)$' --reject-methods='POST|PUT|PATCH|DELETE' \
  >"${log_file}" 2>&1 &
proxy_pid=$!

for _ in $(seq 1 20); do
  if process_identity "${proxy_pid}" && [ "${process_pgid}" = "${proxy_pid}" ]; then
    proxy_start="${process_start}"
    if process_is_owned "${proxy_pid}" "${proxy_start}" "${nonce}"; then
      break
    fi
  fi
  kill -0 "${proxy_pid}" 2>/dev/null || break
  sleep 0.1
done
if [ -z "${proxy_start}" ] || ! process_is_owned "${proxy_pid}" "${proxy_start}" "${nonce}"; then
  cat "${log_file}" >&2 || true
  echo "failed to establish ownership of the NICo Kubernetes status proxy on port ${port}" >&2
  exit 1
fi

state_tmp="${state_file}.tmp.$$"
printf '%s %s %s\n' "${proxy_pid}" "${proxy_start}" "${nonce}" > "${state_tmp}"
chmod 600 "${state_tmp}"
mv -f "${state_tmp}" "${state_file}"
state_tmp=''

ready=false
for _ in $(seq 1 30); do
  # Snap wrappers can temporarily change argv while starting kubectl. Keep
  # waiting while the launched process exists, but require full ownership
  # together with HTTP readiness before reporting success.
  if process_is_owned "${proxy_pid}" "${proxy_start}" "${nonce}" &&
      curl --fail --silent --connect-timeout 2 --max-time 3 "http://127.0.0.1:${port}/version" >/dev/null; then
    ready=true
    break
  fi
  kill -0 "${proxy_pid}" 2>/dev/null || break
  sleep 1
done
if [ "${ready}" != true ]; then
  cat "${log_file}" >&2 || true
  echo "NICo Kubernetes status proxy did not become ready on port ${port}" >&2
  exit 1
fi

trap - EXIT HUP INT TERM
`
}

func kubernetesStatusProxyStopScript(port int) string {
	return kubernetesStatusProxyStateScript(port) + `
prepare_state_dir
[ -e "${state_file}" ] || exit 0

if ! read_owned_state; then
  rm -f "${state_file}"
  exit 0
fi
if ! process_is_owned "${state_pid}" "${state_start}" "${state_nonce}"; then
  rm -f "${state_file}"
  exit 0
fi

stop_owned_proxy "${state_pid}" "${state_start}" "${state_nonce}" || {
  echo "failed to stop the DANTE-owned NICo Kubernetes status proxy on port ${port}" >&2
  exit 1
}
remove_matching_state "${state_pid}" "${state_start}" "${state_nonce}"
`
}
