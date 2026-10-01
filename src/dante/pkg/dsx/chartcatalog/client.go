// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package chartcatalog identifies and publishes pristine charts used by DSX tasks.
package chartcatalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcatalog/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

var groups = []string{"launch-layer", "exchange", "vmaas", "nico", "nico-dpf", "rms"}

func DefaultSources() map[string]types.Source {
	images := imagecatalog.DefaultSources()
	return map[string]types.Source{
		"nico":    images["nico"],
		"nico-ci": {Repository: "https://github.com/ahunnargikar-nvidia/infra-controller.git", Revision: "956544eb66ab86b60df9452d9ec649a711f82304"},
		"rms":     images["rms"], "rms-release": images["rms-tests"],
		"doca-platform": {Repository: "https://github.com/NVIDIA/doca-platform.git", Revision: "v26.4.0"},
		"exchange":      {Repository: "https://github.com/dsx-ai-factory/dsx-exchange.git", Revision: "e0ce1b38c831fc107700caef948c35c1debaa262"},
	}
}

func normalize(c types.Config) (types.Config, error) {
	credentials := map[string]string{}
	for repository, key := range c.ChartRegistry.SourceCredentials {
		credentials[repository] = key
	}
	if c.NGCLaunchlayerAPIKey != "" {
		credentials["https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev"] = c.NGCLaunchlayerAPIKey
	}
	if c.NGCExchangeAPIKey != "" {
		credentials["https://helm.ngc.nvidia.com/0837451325059433/components-dev"] = c.NGCExchangeAPIKey
	}
	c.ChartRegistry.SourceCredentials = credentials
	if !c.ChartRegistry.IsEnabled() {
		return c, fmt.Errorf("chart_registry.repository is required and must be enabled")
	}
	if err := c.ChartRegistry.Validate(); err != nil {
		return c, err
	}
	if c.WorkDir == "" {
		c.WorkDir = "/var/tmp/dante-dsx-charts"
	}
	if !filepath.IsAbs(c.WorkDir) || filepath.Clean(c.WorkDir) == "/" {
		return c, fmt.Errorf("work_dir must be a dedicated absolute directory")
	}
	if len(c.Groups) == 0 {
		c.Groups = append([]string(nil), groups...)
	}
	seen := map[string]bool{}
	for _, group := range c.Groups {
		valid := false
		for _, known := range groups {
			valid = valid || group == known
		}
		if !valid || seen[group] {
			return c, fmt.Errorf("unknown or duplicate chart group %q", group)
		}
		seen[group] = true
	}
	sources := DefaultSources()
	for key, source := range c.Sources {
		original, ok := sources[key]
		if !ok {
			return c, fmt.Errorf("unknown chart source %q", key)
		}
		if source.Repository == "" {
			source.Repository = original.Repository
		}
		if source.Revision == "" {
			source.Revision = original.Revision
		}
		sources[key] = source
	}
	c.Sources = sources
	for key, source := range sources {
		if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`).MatchString(source.Revision) || strings.Contains(source.Revision, "..") {
			return c, fmt.Errorf("source %s requires a pinned Git revision without option prefixes", key)
		}
		parsed, err := url.Parse(source.Repository)
		if err != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Hostname() == "" || parsed.Path == "" || (parsed.Scheme != "https" && parsed.Scheme != "ssh") || (parsed.User != nil && (parsed.Scheme != "ssh" || parsed.User.String() != "git")) {
			return c, fmt.Errorf("source %s requires an HTTPS or Git SSH repository without embedded credentials", key)
		}
	}
	for _, chart := range c.ExtraCharts {
		if chart.Name == "" || chart.Version == "" || chart.Repository == "" {
			return c, fmt.Errorf("extra_charts requires name, version and repository")
		}
		parsed, err := url.Parse(chart.Repository)
		if err != nil || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "oci") {
			return c, fmt.Errorf("extra chart repository must be HTTPS or OCI without embedded credentials")
		}
	}
	return c, nil
}

type operations struct {
	checkout       func(types.Source, string) error
	fetch          func(context.Context, cachetypes.Config, types.RemoteChart, string) (string, error)
	packageSource  func(context.Context, cachetypes.Config, string, string) (string, chartcache.Chart, error)
	packageRelease func(context.Context, cachetypes.Config, string, string, string, string, string) (string, chartcache.Chart, error)
	snapshot       func(context.Context, string, string, []string) (string, error)
	metadata       func(context.Context, string) (chartcache.Chart, error)
	publish        func(context.Context, cachetypes.Config, string) (string, error)
}

func defaults() operations {
	return operations{
		checkout: func(source types.Source, path string) error {
			_, err := nico_lab.NewLocalClient().CheckoutSource(nico_lab.SourceCheckoutRequest{Repository: source.Repository, Revision: source.Revision, SourcePath: path, Update: true})
			return err
		},
		fetch:          fetchOriginal,
		packageSource:  packageSource,
		packageRelease: chartcache.PackageRelease,
		snapshot:       pristineSource,
		metadata:       chartcache.Metadata,
		publish:        chartcache.Publish,
	}
}

// Publish acquires pristine source and upstream packages, discovers the complete
// packaged dependency closure, and then publishes immutable chart versions.
// InventoryOnly performs the same discovery without registry mutations.
func Publish(ctx context.Context, config types.Config) (types.Result, error) {
	return publish(ctx, config, defaults())
}

func publish(ctx context.Context, config types.Config, ops operations) (types.Result, error) {
	c, err := normalize(config)
	if err != nil {
		return types.Result{}, err
	}
	result := types.Result{Planned: c.InventoryOnly != nil && *c.InventoryOnly, Failures: map[string]string{}}
	if danteexec.DefaultExecMode == "dry-run" {
		result.Planned = true
		var declared []types.RemoteChart
		for _, entry := range upstreamCharts {
			for _, group := range c.Groups {
				if entry.group == group {
					declared = append(declared, entry.chart)
					break
				}
			}
		}
		return result, danteexec.RecordActionEvent("DSX chart publication plan", map[string]any{"groups": c.Groups, "sources": c.Sources, "upstream_charts": declared, "extra_charts": c.ExtraCharts})
	}
	if err := os.MkdirAll(c.WorkDir, 0700); err != nil {
		return result, err
	}
	// Clear a stale successful report before source acquisition can block.
	if err := writeReport(c.WorkDir, result); err != nil {
		return result, err
	}
	var failures []error
	fail := func(origin string, err error) {
		message := err.Error()
		secrets := []string{c.ChartRegistry.NGCAPIKey, c.NGCLaunchlayerAPIKey, c.NGCExchangeAPIKey}
		for _, key := range c.ChartRegistry.SourceCredentials {
			secrets = append(secrets, key)
		}
		for _, key := range secrets {
			if key != "" {
				message = strings.ReplaceAll(message, key, "[REDACTED]")
			}
		}
		result.Failures[origin] = message
		failures = append(failures, fmt.Errorf("%s: %s", origin, message))
	}
	selected := map[string]bool{}
	for _, group := range c.Groups {
		selected[group] = true
	}
	collisions := map[string]bool{}
	add := func(group, origin, archive string, meta chartcache.Chart, dependency bool) error {
		ref, version, err := c.ChartRegistry.Resolve(meta.Name, meta.Version)
		if err != nil {
			return err
		}
		if ref == "" {
			result.Excluded = appendUnique(result.Excluded, meta.Name+":"+meta.Version)
			return nil
		}
		candidate := types.Chart{Dependency: dependency, Name: meta.Name, Version: version, SourceVersion: meta.SourceVersion, SourceDigest: meta.SourceDigest, Reference: ref + ":" + strings.ReplaceAll(version, "+", "_"), Groups: []string{group}, Origins: []string{origin}, Archive: archive, Status: "planned"}
		if collisions[candidate.Reference] && candidate.Dependency {
			if err := variantChart(ctx, c, ops, &candidate); err != nil {
				return err
			}
		}
		for i := range result.Charts {
			existing := &result.Charts[i]
			if existing.Reference != candidate.Reference {
				continue
			}
			equal, err := sameArchive(existing.Archive, archive)
			if err != nil {
				return err
			}
			if !equal && existing.Dependency && candidate.Dependency {
				collisions[candidate.Reference] = true
				if err := variantChart(ctx, c, ops, existing); err != nil {
					return err
				}
				if err := variantChart(ctx, c, ops, &candidate); err != nil {
					return err
				}
				continue
			}
			if !equal {
				return fmt.Errorf("chart version collision for %s between %s and %s", candidate.Reference, strings.Join(existing.Origins, ", "), origin)
			}
			existing.Groups = appendUnique(existing.Groups, group)
			existing.Origins = appendUnique(existing.Origins, origin)
			return nil
		}
		result.Charts = append(result.Charts, candidate)
		return nil
	}
	remote := func(group string, chart types.RemoteChart) error {
		ref, _, err := c.ChartRegistry.Resolve(chart.Name, chart.Version)
		if err != nil {
			return err
		}
		if ref == "" {
			result.Excluded = appendUnique(result.Excluded, chart.Name+":"+chart.Version)
			return nil
		}
		origin := strings.TrimSuffix(chart.Repository, "/") + "/" + chart.Name + ":" + chart.Version
		if err := ctx.Err(); err != nil {
			return err
		}
		destination := filepath.Join(c.WorkDir, "upstream", safeName(group+"-"+chart.Name+"-"+chart.Version)+"-"+fmt.Sprintf("%x", sha256.Sum256([]byte(origin)))[:16])
		archive, err := ops.fetch(ctx, c.ChartRegistry, chart, destination)
		var release chartcache.Chart
		if allowsSourceRelease(chart, err) {
			archive, release, err = packageExchangeRelease(ctx, c, ops, chart.Version)
			if err == nil {
				source := c.Sources["exchange"]
				origin = "source-release:" + source.Repository + "@" + source.Revision + "#deploy/nats-event-bus"
			}
		}
		if err != nil {
			return err
		}
		return visitPackagedCharts(ctx, archive, filepath.Join(destination, "dependencies"), ops.metadata, func(path string, meta chartcache.Chart, directory bool) error {
			if path == archive && release.Name != "" {
				meta = release
			}
			if directory {
				var err error
				path, meta, err = variantArchive(ctx, c, ops, path)
				if err != nil {
					return err
				}
			}
			return add(group, origin, path, meta, path != archive)
		})
	}
	for _, entry := range upstreamCharts {
		if !selected[entry.group] {
			continue
		}
		if err := remote(entry.group, entry.chart); err != nil {
			fail(entry.group+"/"+entry.chart.Name+":"+entry.chart.Version, err)
		}
		if err := writeReport(c.WorkDir, result); err != nil {
			return result, errors.Join(append(failures, err)...)
		}
	}
	for _, chart := range c.ExtraCharts {
		if err := remote("extra", chart); err != nil {
			fail("extra/"+chart.Name+":"+chart.Version, err)
		}
	}
	sourceTree := func(group, key, path string) error {
		owned := map[string]bool{}
		if err := visitSourceCharts(path, func(sourcePath string) error {
			data, err := os.ReadFile(filepath.Join(sourcePath, "Chart.yaml"))
			if err != nil {
				return err
			}
			var meta chartMetadata
			if err = yaml.Unmarshal(data, &meta); err != nil {
				return err
			}
			owned[meta.Name+":"+meta.Version] = true
			return nil
		}); err != nil {
			return err
		}
		return visitSourceCharts(path, func(sourcePath string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			archive, meta, err := ops.packageSource(ctx, c.ChartRegistry, sourcePath, filepath.Join(c.WorkDir, "packages", safeName(key)))
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(path, sourcePath)
			if err != nil {
				return err
			}
			origin := key + "/" + filepath.ToSlash(relative)
			if source, ok := c.Sources[strings.SplitN(key, "/", 2)[0]]; ok {
				origin = source.Repository + "@" + source.Revision + "/" + origin
			}
			dependencyDir := safeName(key) + "-" + fmt.Sprintf("%x", sha256.Sum256([]byte(origin)))[:16]
			if err := visitPackagedCharts(ctx, archive, filepath.Join(c.WorkDir, "dependencies", dependencyDir), ops.metadata, func(dependency string, child chartcache.Chart, directory bool) error {
				if dependency == archive || owned[child.Name+":"+child.Version] {
					return nil
				}
				if directory {
					var err error
					dependency, child, err = variantArchive(ctx, c, ops, dependency)
					if err != nil {
						return err
					}
				}
				return add(group, origin+"/dependency", dependency, child, true)
			}); err != nil {
				return err
			}
			return add(group, origin, archive, meta, false)
		})
	}
	for _, source := range []struct {
		group, key string
		roots      []string
	}{
		{"nico", "nico", []string{"helm", "helm-prereqs", "bluefield/charts", "rest-api/temporal-helm/temporal"}},
		{"nico", "nico-ci", []string{"helm", "helm-prereqs", "bluefield/charts", "rest-api/temporal-helm/temporal"}},
		{"rms", "rms", []string{"helm"}}, {"rms", "rms-release", []string{"helm"}},
		{"nico-dpf", "doca-platform", []string{"deploy/charts/dpf-operator"}},
	} {
		if !selected[source.group] {
			continue
		}
		path := filepath.Join(c.WorkDir, "sources", source.key)
		if err := ctx.Err(); err != nil {
			fail(source.key, err)
			break
		}
		if err := ops.checkout(c.Sources[source.key], path); err != nil {
			fail(source.key, err)
			continue
		}
		pristine, err := pristineSource(ctx, c.WorkDir, path, source.roots)
		if err != nil {
			fail(source.key, err)
			continue
		}
		for _, root := range source.roots {
			if err := sourceTree(source.group, source.key+"/"+root, filepath.Join(pristine, root)); err != nil {
				fail(source.key+"/"+root, err)
			}
		}
		_ = os.RemoveAll(pristine)
		if err := writeReport(c.WorkDir, result); err != nil {
			return result, errors.Join(append(failures, err)...)
		}
	}
	if selected["exchange"] {
		path, stageErr := os.MkdirTemp(c.WorkDir, ".embedded-eventbus-")
		if stageErr != nil {
			fail("event-bus-resources", stageErr)
		} else if err := writeFiles(path, eventbus.PristineChartFiles()); err != nil {
			fail("event-bus-resources", err)
		} else if err := sourceTree("exchange", "embedded/event-bus-resources", path); err != nil {
			fail("event-bus-resources", err)
		}
		if stageErr == nil {
			_ = os.RemoveAll(path)
		}
	}
	if selected["nico-dpf"] {
		path, err := os.MkdirTemp(c.WorkDir, ".embedded-dpf-")
		if err != nil {
			fail("embedded/nico-dpf", err)
		} else {
			archive, err := nico_vm.DPFPristineChartArchive()
			if err == nil {
				err = extractArchive(archive, path)
			}
			if err == nil {
				err = sourceTree("nico-dpf", "embedded/nico-dpf", path)
			}
			if err != nil {
				fail("embedded/nico-dpf", err)
			}
			_ = os.RemoveAll(path)
		}
	}
	sort.Slice(result.Charts, func(i, j int) bool { return result.Charts[i].Reference < result.Charts[j].Reference })
	if err := writeReport(c.WorkDir, result); err != nil {
		return result, errors.Join(append(failures, err)...)
	}
	// Detect source/package collisions before the first registry mutation.
	if len(failures) == 0 && !result.Planned {
		for index := range result.Charts {
			chart := &result.Charts[index]
			if err := ctx.Err(); err != nil {
				fail("context", err)
				break
			}
			chart.Status = "publishing"
			if err := writeReport(c.WorkDir, result); err != nil {
				return result, err
			}
			_, err := ops.publish(ctx, c.ChartRegistry, chart.Archive)
			if err != nil {
				chart.Status = "failed"
				fail(chart.Reference, err)
			} else {
				chart.Status = "available"
			}
			if err := writeReport(c.WorkDir, result); err != nil {
				return result, errors.Join(append(failures, err)...)
			}
		}
	}
	result.Complete = len(failures) == 0 && !result.Planned
	if err := writeReport(c.WorkDir, result); err != nil {
		failures = append(failures, err)
		result.Complete = false
	}
	return result, errors.Join(failures...)
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func pristineSource(ctx context.Context, workDir, checkout string, roots []string) (string, error) {
	args := []string{"-C", checkout, "archive", "--format=tar.gz", "HEAD", "--"}
	args = append(args, roots...)
	cmd := danteexec.CommandContext(ctx, "git", args...)
	var output, stderr bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("export pristine tracked chart sources: %w", err)
	}
	path, err := os.MkdirTemp(workDir, ".pristine-source-")
	if err != nil {
		return "", err
	}
	if err = extractArchive(output.Bytes(), path); err != nil {
		_ = os.RemoveAll(path)
		return "", err
	}
	return path, nil
}
func safeName(value string) string {
	return strings.NewReplacer("/", "-", ":", "-", "+", "_").Replace(value)
}

func visitSourceCharts(root string, visit func(string) error) error {
	count := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("pristine source contains a symbolic link: %s", path)
		}
		if entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "tests" || entry.Name() == "testdata") {
			return filepath.SkipDir
		}
		if !entry.IsDir() && entry.Name() == "Chart.yaml" {
			count++
			return visit(filepath.Dir(path))
		}
		return nil
	})
	if err == nil && count == 0 {
		return fmt.Errorf("no Chart.yaml found under %s", root)
	}
	return err
}

func writeFiles(root string, files map[string][]byte) error {
	for path, data := range files {
		if !fs.ValidPath(path) {
			return fmt.Errorf("invalid embedded chart path %q", path)
		}
		path = filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func writeReport(workDir string, result types.Result) error {
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(workDir, ".publication-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(workDir, "publication.json"))
}
