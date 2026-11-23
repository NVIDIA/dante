#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Runs one bao command in DANTE's OpenBao container with the store's root
# token, over TLS to the store. The token goes from the 0600 init record to the
# container on stdin, followed by the request body: neither appears on a
# command line, and the token never leaves this host.
# Inputs (environment): IDENTITY_DIR, BAO_ADDRESS, BAO_ARGS (one argument per
# line), BAO_NAMESPACE (optional), BAO_INPUT (optional request body).
set -euo pipefail
D=${IDENTITY_DIR:?}
# The body can hold secrets: keep it in an unexported variable before any command runs.
input=${BAO_INPUT:-}
unset BAO_INPUT
mapfile -t args <<<"${BAO_ARGS:?}"
token=$(sudo python3 -c 'import json, sys
with open(sys.argv[1]) as f: print(json.load(f)["root_token"])' "$D/openbao/init.json")
namespace=()
[ -n "${BAO_NAMESPACE:-}" ] && namespace=(-e "BAO_NAMESPACE=$BAO_NAMESPACE")
{ printf '%s\n' "$token"; printf '%s' "$input"; } |
  sudo docker exec -i -e "BAO_ADDR=https://${BAO_ADDRESS:?}:8200" -e BAO_CACERT=/openbao/pki/ca.pem ${namespace[@]+"${namespace[@]}"} \
    dante-local-openbao sh -c 'IFS= read -r BAO_TOKEN; export BAO_TOKEN; exec bao "$@"' bao "${args[@]}"
