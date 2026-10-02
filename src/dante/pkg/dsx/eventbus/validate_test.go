// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLeafValidationChecksTheWholeStatefulSet(t *testing.T) {
	start := strings.Index(validateEventBusScript, "check_csc_leaf_connections() {")
	if start < 0 {
		t.Fatal("leaf validation function missing")
	}
	end := strings.Index(validateEventBusScript[start:], "\ncheck \"CSC cluster has leaf connections\"")
	if end < 0 {
		t.Fatal("leaf validation function missing")
	}
	function := validateEventBusScript[start : start+end]
	for _, test := range []struct {
		name string
		mode string
		pass bool
	}{
		{"connection on second replica", "second", true},
		{"nonzero start ordinal", "ordinal", true},
		{"all replicas disconnected", "zero", false},
		{"no configured replicas", "empty", false},
		{"unavailable replica despite another connection", "missing", false},
		{"invalid monitor response", "invalid", false},
		{"failed StatefulSet query with partial output", "failed-set", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			kubectl := filepath.Join(directory, "kubectl")
			fixture := `#!/bin/sh
if [ "$3" = get ]; then
  case "$MODE" in
    empty) echo '{"metadata":{"name":"nats"},"spec":{"replicas":0}}' ;;
    ordinal) echo '{"metadata":{"name":"nats"},"spec":{"replicas":3,"ordinals":{"start":4}}}' ;;
    *) echo '{"metadata":{"name":"nats"},"spec":{"replicas":3}}' ;;
  esac
  [ "$MODE" != failed-set ] || exit 1
  exit 0
fi
case "$MODE:$4" in
  missing:nats-2) exit 1 ;;
  invalid:nats-2) echo '{"leafnodes":"broken"}' ;;
  second:nats-1|missing:nats-1|invalid:nats-1|ordinal:nats-5) echo '{"leafnodes":12}' ;;
  *) echo '{"leafnodes":0}' ;;
esac
`
			if err := os.WriteFile(kubectl, []byte(fixture), 0o755); err != nil {
				t.Fatal(err)
			}
			command := exec.Command("bash", "-c", function+"\ncheck_csc_leaf_connections\n")
			command.Env = append(os.Environ(), "KC="+kubectl, "MODE="+test.mode)
			output, err := command.CombinedOutput()
			if (err == nil) != test.pass {
				t.Fatalf("passed=%v, want %v: %v\n%s", err == nil, test.pass, err, output)
			}
		})
	}
}
