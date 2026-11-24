// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"archive/tar"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Docker 29's default containerd image store gives a loaded image the digest of its archive's index.json entry as
// its ID, not the config digest. The render must accept that ID for the archive's image (it failed with "the archive
// does not hold ..." on a host with that store), and still refuse an archive that holds another image.
func TestRenderMaterializerArchiveContainerdImageStore(t *testing.T) {
	for _, tool := range []string{"bash", "python3", "awk"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	// The stub docker loads like the containerd store: each index.json entry's image name gets the entry's digest.
	stub := `#!/usr/bin/env bash
state=` + dir + `/loaded
echo "docker $*" >>` + dir + `/calls
case $1 in
  info) exit 0 ;;
  image) [ -e "$state" ] && awk -v t="$5" '$1 == t {print $2; f=1} END {exit !f}' "$state" ;;
  load) python3 -c 'import io, json, sys, tarfile
with tarfile.open(fileobj=io.BytesIO(sys.stdin.buffer.read())) as a:
    for e in json.load(a.extractfile("index.json"))["manifests"]:
        print(e["annotations"]["io.containerd.image.name"].removeprefix("docker.io/library/"), e["digest"])' >"$state" ;;
  pull) exit 1 ;;
  run) work=$(printf '%s\n' "$@" | sed -n 's#^\(.*\):/work$#\1#p'); out=$work/materialized_files/site1
    mkdir -p "$out/apps"; printf 'kind: Application\n' >"$out/apps/a.yaml"; printf '{"apps":[]}' >"$out/apps.json" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "m.tar")
	run := func(image string) (string, error) {
		cmd := exec.Command("bash", "-c", renderScript)
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "SITE_REPO_DIR="+filepath.Join(dir, "site"), "CLUSTER_NAME=site1",
			"SPEC_PATH=clusters/site1/materialize.cluster-spec.yaml", "SPEC_YAML=kind: Cluster", "COMMIT=false",
			"MATERIALIZER_IMAGE="+image, "MATERIALIZER_ARCHIVE="+archive)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	writeOCIImageArchive(t, archive, "dante-ncpdk-materializer:abc", strings.Repeat("c", 64), "sha256:"+strings.Repeat("d", 64))
	for i := 0; i < 2; i++ {
		if out, err := run("dante-ncpdk-materializer:abc"); err != nil {
			t.Fatalf("render %d: %v\n%s", i, err, out)
		}
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if strings.Count(string(calls), "docker load") != 1 {
		t.Fatalf("the second render loaded the archive again:\n%s", calls)
	}
	if out, err := run("dante-ncpdk-materializer:other"); err == nil || !strings.Contains(out, "does not hold") {
		t.Fatalf("an archive with another image: %v\n%s", err, out)
	}
}

// writeOCIImageArchive writes a docker save archive from the containerd image store: manifest.json, the config blob
// and an index.json whose entry, annotated with the image name, has the digest the store uses as the image ID.
func writeOCIImageArchive(t *testing.T, path, tag, configID, indexDigest string) {
	t.Helper()
	config := "blobs/sha256/" + configID
	manifest, _ := json.Marshal([]map[string]any{{"Config": config, "RepoTags": []string{tag}}})
	index, _ := json.Marshal(map[string]any{"schemaVersion": 2, "manifests": []map[string]any{{
		"mediaType": "application/vnd.oci.image.index.v1+json", "digest": indexDigest,
		"annotations": map[string]string{"io.containerd.image.name": "docker.io/library/" + tag}}}})
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := tar.NewWriter(f)
	for _, file := range []struct {
		name string
		data []byte
	}{{"manifest.json", manifest}, {"index.json", index}, {"oci-layout", []byte(`{"imageLayoutVersion":"1.0.0"}`)},
		{config, []byte(`{"architecture":"arm64","os":"linux","rootfs":{"type":"layers","diff_ids":[]}}`)}} {
		if err := w.WriteHeader(&tar.Header{Name: file.name, Mode: 0o644, Size: int64(len(file.data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(file.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
