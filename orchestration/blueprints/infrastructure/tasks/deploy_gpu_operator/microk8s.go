// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gpu_operator

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/ghodss/yaml"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_gpu_operator/types"
	"golang.org/x/mod/semver"
)

//go:embed util/nvidia-smi-test.yaml
var nvidiaSMITestPodSpec []byte

// runMicrok8s handles GPU enablement for microk8s environments
func (t Task) runMicrok8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	r.DeployGpuOperator = &types.Result{}

	// Connect to the remote instance
	log.Notice("Connecting to remote instance...")
	client, err := ssh.Connect(t.clients.SSH)
	if err != nil {
		return r, fmt.Errorf("failed to connect to remote instance: %w", err)
	}
	defer client.Close()

	// Check if NVIDIA addon is enabled
	log.Notice("Checking NVIDIA addon status...")
	addonEnabled, err := isNVIDIAAddonEnabled(client)
	if err != nil {
		log.Error(fmt.Sprintf("Failed: Check NVIDIA addon status: %v", err))
		return r, nil
	}

	if addonEnabled { // TODO: microk8s enable nvidia is idempotent
		log.Notice("OK: NVIDIA addon is already enabled")
	} else {
		log.Warn("NVIDIA addon is not enabled")

		// Attempt to enable NVIDIA addon
		log.Notice("Enabling NVIDIA addon...")
		log.Notice("Version: " + cfg.Version)
		if err := enableNVIDIAAddon(client, cfg.Version); err != nil {
			log.Notice("Failed: Enable NVIDIA addon")
			return r, fmt.Errorf("failed to enable NVIDIA addon: %w", err)
		}
		log.Notice("OK: NVIDIA addon enabled")
	}

	// Get installed GPU operator version
	installedVersion, err := getInstalledGPUOperatorVersion(client)
	if err != nil {
		log.Notice("Failed: Get installed GPU operator version")
		return r, fmt.Errorf("failed to get installed GPU operator version: %w", err)
	}
	log.Notice("OK: Installed GPU operator version: " + installedVersion)

	// NOTE: (@amata) Known issues with versions of GPU operator before 24.3.0
	// TODO INPUT VERSION, IF INSTALLED BUT VERSION IS NOT MATCHING, UPGRADE
	// https://github.com/canonical/microk8s/issues/4556
	if semver.Compare(installedVersion, "v24.3.0") < 0 {
		log.Warn("Installed GPU operator version is older than 24.3.0, you may need to upgrade")
	}

	// Verify NVIDIA container runtime is functioning
	log.Notice("Verifying NVIDIA container runtime...")
	if err := verifyNVIDIARuntime(client); err != nil {
		log.Warn(fmt.Sprintf("NVIDIA runtime verification failed: %v", err))
		// Don't fail the task, just warn
	} else {
		log.Notice("OK: NVIDIA container runtime is functional")
	}
	return r, nil
}

func isNVIDIAAddonEnabled(client ssh.Client) (bool, error) {
	// Create a new SSH session
	session, err := client.NewSession()
	if err != nil {
		return false, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	// Check if the NVIDIA addon is already enabled
	// microk8s status --format short

	output, err := session.CombinedOutput("microk8s status --format short")
	if err != nil {
		return false, fmt.Errorf("failed to get NVIDIA addon status: %w", err)
	}
	if strings.Contains(string(output), "core/gpu: enabled") && strings.Contains(string(output), "core/nvidia: enabled") {
		return true, nil
	}
	return false, nil
}

func enableNVIDIAAddon(client ssh.Client, version string) error {
	cmd := ""
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	if version == "" {
		cmd = "sudo microk8s enable nvidia"
	} else {
		cmd = "sudo microk8s enable nvidia --version " + version
		// Check if the version is available
		checkSession, err := client.NewSession()
		if err != nil {
			return fmt.Errorf("failed to create SSH session: %w", err)
		}
		defer checkSession.Close()
		checkVersionCmd := "sudo microk8s helm3 search repo nvidia/gpu-operator -l | grep " + version
		output, err := checkSession.CombinedOutput(checkVersionCmd)
		if err != nil {
			return fmt.Errorf("failed to check if version is available: %w", err)
		}
		if !strings.Contains(string(output), version) {
			return fmt.Errorf("version %s is not available", version)
		}
	}

	// Enable the NVIDIA addon
	err = session.Run(cmd)
	if err != nil {
		return fmt.Errorf("failed to enable NVIDIA addon: %w", err)
	}

	// Check if the NVIDIA addon is enabled
	isEnabled, err := isNVIDIAAddonEnabled(client)
	if err != nil {
		return fmt.Errorf("failed to check NVIDIA addon status: %w", err)
	}
	if !isEnabled {
		return fmt.Errorf("failed to enable NVIDIA addon: %w", err)
	}

	return nil
}

// verifyNVIDIARuntime runs a test job to verify the NVIDIA container runtime is working
func verifyNVIDIARuntime(client ssh.Client) error {
	// First, apply the test job
	applySession, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer applySession.Close()

	// Apply the job spec from embedded YAML
	applyCmd := "microk8s kubectl apply -f -"
	applySession.Stdin = strings.NewReader(string(nvidiaSMITestPodSpec))
	err = applySession.Run(applyCmd)
	if err != nil {
		return fmt.Errorf("failed to apply NVIDIA test job: %w", err)
	}

	// Ensure cleanup happens regardless of success or failure
	defer func() {
		cleanupSession, err := client.NewSession()
		if err != nil {
			log.Warn(fmt.Sprintf("Failed to create SSH session for cleanup: %v", err))
			return
		}
		defer cleanupSession.Close()
		cleanupSession.Run("microk8s kubectl delete job nvidia-smi-test --ignore-not-found=true")
	}()

	// Wait for the job to complete
	waitSession, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session for wait: %w", err)
	}
	defer waitSession.Close()

	waitCmd := "microk8s kubectl wait --for=condition=Complete job/nvidia-smi-test --timeout=90s"
	if err := waitSession.Run(waitCmd); err != nil {
		return fmt.Errorf("failed to wait for NVIDIA test job completion: %w", err)
	}

	// Get logs from the job's pod
	logsSession, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session for logs: %w", err)
	}
	defer logsSession.Close()

	logsCmd := "microk8s kubectl logs job/nvidia-smi-test -c nvidia-smi"
	output, err := logsSession.CombinedOutput(logsCmd)
	if err != nil {
		return fmt.Errorf("failed to get NVIDIA test job logs: %w", err)
	}
	log.Notice(fmt.Sprintf("Detected NVIDIA GPU driver version: %s", strings.TrimSpace(string(output))))
	return nil
}

func getInstalledGPUOperatorVersion(client ssh.Client) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	output, err := session.CombinedOutput("sudo microk8s helm3 list -n gpu-operator-resources -o yaml")
	if err != nil {
		return "", fmt.Errorf("failed to get installed GPU operator version: %w", err)
	}
	// output is like:
	// - app_version: v23.9.1
	// 	 chart: gpu-operator-v23.9.1
	// 	 name: gpu-operator
	// 	 namespace: gpu-operator-resources
	// 	 revision: "1"
	// 	 status: deployed
	// 	 updated: 2026-01-08 02:38:12.338733788 +0000 UTC
	// parse as yaml and return app version
	var data []map[string]interface{}
	err = yaml.Unmarshal(output, &data)
	if err != nil {
		return "", fmt.Errorf("failed to unmarshal GPU operator version: %w", err)
	}
	version := data[0]["app_version"].(string)
	return version, nil
}
