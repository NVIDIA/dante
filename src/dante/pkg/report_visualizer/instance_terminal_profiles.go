// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/nvidia/dante/src/dante/tasks"
)

type terminalProfile struct {
	config        tasks.VisualizerSSHConnectionProfile
	networks      []netip.Prefix
	sshExecutable string
	legacy        bool
}

var terminalUserPattern = regexp.MustCompile(`^[a-z_][a-z0-9_-]*[$]?$`)
var terminalProfileIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func terminalFile(path string, private bool) error {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n\x00%") {
		return fmt.Errorf("SSH file paths must be absolute and contain no control or expansion characters")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("SSH file is missing or not regular: %s", path)
	}
	if private && info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("SSH private key must be owner-only (0600): %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("SSH file is not readable: %s", path)
	}
	return f.Close()
}
func compileTerminalProfiles(c tasks.VisualizerInstanceTerminalConfig, guestUser string, development bool) ([]terminalProfile, error) {
	configs := c.Profiles
	legacy := len(configs) == 0
	if legacy {
		if !development {
			return nil, fmt.Errorf("legacy terminal helper requires development auth; configure user-scoped profiles for bearer access")
		}
		yes := true
		if guestUser == "" {
			guestUser = "rocky"
		}
		configs = []tasks.VisualizerSSHConnectionProfile{{ID: "onboarding", Name: "Onboarding SSH", SiteIDs: c.SiteIDs, CIDRs: c.CIDRs, GuestUser: guestUser, Route: "simulator", AllowDevelopmentIdentity: &yes, HelperPath: c.HelperPath, HelperConfigFile: c.HelperConfigFile}}
	} else if c.HelperPath != "" || c.HelperConfigFile != "" || len(c.SiteIDs) > 0 || len(c.CIDRs) > 0 {
		return nil, fmt.Errorf("configure terminal profiles or legacy helper fields, not both")
	}
	seen := map[string]bool{}
	profiles := make([]terminalProfile, 0, len(configs))
	for _, p := range configs {
		if !terminalProfileIDPattern.MatchString(p.ID) || seen[p.ID] {
			return nil, fmt.Errorf("SSH profile IDs must be unique identifiers")
		}
		seen[p.ID] = true
		if p.Name == "" {
			p.Name = p.ID
		}
		if !terminalUserPattern.MatchString(p.GuestUser) || len(p.SiteIDs) == 0 || len(p.CIDRs) == 0 || (!legacy && len(p.TenantIDs) == 0) {
			return nil, fmt.Errorf("SSH profile %s requires guest_user, site_ids, tenant_ids and cidrs", p.ID)
		}
		allowDev := p.AllowDevelopmentIdentity != nil && *p.AllowDevelopmentIdentity
		if development && !allowDev {
			return nil, fmt.Errorf("SSH profile %s must explicitly allow the shared development identity in this deployment", p.ID)
		}
		if !development && len(p.UserIDs) == 0 {
			return nil, fmt.Errorf("SSH profile %s requires authorized user_ids", p.ID)
		}
		if development && len(p.UserIDs) > 0 {
			return nil, fmt.Errorf("SSH profile %s cannot enforce per-person user_ids with a shared development identity", p.ID)
		}
		compiled := terminalProfile{config: p, legacy: legacy}
		for _, cidr := range p.CIDRs {
			prefix, err := netip.ParsePrefix(cidr)
			if err != nil {
				return nil, fmt.Errorf("SSH profile %s has invalid CIDR", p.ID)
			}
			compiled.networks = append(compiled.networks, prefix)
		}
		if p.Route == "" {
			p.Route = "ssh"
		}
		compiled.config.Route = p.Route
		switch p.Route {
		case "simulator":
			if !development || !allowDev {
				return nil, fmt.Errorf("simulator profile %s requires explicit development identity", p.ID)
			}
			if p.PrivateKeyFile != "" || p.KnownHostsFile != "" || p.Bastion != nil {
				return nil, fmt.Errorf("simulator profile %s configures credentials and routing in its helper configuration", p.ID)
			}
			info, err := os.Stat(p.HelperPath)
			if !filepath.IsAbs(p.HelperPath) || err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
				return nil, fmt.Errorf("SSH profile %s requires an executable absolute helper_path", p.ID)
			}
			if p.HelperConfigFile != "" {
				if err := terminalFile(p.HelperConfigFile, false); err != nil {
					return nil, err
				}
			} else if !legacy {
				return nil, fmt.Errorf("simulator profile %s requires helper_config_file", p.ID)
			}
		case "ssh":
			if p.HelperPath != "" || p.HelperConfigFile != "" {
				return nil, fmt.Errorf("SSH profile %s cannot combine SSH and simulator helper settings", p.ID)
			}
			if p.Port < 0 || p.Port > 65535 {
				return nil, fmt.Errorf("invalid SSH port for %s", p.ID)
			}
			if err := terminalFile(p.PrivateKeyFile, true); err != nil {
				return nil, err
			}
			if err := terminalFile(p.KnownHostsFile, false); err != nil {
				return nil, err
			}
			executable, err := exec.LookPath("ssh")
			if err != nil {
				return nil, fmt.Errorf("SSH profiles require the OpenSSH client on the DANTE host")
			}
			compiled.sshExecutable = executable
			if b := p.Bastion; b != nil {
				if b.Host == "" || strings.HasPrefix(b.Host, "-") || strings.ContainsAny(b.Host, " \t\r\n\x00%/\\\"@") || !terminalUserPattern.MatchString(b.User) || b.Port < 0 || b.Port > 65535 {
					return nil, fmt.Errorf("invalid bastion for profile %s", p.ID)
				}
				if err := terminalFile(b.PrivateKeyFile, true); err != nil {
					return nil, err
				}
				if err := terminalFile(b.KnownHostsFile, false); err != nil {
					return nil, err
				}
			}
		default:
			return nil, fmt.Errorf("SSH profile %s route must be ssh or simulator", p.ID)
		}
		profiles = append(profiles, compiled)
	}
	return profiles, nil
}
func (p terminalProfile) allows(t terminalTarget, requireUser bool) bool {
	if !slices.Contains(p.config.SiteIDs, t.SiteID) || (!p.legacy && !slices.Contains(p.config.TenantIDs, t.TenantID)) {
		return false
	}
	if requireUser {
		if t.UserID == "" || !slices.Contains(p.config.UserIDs, t.UserID) {
			return false
		}
	} else if p.config.AllowDevelopmentIdentity == nil || !*p.config.AllowDevelopmentIdentity {
		return false
	}
	ip, err := netip.ParseAddr(t.Address)
	if err != nil {
		return false
	}
	for _, prefix := range p.networks {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}
func (p terminalProfile) routeLabel() string {
	if p.config.Route == "simulator" {
		return "Simulator route"
	}
	if p.config.Bastion != nil {
		return "SSH bastion"
	}
	return "Direct SSH"
}
func terminalSSHQuote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
func terminalSSHPort(n int) int {
	if n == 0 {
		return 22
	}
	return n
}
func (p terminalProfile) prepare(ctx context.Context, t terminalTarget) (*exec.Cmd, func(), error) {
	c := p.config
	if c.Route == "simulator" {
		args := []string{"--address", t.Address, "--user", c.GuestUser}
		if c.HelperConfigFile != "" {
			args = append([]string{"--config", c.HelperConfigFile}, args...)
		}
		cmd := exec.CommandContext(ctx, c.HelperPath, args...)
		cmd.Env = append(os.Environ(), "TERM=xterm-256color", "DANTE_TERMINAL_SESSION=1")
		return cmd, func() {}, nil
	}
	// Recheck files for rotation/removal between startup and connection. Do not
	// fall back to another profile, the SSH agent or a user's ambient config.
	for _, file := range []struct {
		path    string
		private bool
	}{{c.PrivateKeyFile, true}, {c.KnownHostsFile, false}} {
		if err := terminalFile(file.path, file.private); err != nil {
			return nil, nil, fmt.Errorf("profile %s credentials or host trust are unavailable; ask the operator to check the configured files", c.Name)
		}
	}
	if c.Bastion != nil {
		if terminalFile(c.Bastion.PrivateKeyFile, true) != nil || terminalFile(c.Bastion.KnownHostsFile, false) != nil {
			return nil, nil, fmt.Errorf("profile %s bastion credentials or host trust are unavailable", c.Name)
		}
	}
	dir, err := os.MkdirTemp("", "dante-ssh-session-")
	if err != nil {
		return nil, nil, fmt.Errorf("could not prepare SSH session")
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	var b strings.Builder
	host := func(alias, address, user, key, trust string, port int) {
		port = terminalSSHPort(port)
		hostKey := address
		if port != 22 {
			hostKey = fmt.Sprintf("[%s]:%d", address, port)
		}
		fmt.Fprintf(&b, "Host %s\n HostName %s\n Port %d\n User %s\n IdentityFile %s\n UserKnownHostsFile %s\n HostKeyAlias %s\n", alias, terminalSSHQuote(address), port, terminalSSHQuote(user), terminalSSHQuote(key), terminalSSHQuote(trust), terminalSSHQuote(hostKey))
	}
	host("dante-instance", t.Address, c.GuestUser, c.PrivateKeyFile, c.KnownHostsFile, c.Port)
	b.WriteString(" PermitLocalCommand yes\n LocalCommand printf '\\033]777;dante-ssh-connected\\007'\n")
	if c.Bastion != nil {
		b.WriteString(" ProxyJump dante-bastion\n")
		j := c.Bastion
		host("dante-bastion", j.Host, j.User, j.PrivateKeyFile, j.KnownHostsFile, j.Port)
	}
	b.WriteString("Host *\n BatchMode yes\n IdentitiesOnly yes\n IdentityAgent none\n StrictHostKeyChecking yes\n GlobalKnownHostsFile /dev/null\n UpdateHostKeys no\n ForwardAgent no\n ClearAllForwardings yes\n ControlMaster no\n ControlPath none\n ConnectTimeout 10\n ServerAliveInterval 15\n ServerAliveCountMax 2\n")
	path := filepath.Join(dir, "config")
	if err = os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("could not write SSH configuration")
	}
	cmd := exec.CommandContext(ctx, p.sshExecutable, "-F", path, "-tt", "dante-instance")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	return cmd, cleanup, nil
}
