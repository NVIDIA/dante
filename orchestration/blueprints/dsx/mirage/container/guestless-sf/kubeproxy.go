// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/containerd/nri/pkg/api"
	"github.com/containerd/nri/pkg/stub"
	"gopkg.in/yaml.v3"
)

const kubeProxyPlugin = "/opt/nri/plugins/71-dsx-kube-proxy"

// containerd registers packaged plugins before it starts processing pod requests.
type kubeProxyProjection struct{}

func (kubeProxyProjection) CreateContainer(_ context.Context, pod *api.PodSandbox, ctr *api.Container) (*api.ContainerAdjustment, []*api.ContainerUpdate, error) {
	if pod.Namespace != "kube-system" || pod.Labels["k8s-app"] != "kube-proxy" || ctr.Name != "kube-proxy" {
		return nil, nil, nil
	}
	adjustment, err := localKubeProxyConfig(pod, ctr)
	return adjustment, nil, err
}

func serveKubeProxyProjection() error {
	plugin, err := stub.New(kubeProxyProjection{})
	if err != nil {
		return err
	}
	return plugin.Run(context.Background())
}

var sandboxID = regexp.MustCompile("^[a-f0-9]{64}$")

// Kamaji reconciles the shared ConfigMap. At each kube-proxy start derive the
// worker's configuration from the ConfigMap volume actually mounted by kubelet.
func localKubeProxyConfig(pod *api.PodSandbox, ctr *api.Container) (*api.ContainerAdjustment, error) {
	if _, err := os.Stat("/var/lib/dsx/preserve-conntrack-size"); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	const directory = "/var/lib/kube-proxy"
	const target = directory + "/config.conf"
	if !sandboxID.MatchString(pod.Id) || !filepath.IsLocal(pod.Uid) || filepath.Base(pod.Uid) != pod.Uid || pod.Uid == "." ||
		!slices.Contains(ctr.Args, "--config="+target) {
		return nil, fmt.Errorf("unexpected kube-proxy identity or configuration path")
	}
	volume := filepath.Join("/var/lib/kubelet/pods", pod.Uid, "volumes/kubernetes.io~configmap/kube-proxy")
	for _, m := range ctr.Mounts {
		if m.Destination != directory || m.Source != volume || !slices.Contains(m.Options, "ro") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(volume, "config.conf"))
		if err != nil {
			return nil, err
		}
		var cfg map[string]any
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, err
		}
		ct, ok := cfg["conntrack"].(map[string]any)
		if cfg["kind"] != "KubeProxyConfiguration" || !ok {
			return nil, fmt.Errorf("unexpected kube-proxy configuration")
		}
		if ct["maxPerCore"] == 0 {
			return nil, nil
		}
		if ct["maxPerCore"] != nil {
			return nil, fmt.Errorf("kube-proxy has an explicit conntrack sizing policy")
		}
		ct["maxPerCore"] = 0
		data, err = yaml.Marshal(cfg)
		if err != nil {
			return nil, err
		}
		// containerd removes this directory with the sandbox.
		root := filepath.Join("/run/containerd/io.containerd.grpc.v1.cri/sandboxes", pod.Id)
		tmp, err := os.CreateTemp(root, ".config-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp.Name())
		_, err = tmp.Write(data)
		closeErr := tmp.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		source := filepath.Join(root, "dsx-kube-proxy.conf")
		if err := os.Rename(tmp.Name(), source); err != nil {
			return nil, err
		}
		a := &api.ContainerAdjustment{}
		a.AddMount(&api.Mount{Source: source, Destination: target, Type: "bind", Options: []string{"bind", "ro", "nosuid", "nodev", "noexec"}})
		return a, nil
	}
	return nil, fmt.Errorf("kube-proxy ConfigMap volume missing")
}
