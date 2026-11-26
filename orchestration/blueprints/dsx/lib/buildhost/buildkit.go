// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package buildhost provides shared build-host setup recipes.
package buildhost

const ReconcileBuilder = `builder_create_args=(--name "${builder_name}" --driver docker-container --driver-opt network=host)
if [ -n "${builder_config}" ]; then
  builder_create_args+=(--buildkitd-config "${builder_config}")
fi
if docker buildx inspect "${builder_name}" >/dev/null 2>&1; then
  # Recreate the dedicated builder so endpoint and TLS-mode changes take
  # effect. Keep its BuildKit state so cached layers remain reusable.
  docker buildx rm --force --keep-state "${builder_name}"
fi
docker buildx create "${builder_create_args[@]}"
docker buildx inspect --bootstrap "${builder_name}" >/dev/null`

func BuilderSetup(reuse bool) string {
	if reuse {
		return `docker buildx inspect --bootstrap "${builder_name}" >/dev/null || {
  echo "configured existing NICo Buildx builder is unavailable: ${builder_name}" >&2
  exit 1
}`
	}
	return ReconcileBuilder
}

const ConfigureDNS = `dns_source=
for candidate in /run/systemd/resolve/resolv.conf /etc/resolv.conf; do
  if [ -r "${candidate}" ] && awk '$1 == "nameserver" && $2 !~ /^(127\.|::1$)/ && $2 ~ /^[0-9A-Fa-f:.]+$/ { found=1 } END { exit !found }' "${candidate}"; then
    dns_source="${candidate}"
    break
  fi
done
if [ -n "${dns_source}" ]; then
  dns_nameservers="$(awk '$1 == "nameserver" && $2 !~ /^(127\.|::1$)/ && $2 ~ /^[0-9A-Fa-f:.]+$/ && !seen[$2]++ { printf "%s\"%s\"", separator, $2; separator=", " }' "${dns_source}")"
  printf '\n[dns]\n  nameservers = [%s]\n' "${dns_nameservers}" >>"${builder_config}"
fi`

const ValidateDNS = `dns_preflight_dockerfile='FROM debian:bookworm-slim
RUN getent ahosts deb.debian.org >/dev/null'
dns_preflight_ok=false
dns_preflight_failure=dns
for dns_attempt in 1 2 3 4 5; do
  : >"${preflight_log}"
  if printf '%s\n' "${dns_preflight_dockerfile}" | docker buildx build --builder "${builder_name}" --progress plain --network default - 2>&1 | tee "${preflight_log}"; then
    dns_preflight_ok=true
    break
  fi
  if grep -Fq '429 Too Many Requests' "${preflight_log}"; then
    dns_preflight_failure=dockerhub-rate-limit
  else
    dns_preflight_failure=dns
  fi
  if [ "${dns_attempt}" -lt 5 ]; then
    retry_delay=5
    if [ "${dns_preflight_failure}" = dockerhub-rate-limit ]; then
      retry_delay=$((30 << (dns_attempt - 1)))
      echo "Docker Hub rate limited BuildKit preflight attempt ${dns_attempt}/5; retrying in ${retry_delay} seconds" >&2
    else
      echo "BuildKit DNS preflight attempt ${dns_attempt}/5 failed; retrying in ${retry_delay} seconds" >&2
    fi
    sleep "${retry_delay}"
  fi
done
if ! "${dns_preflight_ok}"; then
  if [ "${dns_preflight_failure}" = dockerhub-rate-limit ]; then
    echo "Docker Hub rate limited BuildKit after 5 attempts; authenticate Docker Hub pulls or configure a registry mirror" >&2
  else
    echo "BuildKit cannot resolve deb.debian.org after 5 attempts; check the target host's upstream DNS configuration" >&2
  fi
  exit 1
fi`
