// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package hostcli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanupInstallerWrappersPreservesUnownedFiles(t *testing.T) {
	for _, name := range []string{"nemoclaw", "nemoclaw-acp", "nemohermes", "nemo-deepagents"} {
		for _, fixture := range []struct {
			name, body, symlink string
			removed             bool
		}{
			{"current", fmt.Sprintf("#!/usr/bin/env bash\n[[ \"$(command -v node 2>/dev/null)\" == \"/usr/bin/node\" ]] || export PATH=\"/usr/bin:$PATH\"\nexec \"/usr/bin/%s\" \"$@\"\n", name), "", true},
			{"legacy", fmt.Sprintf("#!/usr/bin/env bash\nexport PATH=\"/usr/local/bin:$PATH\"\nexec \"/usr/local/bin/%s\" \"$@\"\n", name), "", true},
			{"user-script", "#!/usr/bin/env bash\necho custom\n", "", false},
			{"wrong-target", "#!/usr/bin/env bash\nexport PATH=\"/usr/bin:$PATH\"\nexec \"/usr/bin/custom\" \"$@\"\n", "", false},
			{"custom-target-directory", fmt.Sprintf("#!/usr/bin/env bash\nexport PATH=\"/usr/bin:$PATH\"\nexec \"/opt/custom/%s\" \"$@\"\n", name), "", false},
			{"additional-content", fmt.Sprintf("#!/usr/bin/env bash\nexport PATH=\"/usr/bin:$PATH\"\nexec \"/usr/bin/%s\" \"$@\"\n# owned by user\n", name), "", false},
			{"symlink", "", "/bin/sh", false},
			{"dangling-symlink", "", "/nonexistent/dante-test-cli", false},
		} {
			t.Run(name+"/"+fixture.name, func(t *testing.T) {
				bin := filepath.Join(t.TempDir(), ".local", "bin")
				if err := os.MkdirAll(bin, 0755); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(bin, name)
				var err error
				if fixture.symlink != "" {
					err = os.Symlink(fixture.symlink, path)
				} else {
					err = os.WriteFile(path, []byte(fixture.body), 0755)
				}
				if err != nil {
					t.Fatal(err)
				}
				runCleanup(t, CleanupScript, bin)
				_, err = os.Lstat(path)
				if fixture.removed {
					if !os.IsNotExist(err) {
						t.Fatalf("managed wrapper remains: %v", err)
					}
				} else if err != nil {
					t.Fatalf("unowned file removed: %v", err)
				} else if fixture.symlink == "" {
					body, err := os.ReadFile(path)
					if err != nil || string(body) != fixture.body {
						t.Fatalf("unowned file modified: %v", err)
					}
				}
			})
		}
	}
}

func TestCleanupWorksBeforeAndAfterTargetRemoval(t *testing.T) {
	for _, targetPresent := range []bool{true, false} {
		t.Run(fmt.Sprint(targetPresent), func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "local-bin")
			targetBin := filepath.Join(root, "npm-bin")
			for _, dir := range []string{bin, targetBin} {
				if err := os.Mkdir(dir, 0755); err != nil {
					t.Fatal(err)
				}
			}
			target := filepath.Join(targetBin, "nemoclaw-acp")
			if targetPresent {
				if err := os.WriteFile(target, []byte("fixture"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			wrapper := filepath.Join(bin, "nemoclaw-acp")
			body := fmt.Sprintf("#!/usr/bin/env bash\nexport PATH=\"%s:$PATH\"\nexec \"%s\" \"$@\"\n", targetBin, target)
			if err := os.WriteFile(wrapper, []byte(body), 0755); err != nil {
				t.Fatal(err)
			}
			// Substitute the canonical bin only for this isolated executable fixture.
			script := strings.ReplaceAll(CleanupScript, `bins = ("/usr/bin", "/usr/local/bin")`, fmt.Sprintf("bins = (%q,)", targetBin))
			runCleanup(t, script, bin)
			if _, err := os.Lstat(wrapper); !os.IsNotExist(err) {
				t.Fatalf("wrapper remains: %v", err)
			}
			if targetPresent {
				if _, err := os.Stat(target); err != nil {
					t.Fatalf("cleanup changed target: %v", err)
				}
			}
		})
	}
}

func runCleanup(t *testing.T, script, bin string) {
	t.Helper()
	cmd := exec.Command("bash", "-c", "set -eu\nsudo_cmd() { \"$@\"; }\n"+script+"\ncleanup_nemoclaw_host_cli_wrappers \"$1\"\ncleanup_nemoclaw_host_cli_wrappers \"$1\"\n", "test", bin)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cleanup failed: %v\n%s", err, output)
	}
}
