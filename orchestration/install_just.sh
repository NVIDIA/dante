#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

JUST_VERSION=1.39.0
ARCH=${ARCH:-$(arch)}
INSTALL_DIR=${INSTALL_DIR:-${HOME}/.local/bin}
OS=${OS:-$(uname)}

install_just() {
	with_retry curl -L -f -o /tmp/just.tar.gz https://github.com/casey/just/releases/download/${JUST_VERSION}/just-${JUST_VERSION}-${ARCH_KEY}-${OS_KEY}.tar.gz
	tar xzf /tmp/just.tar.gz -C /tmp
	mkdir -p ${INSTALL_DIR}
	mv /tmp/just ${INSTALL_DIR}/just
}

with_retry() {
	local RETRY=5
  	local COMMAND="$@"

	for ((i=1; i<=RETRY; i++)); do
		set +e
		$COMMAND
		local EXIT_CODE=$?
		set -e
		if [ $EXIT_CODE -eq 0 ]; then
			echo "Command succeeded on attempt $i"
			return $EXIT_CODE
		else
			echo "Command failed on attempt $i, retrying in 2 seconds..."
			sleep 2
		fi
	done

	echo "Command failed after $RETRY attempts"
	exit $EXIT_CODE
}

main() {
	which curl
	which tar

	case "${OS}" in
	"Linux")
		OS_KEY=unknown-linux-musl
		;;
	"Darwin")
		OS_KEY=apple-darwin
		;;
	*)
		echo "OS not understood - please raise issue."
		exit 1
		;;
	esac

	case "${ARCH}" in
	"x86_64")
		ARCH_KEY="x86_64"
		;;
	"arm64" | "aarch" | "aarch64" )
		ARCH_KEY="aarch64"
		;;
	*)
		echo "Arch not understood (got $ARCH) - please raise issue."
		exit 1
		;;
	esac

	install_just
}

main "${@}"
