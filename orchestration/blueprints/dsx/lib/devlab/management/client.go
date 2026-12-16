// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package management owns the optional Incus management node on the SSH target.
package management

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/management/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	dexec "github.com/nvidia/dante/src/dante/pkg/exec"
	ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	sshtypes "github.com/nvidia/dante/src/dante/pkg/ssh/types"
)

const Root = types.Root
const Instance = "dsx-management"

//go:embed image/Dockerfile image/build.sh image/first-boot
var imageFiles embed.FS

//go:embed ethernet.py
var ethernet string

//go:embed lifecycle.py
var lifecycle string

//go:embed check-kubelet-sysctls.sh
var checkKubeletSysctls string

type Config = types.Config
type Selection = types.Selection

func IsSelected(path string) bool { return strings.HasPrefix(path, Root) }

// Environment selects tools on Spark for only this managed deployment.
func Environment(path string) string {
	if !IsSelected(path) {
		return ""
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, Root), "/kubeconfig")
	if !types.UUIDPattern.MatchString(id) || path != Root+id+"/kubeconfig" {
		return "exit 1 # invalid management kubeconfig\n"
	}
	return "export KUBECONFIG='" + path + "'\nexport DSX_MANAGEMENT_BIN='" + Root + id + "/bin'\nexport PATH=\"$DSX_MANAGEMENT_BIN:$PATH\"\n"
}

func Run(client ssh.Client, c Config, action string) (*Selection, error) {
	if err := c.Validate(c.Path()); err != nil {
		return nil, err
	}
	plan := Selection{Mode: "devlab", DeploymentID: c.DeploymentID, Project: "default", Instance: Instance, Image: c.Image, Pool: c.Pool, Volume: "dsx-management-" + c.DeploymentID, RemoteConfig: c.Path()}
	switch action {
	case "bootstrap", "preflight", "prepare", "attach-ethernet", "inspect", "verify", "publish", "retain", "delete", "purge":
	default:
		return nil, fmt.Errorf("invalid management operation %q", action)
	}
	if dexec.DefaultExecMode == "dry-run" {
		return &plan, nil
	}
	request := struct {
		Config
		Files map[string]string `json:"files,omitempty"`
	}{Config: c}
	if c.HasBuild() && action != "inspect" && action != "verify" && action != "retain" && action != "delete" && action != "purge" {
		request.Files = map[string]string{}
		for _, name := range []string{"Dockerfile", "build.sh", "first-boot"} {
			data, err := imageFiles.ReadFile("image/" + name)
			if err != nil {
				return nil, err
			}
			request.Files[name] = string(data)
		}
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	command := lifecycleCommand(action, payload)
	out, err := ssh.RunScriptCaptureWithEnv(client, command, nil)
	if err != nil {
		if _, tail, ok := strings.Cut(string(out), "DSX_MANAGEMENT_ERROR="); ok {
			reason, _, _ := strings.Cut(tail, "\n")
			return nil, fmt.Errorf("management %s: %.250s: %w", action, reason, err)
		}
		return nil, fmt.Errorf("management %s: %w", action, err)
	}
	if err := decodeSelection(out, &plan); err != nil {
		return nil, fmt.Errorf("management %s: %w", action, err)
	}
	return &plan, nil
}

func decodeSelection(output []byte, selection *Selection) error {
	const marker = "DSX_MANAGEMENT_RESULT="
	for _, line := range bytes.Split(output, []byte("\n")) {
		if data, ok := bytes.CutPrefix(line, []byte(marker)); ok {
			if err := json.Unmarshal(data, selection); err != nil {
				return fmt.Errorf("invalid management result: %w", err)
			}
			return nil
		}
	}
	return fmt.Errorf("missing management result")
}

func Check(config sshtypes.Config, workspace string, target Config, action string) error {
	client, closeSSH, err := connection.Connect(config, workspace, "devlab-management")
	if err != nil {
		return err
	}
	defer closeSSH()
	_, err = Run(client, target, action)
	return err
}

// GuardLegacy rejects a host-mode teardown while this Spark has a recorded
// managed deployment. It needs neither Incus nor sudo on legacy targets.
func GuardLegacy(client ssh.Client) error {
	if dexec.DefaultExecMode == "dry-run" {
		return nil
	}
	_, err := ssh.RunScriptCaptureWithEnv(client, "set -eu\nif test -d /var/lib/dsx-devlab-management; then test -x /var/lib/dsx-devlab-management && test ! -e /var/lib/dsx-devlab-management/active; fi", nil)
	if err != nil {
		return fmt.Errorf("cannot establish legacy host placement; check management ownership: %w", err)
	}
	return nil
}

func Inspect(config sshtypes.Config, workspace string, target *Config) (*Selection, error) {
	// A legacy invocation with no SSH target may consist entirely of skipped stages.
	// Each enabled remote stage still requires its normal configured SSH connection.
	if target == nil && strings.TrimSpace(config.IPAddress) == "" {
		return nil, nil
	}
	client, closeSSH, err := connection.Connect(config, workspace, "management-destroy-preflight")
	if err != nil {
		return nil, err
	}
	defer closeSSH()
	if target == nil {
		return nil, GuardLegacy(client)
	}
	info, err := Run(client, *target, "inspect")
	if err != nil || info.SkipApplications() {
		return info, err
	}
	return Run(client, *target, "verify")
}

// ApplicationStateCommand checks the durable cluster identity for standalone cleanup.
func ApplicationStateCommand(path string) (string, error) {
	id := strings.TrimSuffix(strings.TrimPrefix(path, Root), "/kubeconfig")
	if !types.UUIDPattern.MatchString(id) || path != Root+id+"/kubeconfig" {
		return "", fmt.Errorf("invalid management kubeconfig")
	}
	data, err := json.Marshal(map[string]string{"id": id})
	if err != nil {
		return "", err
	}
	return lifecycleCommand("application-state", data), nil
}

func lifecycleCommand(action string, payload []byte) string {
	source := "import sys, types\nethernet = types.ModuleType('ethernet')\nsys.modules['ethernet'] = ethernet\nexec(" + fmt.Sprintf("%q", ethernet) + ", ethernet.__dict__)\n" + lifecycle
	src := base64.StdEncoding.EncodeToString([]byte(source))
	command := "sudo -n python3 -c \"import base64;exec(base64.b64decode('" + src + "'))\" " + action + " " + base64.StdEncoding.EncodeToString(payload)
	switch action {
	case "bootstrap", "preflight", "prepare":
		return checkKubeletSysctls + "\n" + command
	default:
		return command
	}
}

// NodeScript executes only the MicroK8s node installer inside the selected instance.
func NodeScript(config Config, script string) (string, error) {
	if err := config.Validate(config.Path()); err != nil {
		return "", err
	}
	payload, err := json.Marshal(config)
	if err != nil {
		return "", err
	}
	return lifecycleCommand("configure", payload) + " <<'DSX_MANAGEMENT_NODE'\n" + script + "\nDSX_MANAGEMENT_NODE\n", nil
}
