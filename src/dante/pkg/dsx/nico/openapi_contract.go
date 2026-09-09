// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/base64"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

// OpenAPIContract is the deployed NICo revision's REST API contract.
type OpenAPIContract struct {
	Document []byte
	Path     string
	Revision string
}

// OpenAPISpecPath is the canonical REST contract location within a NICo checkout.
const OpenAPISpecPath = "rest-api/openapi/spec.yaml"

// LoadOpenAPIContract reads the canonical REST specification from the NICo
// checkout used by the deployment. It does not use DANTE's generated mock
// fixtures.
func (c Client) LoadOpenAPIContract(sourcePath string) (OpenAPIContract, error) {
	if dante_exec.DefaultExecMode == "dry-run" {
		return OpenAPIContract{Document: []byte(dryRunOpenAPIContract), Path: "dry-run/" + OpenAPISpecPath, Revision: "dry-run"}, nil
	}
	sourcePath = strings.TrimSpace(sourcePath)
	if sourcePath == "" {
		return OpenAPIContract{}, fmt.Errorf("NICo OpenAPI contract requires the deployed source path")
	}
	if c.remote {
		return c.loadRemoteOpenAPIContract(sourcePath)
	}
	resolved := resolveOpenAPIContractPath(sourcePath, false)
	document, err := os.ReadFile(resolved)
	if err != nil {
		return OpenAPIContract{}, fmt.Errorf("read deployed NICo OpenAPI contract: %w", err)
	}
	return OpenAPIContract{Document: document, Path: resolved, Revision: "local-checkout"}, nil
}

func (c Client) loadRemoteOpenAPIContract(sourcePath string) (OpenAPIContract, error) {
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return OpenAPIContract{}, err
	}
	resolved := resolveOpenAPIContractPath(sourcePath, true)
	script := fmt.Sprintf(`set -euo pipefail
[ -f %s ] || { echo %s >&2; exit 1; }
git -C %s rev-parse HEAD
base64 < %s
`, shellQuote(resolved), shellQuote("NICo OpenAPI specification not found: "+resolved), shellQuote(sourcePath), shellQuote(resolved))
	output, err := dante_ssh.RunScript(c.sshClient, script)
	if err != nil {
		return OpenAPIContract{}, fmt.Errorf("read deployed NICo OpenAPI contract: %w", err)
	}
	lines := strings.SplitN(strings.TrimSpace(string(output)), "\n", 2)
	if len(lines) != 2 {
		return OpenAPIContract{}, fmt.Errorf("read deployed NICo OpenAPI contract: missing revision or document")
	}
	document, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(lines[1], "\n", ""))
	if err != nil {
		return OpenAPIContract{}, fmt.Errorf("decode deployed NICo OpenAPI contract: %w", err)
	}
	return OpenAPIContract{Document: document, Path: resolved, Revision: strings.TrimSpace(lines[0])}, nil
}

func resolveOpenAPIContractPath(sourcePath string, remote bool) string {
	if remote {
		return path.Join(path.Clean(sourcePath), OpenAPISpecPath)
	}
	return filepath.Join(sourcePath, filepath.FromSlash(OpenAPISpecPath))
}

const dryRunOpenAPIContract = `openapi: 3.1.0
paths:
  /v2/org/{org}/nico/service-account/current: {get: {}}
  /v2/org/{org}/nico/infrastructure-provider/current: {get: {}}
  /v2/org/{org}/nico/metadata: {get: {}}
  /v2/org/{org}/nico/site: {get: {}}
  /v2/org/{org}/nico/tenant/current: {get: {}}
  /v2/org/{org}/nico/rack: {get: {}}
  /v2/org/{org}/nico/expected-machine: {get: {}, post: {}}
  /v2/org/{org}/nico/expected-machine/{expectedMachineId}: {get: {}, patch: {}, delete: {}}
  /v2/org/{org}/nico/expected-rack: {get: {}, post: {}}
  /v2/org/{org}/nico/expected-rack/{id}: {get: {}, patch: {}}
  /v2/org/{org}/nico/expected-switch: {get: {}, post: {}}
  /v2/org/{org}/nico/expected-switch/{expectedSwitchId}: {get: {}, patch: {}}
  /v2/org/{org}/nico/expected-power-shelf: {get: {}, post: {}}
  /v2/org/{org}/nico/expected-power-shelf/{expectedPowerShelfId}: {get: {}, patch: {}}
  /v2/org/{org}/nico/site-explorer/endpoint: {get: {}}
  /v2/org/{org}/nico/site-explorer/endpoint/action: {post: {}}
  /v2/org/{org}/nico/tenant/account: {get: {}, post: {}}
  /v2/org/{org}/nico/tenant/account/{accountId}: {patch: {}}
  /v2/org/{org}/nico/vpc: {get: {}, post: {}}
  /v2/org/{org}/nico/vpc/{id}: {get: {}}
  /v2/org/{org}/nico/subnet: {get: {}, post: {}}
  /v2/org/{org}/nico/instance/type: {get: {}, post: {}}
  /v2/org/{org}/nico/instance/type/{instanceTypeId}/machine: {get: {}, post: {}}
  /v2/org/{org}/nico/machine: {get: {}}
  /v2/org/{org}/nico/machine/{id}: {get: {}}
  /v2/org/{org}/nico/machine/{machineId}/power: {patch: {}}
  /v2/org/{org}/nico/machine/{machineId}/validation/run: {get: {}, post: {}}
  /v2/org/{org}/nico/operating-system: {get: {}, post: {}}
  /v2/org/{org}/nico/sshkeygroup: {get: {}, post: {}}
  /v2/org/{org}/nico/ipblock: {get: {}, post: {}}
  /v2/org/{org}/nico/allocation: {get: {}, post: {}}
  /v2/org/{org}/nico/allocation/{id}: {get: {}}
  /v2/org/{org}/nico/instance: {get: {}, post: {}}
  /v2/org/{org}/nico/instance/{id}: {get: {}}
  /v2/org/{org}/nico/task/run: {get: {}}
  /v2/org/{org}/nico/task/{id}: {get: {}}
  /v2/org/{org}/nico/task/run/{id}: {get: {}}
  /v2/org/{org}/nico/audit: {get: {}}
`
