// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

//go:embed start.sh
var startScript string

//go:embed keycloak.sh
var keycloakScript string

// remote runs scripts on the target host.
type remote interface {
	Run(ctx context.Context, script string, env map[string]string) error
	Capture(ctx context.Context, script string, env map[string]string) ([]byte, error)
}

type sshRemote struct{ client dante_ssh.Client }

func (r sshRemote) Run(ctx context.Context, script string, env map[string]string) error {
	_, err := dante_ssh.RunSupervisedScriptStreamingWithEnv(ctx, r.client, script, env)
	return err
}

func (r sshRemote) Capture(_ context.Context, script string, env map[string]string) ([]byte, error) {
	return dante_ssh.RunScriptCaptureWithEnv(r.client, script, env)
}

// Client deploys and seeds the local identity stack on one host.
type Client struct {
	DryRun bool
	remote remote
	// openStore is a test seam for the bao runner.
	openStore func(req Request) secretStore
}

// NewClient runs against the workflow's SSH target. Dry-run follows the
// process execution mode.
func NewClient(sshClient dante_ssh.Client) Client {
	r := sshRemote{client: sshClient}
	return Client{
		DryRun: dante_exec.DefaultExecMode == "dry-run",
		remote: r,
		openStore: func(req Request) secretStore {
			return newOpenBao(r, req.DataDir, req.Address)
		},
	}
}

// Deploy starts OpenBao, seeds it, starts Keycloak with the rendered realm
// and sets up the trust settings. In dry-run it validates the request and
// returns the planned endpoints without touching the host.
func (c Client) Deploy(ctx context.Context, req Request) (Result, error) {
	if err := ValidateRequest(req); err != nil {
		return Result{}, err
	}
	result := PlannedResult(req)
	if c.DryRun {
		result.Validation = "dry-run"
		return result, nil
	}
	if c.remote == nil || c.openStore == nil {
		return result, fmt.Errorf("local identity client is not connected")
	}
	timeout := strconv.Itoa(req.WaitTimeoutSeconds)
	if err := c.remote.Run(ctx, startScript, map[string]string{
		"IDENTITY_ADDRESS": req.Address, "IDENTITY_DIR": req.DataDir, "OPENBAO_IMAGE": req.OpenBaoImage, "WAIT_TIMEOUT_SECONDS": timeout,
	}); err != nil {
		return result, fmt.Errorf("start OpenBao: %w", err)
	}
	store := c.openStore(req)
	clientSecrets, err := seed(ctx, store, req, &result)
	if err != nil {
		return result, err
	}
	realm, err := realmJSON(req, clientSecrets)
	if err != nil {
		return result, err
	}
	if err := c.remote.Run(ctx, keycloakScript, map[string]string{
		"IDENTITY_ADDRESS": req.Address, "IDENTITY_DIR": req.DataDir, "KEYCLOAK_IMAGE": req.KeycloakImage, "WAIT_TIMEOUT_SECONDS": timeout,
		"REALM": req.Realm, "REALM_JSON": string(realm), "HTTP_ISSUER": strconv.FormatBool(req.HTTPIssuer),
	}); err != nil {
		return result, fmt.Errorf("start Keycloak: %w", err)
	}
	if err := c.applyTrust(ctx, store, req, &result); err != nil {
		return result, err
	}
	result.Validation = "seeded"
	return result, nil
}
