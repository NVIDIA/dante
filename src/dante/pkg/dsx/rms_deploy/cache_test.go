// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

type cachedRemote struct{ calls int }

func (r *cachedRemote) Run(_ context.Context, script string, _ map[string]string) ([]byte, error) {
	r.calls++
	if strings.Contains(script, "git clone") {
		panic("cache hit checked out source")
	}
	return []byte("DANTE_RMS_IMAGE=registry.example/team/rms-api@sha256:" + strings.Repeat("b", 64) + "\nDANTE_RMS_REVISION=" + strings.Repeat("a", 40) + "\n"), nil
}
func TestCachedRMSDeployAvoidsSourceBuild(t *testing.T) {
	remote, cluster := &cachedRemote{}, newFake()
	cluster.manifest = strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "registry.example/team/rms-api:9a8549cfb322@sha256:"+strings.Repeat("b", 64))
	req := testRequest()
	req.ImageRegistry = cachetypes.Config{Repository: "registry.example/team"}
	result, err := (Client{remote: remote, Kube: cluster}).Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if remote.calls != 1 || !strings.HasPrefix(result.Image, "registry.example/team/rms-api@sha256:") {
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
	return []byte("DANTE_RMS_IMAGE=registry.example/team/rms-api@sha256:" + strings.Repeat("b", 64) + "\n"), nil
}
func TestCachedRMSFetchesMissingDefaultChartWithoutImageBuild(t *testing.T) {
	remote, cluster := &chartCheckoutRemote{}, &missingChartKube{fakeKube: newFake()}
	cluster.manifest = strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "registry.example/team/rms-api:9a8549cfb322@sha256:"+strings.Repeat("b", 64))
	req := testRequest()
	req.ImageRegistry = cachetypes.Config{Repository: "registry.example/team"}
	if _, err := (Client{remote: remote, Kube: cluster}).Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(remote.scripts) != 2 || remote.scripts[1] != checkoutScript {
		t.Fatalf("unexpected source work: %v", remote.scripts)
	}
}

