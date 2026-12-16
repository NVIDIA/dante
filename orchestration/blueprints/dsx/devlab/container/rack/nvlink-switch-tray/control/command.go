// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// sshd executes the configured login program as the unprivileged tray account in its chroot.
// Accept the exact RMS protocol, including its quoted upload paths, without executing a shell.
var uploadCommand = regexp.MustCompile(`^(install -d -m 751|chmod 400|chmod 644|test -f) '?(/home/admin/certs(?:/[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}-[0-9]{2}-[0-9]{2}_[0-9]{3}(?:/(?:client\.key|client\.pem|ca\.pem))?)?)'?( && echo ok)?$`)

func login(command string) error {
	if m := uploadCommand.FindStringSubmatch(command); m != nil {
		name := m[2]
		file := staging.MatchString(name)
		switch {
		case m[1] == "install -d -m 751" && !file && m[3] == "":
			return os.MkdirAll(name, 0751)
		case file && m[1] == "test -f" && m[3] == " && echo ok":
			info, err := os.Lstat(name)
			if err != nil || !info.Mode().IsRegular() {
				return errors.New("upload unavailable")
			}
			fmt.Println("ok")
			return nil
		case file && m[3] == "" && (m[1] == "chmod 400" || m[1] == "chmod 644"):
			if strings.HasSuffix(name, ".key") != (m[1] == "chmod 400") {
				return errors.New("unexpected file mode")
			}
			f, err := os.Open(name)
			if err != nil {
				return err
			}
			defer f.Close()
			if m[1] == "chmod 400" {
				return f.Chmod(0400)
			}
			return f.Chmod(0644)
		}
	}
	if len(command) > 160 || !knownCommand(command) {
		return errors.New("unsupported NVOS command")
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	cl := http.Client{Transport: transport, Timeout: 10 * time.Second}
	res, err := cl.Post("http://tray/command", "text/plain", strings.NewReader(command))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("NVOS command failed")
	}
	return nil
}
func knownCommand(s string) bool {
	switch s {
	case "nv unset system api mtls ca-certificate", "nv config apply --assume-yes", "nv config save":
		return true
	}
	for _, app := range []string{manager, telemetry} {
		if s == "nv action restore cluster apps "+app+" manager encryption" || s == "nv action update cluster apps "+app+" manager encryption mtls" {
			return true
		}
	}
	return false
}
func (c *controller) command(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.URL.Path != "/command" {
		http.NotFound(w, r)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 160))
	cmd := string(b)
	if err != nil || !knownCommand(cmd) {
		http.Error(w, "unsupported command", 400)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch cmd {
	case "nv config save": // commit persists the applied configuration before acknowledging it.
	case "nv config apply --assume-yes":
		if c.sshPending != nil {
			d := c.current.clone()
			d.Bindings[api] = c.sshPending.Bindings[api]
			err = c.commit(d)
			if err == nil {
				c.sshPending = nil
			}
		}
	case "nv unset system api mtls ca-certificate":
		d := c.current.clone()
		b := d.Bindings[api]
		b.CA = ""
		b.Active = false
		d.Bindings[api] = b
		c.sshPending = &d
	default:
		fields := strings.Fields(cmd)
		app := fields[5]
		d := c.current.clone()
		b := d.Bindings[app]
		b.Active = fields[2] == "update"
		d.Bindings[app] = b
		err = c.commit(d)
	}
	if err != nil {
		http.Error(w, "invalid service binding", 409)
		return
	}
	w.WriteHeader(200)
}
