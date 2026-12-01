// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"regexp"
)

// SiteRetirement selects only infrastructure created by PrepareSite. The
// registration UUID also binds namespace ownership across replay cycles.
type SiteRetirement struct {
	FleetName, RMSNamespace, SimulatorNamespace, SimulatorName string
	Name                                                       string
	SiteID                                                     string
	DatabaseNamespace                                          string
	ProtectedNamespaces                                        []string
}

// ResolveSiteRetirement binds a replay reset to the current owned registration,
// so instructors do not have to copy a new UUID into YAML after every replay.
func (c Client) ResolveSiteRetirement(ctx context.Context, r SiteRetirement) (SiteRetirement, error) {
	if r.SiteID != "" {
		return r, validateRetirement(r)
	}
	if c.DryRun {
		r.SiteID = uuid.NewSHA1(uuid.NameSpaceOID, []byte("planned-retirement:"+r.Name)).String()
		return r, validateRetirement(r)
	}
	ns, err := c.Kube.Get(ctx, "", "namespace", r.Name)
	if err != nil {
		return r, err
	}
	if ns == nil {
		return r, fmt.Errorf("owned site namespace is absent; inspect the prior reset result before recovery")
	}
	if err = own(ns, Request{Name: r.Name}); err != nil {
		return r, err
	}
	r.SiteID = str(obj(obj(ns["metadata"])["annotations"])["dante.nvidia.com/site-id"])
	return r, validateRetirement(r)
}

func retirementClaims(raw []byte, cluster string) ([]string, error) {
	var list map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("invalid database claim listing")
	}
	items, ok := list["items"].([]any)
	if !ok {
		return nil, fmt.Errorf("database claim listing has no items array")
	}
	names := []string{}
	pattern := regexp.MustCompile("^pgdata-" + regexp.QuoteMeta(cluster) + "-[0-9]+$")
	for _, item := range items {
		m := obj(obj(item)["metadata"])
		name := str(m["name"])
		if !pattern.MatchString(name) || obj(m["labels"])["cluster-name"] != cluster {
			return nil, fmt.Errorf("database claim ownership is ambiguous")
		}
		names = append(names, name)
	}
	return names, nil
}

func validateRetirement(r SiteRetirement) error {
	if !dnsLabel.MatchString(r.Name) || len(r.Name) > 40 || !dnsLabel.MatchString(r.DatabaseNamespace) {
		return fmt.Errorf("explicit site and database namespaces are required")
	}
	if _, err := uuid.Parse(r.SiteID); err != nil {
		return fmt.Errorf("explicit registered site UUID is required")
	}
	for _, ns := range append([]string{"default", "kube-system", "nico-system", "nico-rest", "rack-manager", "stratumsim", r.DatabaseNamespace}, r.ProtectedNamespaces...) {
		if r.Name == ns || r.Name+"-flow" == ns {
			return fmt.Errorf("refusing to retire protected namespace %s", ns)
		}
	}
	if r.FleetName != "" || r.RMSNamespace != "" || r.SimulatorNamespace != "" || r.SimulatorName != "" {
		for _, name := range []string{r.FleetName, r.RMSNamespace, r.SimulatorNamespace, r.SimulatorName} {
			if !dnsLabel.MatchString(name) {
				return fmt.Errorf("all fleet cleanup identities are required")
			}
		}
		for _, ns := range append([]string{"default", "kube-system", "nico-system", "nico-rest", "rack-manager", "stratumsim", r.DatabaseNamespace, r.Name, r.Name + "-flow"}, r.ProtectedNamespaces...) {
			if r.RMSNamespace == ns || r.SimulatorNamespace == ns {
				return fmt.Errorf("fleet cleanup targets a protected namespace")
			}
		}
		if r.RMSNamespace == r.SimulatorNamespace {
			return fmt.Errorf("fleet cleanup requires separate RMS and simulator namespaces")
		}
	}
	return nil
}

