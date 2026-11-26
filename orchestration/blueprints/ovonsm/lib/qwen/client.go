// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qwen

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	qwentypes "github.com/nvidia/dante/src/dante/pkg/qwen/types"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"net"
	"path"
	"regexp"
	"strings"
)

//go:embed lifecycle.py
var lifecycle string

type Request struct {
	Operation      string `json:"operation"`
	StateDir       string `json:"state_dir"`
	Instance       string `json:"instance"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	Image          string `json:"image"`
	Model          string `json:"model"`
	Revision       string `json:"revision"`
	CacheDir       string `json:"cache_dir"`
	Namespace      string `json:"namespace"`
	ModelName      string `json:"model_name"`
	BackendAddress string `json:"backend_address"`
	BackendPort    int    `json:"backend_port"`
	GPUUUID        string `json:"gpu_uuid"`
	GPUDevice      string `json:"gpu_device"`
	MaxModelLen    int    `json:"max_model_len"`
	Confirm        bool   `json:"confirm"`
}
type Result = qwentypes.Result
type remote interface {
	Run(string, map[string]string) ([]byte, error)
}
type sshRemote struct{ client dantessh.Client }

func (r sshRemote) Run(script string, env map[string]string) ([]byte, error) {
	return dantessh.RunScriptStreamingWithEnv(r.client, script, env)
}

type Client struct{ remote remote }

func NewClient(client dantessh.Client) Client { return Client{remote: sshRemote{client}} }

var label = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
var commit = regexp.MustCompile(`^[0-9a-f]{40}$`)
var image = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9./_:-]*@sha256:[0-9a-f]{64}$`)
var model = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var gpu = regexp.MustCompile(`^GPU-[0-9a-fA-F-]+$`)
var device = regexp.MustCompile(`^/dev/nvidia[0-9]+$`)

func absolute(p string) bool {
	return path.IsAbs(p) && path.Clean(p) != "/" && !strings.ContainsAny(p, "\x00\r\n")
}
func Validate(r Request) error {
	if !label.MatchString(r.Instance) || len(r.Instance) > 40 {
		return fmt.Errorf("qwen instance must be a DNS label of at most 40 characters")
	}
	if !absolute(r.StateDir) {
		return fmt.Errorf("qwen state_dir must be an absolute non-root path")
	}
	if r.TimeoutSeconds < 1 {
		return fmt.Errorf("qwen timeout_seconds must be positive")
	}
	switch r.Operation {
	case "build":
		if !image.MatchString(r.Image) || !model.MatchString(r.Model) || !commit.MatchString(r.Revision) {
			return fmt.Errorf("qwen build requires a digest-pinned image, model repository, and immutable model revision")
		}
		if r.CacheDir != "" && !absolute(r.CacheDir) {
			return fmt.Errorf("qwen cache_dir must be an absolute non-root path")
		}
	case "deploy":
		ip := net.ParseIP(r.BackendAddress)
		if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
			return fmt.Errorf("qwen backend_address must be a non-loopback IPv4 address reachable from pods")
		}
		if r.BackendPort < 1 || r.BackendPort > 65535 {
			return fmt.Errorf("qwen backend_port must be between 1 and 65535")
		}
		if !gpu.MatchString(r.GPUUUID) || !device.MatchString(r.GPUDevice) {
			return fmt.Errorf("qwen gpu_uuid and corresponding gpu_device are required")
		}
		if r.MaxModelLen < 1 || r.MaxModelLen > 1000000 {
			return fmt.Errorf("qwen max_model_len must be between 1 and 1000000")
		}
		if strings.TrimSpace(r.ModelName) == "" || strings.ContainsAny(r.ModelName, "\x00\r\n") {
			return fmt.Errorf("qwen model_name is required")
		}
	case "destroy":
		if !r.Confirm {
			return fmt.Errorf("set destroy-qwen.confirm to true to remove Qwen")
		}
	default:
		return fmt.Errorf("unknown Qwen operation %q", r.Operation)
	}
	if r.Operation != "build" && (!label.MatchString(r.Namespace) || len(r.Namespace) > 63) {
		return fmt.Errorf("qwen namespace must be a DNS label")
	}
	return nil
}
func (c Client) Run(r Request) (Result, error) {
	result := Result{Operation: r.Operation, Instance: r.Instance, StateDir: r.StateDir, ModelName: r.ModelName}
	if err := Validate(r); err != nil {
		return result, err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return result, danteexec.RecordActionEvent("Qwen "+r.Operation, r)
	}
	data, err := json.Marshal(r)
	if err != nil {
		return result, fmt.Errorf("encode Qwen request: %w", err)
	}
	script := "set -euo pipefail\npython3 - <<'DANTE_QWEN_PY'\n" + lifecycle + "\nDANTE_QWEN_PY\n"
	if _, err := c.remote.Run(script, map[string]string{"DANTE_QWEN_REQUEST": base64.StdEncoding.EncodeToString(data)}); err != nil {
		return result, fmt.Errorf("qwen %s failed: %w", r.Operation, err)
	}
	result.Executed = true
	return result, nil
}
