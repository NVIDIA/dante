// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package assets

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func chart(t *testing.T, headers ...*tar.Header) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	metadata := []byte("apiVersion: v2\nname: rack-manager\nversion: 1.2.3\n")
	if headers == nil {
		headers = []*tar.Header{{Name: "rack-manager/Chart.yaml", Mode: 0600, Size: int64(len(metadata)), Typeflag: tar.TypeReg}}
	}
	for _, h := range headers {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := tw.Write(metadata[:h.Size]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func fixture(t *testing.T) (Request, []byte) {
	t.Helper()
	workspace := t.TempDir()
	archive := chart(t)
	if err := os.WriteFile(filepath.Join(workspace, "chart.tgz"), archive, 0600); err != nil {
		t.Fatal(err)
	}
	config := `{"auths":{"registry.example":{"auth":"` + base64.StdEncoding.EncodeToString([]byte("user:private-password")) + `"}}}`
	if err := os.WriteFile(filepath.Join(workspace, "registry.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	return Request{WorkspaceDir: workspace, ChartArchive: "chart.tgz", ChartPath: "/home/nico/.dante-rms/rack-manager.tgz", RegistryConfigFile: "registry.json"}, archive
}

type fakeCluster struct {
	objects                   map[string]map[string]any
	gets, applies, namespaces int
	err                       error
}

func (f *fakeCluster) Get(_ context.Context, namespace, kind, name string) (map[string]any, error) {
	f.gets++
	if f.err != nil {
		return nil, f.err
	}
	return f.objects[namespace+"/"+name], nil
}
func (f *fakeCluster) EnsureNamespace(context.Context, string) error { f.namespaces++; return f.err }
func (f *fakeCluster) Apply(_ context.Context, object map[string]any) error {
	f.applies++
	if f.err != nil {
		return f.err
	}
	key := field(object, "metadata", "namespace").(string) + "/" + field(object, "metadata", "name").(string)
	f.objects[key] = object
	return nil
}

type stageFunc func(context.Context, string, []byte) error

func (f stageFunc) Stage(ctx context.Context, path string, data []byte) error {
	return f(ctx, path, data)
}

func TestPrepareDryRunValidatesWithoutRemoteClients(t *testing.T) {
	req, _ := fixture(t)
	result, err := NewClient(nil, nil, true).Prepare(context.Background(), req)
	if err != nil || !result.Planned || len(result.Secrets) != 2 || len(result.ChartSHA256) != 64 {
		t.Fatalf("dry-run failed: %+v %v", result, err)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), "private-password") || strings.Contains(string(encoded), "auths") {
		t.Fatal("credentials in result")
	}
	if err := os.WriteFile(filepath.Join(req.WorkspaceDir, "registry.json"), []byte("private-password"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(nil, nil, true).Prepare(context.Background(), req); err == nil || strings.Contains(err.Error(), "private-password") {
		t.Fatalf("unsafe validation error: %v", err)
	}
}

func TestRegistryReconciliationCreatesReusesAndUpdatesOnlyOwnedSecrets(t *testing.T) {
	req, archive := fixture(t)
	cluster := &fakeCluster{objects: map[string]map[string]any{}}
	stages := 0
	client := &Client{Kube: cluster, Stager: stageFunc(func(_ context.Context, path string, data []byte) error {
		stages++
		if path != req.ChartPath || !bytes.Equal(data, archive) {
			t.Fatal("staged wrong archive")
		}
		return nil
	})}
	for attempt := 0; attempt < 2; attempt++ {
		result, err := client.Prepare(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		want := "created"
		if attempt == 1 {
			want = "reused"
		}
		for _, secret := range result.Secrets {
			if secret.Action != want {
				t.Fatalf("action %s, expected %s", secret.Action, want)
			}
		}
	}
	if cluster.applies != 2 || cluster.namespaces != 2 || stages != 2 {
		t.Fatalf("matching Secrets mutated: %+v stages%d", cluster, stages)
	}
	object := cluster.objects["stratumsim/dante-simulator-registry"]
	object["data"] = map[string]any{".dockerconfigjson": "outdated"}
	result, err := client.Prepare(context.Background(), req)
	if err != nil || result.Secrets[0].Action != "updated" || cluster.applies != 3 {
		t.Fatalf("owned update failed: %+v %v", result, err)
	}
	if field(object, "metadata", "labels", managedKey) != "DANTE" {
		t.Fatal("ownership labels absent")
	}
}

func TestForeignSecretRefusesAllRemoteMutations(t *testing.T) {
	req, _ := fixture(t)
	cluster := &fakeCluster{objects: map[string]map[string]any{"rack-manager/dante-simulator-registry": {"type": "kubernetes.io/dockerconfigjson", "data": map[string]any{".dockerconfigjson": "private-password"}}}}
	client := &Client{Kube: cluster, Stager: stageFunc(func(context.Context, string, []byte) error {
		t.Fatal("chart staged despite foreign Secret")
		return nil
	})}
	if _, err := client.Prepare(context.Background(), req); err == nil || strings.Contains(err.Error(), "private-password") {
		t.Fatalf("unsafe ownership result: %v", err)
	}
	if cluster.applies != 0 || cluster.namespaces != 0 {
		t.Fatal("foreign Secret caused partial mutation")
	}
	cluster.err = errors.New("server echoed private-password")
	if _, err := client.Prepare(context.Background(), req); err == nil || strings.Contains(err.Error(), "private-password") {
		t.Fatalf("server credentials leaked: %v", err)
	}
}

func TestNoRegistryInputDoesNotTouchSecretsOrNamespaces(t *testing.T) {
	req, _ := fixture(t)
	req.RegistryConfigFile = ""
	stages := 0
	client := &Client{Stager: stageFunc(func(context.Context, string, []byte) error { stages++; return nil })}
	result, err := client.Prepare(context.Background(), req)
	if err != nil || stages != 1 || len(result.Secrets) != 0 {
		t.Fatalf("chart-only preparation failed: %+v %v", result, err)
	}
}

func TestAssetContainmentAndArchiveValidation(t *testing.T) {
	req, archive := fixture(t)
	outside := filepath.Join(t.TempDir(), "outside.tgz")
	if err := os.WriteFile(outside, archive, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(req.WorkspaceDir, "escape.tgz")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{outside, "escape.tgz", "."} {
		req.ChartArchive = name
		if _, err := NewClient(nil, nil, true).Prepare(context.Background(), req); err == nil {
			t.Fatalf("accepted external/non-regular file %s", name)
		}
	}
	for name, input := range map[string][]byte{
		"not gzip":         []byte("private-password"),
		"missing metadata": chart(t, &tar.Header{Name: "rack-manager/values.yaml", Typeflag: tar.TypeReg}),
		"traversal":        chart(t, &tar.Header{Name: "rack-manager/../private-password", Typeflag: tar.TypeReg}),
		"symlink":          chart(t, &tar.Header{Name: "rack-manager/Chart.yaml", Typeflag: tar.TypeSymlink, Linkname: "private-password"}),
		"duplicate":        chart(t, &tar.Header{Name: "rack-manager/values.yaml", Typeflag: tar.TypeReg}, &tar.Header{Name: "rack-manager/values.yaml", Typeflag: tar.TypeReg}),
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateChartArchive(input); err == nil || strings.Contains(err.Error(), "private-password") {
				t.Fatalf("unsafe archive accepted or disclosed: %v", err)
			}
		})
	}
}

func TestStageCommandKeepsPathLiteralAndReusesIdenticalContent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("target uses POSIX shell")
	}
	destination := filepath.Join(t.TempDir(), "quoted' $(printf injected)", "chart.tgz")
	data := []byte("opaque chart bytes")
	for attempt := 0; attempt < 2; attempt++ {
		command := exec.Command("sh", "-c", stageCommand(destination))
		command.Stdin = bytes.NewReader(data)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("stage command: %v %s", err, output)
		}
		if actual, err := os.ReadFile(destination); err != nil || !bytes.Equal(actual, data) {
			t.Fatalf("wrong path or content: %v", err)
		}
		if info, err := os.Stat(destination); err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("chart permissions not private: %v", err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(destination))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary chart files remain: %v", err)
	}
}
