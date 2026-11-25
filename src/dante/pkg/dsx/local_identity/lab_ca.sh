#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Prints the local identity CA (key and certificate) as one JSON object,
# {"pem_bundle": ...}, for import into an OpenBao PKI mount. The caller
# captures it without logging and keeps it in memory only.
set -euo pipefail
D=${IDENTITY_DIR:?}
sudo cat "$D/pki/ca.key" "$D/pki/ca.pem" | python3 -c 'import json,sys; print(json.dumps({"pem_bundle": sys.stdin.read()}))'
