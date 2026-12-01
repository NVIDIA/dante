// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/containerd/nri/pkg/api"
	"github.com/containerd/nri/pkg/stub"
)

const hardwareRoot = "/var/lib/dsx/guestless-hardware"

const nicoDiscoveryPlugin = "/opt/nri/plugins/72-mirage-nico-discovery"

type projection struct {
	namespace string
	mounts    [][2]string
}

func (p projection) CreateContainer(_ context.Context, pod *api.PodSandbox, ctr *api.Container) (*api.ContainerAdjustment, []*api.ContainerUpdate, error) {
	if pod.Namespace == p.namespace && pod.Labels["app"] == "sfc-controller-node" &&
		pod.Labels["dpu.nvidia.com/component"] == "sfc-controller" && ctr.Name == "sfc-controller" {
		const root = "/var/lib/dsx/guestless-host-ports"
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil, nil, fmt.Errorf("read guestless host ports: %w", err)
		}
		if len(entries) != 15 {
			return nil, nil, fmt.Errorf("waiting for the guestless host PF and 14 VFs")
		}
		a := &api.ContainerAdjustment{}
		for _, entry := range entries {
			name := entry.Name()
			alias, err := os.ReadFile(filepath.Join("/sys/class/net", name, "ifalias"))
			if !entry.IsDir() || err != nil || strings.TrimSpace(string(alias)) != "dsx-guestless/"+name {
				return nil, nil, fmt.Errorf("unbound guestless host port %s", name)
			}
			for _, attr := range []string{"phys_port_name", "phys_switch_id"} {
				a.AddMount(&api.Mount{Source: filepath.Join(root, name, attr), Destination: filepath.Join("/sys/devices/virtual/net", name, attr),
					Type: "bind", Options: []string{"bind", "ro", "nosuid", "nodev"}})
			}
		}
		return a, nil, nil
	}
	if pod.Namespace == "kube-system" && pod.Labels["k8s-app"] == "kube-proxy" && ctr.Name == "kube-proxy" {
		// Standalone workers can still install this binary without its startup plugin.
		if _, err := os.Stat(kubeProxyPlugin); os.IsNotExist(err) {
			adjustment, err := localKubeProxyConfig(pod, ctr)
			return adjustment, nil, err
		} else if err != nil {
			return nil, nil, err
		}
		return nil, nil, nil
	}
	if pod.Namespace == p.namespace && pod.Labels["svc.dpu.nvidia.com/dpudeployment-service"] == "doca-hbn" && ctr.Name == "doca-hbn" {
		if _, err := os.Stat("/usr/local/lib/dsx/nl2docad.env"); os.IsNotExist(err) {
			return nil, nil, nil
		} else if err != nil {
			return nil, nil, err
		}
		a := &api.ContainerAdjustment{}
		for src, dst := range map[string]string{"nl2docad.env": "/etc/nl2docad.conf", "netlink.so": "/usr/local/lib/dsx/netlink.so"} {
			a.AddMount(&api.Mount{Source: "/usr/local/lib/dsx/" + src, Destination: dst, Type: "bind", Options: []string{"bind", "ro", "nosuid", "nodev"}})
		}
		return a, nil, nil
	}
	if pod.Namespace == p.namespace && pod.Labels["svc.dpu.nvidia.com/dpudeployment-service"] == "doca-hbn" && ctr.Name == "hbn-init" {
		// The stock init asks for a writable sysfs. Incus already supplies it
		// but Linux rejects redundant remounts from nested user namespaces.
		a := &api.ContainerAdjustment{}
		a.AddMount(&api.Mount{Source: "/usr/local/lib/dsx/hbn-mount", Destination: "/usr/local/bin/mount", Type: "bind", Options: []string{"rbind", "ro", "nosuid", "nodev"}})
		return a, nil, nil
	}
	if !isNICoAgent(pod, p.namespace) {
		return nil, nil, nil
	}
	if ctr.Name == "nico-dpu-agent" {
		// Kubelet retries CreateContainer while the host relay binds the new sandbox.
		if _, err := os.Stat(filepath.Join(hardwareRoot, "stock-forge")); !os.IsNotExist(err) {
			if err != nil {
				return nil, nil, err
			}
			active, err := os.ReadFile("/run/dsx-forge/sandbox")
			if err != nil || pod.Id == "" || strings.TrimSpace(string(active)) != pod.Id {
				return nil, nil, fmt.Errorf("waiting for the Forge transport for sandbox %s", pod.Id)
			}
		}
	}
	if ctr.Name != "nico-dpu-agent-init" {
		return nil, nil, nil
	}
	return adjustDiscovery(ctr, p.mounts)
}

