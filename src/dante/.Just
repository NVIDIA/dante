# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Define a variable for the output binary name
export OVAS_BINARY := "dante"

export DANTE_IMAGE_TAG := env('DANTE_IMAGE_TAG', `git rev-parse --short=8 HEAD || echo 'unknown'`)
export DANTE_IMAGE_NAME := env('DANTE_IMAGE_NAME', "dante")
export DANTE_IMAGE_FULL := DANTE_IMAGE_NAME + ":" + DANTE_IMAGE_TAG

# build the dante binary
[group("dante")]
[working-directory: "./src/dante"]
dante-build: dante-generate
    go build -o ${OVAS_BINARY}

# generate dante code
[group("dante")]
[working-directory: "./src/dante"]
dante-generate: _dante-generate dante-fmt

[working-directory: "./src/dante"]
_dante-generate:
    go run ./scripts/generate_workflow_config.go

# fmt the dante code base - useful for CI
[group("dante")]
[working-directory: "./src/dante"]
dante-fmt:
    go fmt ./...

# check if dante codebase has been properly fmt'ed - useful for CI
[group("dante")]
[working-directory: "./src/dante"]
dante-check-fmt: dante-fmt
    git diff-files .
    git diff-files --quiet .

# check if dante codebase has deadcode - useful for CI
[group("dante")]
[working-directory: "./src/dante"]
dante-check-deadcode:
    if ! command -v staticcheck >/dev/null 2>&1; then \
        echo "Error: staticcheck is not installed."; \
        echo "Run: just install-staticcheck"; \
        echo 'Then run: export PATH="$(go env GOPATH)/bin:$PATH"'; \
        exit 1; \
    fi
    go list ./... | xargs staticcheck

# run static scan tools on dante src - useful for CI
[group("dante")]
[working-directory: "./src/dante"]
dante-vet:
    go vet ./...

# run static scan tools on dante src - useful for CI
[group("dante")]
[working-directory: "./src/dante"]
dante-test:
    go test ./...

[group("dante")]
[working-directory: "."]
dante-regenerate-snapshot workspace:
    #!/usr/bin/env bash
    set -euo pipefail
    root="$(pwd)"
    ws="{{workspace}}"
    ws_abs="${root}/${ws}"
    config_file="dante.yaml"
    snapshot_file="${ws_abs}/dante-actions.jsonl"
    dante_bin="${root}/src/dante/dante"

    if [[ ! -x "${dante_bin}" ]]; then
      echo "dante binary not found at ${dante_bin}. Build it first with: just dante-build"
      exit 1
    fi
    if [[ ! -f "${ws_abs}/${config_file}" ]]; then
      echo "workspace missing ${config_file}: ${ws}"
      exit 1
    fi
    tmp_config="$(mktemp "${ws_abs}/.dante-snapshot-config.XXXXXX")"
    cleanup_snapshot_artifacts() {
      rm -f "${tmp_config}"
      # Dry-run tasks copy IaC, reports, and task state into the workspace.
      # These are execution artifacts, not snapshot inputs.
      rm -rf "${ws_abs}/iac" "${ws_abs}/reports" "${ws_abs}/.dante"
      if grep -q 'dante-snapshot-access-key' "${ws_abs}/.aws_credentials" 2>/dev/null; then
        rm -f "${ws_abs}/.aws_credentials"
      fi
      if grep -q 'dante-snapshot-nvidia-api-key' "${ws_abs}/.nemoclaw_env" 2>/dev/null; then
        rm -f "${ws_abs}/.nemoclaw_env"
      fi
      if grep -q '"id": "i-dante-dry-run-nemoclaw"' "${ws_abs}/terraform.tfstate" 2>/dev/null; then
        rm -f "${ws_abs}/terraform.tfstate"
      fi
    }
    trap cleanup_snapshot_artifacts EXIT
    cp "${ws_abs}/${config_file}" "${tmp_config}"
    perl -0pi -e 's/(^[[:space:]]*block_on_exit:[[:space:]]*)("[^"]*"|[^\n]*)/${1}"never"/m' "${tmp_config}"
    config_file="$(basename "${tmp_config}")"
    snapshot_tasks=""

    echo "Regenerating snapshot for ${ws}"
    if [[ -n "${snapshot_tasks}" ]]; then
      echo "Snapshot tasks: ${snapshot_tasks}"
    else
      echo "Snapshot workflow: deploy"
    fi
    rm -f "${snapshot_file}"
    env -i \
      PATH="${PATH:-/usr/bin:/bin}" \
      HOME="${HOME:-}" \
      USER="${USER:-}" \
      ROOT="${root}" \
      WS="${ws}" \
      WS_ABS="${ws_abs}" \
      CONFIG_FILE="${config_file}" \
      DANTE_BIN="${dante_bin}" \
      SNAPSHOT_TASKS="${snapshot_tasks}" \
      bash -lc 'set -euo pipefail; \
        export DANTE_GLOBAL_BLOCKONEXIT=never; \
        export DANTE_GLOBAL_EXECUTIONMODE=dry-run; \
        export DANTE_GLOBAL_EXITONSUGGESTION=false; \
        export DANTE_GLOBAL_REPORTER_SUFFIX=dry-run; \
        export DANTE_TOFU_IACDIRECTORY="${ROOT}/iac"; \
        export DANTE_NGC_API_KEY=dante-snapshot-ngc-key; \
        export TF_S3_BUCKET=dante-dry-run-snapshot-bucket; \
        export DANTE_TOFU_BACKEND_S3_BUCKET="${TF_S3_BUCKET}"; \
        if [[ -f "${WS_ABS}/credentials.sh" ]]; then \
          set +u; \
          source "${WS_ABS}/credentials.sh" "${WS}"; \
          set -u; \
        fi; \
        if [[ -n "${SNAPSHOT_TASKS}" ]]; then \
          read -r -a task_args <<< "${SNAPSHOT_TASKS}"; \
          "${DANTE_BIN}" execute --workspace "${WS}" --config "${CONFIG_FILE}" "${task_args[@]}" || true; \
        else \
          "${DANTE_BIN}" deploy --workspace "${WS}" --config "${CONFIG_FILE}" || true; \
        fi'
    if [[ ! -f "${snapshot_file}" ]]; then
      echo "snapshot file was not generated: ${snapshot_file}"
      exit 1
    fi

