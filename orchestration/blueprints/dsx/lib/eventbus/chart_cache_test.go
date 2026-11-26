// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddedChartHydrationUsesCompletePristinePackage(t *testing.T) {
	for _, status := range []string{"0", "19"} {
		t.Run(status, func(t *testing.T) {
			root := t.TempDir()
			chart := filepath.Join(root, "chart")
			if err := os.WriteFile(filepath.Join(root, "python3"), []byte("#!/bin/sh\n[ \"$1\" = chart-helper ] && [ \"$2\" = hydrate ] && [ -f \"$3/values.yaml\" ] || exit 99\nexit \"$CACHE_STATUS\"\n"), 0755); err != nil {
				t.Fatal(err)
			}
			script := strings.ReplaceAll(writeEventBusResourcesChartScript, eventBusResourcesChartRemoteDir, chart)
			script += "touch " + shellQuote(filepath.Join(root, "after-hydration")) + "\n"
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"), "DANTE_CHART_HELPER=chart-helper", "CACHE_STATUS="+status)
			for key, value := range eventBusResourcesChartEnvironment() {
				cmd.Env = append(cmd.Env, key+"="+value)
			}
			output, err := cmd.CombinedOutput()
			if (err != nil) != (status != "0") {
				t.Fatalf("status=%s error=%v output=%s", status, err, output)
			}
			_, afterErr := os.Stat(filepath.Join(root, "after-hydration"))
			if (afterErr == nil) != (status == "0") {
				t.Fatal("registry failure did not stop subsequent release work")
			}
			for name, want := range PristineChartFiles() {
				got, err := os.ReadFile(filepath.Join(chart, name))
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("runtime/publisher source chart differs at %s: %v", name, err)
				}
			}
		})
	}
}
