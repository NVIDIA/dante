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
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

type fakeTarget struct {
	events *[]string
	values []byte
	fail   string
}

func (f *fakeTarget) LoadDockerArchive(path string) error {
	*f.events = append(*f.events, "sync")
	if _, err := os.Stat(path); err != nil {
		return err
	}
	if f.fail == "sync" {
		return errors.New("sync failed")
	}
	return nil
}
func (f *fakeTarget) RunScript(script string, env map[string]string) error {
	if strings.HasPrefix(script, "docker push ") {
		*f.events = append(*f.events, "push")
		if f.fail == "push" {
			return errors.New("push failed")
		}
	} else {
		*f.events = append(*f.events, "preflight")
	}
	return nil
}
func (f *fakeTarget) StageFile(path string, content []byte) error {
	*f.events = append(*f.events, "values")
	f.values = content
	return nil
}

func fakeRunner(events *[]string, fail string) commandRunner {
	return func(dir, command string, args ...string) (string, error) {
		op := args[0]
		*events = append(*events, op)
		if op == fail {
			return "", errors.New("injected failure")
		}
		switch op {
		case "clone":
			root := args[len(args)-1]
			components := append(append([]Component{}, DH...), CSC...)
			for _, component := range components {
				path := filepath.Join(root, "services", component.Name, "Dockerfile")
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					return "", err
				}
				if err := os.WriteFile(path, []byte("FROM scratch\n"), 0600); err != nil {
					return "", err
				}
			}
			path := filepath.Join(root, "auth-callout", "build", "package", "Dockerfile")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return "", err
			}
			return "", os.WriteFile(path, []byte("FROM scratch\n"), 0600)
		case "rev-parse":
			return strings.Repeat("a", 40), nil
		case "image":
			return "linux/arm64", nil
		case "save":
			return "", os.WriteFile(args[2], []byte("archive"), 0600)
		}
		return "", nil
	}
}

func TestBuildSyncPushAndHelmValues(t *testing.T) {
	for _, components := range [][]Component{DH, CSC, Exchange} {
		t.Run(components[0].Name, func(t *testing.T) {
			events := []string{}
			target := &fakeTarget{events: &events}
			path, err := build(target, fakeRunner(&events, ""), "git@gitlab.example.com:team/services.git", buildtypes.Options{GitRef: "v1.2.3", PullSecret: "build-registry"}, components)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"preflight", "clone", "fetch", "checkout", "rev-parse"}
			for range components {
				want = append(want, "build", "image", "save", "sync", "push")
			}
			want = append(want, "values")
			if !reflect.DeepEqual(events, want) {
				t.Fatalf("unexpected order: %v", events)
			}
			var values map[string]interface{}
			if err := yaml.Unmarshal(target.values, &values); err != nil {
				t.Fatal(err)
			}
			for _, c := range components {
				image := values[c.Key].(map[string]interface{})["image"].(map[string]interface{})
				if !strings.HasPrefix(image["tag"].(string), strings.Repeat("a", 40)+"-arm64-") {
					t.Fatalf("missing revision in %v", image)
				}
				if c.Name == "auth-callout" {
					if image["repository"] != DefaultRegistry+"/auth-callout" {
						t.Fatalf("wrong Exchange repository: %v", image)
					}
				} else if image["repository"] != "0494871591892252/devtech-core/mono-"+c.Name {
					t.Fatalf("wrong LL repository: %v", image)
				}
			}
			// Local source/archive temp tree is removed, target values are separate.
			if _, err := os.Stat(strings.TrimSuffix(path, ".yaml")); !os.IsNotExist(err) {
				t.Fatalf("temporary build tree leaked: %s", path)
			}
		})
	}
}

func TestFailureNeverStagesDeployValues(t *testing.T) {
	for _, failure := range []string{"clone", "fetch", "checkout", "build", "image", "save", "sync", "push"} {
		t.Run(failure, func(t *testing.T) {
			events := []string{}
			target := &fakeTarget{events: &events, fail: failure}
			_, err := build(target, fakeRunner(&events, failure), "https://gitlab.example.com/team/services.git", buildtypes.Options{GitRef: "main"}, Exchange)
			if err == nil {
				t.Fatal("expected failure")
			}
			if len(target.values) != 0 {
				t.Fatal("staged deployment values after failure")
			}
			if failure != "push" && strings.Contains(strings.Join(events, ","), "push") {
				t.Fatalf("pushed after failure: %v", events)
			}
		})
	}
}

func TestDisabledIsNoOp(t *testing.T) {
	chart := nicotypes.HelmReleaseOverride{Ref: "local/chart", ValuesFiles: []string{"existing.yaml"}}
	for _, enabled := range []*bool{nil, new(bool)} {
		got, err := Prepare(nico.Client{}, enabled, "invalid", buildtypes.Options{}, DH, chart)
		if err != nil || !reflect.DeepEqual(got, chart) {
			t.Fatalf("disabled changed chart: %#v %v", got, err)
		}
		releases, err := PrepareExchange(nico.Client{}, enabled, "invalid", buildtypes.Options{}, nil)
		if err != nil || releases != nil {
			t.Fatal("disabled exchange changed releases")
		}
	}
}

