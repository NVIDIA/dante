// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

type pullSecretTarget struct {
	fakeTarget
	namespaces []string
	err        error
}

func (target *pullSecretTarget) EnsureImagePullSecret(namespace, name, apiKey string) error {
	if name != cachePullSecret || apiKey != "synthetic-ngc-key" {
		return errors.New("unexpected pull Secret inputs")
	}
	target.namespaces = append(target.namespaces, namespace)
	*target.events = append(*target.events, "secret:"+namespace)
	return target.err
}

func installPullSecretDocker(t *testing.T, reject bool) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = login ] || exit 2\nIFS= read -r key\n[ \"$key\" = synthetic-ngc-key ]\n"
	if reject {
		script += "exit 1\n"
	}
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestDeploymentPreparesCachePullSecretAfterSuccessfulImageWork(t *testing.T) {
	installPullSecretDocker(t, false)
	for _, test := range []struct {
		name       string
		components []Component
		namespaces []string
	}{
		{"DH and VMaaS", DH, []string{"launchlayer-dh"}},
		{"CSC", CSC, []string{"launchlayer-csc"}},
		{"Exchange", Exchange, []string{"event-bus-csc", "event-bus-dh"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			events := []string{}
			target := &pullSecretTarget{fakeTarget: fakeTarget{events: &events}}
			options := buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: DefaultRegistry, NGCAPIKey: "synthetic-ngc-key"}}
			runner := func(_ string, command string, args ...string) (string, error) {
				if command != "bash" || !strings.Contains(args[1], "dante_pull_cached_image") {
					t.Fatalf("unexpected source build: %s", command)
				}
				if len(target.namespaces) != 0 {
					t.Fatal("deployment Secret changed before image work succeeded")
				}
				return "", nil
			}
			var err error
			if test.name == "Exchange" {
				var releases map[string]nicotypes.HelmReleaseOverride
				releases, err = prepareExchange(target, runner, nil, "", options, nil)
				if err == nil && (len(releases["nats-event-bus-csc"].ValuesFiles) != 1 || len(releases["nats-event-bus-dh"].ValuesFiles) != 1) {
					t.Fatal("cached image values were not attached to both buses")
				}
			} else {
				_, err = prepare(target, runner, nil, "", options, test.components, nicotypes.HelmReleaseOverride{})
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(target.namespaces, test.namespaces) {
				t.Fatalf("namespaces = %v, want %v", target.namespaces, test.namespaces)
			}
			if !strings.Contains(string(target.values), cachePullSecret) || strings.Contains(string(target.values), "synthetic-ngc-key") {
				t.Fatal("Helm values must contain the Secret name without credential material")
			}
			upstream := "ngc-launchlayer-vmaas-dev-registry-creds"
			if test.name == "Exchange" {
				upstream = "ngc-dsx-registry-creds"
			}
			if !strings.Contains(string(target.values), upstream) {
				t.Fatal("automatic cache Secret must retain the upstream chart credential")
			}
		})
	}
}

func TestPullSecretPreparationPreservesExplicitAndNonNVCRSelections(t *testing.T) {
	for _, test := range []struct {
		name    string
		options buildtypes.Options
	}{
		{"explicit Secret", buildtypes.Options{PullSecret: "existing-pull-secret", ImageRegistry: cachetypes.Config{Repository: DefaultRegistry, NGCAPIKey: "synthetic-ngc-key"}}},
		{"no key", buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: DefaultRegistry}}},
		{"source only", buildtypes.Options{ImageRegistry: cachetypes.Config{NGCAPIKey: "synthetic-ngc-key"}}},
		{"non-NVCR registry", buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: "registry.example/team", NGCAPIKey: "synthetic-ngc-key"}}},
		{"selected image overrides NVCR", buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: DefaultRegistry, NGCAPIKey: "synthetic-ngc-key", Images: map[string]cachetypes.Reference{"auth-callout": {Repository: "registry.example/team"}}}}},
		{"unselected NVCR override", buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: "registry.example/team", NGCAPIKey: "synthetic-ngc-key", Images: map[string]cachetypes.Reference{"mono-inventory": {Repository: DefaultRegistry}}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, reconcile, err := preparePullSecret(nil, test.options, Exchange, []string{"event-bus-csc", "event-bus-dh"})
			if err != nil || reconcile != nil || got.PullSecret != test.options.PullSecret || len(got.AdditionalPullSecrets) != 0 {
				t.Fatalf("pull Secret=%q, error=%v", got.PullSecret, err)
			}
		})
	}
}

func TestPullSecretFailureStopsDeploymentPreparation(t *testing.T) {
	installPullSecretDocker(t, false)
	events := []string{}
	target := &pullSecretTarget{fakeTarget: fakeTarget{events: &events}, err: errors.New("reserved Secret is not DANTE-owned")}
	options := buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: DefaultRegistry, NGCAPIKey: "synthetic-ngc-key"}}
	runner := func(string, string, ...string) (string, error) {
		return "", nil
	}
	chart, err := prepare(target, runner, nil, "", options, DH, nicotypes.HelmReleaseOverride{})
	if err == nil || len(chart.ValuesFiles) != 0 || len(target.namespaces) != 1 {
		t.Fatal("Secret failure did not stop deployment preparation")
	}
}

func TestFailedImagePreparationNeverWritesPullSecret(t *testing.T) {
	for _, exchange := range []bool{false, true} {
		for _, rejectLogin := range []bool{false, true} {
			name := "Launch Layer"
			if exchange {
				name = "Exchange"
			}
			if rejectLogin {
				name += "/login failure"
			} else {
				name += "/image preparation failure"
			}
			t.Run(name, func(t *testing.T) {
				installPullSecretDocker(t, rejectLogin)
				events := []string{}
				target := &pullSecretTarget{fakeTarget: fakeTarget{events: &events}}
				options := buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: DefaultRegistry, NGCAPIKey: "synthetic-ngc-key"}}
				runner := func(string, string, ...string) (string, error) {
					if rejectLogin {
						t.Fatal("image preparation ran after failed Docker authentication")
					}
					return "", cacheExit(1)
				}
				var err error
				if exchange {
					_, err = prepareExchange(target, runner, nil, "", options, nil)
				} else {
					_, err = prepare(target, runner, nil, "", options, DH, nicotypes.HelmReleaseOverride{})
				}
				if err == nil || len(target.namespaces) != 0 || len(events) != 0 {
					t.Fatalf("failed image preparation must leave Kubernetes Secrets untouched: error=%v, events=%v", err, events)
				}
			})
		}
	}
}
