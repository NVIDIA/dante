# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

export streaming_url := "http://localhost:10555/"
export create_stream_args := '{"arguments": {  "usd_stage_uri": "/app/assets/cube.usda"},"id": "usd-viewer","profile": "default","version": "0.2.0"}'

# Run the web-client for local development and testing.
[group('web')]
[working-directory: './src/web-client/web']
web-run:
  npm install
  npm run dev -- --host 0.0.0.0 --clearScreen false

# Build the web-client distribution locally.
[group('web')]
[working-directory: './src/web-client/web']
web-build:
  npm install
  npm run build

# Build the web-client docker container.
[group('web')]
web-docker-build:
  echo "*" > .dockerignore
  echo "!/src/web-client" > .dockerignore
  docker build -f Dockerfile_webclient -t dante-ui .

# Run the web-client docker container.
[group('web')]
web-docker-run: web-docker-build
  echo "http://$(ip route get 8.8.8.8 | awk -F"src " 'NR==1{split($2,a," ");print a[1]}')"
  docker run --net=host dante-ui

export STREAMING_FUNCTION_ID := `echo ${STREAMING_FUNCTION_ID}`
# Start a localhost haproxy service for NVCF. Requires extra variables.
[group('web')]
[working-directory: './src/web-client']
web-launch-nvcf-proxy:
    bash ./scripts/start_test_intermediate_haproxy.sh


[group('ovas')]
create-stream:
  echo ${create_stream_args}
  curl -X 'POST' "${streaming_url}streaming/stream" -H 'accept: application/json' -H 'Content-Type: application/json' -d "${create_stream_args}"

[group('ovas')]
get-streams:
  curl -s -X 'GET' "${streaming_url}streaming/stream" -H 'accept: application/json' | jq -r '.items[].id' | while read -r id; do echo $id; done

[group('ovas')]
get-stream-info stream_id:
  curl -s -X 'GET' "${streaming_url}streaming/stream/{{stream_id}}" -H 'accept: application/json'

[group('ovas')]
delete-stream stream_id:
  curl -s -X 'DELETE' "${streaming_url}streaming/stream" -H 'accept: */*' -H 'Content-Type: application/json' -d '{"id": "{{stream_id}}"}'

[group('ovas')]
delete-all-streams:
  curl -s -X 'GET' "${streaming_url}streaming/stream" -H 'accept: application/json' | jq -r '.items[].id' | while read -r id; do echo "Deleting $id..."; echo curl -s -X 'DELETE' "${streaming_url}streaming/stream" -H 'accept: */*' -H 'Content-Type: application/json' -d "{\"id\": \"$id\"}"; done
