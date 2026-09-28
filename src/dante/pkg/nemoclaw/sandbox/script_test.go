// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package sandbox

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestLookupUsesOwnershipLabelsAndRejectsAmbiguity(t *testing.T) {
	for _, tc := range []struct {
		name, labeled, legacy, expected string
		fail                            bool
	}{
		{name: "current", labeled: "abc123\n", expected: "abc123"},
		{name: "legacy", legacy: "old123\topenshell-nemoclaw-uuid\nother\tollama\n", expected: "old123"},
		{name: "missing", legacy: "other\tollama\n", fail: true},
		{name: "ambiguous labels", labeled: "abc123\ndef456\n", fail: true},
		{name: "ambiguous legacy", legacy: "old123\topenshell-nemoclaw-one\nold456\topenshell-nemoclaw-two\n", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := `set -euo pipefail
SANDBOX_NAME=nemoclaw
sudo_cmd() {
  if [[ "$*" == *"--filter"* ]]; then
    [[ "$*" == *"label=openshell.ai/managed-by=openshell"* ]]
    [[ "$*" == *"label=openshell.ai/sandbox-name=nemoclaw"* ]]
    [[ "$*" == *"label=openshell.ai/sandbox-workspace=default"* ]]
    printf '%s' "$LABELED"
  else
    printf '%s' "$LEGACY"
  fi
}

`
			cmd := exec.Command("bash", "-c", mock+LookupScript+"\nsandbox_container_id")
			cmd.Env = append(os.Environ(), "LABELED="+tc.labeled, "LEGACY="+tc.legacy)
			output, err := cmd.CombinedOutput()
			if tc.fail {
				assert.Assert(t, err != nil, string(output))
			} else {
				assert.NilError(t, err, string(output))
				assert.Equal(t, strings.TrimSpace(string(output)), tc.expected)
			}
		})
	}
}

func TestNetworkExecUsesAgentNamespaceAndPreservesArguments(t *testing.T) {
	for _, managed := range []string{"openshell", ""} {
		t.Run("managed="+managed, func(t *testing.T) {
			mock := `set -euo pipefail
SANDBOX_NAME=nemoclaw
sudo_cmd() {
 if [ "$1 $2" = "docker inspect" ]; then
  printf '%s' "$MANAGED"
 elif [ "$1" = "openshell" ]; then
  [ "$*" = "openshell sandbox exec --name nemoclaw -- env HOME=/sandbox printf %s two words" ]
  [ "$#" = 11 ]
  echo native
 else
  [ "$*" = "docker exec container printf %s two words" ]
  [ "$#" = 6 ]
  echo legacy
 fi
}
`
			cmd := exec.Command("bash", "-c", mock+LookupScript+"\nsandbox_network_exec container printf '%s' 'two words'")
			cmd.Env = append(os.Environ(), "MANAGED="+managed)
			output, err := cmd.CombinedOutput()
			assert.NilError(t, err, string(output))
			expected := "legacy"
			if managed != "" {
				expected = "native"
			}
			assert.Equal(t, strings.TrimSpace(string(output)), expected)
		})
	}
}

func TestNativeExecCannotConsumeCallingScript(t *testing.T) {
	script := `set -eu
SANDBOX_NAME=nemoclaw
sudo_cmd() {
 if [ "$1 $2" = "docker inspect" ]; then echo openshell; else cat >/dev/null; fi
}
` + LookupScript + `
sandbox_network_exec container true
printf 'validation-continued\n'
`
	cmd := exec.Command("bash")
	cmd.Stdin = strings.NewReader(script)
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
	assert.Equal(t, strings.TrimSpace(string(output)), "validation-continued")
}

func TestLookupDynamicGatewayNamespaceFiltersOwnershipAndWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name, matching string
		ambiguous      bool
	}{
		{"dynamic gateway", "native123|openshell|nemoclaw|nemoclaw-openshell-docker-gateway-444727c973c3|default", false},
		{"legacy default namespace", "native123|openshell|nemoclaw|default|default", false},
		{"two gateways", "native123|openshell|nemoclaw|gateway-one|default\nnative456|openshell|nemoclaw|gateway-two|default", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Interpret the generated Docker filters against labeled fixtures, so
			// hardcoding a namespace or dropping ownership/name/workspace filters
			// changes discovery rather than merely changing a string assertion.
			mock := `set -euo pipefail
SANDBOX_NAME=nemoclaw
sudo_cmd() {
  local filters=() id managed name namespace workspace filter matches value
  [ "$1 $2" = "docker ps" ] || return 1
  shift 2
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --filter) filters+=("$2"); shift 2 ;;
      --format) shift 2 ;;
      *) return 1 ;;
    esac
  done
  [ "${#filters[@]}" -gt 0 ] || return 0
  while IFS='|' read -r id managed name namespace workspace; do
    matches=true
    for filter in "${filters[@]}"; do
      case "$filter" in
        label=openshell.ai/managed-by=*) value="$managed" ;;
        label=openshell.ai/sandbox-name=*) value="$name" ;;
        label=openshell.ai/sandbox-namespace=*) value="$namespace" ;;
        label=openshell.ai/sandbox-workspace=*) value="$workspace" ;;
        *) return 1 ;;
      esac
      [ "${filter##*=}" = "$value" ] || matches=false
    done
    if [ "$matches" = true ]; then printf '%s\n' "$id"; fi
  done <<< "$CONTAINERS"
}
`
			fixtures := tc.matching + "\nunowned|custom|nemoclaw|default|default\nother-name|openshell|another-sandbox|default|default\nother-workspace|openshell|nemoclaw|default|another-workspace\n"
			cmd := exec.Command("bash", "-c", mock+LookupScript+"\nsandbox_container_id")
			cmd.Env = append(os.Environ(), "CONTAINERS="+fixtures)
			output, err := cmd.CombinedOutput()
			if tc.ambiguous {
				assert.Assert(t, err != nil)
				assert.Assert(t, strings.Contains(string(output), "Ambiguous OpenShell sandbox containers"))
			} else {
				assert.NilError(t, err, string(output))
				assert.Equal(t, strings.TrimSpace(string(output)), "native123")
			}
		})
	}
}
