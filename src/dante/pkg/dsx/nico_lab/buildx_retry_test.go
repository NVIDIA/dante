// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestDPFBuildxRetries(t *testing.T) {
	const tokenEOF = "ERROR: failed to build: failed to solve: failed to fetch oauth token: unable to decode token response: unexpected EOF"
	const denied = "ERROR: failed to solve: failed to authorize: failed to fetch oauth token: unexpected status: 401 Unauthorized"
	for _, tc := range []struct {
		name, failure, nextFailure string
		failures, attempts         int
		wantSuccess                bool
	}{
		{name: "success", attempts: 1, wantSuccess: true},
		{name: "nvcr-eof-recovers", failure: tokenEOF, failures: 1, attempts: 2, wantSuccess: true},
		{name: "third-attempt-recovers", failure: tokenEOF, failures: 2, attempts: 3, wantSuccess: true},
		{name: "exhausted", failure: tokenEOF, failures: 4, attempts: 3},
		{name: "denied-after-eof", failure: tokenEOF, nextFailure: denied, failures: 4, attempts: 2},
		{name: "denied", failure: denied, failures: 1, attempts: 1},
		{name: "forbidden", failure: "ERROR: failed to fetch anonymous token: unexpected status: 403 Forbidden", failures: 1, attempts: 1},
		{name: "insufficient-scope", failure: "ERROR: failed to authorize: insufficient_scope: authorization failed", failures: 1, attempts: 1},
		{name: "token-429", failure: "ERROR: failed to fetch anonymous token: unexpected status: 429 Too Many Requests", failures: 1, attempts: 2, wantSuccess: true},
		{name: "token-503", failure: "ERROR: failed to fetch oauth token: unexpected status: 503 Service Unavailable", failures: 1, attempts: 2, wantSuccess: true},
		{name: "manifest-502", failure: "ERROR: failed to resolve source metadata for nvcr.io/image: unexpected status from HEAD request: 502 Bad Gateway", failures: 1, attempts: 2, wantSuccess: true},
		{name: "push-500", failure: "ERROR: failed to push registry/image: received unexpected HTTP status: 500 Internal Server Error", failures: 1, attempts: 2, wantSuccess: true},
		{name: "push-501", failure: "ERROR: failed to push registry/image: HTTP 501", failures: 1, attempts: 2, wantSuccess: true},
		{name: "connection-reset", failure: "ERROR: failed to do request: read tcp: connection reset by peer", failures: 1, attempts: 2, wantSuccess: true},
		{name: "connection-refused", failure: "ERROR: failed to do request: dial tcp: connection refused", failures: 1, attempts: 2, wantSuccess: true},
		{name: "timeout", failure: "ERROR: failed to resolve source metadata: failed to do request: i/o timeout", failures: 1, attempts: 2, wantSuccess: true},
		{name: "tls-timeout", failure: "ERROR: failed to do request: net/http: TLS handshake timeout", failures: 1, attempts: 2, wantSuccess: true},
		{name: "layer-eof", failure: "ERROR: failed to copy: unexpected EOF", failures: 1, attempts: 2, wantSuccess: true},
		{name: "compile-error", failure: "ERROR: failed to solve: process \"/bin/sh -c cargo build\" did not complete successfully: exit code: 1", failures: 1, attempts: 1},
		{name: "run-step-network-error", failure: "ERROR: failed to solve: process \"/bin/sh -c echo 'failed to do request: unexpected EOF'\" did not complete successfully: exit code: 1", failures: 1, attempts: 1},
		{name: "dockerfile-error", failure: "ERROR: failed to solve: dockerfile parse error on line 5: unknown instruction", failures: 1, attempts: 1},
		{name: "missing-image", failure: "ERROR: failed to resolve source metadata: nvcr.io/image: not found", failures: 1, attempts: 1},
		{name: "certificate-error", failure: "ERROR: failed to do request: x509: certificate signed by unknown authority", failures: 1, attempts: 1},
		{name: "unknown", failure: "ERROR: failed to solve: unknown failure", failures: 1, attempts: 1},
		{name: "earlier-transient", failure: tokenEOF + "\nERROR: failed to solve: process \"cargo build\" did not complete successfully: exit code: 1", failures: 1, attempts: 1},
		{name: "run-output-only", failure: "#4 0.1 failed to fetch oauth token: unexpected EOF", failures: 1, attempts: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			directory := t.TempDir()
			script := `set -euo pipefail
docker() {
  local count=0
  [[ ! -f $dpf_work/attempts ]] || read -r count <"$dpf_work/attempts"
  count=$((count + 1))
  printf '%s\n' "$count" >"$dpf_work/attempts"
  printf '[%s]\n' "$@" >>"$dpf_work/arguments"
  if (( count <= DPF_TEST_FAILURES )); then
    if (( count > 1 )) && [[ -n $DPF_TEST_NEXT_FAILURE ]]; then
      printf '%s\n' "$DPF_TEST_NEXT_FAILURE" >&2
    else
      printf '%s\n' "$DPF_TEST_FAILURE" >&2
    fi
    return 42
  fi
  echo 'image published'
}
sleep() { printf '%s\n' "$1" >>"$dpf_work/delays"; }
` + dpfBuildxRetryScript + `
dpf_buildx_build registry/image:test --tag registry/image:test 'context with spaces'
echo 'next build step'
`
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, "bash", "-c", script)
			command.Env = append(os.Environ(), "dpf_work="+directory, "DPF_TEST_FAILURE="+tc.failure,
				"DPF_TEST_NEXT_FAILURE="+tc.nextFailure, fmt.Sprintf("DPF_TEST_FAILURES=%d", tc.failures))
			output, err := command.CombinedOutput()
			if tc.wantSuccess {
				assert.NilError(t, err, string(output))
			} else {
				exit, ok := err.(*exec.ExitError)
				assert.Assert(t, ok, "expected build failure: %v\n%s", err, output)
				assert.Equal(t, exit.ExitCode(), 42, "original build exit status must be preserved")
			}
			assert.Equal(t, strings.Contains(string(output), "next build step"), tc.wantSuccess)
			attempts, err := os.ReadFile(filepath.Join(directory, "attempts"))
			assert.NilError(t, err)
			assert.Equal(t, string(attempts), fmt.Sprintf("%d\n", tc.attempts))
			arguments, err := os.ReadFile(filepath.Join(directory, "arguments"))
			assert.NilError(t, err)
			assert.Equal(t, string(arguments), strings.Repeat("[buildx]\n[build]\n[--progress]\n[plain]\n[--tag]\n[registry/image:test]\n[context with spaces]\n", tc.attempts))
			delays, err := os.ReadFile(filepath.Join(directory, "delays"))
			if tc.attempts == 1 {
				assert.Assert(t, os.IsNotExist(err), "must not sleep without a retry")
			} else {
				assert.NilError(t, err)
				assert.Equal(t, string(delays), strings.Join([]string{"5", "15"}[:tc.attempts-1], "\n")+"\n")
			}
			if tc.failures > 0 {
				assert.Assert(t, strings.Contains(string(output), tc.failure), "attempt output must be preserved")
				failures := min(tc.failures, tc.attempts)
				assert.Equal(t, strings.Count(string(output), "failed (exit 42)"), failures)
			}
		})
	}
}
