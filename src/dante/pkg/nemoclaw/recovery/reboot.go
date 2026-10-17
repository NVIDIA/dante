// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package recovery

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/userservice"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

// RebootAndVerify exercises a host reboot, waiting for native boot recovery before
// callers can perform any potentially repairing validation. SSH reconnects through
// its logical client. A dry run records the action without rebooting or waiting.
func RebootAndVerify(client dante_ssh.Client, password, sandbox string, timeout time.Duration) error {
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nemoclaw reboot and verify", map[string]interface{}{"sandbox": sandbox})
	}
	name := fmt.Sprintf("dante-nemoclaw-%x", sha256.Sum256([]byte(sandbox)))[:31]
	preamble := "set -eu\nSUDO_PASSWORD=" + quote(password) + "\n" + userservice.SudoScript
	before, err := dante_ssh.RunScript(client, preamble+"sudo_cmd systemctl is-enabled --quiet "+name+".service\ncat /proc/sys/kernel/random/boot_id\n")
	if err != nil {
		return fmt.Errorf("reboot preflight: %w", err)
	}
	bootID := strings.TrimSpace(string(before))
	if bootID == "" {
		return fmt.Errorf("reboot preflight returned no boot ID")
	}
	log.Notice("Rebooting NemoClaw host to verify automatic recovery", "sandbox", sandbox, "boot_id", bootID)
	_, err = dante_ssh.RunScript(client, preamble+"sudo_cmd systemd-run --on-active=5s /usr/bin/systemctl reboot\n")
	if err != nil {
		return fmt.Errorf("schedule reboot: %w", err)
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		time.Sleep(10 * time.Second)
		// Read only: never invoke recover/start here, or the test could hide a broken boot service.
		probe := preamble + "test \"$(cat /proc/sys/kernel/random/boot_id)\" != " + quote(bootID) + "\nsudo_cmd systemctl is-active --quiet " + name + ".service\nsudo_cmd python3 - <<'PY'\nimport json,pathlib\np=pathlib.Path('/var/lib/dante/nemoclaw-recovery/" + name + "')\nd=json.loads((p/'ready.json').read_text())\nassert d['boot_id'] == pathlib.Path('/proc/sys/kernel/random/boot_id').read_text().strip()\nassert d['status'] == 'ready'\nprint('Verified automatic recovery after reboot:', d['boot_id'])\nPY\n"
		output, err := dante_ssh.RunScript(client, probe)
		if err == nil {
			log.Notice(strings.TrimSpace(string(output)))
			return nil
		}
		lastErr = err
	}
	return fmt.Errorf("automatic recovery did not pass within %s: %w", timeout, lastErr)
}
