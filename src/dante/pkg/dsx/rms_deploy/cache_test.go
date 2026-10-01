// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

type cachedRemote struct{ calls int }

func (r *cachedRemote) Run(_ context.Context, script string, _ map[string]string) ([]byte, error) {
	r.calls++
	if strings.Contains(script, "git clone") {
		panic("cache hit checked out source")
	}
	return []byte("DANTE_RMS_IMAGE=localhost:32000/rms-api@sha256:" + strings.Repeat("b", 64) + "\nDANTE_RMS_REVISION=" + strings.Repeat("a", 40) + "\n"), nil
}
func TestCachedRMSDeployAvoidsSourceBuild(t *testing.T) {
	remote, cluster := &cachedRemote{}, newFake()
	cluster.manifest = strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "localhost:32000/rms-api:dante-cache@sha256:"+strings.Repeat("b", 64))
	req := testRequest()
	req.ImageRegistry = cachetypes.Config{Repository: "registry.example/team"}
	result, err := (Client{remote: remote, Kube: cluster}).Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if remote.calls != 1 || !strings.HasPrefix(result.Image, "localhost:32000/rms-api@sha256:") {
		t.Fatalf("calls=%d result=%+v", remote.calls, result)
	}
}
func TestStandaloneCachedRMSNeedsNoSource(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$1\" in manifest|pull) exit 0;; image) [ \"$2\" = inspect ] && printf 'linux/arm64\\n';; *) echo unexpected-build >&2;exit 99;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	image, err := Publish(context.Background(), PublishRequest{ImageRegistry: cachetypes.Config{Repository: "registry.example/team"}, Revision: strings.Repeat("a", 40)})
	if err != nil || image != "registry.example/team/rms-api:aaaaaaaaaaaa" {
		t.Fatalf("image=%s error=%v", image, err)
	}
}

func TestStandaloneRMSAuthenticationFailureStopsBeforeProbe(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "commands")
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$AUTH_TEST_LOG\"\nexit 17\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AUTH_TEST_LOG", log)
	_, err := Publish(context.Background(), PublishRequest{ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "test-ngc-key"}})
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("unexpected error: %v", err)
	}
	commands, _ := os.ReadFile(log)
	if string(commands) != "login\n" {
		t.Fatalf("unexpected Docker commands: %q", commands)
	}
}

type rejectedLoginRemote struct{ calls int }

func (r *rejectedLoginRemote) Run(_ context.Context, script string, env map[string]string) ([]byte, error) {
	r.calls++
	if !strings.Contains(script, "docker login") || strings.Contains(script, "test-ngc-key") || len(env) != 1 {
		return nil, errors.New("unexpected authentication transport")
	}
	return nil, errors.New("test-ngc-key")
}

func TestRMSDeploymentAuthenticationFailureStopsBeforeCacheAndHelm(t *testing.T) {
	remote := &rejectedLoginRemote{}
	req := testRequest()
	req.ImageRegistry = cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "test-ngc-key"}
	_, err := (Client{remote: remote, Kube: newFake()}).Deploy(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "authentication failed") || strings.Contains(err.Error(), "test-ngc-key") || remote.calls != 1 {
		t.Fatalf("calls=%d error=%v", remote.calls, err)
	}
}

type missingChartKube struct {
	*fakeKube
	inspections int
}

func (k *missingChartKube) Helm(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	if args[0] == "show" {
		k.inspections++
		if k.inspections == 1 {
			return nil, fmt.Errorf("chart absent")
		}
	}
	return k.fakeKube.Helm(ctx, input, args...)
}

type chartCheckoutRemote struct{ scripts []string }

func (r *chartCheckoutRemote) Run(_ context.Context, script string, _ map[string]string) ([]byte, error) {
	r.scripts = append(r.scripts, script)
	if script == checkoutScript {
		return []byte("DANTE_RMS_REVISION=" + strings.Repeat("a", 40) + "\n"), nil
	}
	return []byte("DANTE_RMS_IMAGE=localhost:32000/rms-api@sha256:" + strings.Repeat("b", 64) + "\n"), nil
}
func TestCachedRMSFetchesMissingDefaultChartWithoutImageBuild(t *testing.T) {
	remote, cluster := &chartCheckoutRemote{}, &missingChartKube{fakeKube: newFake()}
	cluster.manifest = strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "localhost:32000/rms-api:dante-cache@sha256:"+strings.Repeat("b", 64))
	req := testRequest()
	req.ImageRegistry = cachetypes.Config{Repository: "registry.example/team"}
	if _, err := (Client{remote: remote, Kube: cluster}).Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(remote.scripts) != 2 || remote.scripts[1] != checkoutScript {
		t.Fatalf("unexpected source work: %v", remote.scripts)
	}
}