func TestCachedRMSScriptNeedsOnlyRegistryPull(t *testing.T) {
	dir := t.TempDir()
	docker := `#!/bin/sh
printf '%s\n' "$*" >> "$RMS_CACHE_TEST_COMMANDS"
case "$1" in
 version) case "$*" in *Server.Os*) echo linux/arm64;; *) echo 1.52;; esac;;
 manifest|pull) exit 0;;
 image) case "$*" in
  *--help*) echo usage;;
  *RepoDigests*) printf '%s@sha256:%064d\n' registry.example/team/rms-api 1;;
  *Architecture*) echo linux/arm64;;
  *revision*) printf '%040d\n' 1;;
  *) exit 91;;
 esac;;
 *) echo 'unexpected mutation' >&2;exit 92;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0755); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"microk8s", "curl"} {
		if err := os.WriteFile(filepath.Join(dir, command), []byte("#!/bin/sh\nexit 93\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("bash", "-c", imagecache.ShellHelpers()+cachedDeploymentScript)
	command.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "RMS_CACHE_IMAGE=registry.example/team/rms-api:v1", "RMS_CACHE_TEST_COMMANDS="+filepath.Join(dir, "commands"))
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("cached direct pull: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "DANTE_RMS_IMAGE=registry.example/team/rms-api@sha256:") {
		t.Fatalf("missing source registry digest: %s", output)
	}
}

type foreignDigestRemote struct{}

func (foreignDigestRemote) Run(context.Context, string, map[string]string) ([]byte, error) {
	return []byte("DANTE_RMS_IMAGE=foreign.example/rms@sha256:" + strings.Repeat("b", 64) + "\n"), nil
}
func TestCachedRMSRejectsDigestFromAnotherRepository(t *testing.T) {
	req := testRequest()
	req.ImageRegistry = cachetypes.Config{Repository: "registry.example/team"}
	cluster := newFake()
	_, err := (Client{remote: foreignDigestRemote{}, Kube: cluster}).Deploy(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "registry image digest") || cluster.mutations != 0 {
		t.Fatalf("err=%v mutations=%d", err, cluster.mutations)
	}
}

func TestPinnedRegistryImageRequiresSelectedRepository(t *testing.T) {
	digest := "sha256:" + strings.Repeat("b", 64)
	for _, test := range []struct {
		image, reported string
		valid           bool
	}{
		{"registry.example/team/rms:v1", "registry.example/team/rms@" + digest, true},
		{"registry.example:5000/team/rms:v1", "registry.example:5000/team/rms@" + digest, true},
		{"registry.example:5000/team/rms", "registry.example:5000/team/rms@" + digest, false},
		{"registry.example/team/rms:v1", "foreign.example/team/rms@" + digest, false},
		{"registry.example/team/rms:v1", "registry.example/team/rms-extra@" + digest, false},
		{"registry.example/team/rms:v1", "registry.example/team/rms@sha256:123", false},
		{"registry.example/team/rms:v1@" + digest, "registry.example/team/rms@" + digest, false},
	} {
		t.Run(test.image+"/"+test.reported, func(t *testing.T) {
			repository, tag, err := pinnedRegistryImage(test.image, test.reported)
			if (err == nil) != test.valid {
				t.Fatalf("repository=%s tag=%s err=%v", repository, tag, err)
			}
			if test.valid && repository+":"+tag != test.image+"@"+digest {
				t.Fatalf("wrong pin %s:%s", repository, tag)
			}
		})
	}
}

func TestRegistryBuildScriptPreservesRemoteSelections(t *testing.T) {
	for _, scenario := range []string{"miss", "hit", "appears-during-build", "unauthorized", "wrong-platform", "blob-pull-failure"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0755); err != nil {
					t.Fatal(err)
				}
			}
			write("docker", `#!/bin/sh
printf '%s\n' "$*" >> "$RMS_TEST_LOG"
case "$1" in
 version) echo linux/arm64;;
 manifest)
  if [ "$RMS_TEST_SCENARIO" = unauthorized ]; then echo 'unauthorized: authentication required' >&2; exit 1; fi
  if [ -f "$RMS_TEST_REMOTE" ]; then exit 0; fi
  echo 'manifest unknown' >&2; exit 1;;
 build)
  case "$*" in *localhost:32000*|*registry.example*) echo unexpected-build-tag >&2;exit 99;; esac
  if [ "$RMS_TEST_SCENARIO" = appears-during-build ]; then touch "$RMS_TEST_REMOTE"; fi;;
 tag) case "$*" in *registry.example/team/rms:v1) :;; *) exit 98;; esac;;
 push)
  [ "$2" = registry.example/team/rms:v1 ] || exit 97
  [ ! -f "$RMS_TEST_REMOTE" ] || { echo overwrite-existing >&2;exit 96; }
  touch "$RMS_TEST_REMOTE";;
 pull)
  if [ "$RMS_TEST_SCENARIO" = blob-pull-failure ]; then echo 'blob unknown' >&2;exit 1; fi
  [ -f "$RMS_TEST_REMOTE" ] || exit 95;;
 image) case "$*" in
  *--help*) echo usage;;
  *Architecture*) if [ "$RMS_TEST_SCENARIO" = wrong-platform ]; then echo linux/amd64; else echo linux/arm64; fi;;
  *RepoDigests*) printf 'registry.example/team/rms@sha256:%064d\n' 7;;
  *) exit 94;;
 esac;;
 *) echo unexpected-command >&2;exit 93;;
