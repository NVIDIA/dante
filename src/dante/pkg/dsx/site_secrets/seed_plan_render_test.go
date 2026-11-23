// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package site_secrets

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	local_identity "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity"
)

// localHost runs files.sh on this machine, as the SSH host runs it on the target.
type localHost struct{}

func (localHost) run(mode, target string, recurse bool) ([]byte, error) {
	cmd := exec.Command("bash", "-c", filesScript)
	cmd.Env = append(os.Environ(), "MODE="+mode, "TARGET_DIR="+target, "RECURSE="+map[bool]string{true: "true", false: "false"}[recurse])
	return cmd.Output()
}

func (h localHost) Kind(_ context.Context, target string) (string, error) {
	out, err := h.run("kind", target, false)
	return strings.TrimSpace(string(out)), err
}

func (h localHost) ReadYAML(_ context.Context, dir string, recurse bool) ([]byte, error) {
	return h.run("read", dir, recurse)
}

// localHelm runs helm template on this machine.
type localHelm struct{}

func (localHelm) Helm(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "helm", args...)
	cmd.Stdin = strings.NewReader(string(input))
	return cmd.Output()
}

// TestSeedPlanFromARenderCoversAReferencePlan generates the seed plan from a
// real render with the built-in overrides and checks that it holds every
// entry and field of a reference plan, with the same value kind. Set
// DANTE_SEED_RENDER_REPO (the site repository), DANTE_SEED_RENDER_CLUSTER and
// DANTE_SEED_REFERENCE_PLAN to run it, and DANTE_SEED_EXTRA_OVERRIDES for a
// workflow's seed_overrides_path; helm must be on PATH.
func TestSeedPlanFromARenderCoversAReferencePlan(t *testing.T) {
	repoDir, cluster, reference := os.Getenv("DANTE_SEED_RENDER_REPO"), os.Getenv("DANTE_SEED_RENDER_CLUSTER"), os.Getenv("DANTE_SEED_REFERENCE_PLAN")
	if repoDir == "" && cluster == "" && reference == "" {
		t.Skip("set DANTE_SEED_RENDER_REPO, DANTE_SEED_RENDER_CLUSTER and DANTE_SEED_REFERENCE_PLAN to check a render")
	}
	if repoDir == "" || cluster == "" || reference == "" {
		t.Fatal("set all of DANTE_SEED_RENDER_REPO, DANTE_SEED_RENDER_CLUSTER and DANTE_SEED_REFERENCE_PLAN")
	}
	data, err := os.ReadFile(reference)
	if err != nil {
		t.Fatal(err)
	}
	want, err := local_identity.ParseSeedPlan(data)
	if err != nil {
		t.Fatal(err)
	}
	overrides, err := ParseSeedOverrides(DefaultSeedOverrides)
	if err != nil {
		t.Fatal(err)
	}
	if extra := os.Getenv("DANTE_SEED_EXTRA_OVERRIDES"); extra != "" {
		data, err := os.ReadFile(extra)
		if err != nil {
			t.Fatal(err)
		}
		more, err := ParseSeedOverrides(data)
		if err != nil {
			t.Fatal(err)
		}
		overrides.Secrets = append(overrides.Secrets, more.Secrets...)
	}
	repoDir, _ = filepath.Abs(repoDir)
	got, err := Client{host: localHost{}, helm: localHelm{}}.SeedPlan(context.Background(), Render{SiteRepoDir: repoDir, RepoPath: "materialized_files", Cluster: cluster}, overrides)
	if err != nil {
		t.Fatal(err)
	}
	generated := map[string]local_identity.SeedSecret{}
	for _, entry := range got.Secrets {
		generated[entry.Mount+"/"+entry.Path] = entry
	}
	kind := func(k string) string { return strings.TrimSuffix(k, "?") }
	for _, entry := range want.Secrets {
		key := entry.Mount + "/" + entry.Path
		have, ok := generated[key]
		if !ok {
			t.Errorf("%s: missing", key)
			continue
		}
		if have.Type != entry.Type {
			t.Errorf("%s: type %s, want %s", key, have.Type, entry.Type)
		}
		for field, k := range entry.Fields {
			// A reference kind that ends in "?" was a guess: the render may read another field instead,
			// which the generated entry must then have.
			if _, ok := have.Fields[field]; !ok && strings.HasSuffix(k, "?") {
				var instead []string
				for name, got := range have.Fields {
					if _, inReference := entry.Fields[name]; !inReference {
						instead = append(instead, name)
						if kind(got) != kind(k) {
							t.Errorf("%s field %s replaces the guessed %s: kind %q, want %q", key, name, field, got, k)
						}
					}
				}
				if len(instead) == 0 {
					t.Errorf("%s: the guessed field %s is missing and no other field replaces it", key, field)
				}
				t.Logf("%s: the render reads %v instead of the guessed field %s", key, instead, field)
				continue
			}
			if kind(have.Fields[field]) != kind(k) {
				t.Errorf("%s field %s: kind %q, want %q", key, field, have.Fields[field], k)
			}
		}
	}
	if os.Getenv("DANTE_SEED_SHOW") != "" {
		for _, entry := range got.Secrets {
			t.Logf("%s %s/%s %v", entry.Type, entry.Mount, entry.Path, entry.Fields)
		}
	}
	t.Logf("generated %d entries; the reference plan has %d", len(got.Secrets), len(want.Secrets))
}
