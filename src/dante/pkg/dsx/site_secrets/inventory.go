// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package site_secrets

import (
	"context"
	"fmt"
	"sort"
)

// Chart is a Helm chart that an Application fetches at sync time.
type Chart struct {
	Application string `json:"application"`
	RepoURL     string `json:"repo_url"`
	Chart       string `json:"chart"`
	Version     string `json:"version"`
}

// Inventory lists what a rendered cluster pulls: the container images of the
// manifests in the site repository, and the charts that Argo CD fetches from
// Helm repositories or OCI registries. The images of a fetched chart are not
// in the render.
type Inventory struct {
	Applications int
	Images       []string
	Charts       []Chart
}

// Inventory reads the render and lists its images and remote charts. It
// fails on a source in the site repository that it cannot read, whose images
// it would miss. In dry-run it returns an empty inventory.
func (c Client) Inventory(ctx context.Context, r Render) (Inventory, error) {
	var inventory Inventory
	if err := r.Validate(); err != nil || c.DryRun {
		return inventory, err
	}
	if err := c.connected(); err != nil {
		return inventory, err
	}
	images := map[string]bool{}
	p := r.planner(c.host, c.helm)
	p.onChart = func(app application, source appSource) {
		inventory.Charts = append(inventory.Charts, Chart{Application: app.Metadata.Name, RepoURL: source.RepoURL, Chart: source.Chart, Version: source.TargetRevision})
	}
	applications, notInspected, err := p.walk(ctx, func(_ application, document map[string]any) {
		collectImages(document, images)
	})
	inventory.Applications = applications
	if err != nil {
		return inventory, err
	}
	for _, source := range notInspected {
		if source.Reason != reasonRemoteChart {
			return inventory, fmt.Errorf("source %s of Application %s could not be read for its images: %s", source.Source, source.Application, source.Reason)
		}
	}
	inventory.Images = entryKeys(images)
	sort.Slice(inventory.Charts, func(i, j int) bool {
		a, b := inventory.Charts[i], inventory.Charts[j]
		return a.RepoURL+a.Chart+a.Version+a.Application < b.RepoURL+b.Chart+b.Version+b.Application
	})
	return inventory, nil
}

// collectImages adds every string value of an "image" key in a manifest:
// the containers of a workload, at any depth.
func collectImages(node any, images map[string]bool) {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			if image, ok := child.(string); ok && key == "image" && image != "" {
				images[image] = true
				continue
			}
			collectImages(child, images)
		}
	case []any:
		for _, child := range value {
			collectImages(child, images)
		}
	}
}