esac
`)
			write("timeout", "#!/bin/sh\nwhile [ \"${1#--}\" != \"$1\" ]; do shift; done\nshift\nexec \"$@\"\n")
			for _, name := range []string{"microk8s", "curl"} {
				write(name, "#!/bin/sh\necho forbidden-local-registry >&2\nexit 92\n")
			}
			remote := filepath.Join(dir, "remote-exists")
			if scenario == "hit" || scenario == "wrong-platform" || scenario == "blob-pull-failure" {
				if err := os.WriteFile(remote, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			log := filepath.Join(dir, "commands")
			command := exec.Command("bash", "-c", imagecache.ShellHelpers()+buildScript)
			command.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "RMS_CACHE_IMAGE=registry.example/team/rms:v1", "RMS_SHA="+strings.Repeat("a", 40), "RMS_REF=v1", "RMS_SOURCE=/source", "RMS_TEST_SCENARIO="+scenario, "RMS_TEST_LOG="+log, "RMS_TEST_REMOTE="+remote)
			output, err := command.CombinedOutput()
			commands, _ := os.ReadFile(log)
			fatal := scenario == "unauthorized" || scenario == "wrong-platform" || scenario == "blob-pull-failure"
			if fatal {
				if err == nil || strings.Contains(string(commands), "build ") || strings.Contains(string(commands), "push ") {
					t.Fatalf("failed remote selection triggered fallback: err=%v commands=%s output=%s", err, commands, output)
				}
				return
			}
			if err != nil {
				t.Fatalf("registry build: %v\n%s\n%s", err, output, commands)
			}
			if !strings.Contains(string(output), "DANTE_RMS_IMAGE=registry.example/team/rms@sha256:") {
				t.Fatalf("missing verified registry digest: %s", output)
			}
			if (scenario != "hit") != strings.Contains(string(commands), "build ") {
				t.Fatalf("unexpected build selection: %s", commands)
			}
			if (scenario == "miss") != strings.Contains(string(commands), "push ") {
				t.Fatalf("unexpected remote overwrite/publication: %s", commands)
			}
			if !strings.Contains(string(commands), "pull --platform linux/arm64 registry.example/team/rms:v1") {
				t.Fatalf("did not verify published selection: %s", commands)
			}
		})
	}
}

type registryMissRemote struct {
	calls    []string
	reported string
}

func (r *registryMissRemote) Run(_ context.Context, script string, env map[string]string) ([]byte, error) {
	r.calls = append(r.calls, script)
	switch len(r.calls) {
	case 1:
		return []byte("DANTE_RMS_CACHE_MISS=true\n"), nil
	case 2:
		if env["RMS_CACHE_IMAGE"] != "registry.example/team/rms-api:9a8549cfb322" {
			return nil, errors.New("checkout omitted configured registry")
		}
		return []byte("DANTE_RMS_REVISION=" + strings.Repeat("a", 40) + "\n"), nil
	case 3:
		return []byte("DANTE_RMS_IMAGE=" + r.reported + "\n"), nil
	default:
		return nil, errors.New("unexpected remote call")
	}
}
func TestRegistryCacheMissDeploysOnlyVerifiedRemoteDigest(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		t.Run(fmt.Sprint(foreign), func(t *testing.T) {
			remote := &registryMissRemote{reported: "registry.example/team/rms-api@sha256:" + strings.Repeat("b", 64)}
			if foreign {
				remote.reported = "localhost:32000/rms-api@sha256:" + strings.Repeat("b", 64)
			}
			cluster := newFake()
			cluster.manifest = strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "registry.example/team/rms-api:9a8549cfb322@sha256:"+strings.Repeat("b", 64))
			req := testRequest()
			req.ImageRegistry = cachetypes.Config{Repository: "registry.example/team"}
			result, err := (Client{remote: remote, Kube: cluster}).Deploy(context.Background(), req)
			if foreign {
				if err == nil || cluster.mutations != 0 {
					t.Fatalf("foreign build result deployed: err=%v mutations=%d", err, cluster.mutations)
				}
				return
			}
			if err != nil || result.Image != remote.reported || len(remote.calls) != 3 {
				t.Fatalf("result=%+v err=%v calls=%d", result, err, len(remote.calls))
			}
		})
	}
}

func TestRegistryCheckoutDoesNotRequireMicroK8s(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	if err := os.MkdirAll(filepath.Join(source, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "Dockerfile"), []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{
		"git": `#!/bin/sh
shift 2
case "$1" in
 config) echo https://example.test/rms.git;;
 status|fetch|checkout) exit 0;;
 rev-parse) printf '%040d\n' 1;;
 *) exit 99;;
esac
`,
		"docker":   "#!/bin/sh\nexit 0\n",
		"microk8s": "#!/bin/sh\necho forbidden-microk8s >&2\nexit 97\n",
		"curl":     "#!/bin/sh\necho forbidden-local-registry >&2\nexit 96\n",
		"timeout":  "#!/bin/sh\nwhile [ \"${1#--}\" != \"$1\" ]; do shift; done\nshift\nexec \"$@\"\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("bash", "-c", checkoutScript)
	command.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "RMS_SOURCE="+source, "RMS_REPOSITORY=https://example.test/rms.git", "RMS_REVISION=v1", "RMS_CACHE_IMAGE=registry.example/team/rms:v1")
	output, err := command.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "DANTE_RMS_REVISION=") {
		t.Fatalf("configured registry checkout: %v\n%s", err, output)
	}
}
