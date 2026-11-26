// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"errors"
	"strings"
	"testing"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

type cacheExit int

func (e cacheExit) Error() string { return "registry probe failed" }
func (e cacheExit) ExitCode() int { return int(e) }

func TestCachedImagesPullBeforeSourceAndBuildOnlyMissing(t *testing.T) {
	events := []string{}
	target := &fakeTarget{events: &events}
	base := fakeRunner(&events, "")
	buildTags := []string{}
	pulls := 0
	runner := func(dir, command string, args ...string) (string, error) {
		if command == "bash" && args[0] == "-c" {
			pulls++
			if strings.Contains(args[1], "dante_pull_cached_image 'registry.example/team/mono-vpc:v1.2.3'") {
				return "", cacheExit(3)
			}
			return "", nil
		}
		if command == "git" && args[0] == "clone" && pulls != 2 {
			t.Fatal("source touched before all registry checks")
		}
		if command == "docker" && args[0] == "build" {
			buildTags = append(buildTags, strings.Join(args, " "))
		}
		return base(dir, command, args...)
	}
	_, err := build(target, runner, "https://example.com/services.git", buildtypes.Options{GitRef: "v1.2.3", ImageRegistry: cachetypes.Config{Repository: "registry.example/team"}}, []Component{{"settings", "settings"}, {"vpc", "vpc"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(buildTags) != 1 || !strings.Contains(buildTags[0], "registry.example/team/mono-vpc:v1.2.3") {
		t.Fatalf("wrong missing-image builds: %v", buildTags)
	}
	if !strings.Contains(string(target.values), "mono-settings") || !strings.Contains(string(target.values), "mono-vpc") {
		t.Fatalf("incomplete Helm values: %s", target.values)
	}
}

func TestCacheHitNeedsNoSourceAndProbeErrorsNeverBuild(t *testing.T) {
	for _, probeError := range []error{nil, cacheExit(1), errors.New("connection reset")} {
		events := []string{}
		target := &fakeTarget{events: &events}
		runner := func(_ string, command string, args ...string) (string, error) {
			if command != "bash" {
				t.Fatalf("unexpected source/build command: %s %v", command, args)
			}
			return "", probeError
		}
		_, err := build(target, runner, "", buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: "registry.example/team"}}, Exchange)
		if (err != nil) != (probeError != nil) {
			t.Fatalf("error=%v probe=%v", err, probeError)
		}
	}
}

func TestMixedLaunchLayerRegistryHostsRejectedBeforeIO(t *testing.T) {
	options := buildtypes.Options{ImageRegistry: cachetypes.Config{Repository: "registry.example/team", Images: map[string]cachetypes.Reference{"mono-vpc": {Repository: "other.example/team"}}}}
	_, err := build(nil, func(string, string, ...string) (string, error) { t.Fatal("unexpected I/O"); return "", nil }, "", options, []Component{{"settings", "settings"}, {"vpc", "vpc"}})
	if err == nil || !strings.Contains(err.Error(), "same registry host") {
		t.Fatalf("got %v", err)
	}
}

func TestStratumCacheHitNeedsNoCheckout(t *testing.T) {
	image, err := buildStratumSim(nil, func(_ string, command string, args ...string) (string, error) {
		if command != "bash" {
			t.Fatal("unexpected build")
		}
		return "", nil
	}, StratumOptions{ImageRegistry: cachetypes.Config{Repository: "registry.example/team"}, Revision: strings.Repeat("a", 40)})
	if err != nil || image != "registry.example/team/stratumsim-arm64:aaaaaaaaaaaa" {
		t.Fatalf("image=%s err=%v", image, err)
	}
}
