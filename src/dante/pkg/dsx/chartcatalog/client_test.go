// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcatalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcatalog/types"
	"gopkg.in/yaml.v3"
)

func fixtureMetadata(_ context.Context, filename string) (chartcache.Chart, error) {
	payload, err := os.ReadFile(filename)
	if err != nil {
		return chartcache.Chart{}, err
	}
	files, err := archiveFiles(payload)
	if err != nil {
		return chartcache.Chart{}, err
	}
	for name, content := range files {
		if strings.Count(name, "/") == 1 && strings.HasSuffix(name, "/Chart.yaml") {
			var meta chartMetadata
			err = yaml.Unmarshal(content, &meta)
			return chartcache.Chart{Name: meta.Name, Version: meta.Version}, err
		}
	}
	return chartcache.Chart{}, errors.New("missing metadata")
}

func fixtureArchive(t *testing.T, directory, name, version, values string) string {
	t.Helper()
	filename := filepath.Join(directory, name+"-"+version+".tgz")
	if err := packFiles(map[string][]byte{name + "/Chart.yaml": []byte("apiVersion: v2\nname: " + name + "\nversion: " + version + "\n"), name + "/values.yaml": []byte(values)}, filename); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestCatalogAcquiresAllBeforePublishingAndPreservesVersions(t *testing.T) {
	work := t.TempDir()
	count := 0
	published := 0
	cfg := types.Config{WorkDir: work, Groups: []string{"launch-layer"}, ChartRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
	ops := operations{metadata: fixtureMetadata, fetch: func(_ context.Context, _ cachetypes.Config, c types.RemoteChart, dest string) (string, error) {
		count++
		return fixtureArchive(t, dest, c.Name, c.Version, "enabled: true\n"), nil
	}, publish: func(_ context.Context, _ cachetypes.Config, _ string) (string, error) {
		if count != 3 {
			t.Fatalf("publication began before complete discovery: %d", count)
		}
		published++
		return "verified", nil
	}}
	result, err := publish(context.Background(), cfg, ops)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Complete || result.Planned || published != 3 || len(result.Charts) != 3 {
		t.Fatalf("incorrect result: %+v, published=%d", result, published)
	}
	found := false
	for _, chart := range result.Charts {
		if chart.Name == "mono-launch-layer" {
			found = chart.Version == "v1.1.0-rc.11"
		}
		if chart.Status != "available" {
			t.Fatal(chart)
		}
	}
	if !found {
		t.Fatal("known upstream version lost")
	}
}

func TestDiscoveryFailureResetsStaleSuccessAndNeverPublishes(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "publication.json"), []byte(`{"complete":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	key := "private-test-credential"
	cfg := types.Config{WorkDir: work, Groups: []string{"launch-layer"}, ChartRegistry: cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: key}}
	ops := operations{fetch: func(_ context.Context, _ cachetypes.Config, _ types.RemoteChart, _ string) (string, error) {
		data, err := os.ReadFile(filepath.Join(work, "publication.json"))
		if err != nil {
			t.Fatal(err)
		}
		var prior types.Result
		if err = json.Unmarshal(data, &prior); err != nil {
			t.Fatal(err)
		}
		if prior.Complete {
			t.Fatal("stale successful report visible during acquisition")
		}
		return "", errors.New("denied " + key)
	}, publish: func(context.Context, cachetypes.Config, string) (string, error) {
		t.Fatal("must not publish an incomplete catalog")
		return "", nil
	}}
	result, err := publish(context.Background(), cfg, ops)
	if err == nil || result.Complete {
		t.Fatal("failure not propagated")
	}
	data, readErr := os.ReadFile(filepath.Join(work, "publication.json"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if strings.Contains(string(data), key) || strings.Contains(err.Error(), key) {
		t.Fatal("credential appeared in report/error")
	}
}

func TestDuplicateReferenceCollisionPreventsEveryPublication(t *testing.T) {
	work := t.TempDir()
	cfg := types.Config{WorkDir: work, Groups: []string{"launch-layer"}, ExtraCharts: []types.RemoteChart{{Name: "cluster", Version: "0.8.1", Repository: "https://different.example/charts"}}, ChartRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
	ops := operations{metadata: fixtureMetadata, fetch: func(_ context.Context, _ cachetypes.Config, c types.RemoteChart, dest string) (string, error) {
		return fixtureArchive(t, dest, c.Name, c.Version, c.Repository), nil
	}, publish: func(context.Context, cachetypes.Config, string) (string, error) {
		t.Fatal("collision must stop before writes")
		return "", nil
	}}
	result, err := publish(context.Background(), cfg, ops)
	if err == nil || !strings.Contains(err.Error(), "collision") || result.Complete {
		t.Fatalf("unexpected result: %+v %v", result, err)
	}
}

func TestInventoryIncludesBothPinnedSourceProfiles(t *testing.T) {
	sources := DefaultSources()
	if sources["nico"].Revision == sources["nico-ci"].Revision || sources["rms"].Revision == sources["rms-release"].Revision {
		t.Fatal("active source profiles were collapsed")
	}
	for _, key := range []string{"nico", "nico-ci", "rms", "rms-release", "doca-platform", "exchange"} {
		if sources[key].Repository == "" || sources[key].Revision == "" {
			t.Fatal(key)
		}
	}
}

func TestExchangeSourceRecipeRequiresExactUpstreamDenial(t *testing.T) {
	original := types.RemoteChart{Name: "nats-event-bus", Version: "2.9.0", Repository: "https://helm.ngc.nvidia.com/0837451325059433/components-dev"}
	denied := &chartcache.UpstreamHTTPError{StatusCode: 403, Host: "helm.ngc.nvidia.com"}
	for _, test := range []struct {
		name  string
		chart types.RemoteChart
		err   error
		want  bool
	}{
		{"known-private-source", original, fmt.Errorf("fetch: %w", denied), true},
		{"destination-denied", original, errors.New("destination registry HTTP 403"), false},
		{"cache-hit", original, nil, false},
		{"network-error", original, errors.New("connection reset"), false},
		{"upstream-not-found", original, &chartcache.UpstreamHTTPError{StatusCode: 404, Host: "helm.ngc.nvidia.com"}, false},
		{"other-host", original, &chartcache.UpstreamHTTPError{StatusCode: 403, Host: "other.example"}, false},
		{"other-version", types.RemoteChart{Name: original.Name, Version: "3.0.0", Repository: original.Repository}, denied, false},
		{"other-repository", types.RemoteChart{Name: original.Name, Version: original.Version, Repository: "https://other.example/charts"}, denied, false},
		{"other-chart", types.RemoteChart{Name: "nats", Version: original.Version, Repository: original.Repository}, denied, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := allowsSourceRelease(test.chart, test.err); got != test.want {
				t.Fatalf("source fallback=%t, want %t", got, test.want)
			}
		})
	}
}

func TestExchangeReleaseRetainsProvenanceAndDependencyClosure(t *testing.T) {
	truth := true
	cfg := types.Config{WorkDir: t.TempDir(), Groups: []string{"launch-layer"}, InventoryOnly: &truth, ChartRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}, ExtraCharts: []types.RemoteChart{{Name: "nats-event-bus", Version: "2.9.0", Repository: "https://helm.ngc.nvidia.com/0837451325059433/components-dev"}}}
	checkoutCount, packageCount := 0, 0
	ops := operations{metadata: fixtureMetadata}
	ops.fetch = func(_ context.Context, _ cachetypes.Config, chart types.RemoteChart, dest string) (string, error) {
		if chart.Name == "nats-event-bus" {
			return "", &chartcache.UpstreamHTTPError{StatusCode: 403, Host: "helm.ngc.nvidia.com"}
		}
		return fixtureArchive(t, dest, chart.Name, chart.Version, "{}"), nil
	}
	ops.checkout = func(source types.Source, path string) error {
		checkoutCount++
		if source != DefaultSources()["exchange"] || source.Revision != "e0ce1b38c831fc107700caef948c35c1debaa262" || filepath.Base(path) != "exchange" {
			t.Fatalf("unexpected source release: %+v at %s", source, path)
		}
		return nil
	}
	var pristine string
	ops.snapshot = func(_ context.Context, workDir, checkout string, roots []string) (string, error) {
		if workDir != cfg.WorkDir || filepath.Base(checkout) != "exchange" || strings.Join(roots, ",") != "deploy/nats-event-bus,auth-callout/deploy" {
			t.Fatal("source snapshot lost the sibling file dependency")
		}
		var err error
		pristine, err = os.MkdirTemp(workDir, ".release-test-")
		return pristine, err
	}
	ops.packageRelease = func(_ context.Context, _ cachetypes.Config, source, destination, version, repository, revision string) (string, chartcache.Chart, error) {
		packageCount++
		if source != filepath.Join(pristine, "deploy", "nats-event-bus") || version != "2.9.0" || repository != DefaultSources()["exchange"].Repository || revision != DefaultSources()["exchange"].Revision {
			t.Fatal("release version/provenance changed")
		}
		child := fixtureArchive(t, filepath.Join(destination, "child"), "auth-callout", "0.1.1", "{}")
		childData, err := os.ReadFile(child)
		if err != nil {
			t.Fatal(err)
		}
		archive := filepath.Join(destination, "nats-event-bus-2.9.0.tgz")
		err = packFiles(map[string][]byte{
			"nats-event-bus/Chart.yaml":                    []byte("apiVersion: v2\nname: nats-event-bus\nversion: 2.9.0\nappVersion: 0.2.0\ndependencies:\n- name: auth-callout\n  version: 0.1.1\n"),
			"nats-event-bus/charts/auth-callout-0.1.1.tgz": childData,
		}, archive)
		return archive, chartcache.Chart{Name: "nats-event-bus", Version: version, SourceVersion: "0.2.0", SourceDigest: "pristine-digest"}, err
	}
	result, err := publish(context.Background(), cfg, ops)
	if err != nil || checkoutCount != 1 || packageCount != 1 || len(result.Charts) != 5 {
		t.Fatalf("incomplete source recipe: %+v, checkout=%d package=%d error=%v", result, checkoutCount, packageCount, err)
	}
	for _, chart := range result.Charts {
		if chart.Name == "nats-event-bus" && (chart.Version != "2.9.0" || chart.SourceVersion != "0.2.0" || chart.SourceDigest != "pristine-digest" || !strings.HasPrefix(chart.Origins[0], "source-release:")) {
			t.Fatalf("lost release provenance: %+v", chart)
		}
		if chart.Name == "auth-callout" && !chart.Dependency {
			t.Fatal("release dependency not included")
		}
	}
	if _, err := os.Stat(pristine); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("temporary source snapshot was retained")
	}
}

func TestInventoryAcquiresWithoutPublishing(t *testing.T) {
	truth := true
	count := 0
	cfg := types.Config{WorkDir: t.TempDir(), Groups: []string{"launch-layer"}, InventoryOnly: &truth, ChartRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
	ops := operations{metadata: fixtureMetadata, fetch: func(_ context.Context, _ cachetypes.Config, c types.RemoteChart, dest string) (string, error) {
		count++
		return fixtureArchive(t, dest, c.Name, c.Version, "{}"), nil
	}, publish: func(context.Context, cachetypes.Config, string) (string, error) {
		t.Fatal("inventory mutated registry")
		return "", nil
	}}
	result, err := publish(context.Background(), cfg, ops)
	if err != nil || !result.Planned || result.Complete || count != 3 || len(result.Charts) != 3 {
		t.Fatalf("unexpected inventory: %+v %v", result, err)
	}
}

func TestDisabledUpstreamChartIsRecordedWithoutAccess(t *testing.T) {
	falsity, truth := false, true
	calls := 0
	cfg := types.Config{WorkDir: t.TempDir(), Groups: []string{"launch-layer"}, InventoryOnly: &truth, ChartRegistry: cachetypes.Config{Repository: "nvcr.io/org/team", Charts: map[string]cachetypes.Reference{"mono-launch-layer": {Enabled: &falsity}}}}
	ops := operations{metadata: fixtureMetadata, fetch: func(_ context.Context, _ cachetypes.Config, c types.RemoteChart, dest string) (string, error) {
		calls++
		if c.Name == "mono-launch-layer" {
			t.Fatal("disabled private source contacted")
		}
		return fixtureArchive(t, dest, c.Name, c.Version, "{}"), nil
	}}
	result, err := publish(context.Background(), cfg, ops)
	if err != nil || calls != 2 || len(result.Charts) != 2 || len(result.Excluded) != 1 || result.Excluded[0] != "mono-launch-layer:v1.1.0-rc.11" {
		t.Fatalf("incorrect explicit selection: %+v %v", result, err)
	}
}

func TestOriginalSourceCredentialsAreScopedAndNotSerialized(t *testing.T) {
	cfg, err := normalize(types.Config{ChartRegistry: cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "destination-test-key"}, NGCLaunchlayerAPIKey: "launchlayer-test-key", NGCExchangeAPIKey: "exchange-test-key"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.ChartRegistry.SourceCredentials) != 2 || cfg.ChartRegistry.SourceCredentials["https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev"] != "launchlayer-test-key" || cfg.ChartRegistry.SourceCredentials["https://helm.ngc.nvidia.com/0837451325059433/components-dev"] != "exchange-test-key" {
		t.Fatal("source credential scope changed")
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"destination-test-key", "launchlayer-test-key", "exchange-test-key"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("credential serialized")
		}
	}
}

func TestBundledDependenciesWithSameVersionGetDistinctVariants(t *testing.T) {
	for _, nestedArchive := range []bool{false, true} {
		t.Run(fmt.Sprintf("nested-archive-%t", nestedArchive), func(t *testing.T) {
			truth := true
			cfg := types.Config{WorkDir: t.TempDir(), Groups: []string{"launch-layer"}, InventoryOnly: &truth, ChartRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
			originals := map[string][32]byte{}
			ops := operations{metadata: fixtureMetadata}
			ops.fetch = func(_ context.Context, _ cachetypes.Config, c types.RemoteChart, dest string) (string, error) {
				archive := fixtureArchive(t, dest, c.Name, c.Version, "{}")
				if c.Name != "mono-launch-layer" {
					payload, err := os.ReadFile(archive)
					if err != nil {
						t.Fatal(err)
					}
					files, err := archiveFiles(payload)
					if err != nil {
						t.Fatal(err)
					}
					files[c.Name+"/Chart.yaml"] = append(files[c.Name+"/Chart.yaml"], []byte("dependencies:\n- name: crds\n  version: 0.0.0\n")...)
					if nestedArchive {
						child := fixtureArchive(t, filepath.Join(dest, "child"), "crds", "0.0.0", c.Name)
						files[c.Name+"/charts/crds-0.0.0.tgz"], err = os.ReadFile(child)
						if err != nil {
							t.Fatal(err)
						}
					} else {
						files[c.Name+"/charts/crds/Chart.yaml"] = []byte("apiVersion: v2\nname: crds\nversion: 0.0.0\n")
						files[c.Name+"/charts/crds/values.yaml"] = []byte(c.Name)
					}
					if err = packFiles(files, archive); err != nil {
						t.Fatal(err)
					}
				}
				digest, err := archiveDigest(archive)
				if err != nil {
					t.Fatal(err)
				}
				originals[archive] = digest
				return archive, nil
			}
			ops.packageSource = func(_ context.Context, _ cachetypes.Config, source, dest string) (string, chartcache.Chart, error) {
				value, err := os.ReadFile(filepath.Join(source, "values.yaml"))
				if err != nil {
					return "", chartcache.Chart{}, err
				}
				digest := fmt.Sprintf("%x", sha256.Sum256(value))
				version := "0.0.0+source." + digest[:16]
				archive := fixtureArchive(t, dest, "crds", version, string(value))
				return archive, chartcache.Chart{Name: "crds", Version: version, SourceVersion: "0.0.0", SourceDigest: digest}, nil
			}
			result, err := publish(context.Background(), cfg, ops)
			if err != nil {
				t.Fatal(err)
			}
			variants := map[string]bool{}
			for _, chart := range result.Charts {
				if chart.Name == "crds" {
					if chart.SourceVersion != "0.0.0" || !chart.Dependency || !strings.Contains(chart.Version, "+source.") {
						t.Fatalf("lost dependency provenance: %+v", chart)
					}
					variants[chart.Version] = true
				}
			}
			if len(variants) != 2 || len(result.Charts) != 5 {
				t.Fatalf("did not retain both variants: %+v", result.Charts)
			}
			for path, original := range originals {
				digest, err := archiveDigest(path)
				if err != nil || digest != original {
					t.Fatal("parent package was changed")
				}
			}
		})
	}
}
