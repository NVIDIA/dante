// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package devlab

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/deployscript"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"net/netip"
	"regexp"
	"time"
)

//go:embed assets/router.py
var routerScript string

//go:embed management/ethernet.py
var controllerFabricScript string

//go:embed assets/incus_project.py
var projectScript string

// Both embedded scripts receive the fleet as their penultimate argument.
func withIncusProject(script string) string {
	return projectScript + "\nos.environ['INCUS_PROJECT'] = select_project(sys.argv[-2], len(sys.argv) == 4 and sys.argv[1] == 'prepare')\n" + script
}

var fingerprint = regexp.MustCompile("^[0-9a-f]{64}$")

type RouterClient struct {
	SSH                     dantessh.Client
	DryRun                  bool
	ManagementKubeconfig    string
	RequireChassis          bool
	AttestHostScouts        bool
	InitializeFromEquipment bool
}

func ValidateRouter(fleet string, r types.Router) error {
	if r.Name == "" && r.ImageFingerprint == "" && r.HostOSImageFingerprint == "" && r.DPUOSImageFingerprint == "" && r.RouterID == "" && r.ASN == 0 && len(r.Workers) == 0 {
		return nil
	}
	ip, e := netip.ParseAddr(r.RouterID)
	if r.DPUOSImageFingerprint != "" && !fingerprint.MatchString(r.DPUOSImageFingerprint) {
		return fmt.Errorf("invalid DPU OS Incus image fingerprint")
	}
	if r.HostOSImageFingerprint != "" && !fingerprint.MatchString(r.HostOSImageFingerprint) {
		return fmt.Errorf("invalid Scout Incus image fingerprint")
	}
	if !dnsLabel.MatchString(fleet) || len(fleet) > 63 || !dnsLabel.MatchString(r.Name) || len(r.Name) > 63 || !fingerprint.MatchString(r.ImageFingerprint) || e != nil || !ip.Is4() || !ip.IsGlobalUnicast() || r.ASN == 0 || len(r.Workers) == 0 || len(r.Workers) > 128 {
		return fmt.Errorf("invalid Devlab router identity, image fingerprint, IPv4 loopback, ASN or worker count")
	}
	seen := map[string]bool{r.Name: true}
	for _, n := range r.Workers {
		if !dnsLabel.MatchString(n) || len(n) > 63 || seen[n] {
			return fmt.Errorf("invalid or duplicate router attachment %q", n)
		}
		seen[n] = true
	}
	return nil
}
func (c RouterClient) run(ctx context.Context, action, fleet string, r types.Router) ([]byte, error) {
	if e := ValidateRouter(fleet, r); e != nil {
		return nil, e
	}
	if c.DryRun || r.Name == "" {
		return nil, nil
	}
	cfg, e := json.Marshal(struct {
		types.Router
		RequireChassis       bool   `json:"require_chassis,omitempty"`
		ManagementKubeconfig string `json:"management_kubeconfig,omitempty"`
	}{r, c.RequireChassis, c.ManagementKubeconfig})
	if e != nil {
		return nil, e
	}
	script := routerScript
	if action == "prepare" && c.ManagementKubeconfig != "" {
		script = "import types, sys\nethernet = types.ModuleType('ethernet')\nsys.modules['ethernet'] = ethernet\nexec(" + fmt.Sprintf("%q", controllerFabricScript) + ", ethernet.__dict__)\n" + script
	}
	cmd := fmt.Sprintf("sudo -n python3 - %s %s %s <<'DEVLAB_ROUTER'\n%s\nDEVLAB_ROUTER\n", action, fleet, base64.StdEncoding.EncodeToString(cfg), withIncusProject(script))
	if action == "prepare" || action == "reconcile" {
		return deployscript.Run(ctx, c.SSH, "router "+action, cmd, nil)
	}
	return dantessh.RunSupervisedScriptStreamingWithEnv(ctx, c.SSH, cmd, nil)
}
func (c RouterClient) Prepare(ctx context.Context, fleet string, r types.Router) error {
	_, e := c.run(ctx, "prepare", fleet, r)
	return e
}
func (c RouterClient) Destroy(ctx context.Context, fleet string, r types.Router) error {
	_, e := c.run(ctx, "destroy", fleet, r)
	return e
}
func (c RouterClient) RetireWorkers(ctx context.Context, fleet string, r types.Router) error {
	if len(r.Workers) == 0 {
		return fmt.Errorf("removing workers requires an explicit router worker list")
	}
	_, err := c.run(ctx, "retire-workers", fleet, r)
	return err
}

func (c RouterClient) WaitReady(ctx context.Context, fleet string, r types.Router) error {
	for {
		raw, e := c.run(ctx, "reconcile", fleet, r)
		if e != nil {
			return e
		}
		if c.DryRun || r.Name == "" {
			return nil
		}
		var v struct {
			Ready                 bool
			Established, Expected int
		}
		// SSH supervision combines stdout and stderr. Only the tagged status line is a result.
		var payload []byte
		for _, line := range bytes.Split(raw, []byte("\n")) {
			if data, ok := bytes.CutPrefix(line, []byte("DEVLAB_ROUTER_STATUS ")); ok {
				payload = data
			}
		}
		if e = json.Unmarshal(payload, &v); e != nil {
			return fmt.Errorf("invalid Devlab router readiness: %w", e)
		}
		if v.Ready && v.Expected == 2*len(r.Workers) && v.Established == v.Expected {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Devlab router established %d/%d peers: %w", v.Established, 2*len(r.Workers), ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}
}
