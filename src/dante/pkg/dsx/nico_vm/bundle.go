// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	"fmt"
	"net"
	"path"
	"regexp"
	"strconv"
	"strings"

	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

var bundleReference = regexp.MustCompile(`^[a-z0-9][a-z0-9.:-]*/[a-z0-9][a-z0-9._/-]*(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|@sha256:[0-9a-f]{64})$`)

// ValidateVMBundle rejects unversioned or ambiguous artifact selections.
func ValidateVMBundle(config vmtypes.BundleConfig, publish bool) error {
	if config.Reference == "" {
		return nil
	}
	if !bundleReference.MatchString(config.Reference) || (publish && strings.Contains(config.Reference, "@")) {
		return fmt.Errorf("VM bundle requires an explicit OCI %s", map[bool]string{true: "tag for publication", false: "tag or sha256 digest"}[publish])
	}
	if config.PlainHTTP != nil && *config.PlainHTTP {
		host := strings.SplitN(config.Reference, "/", 2)[0]
		if parsed, _, err := net.SplitHostPort(host); err == nil {
			host = parsed
		}
		address := net.ParseIP(host)
		if host != "localhost" && (address == nil || !address.IsLoopback()) {
			return fmt.Errorf("plain HTTP VM bundles require a loopback registry supported by vmctl")
		}
	}
	return nil
}

// RestoreVMBundle imports a complete published set before deployment preparation.
// It never builds artifacts or operates on running machines.
func (c Client) RestoreVMBundle(config vmtypes.BundleConfig, working, assets string, deploymentConfig []byte) error {
	if config.Reference == "" {
		return nil
	}
	if err := ValidateVMBundle(config, false); err != nil {
		return err
	}
	if err := ValidateWorkingDirectory(working); err != nil {
		return err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("restore NICo VM bundle", map[string]any{"reference": config.Reference, "working_directory": working, "build": false})
	}
	script := "python3 " + shellQuote(path.Join(assets, "dante/vm_bundle.py")) + " restore " + shellQuote(working) + " " + shellQuote(config.Reference) + " " + strconv.FormatBool(config.PlainHTTP != nil && *config.PlainHTTP)
	_, err := c.runWithEnv(script, map[string]string{"DANTE_DPF_CONFIG": string(deploymentConfig)})
	return err
}

// VerifyVMBundleSelection checks that deployment consumes its selected artifact set.
func (c Client) VerifyVMBundleSelection(config vmtypes.BundleConfig, working, assets string) error {
	if config.Reference == "" {
		return nil
	}
	if err := ValidateVMBundle(config, false); err != nil {
		return err
	}
	if err := ValidateWorkingDirectory(working); err != nil {
		return err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("verify NICo VM bundle selection", map[string]any{"reference": config.Reference, "working_directory": working})
	}
	_, err := c.run("python3 " + shellQuote(path.Join(assets, "dante/vm_bundle.py")) + " check " + shellQuote(working) + " " + shellQuote(config.Reference) + " false")
	return err
}

func publishVMBundle(config vmtypes.BundleConfig, working, snapshot string) (string, error) {
	return NewLocalClient().publishVMBundle(config, working, snapshot)
}

func (c Client) publishVMBundle(config vmtypes.BundleConfig, working, snapshot string) (string, error) {
	if config.Reference == "" {
		return "", nil
	}
	if err := ValidateVMBundle(config, true); err != nil {
		return "", err
	}
	script := "python3 " + shellQuote(path.Join(snapshot, "dante/vm_bundle.py")) + " publish " + shellQuote(working) + " " + shellQuote(config.Reference) + " " + strconv.FormatBool(config.PlainHTTP != nil && *config.PlainHTTP)
	output, err := c.run(script)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(output, "\n") {
		if ref, ok := strings.CutPrefix(line, "DANTE_VM_BUNDLE="); ok && bundleReference.MatchString(ref) && strings.Contains(ref, "@sha256:") {
			return ref, nil
		}
	}
	return "", fmt.Errorf("VM bundle publication returned no immutable digest")
}
