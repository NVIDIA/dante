// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nvcf_sample manages the local inference-endpoints demo on an existing
// MicroK8s host. It never creates or destroys the cluster itself.
package nvcf_sample

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"regexp"
	"strings"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	sampletypes "github.com/nvidia/dante/src/dante/pkg/nvcf_sample/types"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

//go:embed lifecycle.py
var lifecycle string

// Request contains only non-secret inputs. Paths belong to the SSH host.
type Request struct {
	Operation        string `json:"operation"`
	SourcePath       string `json:"source_path"`
	SourceRepository string `json:"source_repository"`
	SourceRevision   string `json:"source_revision"`
	SourceCommit     string `json:"source_commit"`
	SourceSHA256     string `json:"source_sha256"`
	SourceArchive    string `json:"source_archive"`
	StateDir         string `json:"state_dir"`
	Instance         string `json:"instance"`
	TimeoutSeconds   int    `json:"timeout_seconds"`
	BackendAddress   string `json:"backend_address"`
	BackendPort      int    `json:"backend_port"`
	ModelName        string `json:"model_name"`
	GPUProduct       string `json:"gpu_product"`
	Confirm          bool   `json:"confirm"`
}

// Result records completed lifecycle operations.
type Result = sampletypes.Result

type remote interface {
	Run(string, map[string]string) ([]byte, error)
	Stage(io.Reader) (string, error)
	RemoveArchive(string) error
}
type sshRemote struct{ client dantessh.Client }

func (r sshRemote) Run(script string, env map[string]string) ([]byte, error) {
	return dantessh.RunScriptStreamingWithEnv(r.client, script, env)
}

type Client struct {
	remote  remote
	acquire func(Request) (*sourceArchive, error)
}

func NewClient(client dantessh.Client) Client { return Client{remote: sshRemote{client}} }

var label = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func Validate(req Request) error {
	if !label.MatchString(req.Instance) || len(req.Instance) > 40 {
		return fmt.Errorf("NVCF sample instance must be a DNS label of at most 40 characters")
	}
	if !path.IsAbs(req.StateDir) || path.Clean(req.StateDir) == "/" || strings.ContainsAny(req.StateDir, "\x00\r\n") {
		return fmt.Errorf("NVCF sample state_dir must be an absolute non-root path on the SSH host")
	}
	if req.TimeoutSeconds < 1 {
		return fmt.Errorf("NVCF sample timeout_seconds must be positive")
	}
	switch req.Operation {
	case "build":
		if req.SourcePath != "" && (!path.IsAbs(req.SourcePath) || strings.ContainsAny(req.SourcePath, "\x00\r\n")) {
			return fmt.Errorf("NVCF sample source_path must be an absolute path on the SSH host")
		}
		if req.SourcePath == "" {
			if !repositoryName.MatchString(req.SourceRepository) {
				return fmt.Errorf("NVCF source_repository must be a GitHub owner/repository")
			}
			if strings.TrimSpace(req.SourceRevision) == "" || strings.ContainsAny(req.SourceRevision, "\x00\r\n") {
				return fmt.Errorf("NVCF source_revision is required")
			}
		}
	case "deploy":
		if req.BackendAddress != "" {
			ip := net.ParseIP(req.BackendAddress)
			if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
				return fmt.Errorf("NVCF sample backend_address must be a non-loopback IP reachable from MicroK8s pods")
			}
			if req.BackendPort < 1 || req.BackendPort > 65535 {
				return fmt.Errorf("NVCF sample backend_port must be between 1 and 65535")
			}
			if strings.TrimSpace(req.ModelName) == "" {
				return fmt.Errorf("NVCF sample model_name is required for an external backend")
			}
		} else if req.ModelName != "" && req.ModelName != "test-model" {
			return fmt.Errorf("the fixed-response NVCF sample serves only test-model")
		}
	case "destroy":
		if !req.Confirm {
			return fmt.Errorf("set destroy-nvcf-sample.confirm to true to remove the owned sample resources")
		}
	default:
		return fmt.Errorf("unknown NVCF sample operation %q", req.Operation)
	}
	return nil
}

func (c Client) Run(req Request) (result Result, err error) {
	result = Result{Operation: req.Operation, Instance: req.Instance, StateDir: req.StateDir}
	if err := Validate(req); err != nil {
		return result, err
	}
	if req.Operation == "deploy" {
		result.ModelName = req.ModelName
		if result.ModelName == "" {
			result.ModelName = "test-model"
		}
		result.GatewayService = "llm-api-gateway." + req.Instance + "-stack.svc:8080"
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return result, danteexec.RecordActionEvent("NVCF sample "+req.Operation, req)
	}
	if req.Operation == "build" && req.SourcePath == "" {
		acquire := c.acquire
		if acquire == nil {
			acquire = downloadSource
		}
		archive, downloadErr := acquire(req)
		if downloadErr != nil {
			return result, downloadErr
		}
		defer func() { err = errors.Join(err, archive.Close()) }()
		staged, stageErr := c.remote.Stage(archive.file)
		if stageErr != nil {
			return result, fmt.Errorf("stage NVCF source: %w", stageErr)
		}
		if !stagedArchiveName.MatchString(staged) {
			return result, fmt.Errorf("SSH host returned an invalid source archive path")
		}
		defer func() { err = errors.Join(err, c.remote.RemoveArchive(staged)) }()
		req.SourceArchive = staged
		req.SourceCommit = archive.commit
		req.SourceSHA256 = archive.sha256
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return result, fmt.Errorf("encode NVCF sample request: %w", err)
	}
	script := "set -euo pipefail\npython3 - <<'DANTE_NVCF_PY'\n" + lifecycle + "\nDANTE_NVCF_PY\n"
	_, err = c.remote.Run(script, map[string]string{"DANTE_NVCF_REQUEST": base64.StdEncoding.EncodeToString(payload)})
	if err != nil {
		return result, fmt.Errorf("NVCF sample %s failed: %w", req.Operation, err)
	}
	result.Executed = true
	return result, nil
}