func TestDryRunAndExchangeOverlay(t *testing.T) {
	oldMode, oldFile := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() { dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile = oldMode, oldFile })
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	enabled := true
	original := map[string]nicotypes.HelmReleaseOverride{"nats-event-bus-csc": {Ref: "custom/chart", ValuesFiles: []string{"custom.yaml"}}, "other": {Version: "1"}}
	got, err := PrepareExchange(nico.Client{}, &enabled, "ssh://git@gitlab.example.com:12051/team/exchange.git", buildtypes.Options{GitRef: "v2.9.0"}, original)
	if err != nil {
		t.Fatal(err)
	}
	if len(original["nats-event-bus-csc"].ValuesFiles) != 1 {
		t.Fatal("mutated input")
	}
	if got["nats-event-bus-csc"].Ref != "custom/chart" || len(got["nats-event-bus-csc"].ValuesFiles) != 2 || len(got["nats-event-bus-dh"].ValuesFiles) != 1 {
		t.Fatalf("incorrect release overrides: %v", got)
	}
	data, err := os.ReadFile(dante_exec.DefaultRecordFile)
	if err != nil || !strings.Contains(string(data), "dsx build sync push images") {
		t.Fatalf("missing dry run record: %s %v", data, err)
	}
}

func TestValidateSourceOptions(t *testing.T) {
	for _, repo := range []string{"/tmp/repo", "-x", "ext::command", "https://token@gitlab.example.com/repo", "ssh://git:password@gitlab.example.com/repo"} {
		if _, err := validate(repo, buildtypes.Options{GitRef: "main"}); err == nil {
			t.Fatalf("accepted %q", repo)
		}
	}
	for _, options := range []buildtypes.Options{{}, {GitRef: "--help"}, {GitRef: "main", Registry: "host/ns';touch /tmp/x"}, {GitRef: "main", Platform: "linux/ppc64le"}} {
		if _, err := validate("git@gitlab.example.com:team/repo.git", options); err == nil {
			t.Fatalf("accepted %#v", options)
		}
	}
}

func TestWrongArchitectureStopsBeforeTransfer(t *testing.T) {
	events := []string{}
	base := fakeRunner(&events, "")
	runner := func(dir, cmd string, args ...string) (string, error) {
		if cmd == "docker" && args[0] == "image" {
			return "linux/amd64", nil
		}
		return base(dir, cmd, args...)
	}
	target := &fakeTarget{events: &events}
	_, err := build(target, runner, "git@gitlab.example.com:team/services.git", buildtypes.Options{GitRef: "main"}, DH)
	if err == nil || !strings.Contains(err.Error(), "expected linux/arm64") {
		t.Fatalf("expected platform mismatch: %v", err)
	}
	for _, event := range events {
		if event == "save" || event == "sync" || event == "push" || event == "values" {
			t.Fatalf("continued after mismatch: %v", events)
		}
	}
}

func TestBuck2SourceBuildUsesARM64Archives(t *testing.T) {
	events := []string{}
	base := fakeRunner(&events, "")
	var buckArgs [][]string
	runner := func(dir, command string, args ...string) (string, error) {
		if command == "buck2" {
			buckArgs = append(buckArgs, append([]string{}, args...))
			for i, arg := range args {
				if arg == "--out" {
					return "", os.WriteFile(args[i+1], []byte("buck archive"), 0600)
				}
			}
			return "", nil
		}
		result, err := base(dir, command, args...)
		if err == nil && command == "git" && args[0] == "clone" {
			service := filepath.Join(args[len(args)-1], "services", "settings")
			if err := os.Remove(filepath.Join(service, "Dockerfile")); err != nil {
				return "", err
			}
			return "", os.WriteFile(filepath.Join(service, "BUCK"), []byte("service_docker_image(name = 'image')\n"), 0600)
		}
		return result, err
	}
	target := &fakeTarget{events: &events}
	_, err := build(target, runner, "git@gitlab.example.com:team/services.git", buildtypes.Options{GitRef: "main"}, []Component{{"settings", "settings"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(buckArgs) != 4 {
		t.Fatalf("expected version, batch build, archive materialization, daemon shutdown; got %v", buckArgs)
	}
	if !strings.Contains(strings.Join(buckArgs[1], " "), "--target-platforms=root//platforms:linux_arm64 //services/settings:image") {
		t.Fatalf("wrong build platform: %v", buckArgs)
	}
	if !reflect.DeepEqual(events, []string{"preflight", "clone", "fetch", "checkout", "rev-parse", "./select_profile", "load", "tag", "image", "save", "sync", "push", "values"}) {
		t.Fatalf("wrong archive lifecycle: %v", events)
	}
}
