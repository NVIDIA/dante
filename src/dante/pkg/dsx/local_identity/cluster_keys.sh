#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Prints a cluster's service-account token issuer and its public signing keys
# (the API server's OpenID discovery document and JWKS) as one JSON object.
# Input (environment): KUBECONFIG_PATH, a kubeconfig on this host.
set -euo pipefail
command -v kubectl >/dev/null || { echo "local-identity: kubectl is required on the target host" >&2; exit 1; }
k=(kubectl --kubeconfig "${KUBECONFIG_PATH:?}" --request-timeout=30s)
issuer=$("${k[@]}" get --raw /.well-known/openid-configuration | python3 -c 'import json,sys; print(json.load(sys.stdin)["issuer"])')
"${k[@]}" get --raw /openid/v1/jwks | python3 -c 'import json,sys; print(json.dumps({"issuer": sys.argv[1], "jwks": json.load(sys.stdin)}))' "$issuer"