func isNICoAgent(pod *api.PodSandbox, namespace string) bool {
	return pod.Namespace == namespace && pod.Labels["app.kubernetes.io/name"] == "nico-dpu-agent" &&
		pod.Labels["svc.dpu.nvidia.com/dpudeployment-service"] == "carbide-dpu-agent"
}

// Rack workers enroll from the hardware record injected at initialization.
// It can arrive after containerd starts, so load it on each discovery attempt.
type rackDiscovery struct{}

func (rackDiscovery) CreateContainer(_ context.Context, pod *api.PodSandbox, ctr *api.Container) (*api.ContainerAdjustment, []*api.ContainerUpdate, error) {
	if ctr.Name != "nico-dpu-agent-init" || !isNICoAgent(pod, "dpf-operator-system") {
		return nil, nil, nil
	}
	mounts, err := readHardwareMounts()
	if err != nil {
		return nil, nil, err
	}
	return adjustDiscovery(ctr, mounts)
}

func adjustDiscovery(ctr *api.Container, mounts [][2]string) (*api.ContainerAdjustment, []*api.ContainerUpdate, error) {
	if !slices.Equal(ctr.Args, []string{"/opt/carbide/forge-dpu-agent", "init-container", "--bootstrap-ca-source=mounted"}) {
		return nil, nil, fmt.Errorf("unexpected NICo hardware discovery entrypoint")
	}
	adjustment := &api.ContainerAdjustment{}
	adjustment.AddEnv("SYSTEMD_DEVICE_VERIFY_SYSFS", "0")
	for _, entry := range mounts {
		src, dst := entry[0], entry[1]
		if !filepath.IsLocal(src) || !filepath.IsAbs(dst) || filepath.Clean(dst) != dst ||
			!(strings.HasPrefix(dst, "/sys/") || dst == "/host-cpu-info" || dst == "/dev/mst" || dst == "/run/udev" || dst == "/usr/local/bin/lscpu" || dst == "/usr/local/bin/flint") {
			return nil, nil, fmt.Errorf("invalid guestless hardware mount")
		}
		for _, m := range ctr.Mounts {
			if m.Destination == dst {
				adjustment.RemoveMount(dst)
				break
			}
		}
		adjustment.AddMount(&api.Mount{Source: filepath.Join(hardwareRoot, src), Destination: dst, Type: "bind", Options: []string{"rbind", "ro", "nosuid", "nodev"}})
	}
	return adjustment, nil, nil
}

func readHardwareMounts() ([][2]string, error) {
	data, err := os.ReadFile(filepath.Join(hardwareRoot, "mounts.json"))
	if err != nil {
		return nil, err
	}
	var mounts [][2]string
	if err := json.Unmarshal(data, &mounts); err != nil {
		return nil, err
	}
	if len(mounts) == 0 {
		return nil, fmt.Errorf("missing hardware projections")
	}
	return mounts, nil
}

func serveProjection(namespace string) error {
	mounts, err := readHardwareMounts()
	if err != nil {
		return err
	}
	plugin, err := stub.New(projection{namespace: namespace, mounts: mounts}, stub.WithPluginName("dsx-hardware"), stub.WithPluginIdx("72"))
	if err != nil {
		return err
	}
	return plugin.Run(context.Background())
}

func serveRackDiscovery() error {
	plugin, err := stub.New(rackDiscovery{})
	if err != nil {
		return err
	}
	return plugin.Run(context.Background())
}
