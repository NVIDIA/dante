#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

if [ "$#" -ne 2 ]; then
    echo "usage: $0 <tls-root> <switch-domain>" >&2
    exit 2
fi

tls_root=$1
domain=$2

if [ -z "$tls_root" ] || [ "$tls_root" = / ] || [ -z "$domain" ]; then
    echo "TLS root and switch domain must be non-empty; TLS root cannot be /" >&2
    exit 2
fi

server_dir="$tls_root/switch/$domain"
client_dir="$tls_root/client/$domain"
runner_dir="$tls_root/runner/$domain"
work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT

# RMS and the test runner mount this shared volume. A targeted
# `docker compose up` can recreate preflight while those services are running,
# so retain a complete, still-valid bundle instead of replacing its CA.
if [ -s "$tls_root/ca.pem" ] \
    && [ -s "$server_dir/client.pem" ] && [ -s "$server_dir/client.key" ] \
    && [ -s "$client_dir/client.pem" ] && [ -s "$client_dir/client.key" ] \
    && [ -s "$runner_dir/client.pem" ] && [ -s "$runner_dir/client.key" ] \
    && openssl x509 -checkend 300 -noout -in "$tls_root/ca.pem" >/dev/null 2>&1 \
    && openssl verify -CAfile "$tls_root/ca.pem" -purpose sslserver \
        -verify_hostname "$domain" "$server_dir/client.pem" >/dev/null 2>&1 \
    && openssl verify -CAfile "$tls_root/ca.pem" -purpose sslclient \
        "$client_dir/client.pem" "$runner_dir/client.pem" >/dev/null 2>&1; then
    exit 0
fi

rm -rf "$tls_root/switch" "$tls_root/client" "$tls_root/runner"
install -d -m 0700 "$server_dir" "$client_dir" "$runner_dir"
umask 077

ca_key="$work_dir/ca.key"
server_csr="$work_dir/server.csr"
client_csr="$work_dir/client.csr"
runner_csr="$work_dir/runner.csr"
server_extensions="$work_dir/server.ext"
client_extensions="$work_dir/client.ext"

printf '%s\n' \
    'basicConstraints=critical,CA:FALSE' \
    'keyUsage=critical,digitalSignature,keyEncipherment' \
    'extendedKeyUsage=serverAuth' \
    "subjectAltName=DNS:$domain" > "$server_extensions"
printf '%s\n' \
    'basicConstraints=critical,CA:FALSE' \
    'keyUsage=critical,digitalSignature,keyEncipherment' \
    'extendedKeyUsage=clientAuth' > "$client_extensions"

openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days 2 \
    -subj '/CN=rms-switch-ca' \
    -addext 'basicConstraints=critical,CA:TRUE' \
    -addext 'keyUsage=critical,keyCertSign,cRLSign' \
    -keyout "$ca_key" \
    -out "$tls_root/ca.pem" >/dev/null 2>&1

openssl req -newkey rsa:2048 -nodes -sha256 \
    -subj "/CN=$domain" \
    -keyout "$server_dir/client.key" \
    -out "$server_csr" >/dev/null 2>&1
openssl x509 -req -sha256 -days 2 \
    -in "$server_csr" \
    -CA "$tls_root/ca.pem" \
    -CAkey "$ca_key" \
    -CAcreateserial \
    -extfile "$server_extensions" \
    -out "$server_dir/client.pem" >/dev/null 2>&1

openssl req -newkey rsa:2048 -nodes -sha256 \
    -subj '/CN=rms-secure-switch' \
    -keyout "$client_dir/client.key" \
    -out "$client_csr" >/dev/null 2>&1
openssl x509 -req -sha256 -days 2 \
    -in "$client_csr" \
    -CA "$tls_root/ca.pem" \
    -CAkey "$ca_key" \
    -CAserial "$tls_root/ca.srl" \
    -extfile "$client_extensions" \
    -out "$client_dir/client.pem" >/dev/null 2>&1

openssl req -newkey rsa:2048 -nodes -sha256 \
    -subj '/CN=rms-test-runner' \
    -keyout "$runner_dir/client.key" \
    -out "$runner_csr" >/dev/null 2>&1
openssl x509 -req -sha256 -days 2 \
    -in "$runner_csr" \
    -CA "$tls_root/ca.pem" \
    -CAkey "$ca_key" \
    -CAserial "$tls_root/ca.srl" \
    -extfile "$client_extensions" \
    -out "$runner_dir/client.pem" >/dev/null 2>&1

cp "$tls_root/ca.pem" "$server_dir/ca.pem"
cp "$tls_root/ca.pem" "$client_dir/ca.pem"
cp "$tls_root/ca.pem" "$runner_dir/ca.pem"
chmod 0444 "$tls_root/ca.pem" "$server_dir/ca.pem" \
    "$server_dir/client.pem" "$client_dir/ca.pem" "$client_dir/client.pem" \
    "$runner_dir/ca.pem" "$runner_dir/client.pem"
chmod 0400 "$server_dir/client.key" "$client_dir/client.key" \
    "$runner_dir/client.key"

openssl verify -CAfile "$tls_root/ca.pem" -purpose sslserver \
    -verify_hostname "$domain" "$server_dir/client.pem"
openssl verify -CAfile "$tls_root/ca.pem" -purpose sslclient \
    "$client_dir/client.pem"
openssl verify -CAfile "$tls_root/ca.pem" -purpose sslclient \
    "$runner_dir/client.pem"
