// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package shim

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOSRunnerHostCommandsPreservesArguments(t *testing.T) {
	directory := t.TempDir()
	// Stand in only for namespace entry, so this test exercises the actual
	// process execution and argument boundary without entering host namespaces.
	if err := os.WriteFile(filepath.Join(directory, "nsenter"), []byte("#!/bin/sh\nprintf '%s\\000' \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("NICO_HARDWARE_SHIM_HOST_COMMANDS", "true")
	arguments := []string{"run", "sh", "-ceu", "literal $(must-not-run); spaces", ""}
	output, err := (OSRunner{}).Run(context.Background(), "podman", arguments...)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(output, "\x00"), "\x00")
	want := append([]string{
		"--mount=/proc/1/ns/mnt", "--net=/proc/1/ns/net",
		"--root=/proc/1/root", "--wdns=/", "--", "podman",
	}, arguments...)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("namespace command arguments = %#v, want %#v", got, want)
	}
}

func TestOSRunnerRequiresExplicitHostMode(t *testing.T) {
	for _, mode := range []string{"", "false"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("NICO_HARDWARE_SHIM_HOST_COMMANDS", mode)
			output, err := (OSRunner{}).Run(context.Background(), "printf", "%s", "literal $(must-not-run)")
			if err != nil || output != "literal $(must-not-run)" {
				t.Fatalf("direct execution output %q, error %v", output, err)
			}
		})
	}
	t.Setenv("NICO_HARDWARE_SHIM_HOST_COMMANDS", "tru")
	if _, err := (OSRunner{}).Run(context.Background(), "printf", "must not execute"); err == nil {
		t.Fatal("invalid host-mode configuration must fail before executing a command")
	}
}
