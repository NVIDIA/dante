// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

//go:embed assets/chart_registry.py
var registryServer string

//go:embed assets/configure_chart_access.py
var registrySetup string

type ChartClient struct {
	SSH        dantessh.Client
	Kubeconfig string
	DryRun     bool
}

func registryHost(authority string) (string, error) {
	host, port, err := net.SplitHostPort(authority)
	n, perr := strconv.ParseUint(port, 10, 16)
	if err != nil || perr != nil || n == 0 {
		return "", fmt.Errorf("Mirage registry requires a host and numeric port")
	}
	if ip, e := netip.ParseAddr(host); e == nil {
		if !ip.IsGlobalUnicast() {
			return "", fmt.Errorf("Mirage upstream must be reachable from the DPF Pod")
		}
	} else {
		if len(host) > 253 {
			return "", fmt.Errorf("invalid Mirage registry hostname")
		}
		for _, label := range strings.Split(host, ".") {
			if len(label) > 63 || !dnsLabel.MatchString(label) {
				return "", fmt.Errorf("invalid Mirage registry hostname")
			}
		}
	}
	return host, nil
}

func (c ChartClient) Configure(ctx context.Context, fleet, image string, target types.ChartRegistry) error {
	host, err := registryHost(target.Registry)
	if err != nil {
		return err
	}
	if _, err := netip.ParseAddr(host); err == nil || image == "" {
		return fmt.Errorf("Mirage chart reader requires a DNS chart hostname and network image")
	}
	upstream, err := registryHost(target.Endpoint)
	if err != nil {
		return err
	}
	if upstream == host {
		return fmt.Errorf("chart upstream resolves to the Pod's TLS listener")
	}
	return c.run(ctx, "configure", fleet, target.Namespace, map[string]string{"registry": target.Registry, "endpoint": target.Endpoint, "image": image, "script": base64.StdEncoding.EncodeToString([]byte(registryServer))})
}

func (c ChartClient) Detach(ctx context.Context, fleet, namespace string) error {
	return c.run(ctx, "detach", fleet, namespace, map[string]string{})
}

func (c ChartClient) run(ctx context.Context, action, fleet, namespace string, cfg map[string]string) error {
	if !dnsLabel.MatchString(namespace) || len(namespace) > 63 || !dnsLabel.MatchString(fleet) || len(fleet) > 63 {
		return fmt.Errorf("invalid chart reader fleet or namespace")
	}
	if c.DryRun {
		return nil
	}
	cfg["fleet"], cfg["namespace"], cfg["kubeconfig"], cfg["action"] = fleet, namespace, c.Kubeconfig, action
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	cmd := fmt.Sprintf("export PATH=\"$HOME/.local/bin:$HOME/bin:/usr/local/bin:/snap/bin:$PATH\"\n%spython3 - --config %s <<'MIRAGE_CHART_READER'\n%s\nMIRAGE_CHART_READER", management.Environment(c.Kubeconfig), base64.StdEncoding.EncodeToString(raw), registrySetup)
	_, err = dantessh.RunSupervisedScriptStreamingWithEnv(ctx, c.SSH, cmd, nil)
	return err
}