// CheckSiteRetirement verifies every destructive target before API retirement.
func (c Client) CheckSiteRetirement(ctx context.Context, r SiteRetirement) error {
	if err := validateRetirement(r); err != nil {
		return err
	}
	if c.DryRun {
		return nil
	}
	for _, ns := range []string{r.Name, r.Name + "-flow"} {
		o, err := c.Kube.Get(ctx, "", "namespace", ns)
		if err != nil {
			return err
		}
		if err = own(o, Request{Name: r.Name}); err != nil {
			return err
		}
		if o != nil && obj(obj(o["metadata"])["annotations"])["dante.nvidia.com/site-id"] != r.SiteID {
			return fmt.Errorf("namespace %s belongs to another site", ns)
		}
	}
	db, err := c.Kube.Get(ctx, r.DatabaseNamespace, "postgresql", r.Name+"-pg")
	if err != nil {
		return err
	}
	if err := own(db, Request{Name: r.Name}); err != nil {
		return err
	}
	return c.retirementAttachments(ctx, r, false)
}

// RetireSiteInfrastructure removes the owned Core/Flow namespaces and database.
// Call only after NICo has accepted site retirement. Shared platform services,
// RMS and the hardware simulator are separate workflow-owned lifecycle steps.
func (c Client) RetireSiteInfrastructure(ctx context.Context, r SiteRetirement) error {
	if err := c.CheckSiteRetirement(ctx, r); err != nil {
		return err
	}
	if c.DryRun {
		return nil
	}
	cluster := r.Name + "-pg"
	// Capture exact PVC names while the owned database still exists. Never
	// delete arbitrary claims by namespace or by a broad owner selector.
	raw, err := c.Kube.Kubectl(ctx, nil, "-n", r.DatabaseNamespace, "get", "pvc", "-l", "cluster-name="+cluster, "-o", "json")
	if err != nil {
		return err
	}
	claims, err := retirementClaims(raw, cluster)
	if err != nil {
		return err
	}
	for _, ns := range []string{r.Name + "-flow", r.Name} {
		if _, err = c.Kube.Kubectl(ctx, nil, "delete", "namespace", ns, "--ignore-not-found", "--wait=true", "--timeout=600s"); err != nil {
			return err
		}
	}
	if _, err = c.Kube.Kubectl(ctx, nil, "-n", r.DatabaseNamespace, "delete", "postgresql", cluster, "--ignore-not-found", "--wait=true", "--timeout=600s"); err != nil {
		return err
	}
	if _, err = c.Kube.Kubectl(ctx, nil, "-n", r.DatabaseNamespace, "wait", "--for=delete", "pod", "-l", "cluster-name="+cluster, "--timeout=600s"); err != nil {
		return err
	}
	for _, name := range claims {
		if _, err = c.Kube.Kubectl(ctx, nil, "-n", r.DatabaseNamespace, "delete", "pvc", name, "--ignore-not-found", "--wait=true", "--timeout=120s"); err != nil {
			return err
		}
	}
	return c.retirementAttachments(ctx, r, true)
}

// retirementAttachments checks every exact object before deleting any. Core's
// own namespace deletion removes the Scout volume and other fleet resources.
func (c Client) retirementAttachments(ctx context.Context, r SiteRetirement, remove bool) error {
	if r.FleetName == "" || c.DryRun {
		return nil
	}
	targets := []struct{ namespace, kind, name string }{
		{r.RMSNamespace, "configmap", r.FleetName},
		{r.SimulatorNamespace, "service", r.SimulatorName + "-fleet-runtime"},
	}
	for _, target := range targets {
		o, err := c.Kube.Get(ctx, target.namespace, target.kind, target.name)
		if err != nil {
			return err
		}
		if o == nil {
			continue
		}
		if err = own(o, Request{Name: r.FleetName}); err != nil {
			return err
		}
		if obj(obj(o["metadata"])["annotations"])["dante.nvidia.com/site-id"] != r.SiteID {
			return fmt.Errorf("fleet attachment belongs to another site")
		}
	}
	if !remove {
		return nil
	}
	for _, target := range targets {
		if _, err := c.Kube.Kubectl(ctx, nil, "-n", target.namespace, "delete", target.kind, target.name, "--ignore-not-found", "--wait=true", "--timeout=120s"); err != nil {
			return err
		}
	}
	return nil
}
