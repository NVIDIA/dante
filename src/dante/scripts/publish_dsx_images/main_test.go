// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog"
	catalogtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"gopkg.in/yaml.v3"
)

const testWorkspace = `global:
  exec_mode: standard
  block_on_exit: always
  visualizer:
    enabled: true
  image_registry:
    repository: registry.example.com/dsx
  chart_registry:
    repository: oci://registry.example.com/charts
tasks:
  publish-dsx-images:
    work_dir: build
    dante_source_path: source
workflows:
  images-inventory-all:
    - name: publish-dsx-images
      config:
        inventory_only: true
  images-inventory:
    - name: publish-dsx-images
      config:
        inventory_only: true
  images-publish:
    - publish-dsx-images
  other:
    - publish-dsx-images
    - deploy-nico
`

func workspace(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "dante.yaml"), []byte(testWorkspace), 0600); err != nil {
		t.Fatal(err)
	}
	return directory
}

func TestPublicationPassesYAMLNGCKeyOnlyInRuntimeConfiguration(t *testing.T) {
	directory := workspace(t)
	const key = "publication-yaml-test-key"
	if err := os.WriteFile(filepath.Join(directory, "dante.yaml"), []byte(testWorkspace+"\nngc:\n  api_key: "+key+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	err := run(context.Background(), []string{"--workspace", directory, "--workflow", "images-publish"}, &output, &output,
		func(_ context.Context, selection catalogtypes.Config) (catalogtypes.Result, error) {
			if selection.ImageRegistry.NGCAPIKey != key {
				t.Fatal("publication did not receive the YAML NGC credential")
			}
			if selection.ChartRegistry.NGCAPIKey != key || selection.ChartRegistry.Repository != "oci://registry.example.com/charts" {
				t.Fatal("image publication did not inherit the chart registry and runtime credential")
			}
			encoded, err := json.Marshal(selection)
			if err != nil || bytes.Contains(encoded, []byte(key)) {
				t.Fatal("runtime key must be excluded from serialized publication configuration")
			}
			return catalogtypes.Result{Complete: true}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	report, err := os.ReadFile(filepath.Join(directory, "reports", "image-publication.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(report, []byte(key)) || strings.Contains(output.String(), key) {
		t.Fatal("publication output exposed the configured credential")
	}
}

func resultFile(t *testing.T, directory string) catalogtypes.Result {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, "reports", "image-publication.json"))
	if err != nil {
		t.Fatal(err)
	}
	var result catalogtypes.Result
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestInventoryHonorsYAMLAndReturnsWithVisualizerEnabled(t *testing.T) {
	directory := workspace(t)
	err := run(context.Background(), []string{"--workspace", directory}, io.Discard, io.Discard,
		func(_ context.Context, config catalogtypes.Config) (catalogtypes.Result, error) {
			if config.InventoryOnly == nil || !*config.InventoryOnly || config.ImageRegistry.Repository != "registry.example.com/dsx" {
				t.Fatalf("workflow/global configuration not inherited: %+v", config)
			}
			if config.WorkDir != filepath.Join(directory, "build") || config.DanteSourcePath != filepath.Join(directory, "source") {
				t.Fatalf("workspace paths were not resolved: %+v", config)
			}
			return catalogtypes.Result{Planned: true}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if result := resultFile(t, directory); !result.Planned || result.Complete {
		t.Fatalf("inventory claimed completed publication: %+v", result)
	}
}

func TestPublicationFailureRetainsReportAndReturnsFailure(t *testing.T) {
	directory := workspace(t)
	failure := errors.New("image build failed")
	err := run(context.Background(), []string{"--workspace", directory, "--workflow", "images-publish"}, io.Discard, io.Discard,
		func(context.Context, catalogtypes.Config) (catalogtypes.Result, error) {
			return catalogtypes.Result{Images: []catalogtypes.Image{{Key: "nico", Status: "unverified"}}}, failure
		})
	if !errors.Is(err, failure) {
		t.Fatalf("publication error was hidden: %v", err)
	}
	result := resultFile(t, directory)
	if result.Complete || result.Failures["publication"] != failure.Error() || len(result.Images) != 1 {
		t.Fatalf("failure report lost publication state: %+v", result)
	}
}

func TestRerunReplacesStaleSuccessBeforeFirstProfile(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		name := "early-failure"
		if interrupted {
			name = "interruption"
		}
		t.Run(name, func(t *testing.T) {
			directory := workspace(t)
			text := strings.Replace(testWorkspace, "  other:\n", `  images-publish-all:
    - name: publish-dsx-images
      config:
        work_dir: /tmp/dsx-first
        groups: [nico]
        sources:
          nico:
            repository: https://example.com/first.git
            revision: first-source
    - name: publish-dsx-images
      config:
        work_dir: /tmp/dsx-second
        groups: [simulators]
        sources:
          rms:
            repository: https://example.com/second.git
            revision: second-source
  other:
`, 1)
			if err := os.WriteFile(filepath.Join(directory, "dante.yaml"), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			reportPath := filepath.Join(directory, "reports", "image-publication.json")
			if err := writeReport(reportPath, catalogtypes.Result{Complete: true, Images: []catalogtypes.Image{{Reference: "registry.example.com/old:success", Status: "available"}}}); err != nil {
				t.Fatal(err)
			}
			readBatch := func() batchReport {
				t.Helper()
				data, err := os.ReadFile(reportPath)
				if err != nil {
					t.Fatal(err)
				}
				var report batchReport
				if err := json.Unmarshal(data, &report); err != nil {
					t.Fatal(err)
				}
				return report
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			failure := errors.New("first profile failed before publishing")
			calls := 0
			err := run(ctx, []string{"--workspace", directory, "--workflow", "images-publish-all"}, io.Discard, io.Discard,
				func(context.Context, catalogtypes.Config) (catalogtypes.Result, error) {
					calls++
					if calls != 1 {
						return catalogtypes.Result{Complete: true}, nil
					}
					initial := readBatch()
					if initial.Complete || initial.Planned || len(initial.Images) != 0 || len(initial.Failures) != 0 {
						t.Fatalf("previous success still visible during first profile: %+v", initial)
					}
					if initial.Workflow != "images-publish-all" || len(initial.Profiles) != 2 {
						t.Fatalf("selected profile identities missing before publication: %+v", initial)
					}
					first, second := initial.Profiles[0], initial.Profiles[1]
					if first.ID != "publication-01" || first.WorkDir != "/tmp/dsx-first" || len(first.Groups) != 1 || first.Groups[0] != "nico" || first.SourceRevisions["nico"] != "first-source" || second.ID != "publication-02" || second.WorkDir != "/tmp/dsx-second" || second.SourceRevisions["rms"] != "second-source" {
						t.Fatalf("profile identity/source selections changed: %+v", initial.Profiles)
					}
					if interrupted {
						cancel()
						return catalogtypes.Result{}, ctx.Err()
					}
					return catalogtypes.Result{}, failure
				})
			if interrupted {
				if !errors.Is(err, context.Canceled) || calls != 1 {
					t.Fatalf("interruption did not stop subsequent profiles: calls=%d err=%v", calls, err)
				}
			} else if !errors.Is(err, failure) || calls != 2 {
				t.Fatalf("early failure did not preserve independent profile execution: calls=%d err=%v", calls, err)
			}
			final := readBatch()
			if final.Complete || len(final.Images) != 0 || len(final.Failures) == 0 || len(final.Profiles) != 2 {
				t.Fatalf("failed rerun restored stale success or lost profile identities: %+v", final)
			}
		})
	}
}

func TestIncompletePublicationIsAnError(t *testing.T) {
	err := run(context.Background(), []string{"--workspace", workspace(t), "--workflow", "images-publish"}, io.Discard, io.Discard,
		func(context.Context, catalogtypes.Config) (catalogtypes.Result, error) {
			return catalogtypes.Result{}, nil
		})
	if err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("incomplete publication reported success: %v", err)
	}
}

func TestBatchCommandRejectsMultiTaskWorkflow(t *testing.T) {
	err := run(context.Background(), []string{"--workspace", workspace(t), "--workflow", "other"}, io.Discard, io.Discard,
		func(context.Context, catalogtypes.Config) (catalogtypes.Result, error) {
			t.Fatal("unsupported workflow reached publication")
			return catalogtypes.Result{}, nil
		})
	if err == nil || !strings.Contains(err.Error(), "only publish-dsx-images") {
		t.Fatalf("multi-task workflow was accepted: %v", err)
	}
}

func TestPublicationExamplePinsMatchCatalogAndInventoryRunsOffline(t *testing.T) {
	repository, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	reportDirectory := t.TempDir()
	err = run(context.Background(), []string{
		"--workspace", filepath.Join(repository, "docs", "examples", "dsx", "images"),
		"--workflow", "images-inventory",
		"--report", filepath.Join(reportDirectory, "reports", "image-publication.json"),
	}, io.Discard, io.Discard, func(ctx context.Context, settings catalogtypes.Config) (catalogtypes.Result, error) {
		defaults := imagecatalog.DefaultSources()
		if len(settings.Sources) != len(defaults) {
			t.Fatalf("publication example must explicitly pin all %d sources, found %d", len(defaults), len(settings.Sources))
		}
		for name, source := range defaults {
			if settings.Sources[name] != source {
				t.Fatalf("publication example source %s diverged from catalog: got %+v, want %+v", name, settings.Sources[name], source)
			}
		}
		if settings.DanteSourcePath != repository {
			t.Fatalf("example's relative dante_source_path resolved to %s, want %s", settings.DanteSourcePath, repository)
		}
		return imagecatalog.Publish(ctx, settings)
	})
	if err != nil {
		t.Fatal(err)
	}
	result := resultFile(t, reportDirectory)
	if !result.Planned || result.Complete || len(result.Images) == 0 {
		t.Fatalf("offline inventory did not produce a planned catalog: %+v", result)
	}
	for _, image := range result.Images {
		if image.Key == "nico-dpf-bmc-mock" {
			source := catalogtypes.Source{Repository: nico_vm.DefaultBMCSourceRepository, Revision: nico_vm.DefaultBMCSourceRevision}
			inputs, err := nico_vm.BMCBuildInputDigest(source.Repository, source.Revision)
			if err != nil {
				t.Fatal(err)
			}
			if image.Source != source || !strings.HasSuffix(image.Reference, ":nico-local-"+source.Revision[:12]+"-vm-inputs"+inputs) {
				t.Fatalf("BMC cache tag and independent source are inconsistent: %+v", image)
			}
			return
		}
	}
	t.Fatal("VM BMC image missing from default inventory")
}

func TestMultiplePublicationsContinueAndRetainProfileReports(t *testing.T) {
	directory := workspace(t)
	text := strings.Replace(testWorkspace, "  other:\n", `  images-publish-all:
    - name: publish-dsx-images
      config:
        work_dir: /tmp/dsx-base
        sources:
          nico:
            revision: first
    - name: publish-dsx-images
      config:
        work_dir: /tmp/dsx-other
  other:
`, 1)
	if err := os.WriteFile(filepath.Join(directory, "dante.yaml"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("first profile failed after one publication")
	calls := 0
	image := catalogtypes.Image{Key: "rms", Reference: "registry.example.com/dsx/rms:0.0.1", Platform: "linux/arm64", Status: "available"}
	err := run(context.Background(), []string{"--workspace", directory, "--workflow", "images-publish-all"}, io.Discard, io.Discard,
		func(_ context.Context, settings catalogtypes.Config) (catalogtypes.Result, error) {
			calls++
			if calls == 1 {
				if settings.WorkDir != "/tmp/dsx-base" || settings.Sources["nico"].Revision != "first" {
					t.Fatalf("first profile overrides lost: %+v", settings)
				}
				return catalogtypes.Result{Images: []catalogtypes.Image{image}, Failures: map[string]string{"nico": failure.Error()}}, failure
			}
			if settings.WorkDir != "/tmp/dsx-other" || settings.Sources["nico"].Revision != "" {
				t.Fatalf("profile overrides leaked into the next invocation: %+v", settings)
			}
			if progress := resultFile(t, directory); progress.Complete {
				t.Fatal("aggregate claimed completion before all profiles ran")
			}
			return catalogtypes.Result{Complete: true, Images: []catalogtypes.Image{image, {Key: "rms", Reference: "registry.example.com/dsx/rms:second", Status: "available"}}}, nil
		})
	if !errors.Is(err, failure) || calls != 2 {
		t.Fatalf("independent profile did not run after failure: calls=%d, err=%v", calls, err)
	}
	result := resultFile(t, directory)
	if result.Complete || len(result.Images) != 2 || result.Failures["publication-01/nico"] != failure.Error() {
		t.Fatalf("aggregate lost failure or failed to deduplicate references: %+v", result)
	}
	for ordinal := 1; ordinal <= 2; ordinal++ {
		path := profileReportPath(filepath.Join(directory, "reports", "image-publication.json"), ordinal)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("profile %d report missing: %v", ordinal, err)
		}
	}
}

func TestMultiplePublicationsRequireSeparateBuildDirectories(t *testing.T) {
	directory := workspace(t)
	text := strings.Replace(testWorkspace, "  other:\n", "  images-publish-all:\n    - publish-dsx-images\n    - publish-dsx-images\n  other:\n", 1)
	if err := os.WriteFile(filepath.Join(directory, "dante.yaml"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), []string{"--workspace", directory, "--workflow", "images-publish-all"}, io.Discard, io.Discard,
		func(context.Context, catalogtypes.Config) (catalogtypes.Result, error) {
			t.Fatal("ambiguous build directories reached publication")
			return catalogtypes.Result{}, nil
		})
	if err == nil || !strings.Contains(err.Error(), "distinct work_dir") {
		t.Fatalf("reused build directory accepted: %v", err)
	}
}

func TestFailFastStopsProfilesAndRetainsFailureReports(t *testing.T) {
	for _, policy := range []string{"flag", "yaml", "incomplete-result"} {
		t.Run(policy, func(t *testing.T) {
			directory := workspace(t)
			text := strings.Replace(testWorkspace, "  other:\n", `  images-publish-all:
    - name: publish-dsx-images
      config:
        work_dir: /tmp/dsx-first
        fail_fast: false
    - name: publish-dsx-images
      config:
        work_dir: /tmp/dsx-second
        fail_fast: false
    - name: publish-dsx-images
      config:
        work_dir: /tmp/dsx-third
  other:
`, 1)
			arguments := []string{"--workspace", directory, "--workflow", "images-publish-all"}
			if policy == "yaml" {
				text = strings.ReplaceAll(text, "fail_fast: false", "fail_fast: true")
			} else {
				arguments = append(arguments, "--fail-fast")
			}
			if err := os.WriteFile(filepath.Join(directory, "dante.yaml"), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("required source is unavailable")
			calls := 0
			err := run(context.Background(), arguments, io.Discard, io.Discard,
				func(_ context.Context, selection catalogtypes.Config) (catalogtypes.Result, error) {
					calls++
					if selection.FailFast == nil || !*selection.FailFast {
						t.Fatal("fail-fast policy did not reach the image group publisher")
					}
					if calls == 1 {
						return catalogtypes.Result{Complete: true, Images: []catalogtypes.Image{{Key: "available", Reference: "registry.example.com/dsx/available:v1", Status: "available"}}}, nil
					}
					if calls != 2 {
						t.Fatal("later profile started after required publication failed")
					}
					if policy == "incomplete-result" {
						return catalogtypes.Result{}, nil
					}
					return catalogtypes.Result{Images: []catalogtypes.Image{{Key: "failed", Status: "unverified"}}, Failures: map[string]string{"nico": failure.Error()}}, failure
				})
			if calls != 2 || err == nil {
				t.Fatalf("calls=%d error=%v", calls, err)
			}
			if policy != "incomplete-result" && !errors.Is(err, failure) {
				t.Fatalf("original publication error was hidden: %v", err)
			}
			result := resultFile(t, directory)
			if result.Complete || result.Planned || len(result.Images) == 0 || result.Images[0].Status != "available" {
				t.Fatalf("aggregate lost verified work or claimed completion: %+v", result)
			}
			failureKey := "publication-02/nico"
			if policy == "incomplete-result" {
				failureKey = "publication-02/publication"
			}
			if len(result.Failures) != 1 || result.Failures[failureKey] == "" {
				t.Fatalf("aggregate lost failure: %+v", result)
			}
			reportPath := filepath.Join(directory, "reports", "image-publication.json")
			raw, err := os.ReadFile(profileReportPath(reportPath, 2))
			if err != nil {
				t.Fatal(err)
			}
			var failed catalogtypes.Result
			if err := json.Unmarshal(raw, &failed); err != nil || failed.Complete || len(failed.Failures) != 1 {
				t.Fatalf("failed profile report missing failure: %+v error=%v", failed, err)
			}
			if _, err := os.Stat(profileReportPath(reportPath, 3)); !os.IsNotExist(err) {
				t.Fatalf("unstarted profile should not have a publication report: %v", err)
			}
		})
	}
}

func TestAllProfilesCoverPinnedConsumers(t *testing.T) {
	repository, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	readMapping := func(relativePath string) map[string]any {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(repository, relativePath))
		if err != nil {
			t.Fatal(err)
		}
		var parsed map[string]any
		if err := yaml.Unmarshal(data, &parsed); err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	ci := readMapping(".github/workflows/dante-dsx-nico.yml")
	inputs := ci["on"].(map[string]any)["workflow_dispatch"].(map[string]any)["inputs"].(map[string]any)
	ciSource := catalogtypes.Source{
		Repository: inputs["repository"].(map[string]any)["default"].(string),
		Revision:   inputs["revision"].(map[string]any)["default"].(string),
	}
	rms := readMapping("docs/examples/dsx/dante-deploy-rms-microk8s.yaml")["tasks"].(map[string]any)["deploy-rms"].(map[string]any)
	rmsSource := catalogtypes.Source{Repository: rms["repository"].(string), Revision: rms["revision"].(string)}
	for _, workflow := range []string{"images-inventory-all", "images-publish-all"} {
		t.Run(workflow, func(t *testing.T) {
			directory := t.TempDir()
			calls := 0
			workDirectories := map[string]bool{}
			err := run(context.Background(), []string{"--workspace", filepath.Join(repository, "docs/examples/dsx/images"), "--workflow", workflow, "--report", filepath.Join(directory, "reports/image-publication.json")}, io.Discard, io.Discard,
				func(_ context.Context, settings catalogtypes.Config) (catalogtypes.Result, error) {
					calls++
					if settings.PackagingBuilderName != "default" {
						t.Fatalf("profile %d lost its local packaging builder: %q", calls, settings.PackagingBuilderName)
					}
					if workDirectories[settings.WorkDir] {
						t.Fatalf("profiles reuse build directory %s", settings.WorkDir)
					}
					workDirectories[settings.WorkDir] = true
					if settings.InventoryOnly == nil || *settings.InventoryOnly != strings.Contains(workflow, "inventory") {
						t.Fatalf("profile %d has incorrect execution mode: %+v", calls, settings.InventoryOnly)
					}
					if calls == 2 {
						source := settings.Sources["nico"]
						if settings.BFBKernelVersion != "6.8.0-1064-nvidia-64k" {
							t.Fatalf("CI physical BFB kernel selection diverged: %q", settings.BFBKernelVersion)
						}
						if source != ciSource || settings.NicoTarget != "images-all" || *settings.IncludeDPF || *settings.IncludeMachineATron {
							t.Fatalf("CI NICo selection diverged: %+v", settings)
						}
						for _, key := range []string{"nico-vm-arm64-builder", "nico-vm-arm64-binaries", "nico-vm-forge-dpu-agent", "nico-vm-forge-dhcp-server", "nico-vm-otelcol-contrib"} {
							if settings.ImageRegistry.Images[key].Tag != source.Revision[:12] {
								t.Fatalf("CI VM source-specific image %s uses the wrong tag: %+v", key, settings.ImageRegistry.Images[key])
							}
						}
					}
					if calls == 3 && settings.Sources["rms"] != rmsSource {
						t.Fatalf("RMS release profile diverged from its consumer: %+v", settings.Sources["rms"])
					}
					images, err := imagecatalog.Inventory(settings)
					return catalogtypes.Result{Planned: true, Images: images}, err
				})
			if err != nil || calls != 3 {
				t.Fatalf("all-source workflow failed: calls=%d, err=%v", calls, err)
			}
			result := resultFile(t, directory)
			want := map[string]bool{
				"nico:b2a72e643609a8c188d06fb31ee2781c638d6bf8":                                                false,
				"nico:956544eb66ab86b60df9452d9ec649a711f82304":                                                false,
				"boot-artifacts-aarch64:956544eb66ab86b60df9452d9ec649a711f82304-kernel-6.8.0-1064-nvidia-64k": false,
				"rms-api:5db9c6b3c380": false, "rms-api:9a8549cfb322": false,
				"nico-buildcontainer:b2a72e643609a8c188d06fb31ee2781c638d6bf8-arm64": false,
				"nico-buildcontainer:956544eb66ab86b60df9452d9ec649a711f82304-arm64": false,
			}
			seen := map[string]bool{}
			for _, image := range result.Images {
				if seen[image.Reference] {
					t.Fatalf("duplicate image in aggregate: %s", image.Reference)
				}
				seen[image.Reference] = true
				for suffix := range want {
					if strings.HasSuffix(image.Reference, "/"+suffix) {
						want[suffix] = true
					}
				}
			}
			for suffix, found := range want {
				if !found {
					t.Fatalf("pinned consumer image missing: %s", suffix)
				}
			}
		})
	}
}
