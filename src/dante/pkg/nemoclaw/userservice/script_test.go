// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package userservice

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestServiceLifecyclePreservesPreexistingHostSettings(t *testing.T) {
	for _, preexisting := range []string{"yes", "no"} {
		for _, owner := range []string{"managed", "unrelated"} {
			t.Run(preexisting+"/"+owner, func(t *testing.T) {
				root := t.TempDir()
				assert.NilError(t, os.MkdirAll(filepath.Join(root, "source/scripts/lib"), 0755))
				assert.NilError(t, os.Mkdir(filepath.Join(root, "state"), 0755))
				assert.NilError(t, os.WriteFile(filepath.Join(root, "source/scripts/lib/openshell-gateway.service.in"), nil, 0644))
				assert.NilError(t, os.WriteFile(filepath.Join(root, "linger"), []byte(preexisting), 0644))
				unit := filepath.Join(root, "gateway.service")
				content := "# unrelated service\n"
				if owner == "managed" {
					content = "# NEMOCLAW_MANAGED_OPENSHELL_GATEWAY=1\n"
				}
				assert.NilError(t, os.WriteFile(unit, []byte(content), 0644))
				script := strings.ReplaceAll(LifecycleScript, "/run/systemd/system", root)
				script = strings.ReplaceAll(script, "/root/.config/systemd/user/nemoclaw-openshell-gateway.service", unit)
				mock := `set -eu
ROOT=$1
INSTALL_DIR="$ROOT/source"
STATE_DIR="$ROOT/state"
sudo_cmd() {
  printf '%s\n' "$*" >> "$ROOT/events"
  if [ "$1" = loginctl ]; then
    case "$2" in
      show-user) cat "$ROOT/linger" ;;
      enable-linger) printf yes > "$ROOT/linger" ;;
      disable-linger) printf no > "$ROOT/linger" ;;
      *) return 1 ;;
    esac
  elif [ "$1" = systemctl ]; then
    return 0
  else
    "$@"
  fi
}
`
				cmd := exec.Command("bash", "-c", mock+script+"\nprepare_nemoclaw_user_service\nprepare_nemoclaw_user_service\nstop_nemoclaw_user_service\nrestore_nemoclaw_user_service\n", "test", root)
				output, err := cmd.CombinedOutput()
				assert.NilError(t, err, string(output))
				linger, err := os.ReadFile(filepath.Join(root, "linger"))
				assert.NilError(t, err)
				assert.Equal(t, string(linger), preexisting)
				events, err := os.ReadFile(filepath.Join(root, "events"))
				assert.NilError(t, err)
				expectedChanges := 0
				if preexisting == "no" {
					expectedChanges = 1
				}
				assert.Equal(t, strings.Count(string(events), "loginctl enable-linger root"), expectedChanges)
				assert.Equal(t, strings.Count(string(events), "loginctl disable-linger root"), expectedChanges)
				_, err = os.Stat(unit)
				if owner == "managed" {
					assert.Assert(t, os.IsNotExist(err))
					assert.Assert(t, strings.Contains(string(events), "systemctl --user disable --now nemoclaw-openshell-gateway.service"))
				} else {
					assert.NilError(t, err)
					assert.Assert(t, !strings.Contains(string(events), "systemctl --user disable"))
				}
			})
		}
	}
}

func TestRootCommandsUseRootSessionBus(t *testing.T) {
	for _, password := range []string{"", "test-password"} {
		cmd := exec.Command("bash", "-c", `set -eu
SUDO_PASSWORD=$1
sudo() { printf '%s\n' "$*"; cat >/dev/null; }
`+SudoScript+"\nsudo_cmd systemctl --user daemon-reload", "test", password)
		output, err := cmd.CombinedOutput()
		assert.NilError(t, err, string(output))
		assert.Assert(t, strings.Contains(string(output), "env XDG_RUNTIME_DIR=/run/user/0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/0/bus systemctl --user daemon-reload"))
	}
}

func TestSudoCommandsPreserveStdin(t *testing.T) {
	for _, password := range []string{"", "test-password"} {
		cmd := exec.Command("bash", "-c", `set -eu
SUDO_PASSWORD=$1
sudo() {
  if [ "$1" = -S ]; then
    read -r supplied_password
    [ "$supplied_password" = "$SUDO_PASSWORD" ]
    return
  fi
  [ "$1" = -n ]
  shift
  "$@"
}
`+SudoScript+`
sudo_cmd bash -s <<'SCRIPT'
printf 'script input preserved\n'
SCRIPT
`, "test", password)
		output, err := cmd.CombinedOutput()
		assert.NilError(t, err, string(output))
		assert.Equal(t, string(output), "script input preserved\n")
	}
}

func TestSudoAuthenticationFailureStopsCommand(t *testing.T) {
	cmd := exec.Command("bash", "-c", `set -eu
SUDO_PASSWORD=test-password
sudo() {
  if [ "$1" = -S ]; then cat >/dev/null; return 42; fi
  printf 'command must not run\n'
}
`+SudoScript+"\nsudo_cmd true")
	output, err := cmd.CombinedOutput()
	assert.Assert(t, err != nil)
	assert.Equal(t, cmd.ProcessState.ExitCode(), 42)
	assert.Equal(t, string(output), "")
}
