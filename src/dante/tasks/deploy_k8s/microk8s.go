// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_k8s

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
	"golang.org/x/mod/semver"
)

func (t Task) validateMicrok8sOptions(conf tasks.WorkflowConfig) {
	if conf.SSH.IPAddress == "" {
		log.Suggestion("IP Address required when using microk8s deploy mode", &conf, &conf.SSH.IPAddress, "<127.0.0.1>")
	}
	if conf.SSH.Password == "" && conf.SSH.SSHKeyPath == "" {
		log.Suggestion("Either SSH Password or SSH PrivateKey is required", &conf, &conf.SSH.Password, "<horde>")
		log.Suggestion("Either SSH Password or SSH PrivateKey is required", &conf, &conf.SSH.SSHKeyPath, "<~/.ssh/id_rsa>")
	}
}

func (t Task) deployMicroK8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Notice("Setting up MicroK8s cluster...")

	client, err := ssh.Connect(t.clients.SSH)
	if err != nil {
		return r, fmt.Errorf("failed to establish ssh connection: %w", err)
	}
	defer client.Close()

	// Check if microk8s is already installed
	installed, err := isMicrok8sInstalled(client)
	if err != nil {
		return r, fmt.Errorf("failed to check microk8s installation status: %w", err)
	}

	if !installed {
		log.Notice("MicroK8s is not installed, installing...")
		err = installMicroK8s(client, t.conf.Microk8s.KubernetesVersion)
		if err != nil {
			return r, fmt.Errorf("failed to install microk8s: %w", err)
		}
		log.Notice("OK: MicroK8s installed successfully")
	} else {
		log.Notice("OK: MicroK8s is already installed")

		// Get current version and check if upgrade is needed
		version, err := getMicrok8sVersion(client)
		if err != nil {
			return r, fmt.Errorf("failed to get microk8s version: %w", err)
		}
		log.Notice(fmt.Sprintf("Current MicroK8s version: %s", version))

		// Check if version is older than 1.32.0
		if semver.Compare(version, t.conf.Microk8s.KubernetesVersion) != 0 {
			log.Notice(fmt.Sprintf("MicroK8s version %s is not the desired version %s, upgrading...", version, t.conf.Microk8s.KubernetesVersion))
			if err := upgradeMicroK8s(client, t.conf.Microk8s.KubernetesVersion); err != nil {
				return r, fmt.Errorf("failed to upgrade microk8s: %w", err)
			}
			log.Notice("OK: MicroK8s upgraded successfully")
			if err := restartMicroK8s(client); err != nil {
				return r, fmt.Errorf("failed to restart microk8s: %w", err)
			}
			log.Notice("OK: MicroK8s cluster restarted")
		} else {
			log.Notice("OK: MicroK8s version is up to date")
		}
	}
	// WORKAROUND: (@amata)
	// HORDE instance templates might have existing residual nodes that need
	// to be removed before proceeding with the deployment.
	removeNodeSession, err := client.NewSession()
	if err != nil {
		return r, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer removeNodeSession.Close()

	getNodesCmd := "sudo microk8s kubectl get nodes -o jsonpath='{.items[*].metadata.name}'"
	nodesOutput, err := removeNodeSession.CombinedOutput(getNodesCmd)
	if err != nil {
		return r, fmt.Errorf("failed to get node list: %w", err)
	}
	nodeNames := strings.Fields(strings.Trim(string(nodesOutput), "'"))

	// Get the hostname of the current instance
	hostSession, err := client.NewSession()
	if err != nil {
		return r, fmt.Errorf("failed to create SSH session for hostname: %w", err)
	}
	defer hostSession.Close()
	hostnameOutput, err := hostSession.CombinedOutput("hostname")
	if err != nil {
		return r, fmt.Errorf("failed to get instance hostname: %w", err)
	}
	hostname := strings.TrimSpace(string(hostnameOutput))

	for _, nodeName := range nodeNames {
		if nodeName != hostname {
			log.Notice(fmt.Sprintf("Removing node %s", nodeName))
			removeCmd := fmt.Sprintf("sudo microk8s remove-node %s --force", nodeName)
			removeSession, err := client.NewSession()
			if err != nil {
				return r, fmt.Errorf("failed to create SSH session for removing node %s: %w", nodeName, err)
			}
			_ = removeSession.Run(removeCmd)
			removeSession.Close()
		}
	}
	log.Notice("OK: All nodes removed except master")
	// END WORKAROUND: (@amata)

	err = rotateMicrok8sCerts(client)
	if err != nil {
		log.Notice("Failed: Refresh Microk8s Certs")
		return r, fmt.Errorf("failed to refresh certs: %w", err)
	}

	fin := types.Result{}
	r.DeployK8s = &fin
	return r, nil
}