[group("dante")]
[working-directory: "."]
dante-regenerate-snapshots:
    #!/usr/bin/env bash
    set -euo pipefail
    jobs="${SNAPSHOT_JOBS:-4}"
    workspaces=()
    for ws_dir in ci/workspaces/*; do
      [[ -d "${ws_dir}" ]] || continue
      ws="${ws_dir}"
      if [[ -f "${ws}/dante.yaml" || -f "${ws}/dante-ollama-nemoclaw.yaml" ]]; then
        workspaces+=("${ws}")
      fi
    done

    if [[ "${#workspaces[@]}" -eq 0 ]]; then
      echo "No workspaces found with Dante config files under ci/workspaces"
      exit 0
    fi

    printf '%s\0' "${workspaces[@]}" | xargs -0 -P "${jobs}" -I{} just dante-regenerate-snapshot "{}"

[group("dante")]
[working-directory: "."]
dante-check-snapshot workspace:
    just dante-regenerate-snapshot "{{workspace}}"
    if ! git diff --quiet -- "{{workspace}}/dante-actions.jsonl"; then \
      echo "snapshot changed, regenerate"; \
      echo "Run: just dante-regenerate-snapshot {{workspace}}"; \
      git diff -- "{{workspace}}/dante-actions.jsonl"; \
      exit 1; \
    fi

[group("dante")]
[working-directory: "."]
dante-check-snapshots:
    just dante-regenerate-snapshots
    if ! git diff --quiet -- ci/workspaces/*/dante-actions.jsonl; then \
      echo "snapshot changed, regenerate"; \
      echo "Run: just regenerate-snapshots"; \
      git diff -- ci/workspaces/*/dante-actions.jsonl; \
      exit 1; \
    fi

# clean the dante source directory
[group("dante")]
[working-directory: "./src/dante"]
dante-clean:
    rm -f ${OVAS_BINARY}


# build the tools image with dante in it
[group("dante artifacts")]
[working-directory: "."]
dante-build-image:
    docker build --network=host -t ${DANTE_IMAGE_FULL} -f Dockerfile.dante .

[private]
[working-directory: "./src/dante"]
_dante-do action config:
    set -eux
    docker run --rm ${LAUNCH_DOCKER_FLAGS} \
        --network host \
        -v {{ config }}:/etc/dante \
        --env-file <(env | grep "^DANTE_.*") \
        --env-file <(env | grep "^NGC_.*") \
        --env-file <(env | grep "^AWS_.*") \
        -e NGC_CLI_API_KEY=${NGC_CLI_API_KEY} \
        "${DANTE_IMAGE_FULL}" \
        execute -w {{ action }}

# run dante to deploy a user-provided workspace
[group("dante")]
[working-directory: "./src/dante"]
dante-deploy workspace: (_dante-do "deploy" workspace)

# run dante to destroy a user-provided workspace
[group("dante")]
[working-directory: "./src/dante"]
dante-destroy workspace: (_dante-do "destroy" workspace)

# run dante workflows with a user-provided workspace
[group("dante")]
[working-directory: "./src/dante"]
dante-execute workflow workspace: (_dante-do workflow workspace)

# run dante deploy against the horde workspace
[group("dante")]
[working-directory: "./src/dante"]
dante-deploy-horde: (_dante-do "deploy" "./workspaces/horde")

# run dante destroy against the horde workspace
[group("dante")]
[working-directory: "./src/dante"]
dante-destroy-horde: (_dante-do "destroy" "./workspaces/horde")

# run dante deploy against the EKS workspace
[group("dante")]
[working-directory: "./src/dante"]
dante-deploy-eks: (_dante-do "deploy" "./workspaces/eks")

# run dante destroy against the EKS workspace
[group("dante")]
[working-directory: "./src/dante"]
dante-destroy-eks: (_dante-do "destroy" "./workspaces/eks")

# enable the visualizer dashboard in dante
[group("dante")]
[working-directory: "./src/dante"]
dante-enable-report-visualizer: rv-build dante-build-docs
    rm -rf ./pkg/report_visualizer/build
    mkdir -p ./pkg/report_visualizer/build
    cp -r ../report-visualizer/dist/* ./pkg/report_visualizer/build/
    mkdir -p ./pkg/report_visualizer/build/docs
    cp -r ../../docs/pages/public/* ./pkg/report_visualizer/build/docs/

# enable the web stream client in dante
[group("dante")]
[working-directory: "./src/dante"]
dante-enable-stream-client: web-build
    cp -r ../web-client/web/dist/* ./pkg/streamer/build/

# build the dante documentation
[group("dante")]
[working-directory: "./docs/pages"]
dante-build-docs:
    mkdocs build --strict --verbose

[group("dante")]
[working-directory: "./src/dante"]
dante-install-playwright-deps:
    go install github.com/playwright-community/playwright-go/cmd/playwright@$(grep -oE "playwright-go v\S+" go.mod | sed 's/playwright-go //g')
    playwright install --with-deps
