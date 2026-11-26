// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// login_dsx_registry authenticates CI Docker clients without placing keys in
// command arguments, workflow configuration, or captured command output.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	sshtypes "github.com/nvidia/dante/src/dante/pkg/ssh/types"
)

func main() {
	registry := flag.String("registry", "nvcr.io", "Registry hostname")
	host := flag.String("target-host", "", "Optional remote Docker host")
	user := flag.String("remote-user", "", "Remote SSH account")
	flag.Parse()
	if err := authenticate(*registry, *host, *user); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func authenticate(registry, host, user string) error {
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?$`).MatchString(registry) {
		return fmt.Errorf("registry must be a hostname without a URL scheme or path")
	}
	key := ""
	if registry == "nvcr.io" {
		key = strings.TrimSpace(os.Getenv("DSX_NVCR_KEY"))
	}
	if key != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", "login", registry, "--username", "$oauthtoken", "--password-stdin")
		cmd.Stdin = strings.NewReader(key + "\n")
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("runner Docker login failed for %s: %w", registry, err)
		}
	} else if !hasDockerAuth(registry) {
		return fmt.Errorf("runner Docker has no authentication configured for %s; set DSX_NVCR_KEY for nvcr.io or authenticate Docker before running", registry)
	}
	if host == "" {
		return nil
	}
	client, err := dantessh.Connect(sshtypes.Config{
		IPAddress: host, Port: 22, User: user,
		Password: os.Getenv("SSH_PASSWORD"), SSHKeyPath: os.Getenv("DANTE_SSH_SSHKEYPATH"),
	})
	if err != nil {
		return fmt.Errorf("connect to image build host: %w", err)
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	session.Stdout, session.Stderr = io.Discard, io.Discard
	command := "docker login " + registry + " --username '$oauthtoken' --password-stdin"
	if key != "" {
		session.Stdin = strings.NewReader(key + "\n")
	} else {
		// Inspect credentials on the target itself. Never transfer Docker config
		// contents, which can contain other registries' credentials, to CI logs.
		command = "python3 -c 'import json,os,sys; p=os.path.join(os.environ.get(\"DOCKER_CONFIG\",os.path.expanduser(\"~/.docker\")),\"config.json\"); c=json.load(open(p)); r=sys.argv[1]; a=c.get(\"auths\",{}); sys.exit(0 if c.get(\"credsStore\") or c.get(\"credHelpers\",{}).get(r) or any(a.get(k,{}).get(\"auth\") or a.get(k,{}).get(\"identitytoken\") for k in (r,\"https://\"+r,\"https://\"+r+\"/v1/\")) else 1)' " + registry
	}
	timer := time.AfterFunc(2*time.Minute, func() { _ = session.Close() })
	defer timer.Stop()
	if err := session.Run(command); err != nil {
		return fmt.Errorf("target Docker authentication failed for %s; set DSX_NVCR_KEY for nvcr.io or authenticate the target Docker account before running: %w", registry, err)
	}
	return nil
}

func hasDockerAuth(registry string) bool {
	dir := os.Getenv("DOCKER_CONFIG")
	if dir == "" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		dir = filepath.Join(homeDir, ".docker")
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return false
	}
	var conf struct {
		Auths map[string]struct {
			Auth          string `json:"auth"`
			IdentityToken string `json:"identitytoken"`
		} `json:"auths"`
		CredsStore  string            `json:"credsStore"`
		CredHelpers map[string]string `json:"credHelpers"`
	}
	if json.Unmarshal(data, &conf) != nil {
		return false
	}
	if conf.CredsStore != "" || conf.CredHelpers[registry] != "" {
		return true
	}
	for _, name := range []string{registry, "https://" + registry, "https://" + registry + "/v1/"} {
		if entry := conf.Auths[name]; entry.Auth != "" || entry.IdentityToken != "" {
			return true
		}
	}
	return false
}
