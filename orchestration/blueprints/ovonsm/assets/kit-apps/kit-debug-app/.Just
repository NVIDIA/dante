# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

export DANTE_KIT_APP_DOCKER_NAME := env('DANTE_KIT_APP_DOCKER_NAME', "dante-kit-app")
export DANTE_KIT_APP_GIT_TAG := env('DANTE_KIT_APP_GIT_TAG', `[ -e .git ] && git rev-parse --short=8 HEAD || echo 'unknown'`)
export DANTE_KIT_APP_HUMAN_TAG := env('DANTE_KIT_APP_HUMAN_TAG', "107.3.0")

# Builds the kit-debug-app locally.
[group('kit')]
[working-directory: './src/kit-apps/kit-debug-app']
kit-build:
  ./repo.sh build -r

# Run the kit-debug-app locally with no-window, for streaming to the web-client.
[group('kit')]
[working-directory: './src/kit-apps/kit-debug-app']
kit-run-streaming: kit-build
  ./_build/linux-x86_64/release/omni.dante.app_streaming.kit.sh --no-window

# Run the kit-debug-app locally, with a window, for development without the web-client.
[group('kit')]
[working-directory: './src/kit-apps/kit-debug-app']
kit-run: kit-build
  ./_build/linux-x86_64/release/omni.dante.app.kit.sh

# Build the kit-debug-app docker container.
[group('kit')]
[working-directory: './src/kit-apps/kit-debug-app']
kit-docker-build: kit-build
  ./repo.sh package --container -n ${DANTE_KIT_APP_DOCKER_NAME}:${DANTE_KIT_APP_HUMAN_TAG}-${DANTE_KIT_APP_GIT_TAG} -c release --target-app omni.dante.app_streaming.kit

# Open the web-client served by the Kit application in the browser.
[group('kit')]
kit-open-web:
  open http://localhost:8011
