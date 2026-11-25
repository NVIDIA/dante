# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import shlex


def configure_plaintext_rms_check(root, endpoint):
    script = root / "helm-prereqs/health-check.sh"
    original = script.read_text()
    namespace = 'RMS_NS="${RMS_NS:-rack-manager}"'
    secrets = '''  for _S in rms-api-server-certificate rms.nico.nico-pg-cluster.credentials; do
    _check_secret_exists "${RMS_NS}" "${_S}"
  done'''
    database = '  _check_secret_exists "${RMS_NS}" rms.nico.nico-pg-cluster.credentials'
    method = shlex.quote(endpoint.rstrip("/") + "/rack_manager.RackManager/GetVersion")
    # Five zero bytes encode one uncompressed, empty protobuf request. Check the
    # RPC status trailer because gRPC errors can also carry HTTP status 200.
    probe = r'''if _RMS_HEADERS=$(printf '\000\000\000\000\000' | kc exec -i -n "${NICO_NS}" deploy/nico-api -- \
    curl --noproxy '*' --http2-prior-knowledge --fail --silent --show-error --max-time 10 \
      -H 'content-type: application/grpc' -H 'te: trailers' --data-binary @- \
      -D - -o /dev/null -- ENDPOINT) && \
    grep -Eiq '^grpc-status:[[:blank:]]*0[[:space:]]*$' <<< "${_RMS_HEADERS}"; then
  pass "RMS plaintext gRPC GetVersion from NICo API"
else
  fail "RMS plaintext gRPC GetVersion from NICo API"
fi'''.replace("ENDPOINT", method)
    with_probe = namespace + "\n" + probe
    if original.count(with_probe) == 1 and original.count(database) == 1 and secrets not in original:
        return
    if original.count(namespace) != 1 or original.count(secrets) != 1 or database in original:
        raise ValueError("unsupported RMS health check in NICo lab")
    script.write_text(original.replace(namespace, with_probe).replace(secrets, database))
