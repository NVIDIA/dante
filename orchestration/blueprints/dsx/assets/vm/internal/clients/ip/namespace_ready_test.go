// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ip

import (
	"errors"
	"os"
	"testing"
)

func TestNamespaceReadinessWaitsForAnchorExecAndExactOwner(t *testing.T) {
	for _, test := range []struct {
		name, namespace, executable, command string
		want                                 bool
	}{
		{"unshare still running", "net:[2]", "/usr/bin/unshare", "unshare\x00--net\x00/opt/vm\x00_network-anchor\x00network-id\x00", false},
		{"exec command line not yet visible", "net:[2]", "/opt/vm", "", false},
		{"different owner", "net:[2]", "/opt/vm", "/opt/vm\x00_network-anchor\x00network-id-other\x00", false},
		{"host namespace retained", "net:[1]", "/opt/vm", "/opt/vm\x00_network-anchor\x00network-id\x00", false},
		{"owned anchor ready", "net:[2]", "/opt/vm", "/opt/vm\x00_network-anchor\x00network-id\x00", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			readLink := func(path string) (string, error) {
				if path == "/proc/42/ns/net" {
					return test.namespace, nil
				}
				if path == "/proc/42/exe" {
					return test.executable, nil
				}
				t.Fatalf("unexpected link %q", path)
				return "", nil
			}
			readFile := func(path string) ([]byte, error) {
				if path != "/proc/42/cmdline" {
					t.Fatalf("unexpected file %q", path)
				}
				return []byte(test.command), nil
			}
			got, err := namespaceAnchorReady(42, "network-id", "/opt/vm", "net:[1]", readLink, readFile)
			if err != nil || got != test.want {
				t.Fatalf("ready = %t, err = %v, want %t", got, err, test.want)
			}
		})
	}
}

func TestNamespaceReadinessPreservesInspectionErrors(t *testing.T) {
	for _, source := range []error{os.ErrNotExist, os.ErrPermission} {
		readLink := func(string) (string, error) { return "", source }
		readFile := func(string) ([]byte, error) {
			t.Fatal("read command line after failed namespace inspection")
			return nil, nil
		}
		ready, err := namespaceAnchorReady(42, "network-id", "/opt/vm", "net:[1]", readLink, readFile)
		if ready {
			t.Fatal("failed inspection reported ready")
		}
		if errors.Is(source, os.ErrNotExist) {
			if err != nil {
				t.Fatalf("missing startup process: %v", err)
			}
		} else if !errors.Is(err, source) {
			t.Fatalf("inspection error = %v, want wrapped %v", err, source)
		}
	}
}
