// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The flattened host image is exported once per image: a build that finds the
// same image keeps the last export, and a changed image or an export without
// its record is exported again.
func TestExportImageReusesTheExportOfAnUnchangedImage(t *testing.T) {
	root := t.TempDir()
	stub := `#!/bin/bash
set -euo pipefail
[[ $1 == --state-dir && $2 == "$VM_STATE_DIR" && $3 == image ]]
case $4 in
  ls)
    [[ $5 == --json ]]
    printf '[{"tag":"lab/host-os","hash":"sha256:old","current":false},{"tag":"lab/host-os","hash":"%s","current":true},{"tag":"lab/other","hash":"sha256:other","current":true}]\n' "$(<"$IMAGE_HASH")" ;;
  export)
    [[ $5 == --flatten && $6 == lab/host-os && $7 == --output ]]
    echo export >>"$EXPORTS"
    [[ $(<"$EXPORT_MODE") == ok ]] || { printf partial >"$8"; exit 1; }
    printf 'disk of %s' "$(<"$IMAGE_HASH")" >"$8" ;;
  *) exit 2 ;;
esac
`
	vm := filepath.Join(root, "vm")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("vm", stub)
	write("hash", "sha256:first")
	write("mode", "ok")
	write("exports", "")
	output := filepath.Join(root, "inputs", "host-image.vmi")
	if err := os.Mkdir(filepath.Dir(output), 0o755); err != nil {
		t.Fatal(err)
	}
	export := func(tag string) (string, error) {
		t.Helper()
		command := exec.Command("bash", "-c", `set -euo pipefail
source assets/adapter/helper-cache.sh
dante_vm_export_image "$1" "$2"`, "export", tag, output)
		command.Env = append(os.Environ(), "VM_BIN="+vm, "VM_STATE_DIR="+filepath.Join(root, "state"),
			"IMAGE_HASH="+filepath.Join(root, "hash"), "EXPORT_MODE="+filepath.Join(root, "mode"), "EXPORTS="+filepath.Join(root, "exports"))
		result, err := command.CombinedOutput()
		return string(result), err
	}
	read := func(path string) string {
		t.Helper()
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	expect := func(step string, exports int, disk string) {
		t.Helper()
		if got := strings.Count(read(filepath.Join(root, "exports")), "export"); got != exports {
			t.Fatalf("%s: %d exports, want %d", step, got, exports)
		}
		if got := read(output); got != disk {
			t.Fatalf("%s: exported %q, want %q", step, got, disk)
		}
	}

	if result, err := export("lab/host-os"); err != nil {
		t.Fatalf("first export failed: %v %s", err, result)
	}
	expect("first build", 1, "disk of sha256:first")
	result, err := export("lab/host-os")
	if err != nil || !strings.Contains(result, "Reusing the export of lab/host-os (sha256:first)") {
		t.Fatalf("unchanged image was not reused: %v %s", err, result)
	}
	expect("unchanged image", 1, "disk of sha256:first")

	write("hash", "sha256:second")
	if result, err := export("lab/host-os"); err != nil {
		t.Fatalf("export of a changed image failed: %v %s", err, result)
	}
	expect("changed image", 2, "disk of sha256:second")

	// A failed export leaves no record, so the next build exports again
	// instead of keeping the partial file.
	write("hash", "sha256:third")
	write("mode", "fail")
	if result, err := export("lab/host-os"); err == nil {
		t.Fatalf("failed export was reported as success: %s", result)
	}
	if _, err := os.Stat(output + ".image"); !os.IsNotExist(err) {
		t.Fatalf("failed export left its record: %v", err)
	}
	write("mode", "ok")
	if result, err := export("lab/host-os"); err != nil {
		t.Fatalf("export after a failure failed: %v %s", err, result)
	}
	expect("after a failed export", 4, "disk of sha256:third")

	if result, err := export("lab/missing"); err == nil || !strings.Contains(result, "no current image is tagged lab/missing") {
		t.Fatalf("missing image was not rejected: %v %s", err, result)
	}
	expect("missing image", 4, "disk of sha256:third")
}
