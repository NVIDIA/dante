// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeRecipesRetainSourceAndRejectMissingSelectors(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	destination := filepath.Join(root, "recipes")
	fixtures := map[string]string{
		"carbide-fmds":         "FROM pinned/runtime\nCOPY target/aarch64-unknown-linux-gnu/release/carbide-fmds /usr/bin/\n",
		"forge-dhcp-server":    "FROM --platform=linux/arm64 pinned/runtime\nCOPY target/aarch64-unknown-linux-gnu/release/forge-dhcp-server /bin/\n",
		"otelcol-contrib":      "RUN GOARCH=arm64 go build\nCOPY --from=builder /lib/aarch64-linux-gnu/libudev.so.1 /lib/aarch64-linux-gnu/libudev.so.1\n",
		"transceiver-exporter": "FROM --platform=linux/arm64 runtime\nRUN curl https://example.invalid/release-linux-arm64.tar.gz\n",
	}
	for name, text := range fixtures {
		p := filepath.Join(source, "bluefield/containers", name, "Dockerfile")
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	adapter := filepath.Join(root, "adapter.py")
	if err := os.WriteFile(adapter, []byte(NativeRecipeAdapter), 0600); err != nil {
		t.Fatal(err)
	}
	run := func() error {
		cmd := exec.Command("python3", adapter, source, destination)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("adapter: %s", out)
		}
		return err
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	for name, original := range fixtures {
		p := filepath.Join(source, "bluefield/containers", name, "Dockerfile")
		unchanged, _ := os.ReadFile(p)
		if string(unchanged) != original {
			t.Fatal("source changed")
		}
		native, err := os.ReadFile(filepath.Join(destination, name, "Dockerfile"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(native), "arm64") || strings.Contains(string(native), "aarch64") {
			t.Errorf("%s retained ARM selector: %s", name, native)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "bluefield/containers/otelcol-contrib/Dockerfile"), []byte("FROM changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if run() == nil {
		t.Fatal("unexpected upstream recipe must fail closed")
	}
}

func TestNativeDPFBuildSelectsActualAMD64Binaries(t *testing.T) {
	req := BuildRequest{RuntimeArchitecture: "amd64", Registry: "registry/nico", Tag: "source", BuilderName: "builder", DPFBuildVersion: "v0.0.0-dante"}
	script := BuildCommands(req, "amd64")
	for _, required := range []string{"--target=x86_64-unknown-linux-gnu", "target-amd64-local", "PKG_CONFIG_PATH=/usr/lib/x86_64-linux-gnu/pkgconfig", "/containers/forge-dhcp-server/Dockerfile", "--platform 'linux/amd64'"} {
		if !strings.Contains(script, required) {
			t.Errorf("missing native build input %s", required)
		}
	}
	for _, forbidden := range []string{"--bin forge-scout", "--platform linux/arm64", "target-arm64-local/aarch64-unknown-linux-gnu/release"} {
		if strings.Contains(script, forbidden) {
			t.Errorf("native build reused guest payload %s", forbidden)
		}
	}
	command := exec.Command("bash", "-n")
	command.Stdin = strings.NewReader(script)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("invalid generated script: %v %s", err, out)
	}
	recipe := NativeServicesDockerfile()
	for _, required := range []string{"x86_64/mft_4.34.1-25_amd64.deb", "a46ba562edc274fc3f6a6d817bc43edec89d93cbf9a6cb5a6a870fa5a0655627", "target-amd64-local/x86_64-unknown-linux-gnu/release/forge-dpu-agent"} {
		if !strings.Contains(recipe, required) {
			t.Errorf("missing native recipe input %s", required)
		}
	}
	if strings.Contains(recipe, "aarch64") || strings.Contains(recipe, "arm64") {
		t.Fatal("native recipe retains ARM payload")
	}
}