// isMicrok8sInstalled checks if MicroK8s is already installed on the remote host
func isMicrok8sInstalled(client ssh.Client) (bool, error) {
	session, err := client.NewSession()
	if err != nil {
		return false, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	// Check if microk8s appears healthy by running 'microk8s status --wait-ready' and examining the output
	output, err := session.CombinedOutput("sudo microk8s status --wait-ready")
	if err != nil {
		return false, fmt.Errorf("failed to check microk8s installation status: %w", err)
	}
	log.Notice(fmt.Sprintf("MicroK8s status: %s", string(output)))
	if !strings.Contains(string(output), "microk8s is running") {
		return false, fmt.Errorf("microk8s status did not report running: %s", string(output))
	}
	return true, nil
}

// getMicrok8sVersion gets the version of MicroK8s installed on the remote host
// example:
// $ sudo microk8s version
// > MicroK8s v1.29.15 revision 8578
func getMicrok8sVersion(client ssh.Client) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	output, err := session.CombinedOutput("sudo microk8s version")
	if err != nil {
		return "", fmt.Errorf("failed to get MicroK8s version: %w", err)
	}
	// output is like: "MicroK8s v1.29.15 revision 8578"
	// we want to return just the version number
	version := strings.Split(string(output), " ")[1]
	return version, nil
}

// installMicroK8s installs MicroK8s on the remote host
// microK8sMaxPods is the kubelet --max-pods applied to single-node labs.
const microK8sMaxPods = 250

func installMicroK8s(client ssh.Client, version string) error {
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	// Install MicroK8s via snap
	installCmd := `
		sudo snap install microk8s --classic --channel=` + version + `/stable
		sudo usermod -a -G microk8s $USER
		sudo microk8s status --wait-ready
	`
	// Raise the kubelet pod cap above the upstream default of 110. A
	// single-node full stack (NICo + Exchange + LaunchLayer + VMaaS)
	// runs more pods than that; observed live, the LaunchLayer CSC
	// release stalled with "0/1 nodes are available: 1 Too many pods"
	// while CPU and memory requests were both well under 60%.
	installCmd += `
		if ! grep -q -- '--max-pods=' /var/snap/microk8s/current/args/kubelet; then
			echo '--max-pods=` + strconv.Itoa(microK8sMaxPods) + `' | sudo tee -a /var/snap/microk8s/current/args/kubelet >/dev/null
			sudo snap restart microk8s.daemon-kubelite
			sudo microk8s status --wait-ready
		fi
	`

	err = session.Run(installCmd)
	if err != nil {
		return fmt.Errorf("failed to install MicroK8s: %w", err)
	}

	return nil
}

// upgradeMicroK8s upgrades MicroK8s to the specified version
func upgradeMicroK8s(client ssh.Client, version string) error {
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	// Upgrade MicroK8s via snap refresh
	upgradeCmd := "sudo snap refresh microk8s --classic --channel=" + version + "/stable"

	err = session.Run(upgradeCmd)
	if err != nil {
		return fmt.Errorf("failed to upgrade MicroK8s: %w", err)
	}

	return nil
}

// restartMicroK8s stops and starts the MicroK8s cluster
func restartMicroK8s(client ssh.Client) error {
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	// Stop and start MicroK8s
	restartCmd := `
		sudo microk8s stop
		sudo microk8s start
		sudo microk8s status --wait-ready
	`

	err = session.Run(restartCmd)
	if err != nil {
		return fmt.Errorf("failed to restart MicroK8s: %w", err)
	}

	return nil
}

func rotateMicrok8sCerts(client ssh.Client) error {
	log.Notice("Refreshing microk8s certs...")
	for _, cname := range []string{"ca.crt", "server.crt", "front-proxy-client.crt"} {
		session, err := client.NewSession()
		if err != nil {
			return fmt.Errorf("could not establish new session over ssh tunnel: %w", err)
		}
		defer session.Close()

		log.Notice(fmt.Sprintf("Refreshing microk8s certs '%s'", cname))
		err = session.Run(fmt.Sprintf("sudo microk8s refresh-certs --cert %s", cname))
		if err != nil {
			return fmt.Errorf("could not refresh %s: %w", cname, err)
		}
	}
	return nil
}
