#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

: "${NATS_SERVER:?NATS_SERVER is required}"

log() {
	echo "[nats-stream-create] $*"
}

setup_nats_auth() {
	if [ -z "${OAUTH_ISSUER_URL:-}${OAUTH_CLIENT_ID:-}${OAUTH_CLIENT_SECRET:-}" ]; then
		log "OAuth not configured; connecting to NATS without a token"
		NATS_TOKEN=""
		return 0
	fi

	: "${OAUTH_ISSUER_URL:?OAUTH_ISSUER_URL is required when OAuth is configured}"
	: "${OAUTH_CLIENT_ID:?OAUTH_CLIENT_ID is required when OAuth is configured}"
	: "${OAUTH_CLIENT_SECRET:?OAUTH_CLIENT_SECRET is required when OAuth is configured}"

	NATS_TOKEN="$(fetch_oauth_token)"
}

fetch_oauth_token() {
	issuer_url="${OAUTH_ISSUER_URL%/}"
	token_url="$(curl -fsS "$issuer_url/.well-known/openid-configuration" |
		sed -n 's/.*"token_endpoint"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')"
	[ -n "$token_url" ]

	set -- -fsS -u "${OAUTH_CLIENT_ID}:${OAUTH_CLIENT_SECRET}" \
		-H "Content-Type: application/x-www-form-urlencoded" \
		--data-urlencode grant_type=client_credentials
	if [ -n "${OAUTH_SCOPES:-}" ]; then
		set -- "$@" --data-urlencode "scope=$OAUTH_SCOPES"
	fi

	token="$(curl "$@" "$token_url" | sed -n 's/.*"access_token"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')"
	[ -n "$token" ]
	printf '%s' "$token"
}

run_nats() {
	if [ -n "$NATS_TOKEN" ]; then
		nats --server "$NATS_SERVER" --token "$NATS_TOKEN" "$@"
	else
		nats --server "$NATS_SERVER" "$@"
	fi
}

add_stream() {
	stream_name="$1"
	subject="$2"

	log "Creating NATS stream $stream_name"
	output="$(run_nats stream add "$stream_name" \
		--subjects "$subject" \
		--retention limits \
		--storage memory \
		--discard old \
		--max-consumers=-1 \
		--max-msgs=-1 \
		--max-bytes=-1 \
		--max-age 72h \
		--max-msg-size=-1 \
		--replicas 3 \
		--defaults 2>&1)" || {
		case "$output" in
			*"already exists"*|*"already in use"*)
				log "NATS stream $stream_name already exists"
				return 0
				;;
		esac
		printf '%s\n' "$output" >&2
		return 1
	}
	printf '%s\n' "$output"
}

setup_nats_auth
add_stream "COMPUTE_API_INSTANCE_COMMANDS" "com.nvidia.launchlayer.compute.instance.command.>"
add_stream "COMPUTE_LEDGER_INSTANCE_EVENTS" "com.nvidia.launchlayer.compute.instance.event.>"
