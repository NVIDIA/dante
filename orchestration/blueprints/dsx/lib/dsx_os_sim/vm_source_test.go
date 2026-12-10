// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitRun runs git in dir without the user's configuration and returns its trimmed output.
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com")
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitRepository makes a repository in dir with one commit for each entry of commits (file name to content). It
// returns the commit SHAs in order.
func gitRepository(t *testing.T, dir string, commits ...map[string]string) []string {
	t.Helper()
	run := func(args ...string) string { t.Helper(); return gitRun(t, dir, args...) }
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run("init", "-q")
	var shas []string
	for _, files := range commits {
		for name, content := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		run("add", "-A")
		run("commit", "-q", "-m", "commit")
		shas = append(shas, run("rev-parse", "HEAD"))
	}
	return shas
}

// build-vm-source.sh archives the commits that its caller passes, not the HEAD of the clones or a pin of its own.
func TestBuildVMSourceUsesTheCallersCommits(t *testing.T) {
	for _, tool := range []string{"bash", "git", "python3", "shasum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
	dir := t.TempDir()
	replace := "// Use the Core revision pinned by the deps/vmctl submodule for checkout builds.\n" +
		"// Device package builds through vm use its embedded SDK.\nreplace github.com/NVIDIA/vmctl => ../../deps/vmctl\n"
	devices := map[string]string{"devices/rshim/marker": "first"}
	for _, device := range []string{"mlx5", "power_reset_controller", "rshim"} {
		devices["devices/"+device+"/go.mod"] = "module github.com/NVIDIA/vmctl-library/devices/" + device + "\n\n" + replace
	}
	vmctl := gitRepository(t, filepath.Join(dir, "vmctl"),
		map[string]string{"go.mod": "module github.com/NVIDIA/vmctl\n", "marker": "first"},
		map[string]string{"marker": "second"})
	library := gitRepository(t, filepath.Join(dir, "vmctl-library"), devices, map[string]string{"devices/rshim/marker": "second"})

	script, err := assets.ReadFile("assets/site/build-vm-source.sh")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "build-vm-source.sh")
	if err := os.WriteFile(path, script, 0o755); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "vm-source.tar.gz")
	// The first commit of each repository: neither one is the HEAD of its clone.
	command := exec.Command("bash", path, filepath.Join(dir, "vmctl"), vmctl[0], filepath.Join(dir, "vmctl-library"), library[0], output)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build-vm-source.sh: %v\n%s", err, out)
	}
	files := tarFiles(t, output)
	// The caller names where each commit comes from; main by default.
	for _, want := range []string{"vmctl `" + vmctl[0] + "` (main)", "vmctl-library `" + library[0] + "` (main)"} {
		if !strings.Contains(files["VM-SOURCE.md"], want) {
			t.Errorf("VM-SOURCE.md lacks %q:\n%s", want, files["VM-SOURCE.md"])
		}
	}
	if files["marker"] != "first" || files["devices/rshim/marker"] != "first" {
		t.Errorf("the archive has the markers %q (vmctl) and %q (vmctl-library), want the ones of the first commits",
			files["marker"], files["devices/rshim/marker"])
	}

	command = exec.Command("bash", path, filepath.Join(dir, "vmctl"), vmctl[0], filepath.Join(dir, "vmctl-library"), library[0], output)
	command.Env = append(os.Environ(), "VM_SOURCE_VMCTL_FROM=vmctl_revision", "VM_SOURCE_LIBRARY_FROM=vmctl_library_revision")
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build-vm-source.sh: %v\n%s", err, out)
	}
	if manifest := tarFiles(t, output)["VM-SOURCE.md"]; !strings.Contains(manifest, "` (vmctl_revision)") ||
		!strings.Contains(manifest, "` (vmctl_library_revision)") {
		t.Errorf("VM-SOURCE.md does not name the settings:\n%s", manifest)
	}

	// An abbreviated or symbolic revision is not a pin, nor is the object ID of an annotated tag, although it names a
	// commit. Each is refused for either repository.
	for _, repository := range []string{"vmctl", "vmctl-library"} {
		gitRun(t, filepath.Join(dir, repository), "tag", "-a", "-m", "tag", "v1", "HEAD~1")
		for bad, message := range map[string]string{"HEAD": "full 40-character",
			gitRun(t, filepath.Join(dir, repository), "rev-parse", "v1"): "lacks commit"} {
			revisions := map[string]string{"vmctl": vmctl[0], "vmctl-library": library[0]}
			revisions[repository] = bad
			command = exec.Command("bash", path, filepath.Join(dir, "vmctl"), revisions["vmctl"], filepath.Join(dir, "vmctl-library"),
				revisions["vmctl-library"], output)
			if out, err := command.CombinedOutput(); err == nil || !strings.Contains(string(out), message) {
				t.Errorf("build-vm-source.sh accepted the %s revision %s: %v\n%s", repository, bad, err, out)
			}
		}
	}
}

// build_vm_source fetches a vmctl or vmctl-library commit that no branch or tag reaches, such as a pull request head,
// by its SHA.
func TestBuildVMSourceFetchesUnreachableCommits(t *testing.T) {
	h, library := revisionHarness(t)
	if _, err := exec.LookPath("shasum"); err != nil {
		t.Skip("shasum is unavailable")
	}
	script, err := assets.ReadFile("assets/site/build-vm-source.sh")
	if err != nil {
		t.Fatal(err)
	}
	h.write(filepath.Join(h.root, "assets/site/build-vm-source.sh"), string(script))
	replace := "// Use the Core revision pinned by the deps/vmctl submodule for checkout builds.\n" +
		"// Device package builds through vm use its embedded SDK.\nreplace github.com/NVIDIA/vmctl => ../../deps/vmctl\n"
	devices := map[string]string{}
	for _, device := range []string{"mlx5", "power_reset_controller", "rshim"} {
		devices["devices/"+device+"/go.mod"] = "module github.com/NVIDIA/vmctl-library/devices/" + device + "\n\n" + replace
	}
	dir := t.TempDir()
	heads := map[string]string{}
	for repository, files := range map[string]map[string]string{
		"vmctl":         {"go.mod": "module github.com/NVIDIA/vmctl\n", "marker": "main"},
		"vmctl-library": devices,
	} {
		path := filepath.Join(dir, repository)
		gitRepository(t, path, files)
		// A pull request head: a commit that only refs/pull/1/head reaches. A clone does not fetch that ref.
		gitRun(t, path, "checkout", "-q", "-b", "pull")
		gitRun(t, path, "commit", "-q", "--allow-empty", "-m", "pull request")
		heads[repository] = gitRun(t, path, "rev-parse", "HEAD")
		gitRun(t, path, "update-ref", "refs/pull/1/head", "HEAD")
		gitRun(t, path, "checkout", "-q", "-")
		gitRun(t, path, "branch", "-q", "-D", "pull")
		gitRun(t, path, "config", "uploadpack.allowReachableSHA1InWant", "true")
	}
	// file:// clones over the transport, as from a server: a local path would copy the unreachable commit too.
	out, err := runFunctions(t, h, library, `build_vm_source "$OUTPUT"`, "OUTPUT="+filepath.Join(dir, "vm-source.tar.gz"),
		"HOME="+dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"DSX_SITE_VMCTL_REPOSITORY=file://"+filepath.Join(dir, "vmctl"), "DSX_SITE_VMCTL_REVISION="+heads["vmctl"],
		"DSX_SITE_VMCTL_LIBRARY_REPOSITORY=file://"+filepath.Join(dir, "vmctl-library"),
		"DSX_SITE_VMCTL_LIBRARY_REVISION="+heads["vmctl-library"])
	if err != nil {
		t.Fatalf("build_vm_source: %v\n%s", err, out)
	}
	manifest := tarFiles(t, filepath.Join(dir, "vm-source.tar.gz"))["VM-SOURCE.md"]
	for _, want := range []string{"vmctl `" + heads["vmctl"] + "` (vmctl_revision)",
		"vmctl-library `" + heads["vmctl-library"] + "` (vmctl_library_revision)"} {
		if !strings.Contains(manifest, want) {
			t.Errorf("VM-SOURCE.md lacks %q:\n%s", want, manifest)
		}
	}
}

// tarFiles returns the files of a tar.gz archive on disk by name, with archiveFiles.
func tarFiles(t *testing.T, name string) map[string]string {
	t.Helper()
	archive, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for path, file := range archiveFiles(t, archive) {
		files[path] = string(file.content)
	}
	return files
}

// The BMC shim the site builds is vmctl's. A vmctl-library commit that has the board power commands gives them to it,
// with its board power controller: board_power.go as it is, and the three places in client.go that reach it. Any
// other pair of commits gives the archive it gave before, and a shim the commands do not fit fails the build.
func TestBuildVMSourceGivesTheShimTheLibrarysBoardPowerCommands(t *testing.T) {
	for _, tool := range []string{"bash", "git", "python3", "shasum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
	dir := t.TempDir()
	replace := "// Use the Core revision pinned by the deps/vmctl submodule for checkout builds.\n" +
		"// Device package builds through vm use its embedded SDK.\nreplace github.com/NVIDIA/vmctl => ../../deps/vmctl\n"
	devices := map[string]string{}
	for _, device := range []string{"mlx5", "power_reset_controller", "rshim"} {
		devices["devices/"+device+"/go.mod"] = "module github.com/NVIDIA/vmctl-library/devices/" + device + "\n\n" + replace
	}
	const shim = "library/bmc/shims/virsh/internal/"
	// vmctl's client.go, reduced to the three places the commands go to.
	client := "package virsh\n\ntype command struct {\n\tverboseReset    bool\n}\n\n" +
		"func (c Client) Run(ctx context.Context, arguments []string) (stdout string, returnErr error) {\n" +
		"\tcommand, err := parseCommand(arguments)\n\tif err != nil {\n\t\treturn \"\", err\n\t}\n\treturn \"\", nil\n}\n\n" +
		"func parseCommand(arguments []string) (command, error) {\n" +
		"\trequest := powerRequest{Operation: \"apply\"}\n\tswitch remaining[0] {\n\tcase \"start\":\n\t}\n}\n"
	vmctl := gitRepository(t, filepath.Join(dir, "vmctl"),
		map[string]string{"go.mod": "module github.com/NVIDIA/vmctl\n", shim + "client.go": client},
		// A shim of another layout: the switch is gone.
		map[string]string{shim + "client.go": strings.Replace(client, "\tswitch remaining[0] {\n", "\tswitch name {\n", 1)},
		// A vmctl that has the commands itself.
		map[string]string{shim + "client.go": client, shim + "board_power.go": "package virsh // vmctl's own\n"})
	library := gitRepository(t, filepath.Join(dir, "vmctl-library"), devices, map[string]string{
		"devices/board_power_controller/go.mod": "module github.com/NVIDIA/vmctl/devices/board_power_controller\n\n" + replace,
		shim + "board_power.go":                 "package virsh // the library's\n",
		// The library's own client.go is not what the site builds.
		shim + "client.go": "package virsh // the library's shim\n",
	})
	script, err := assets.ReadFile("assets/site/build-vm-source.sh")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "build-vm-source.sh")
	if err := os.WriteFile(path, script, 0o755); err != nil {
		t.Fatal(err)
	}
	build := func(vmctlCommit, libraryCommit string) (map[string]string, string, error) {
		output := filepath.Join(dir, "vm-source.tar.gz")
		_ = os.Remove(output)
		out, err := exec.Command("bash", path, filepath.Join(dir, "vmctl"), vmctlCommit, filepath.Join(dir, "vmctl-library"),
			libraryCommit, output).CombinedOutput()
		if err != nil {
			return nil, string(out), err
		}
		return tarFiles(t, output), string(out), nil
	}

	// A library commit without the commands or the device: the shim is vmctl's, and neither is in the archive.
	files, out, err := build(vmctl[0], library[0])
	if err != nil {
		t.Fatalf("build-vm-source.sh: %v\n%s", err, out)
	}
	if files[shim+"client.go"] != client || files[shim+"board_power.go"] != "" ||
		files["devices/board_power_controller/go.mod"] != "" || strings.Contains(files["VM-SOURCE.md"], "board") {
		t.Errorf("a vmctl-library commit without board power changed the archive:\n%s", files["VM-SOURCE.md"])
	}

	// A library commit with them: the device, the library's board_power.go and the three places in vmctl's client.go.
	files, out, err = build(vmctl[0], library[1])
	if err != nil {
		t.Fatalf("build-vm-source.sh: %v\n%s", err, out)
	}
	if got := files["devices/board_power_controller/go.mod"]; !strings.Contains(got, "replace github.com/NVIDIA/vmctl => ../..\n") {
		t.Errorf("the board power controller is not in the archive against this tree:\n%s", got)
	}
	if files[shim+"board_power.go"] != "package virsh // the library's\n" {
		t.Errorf("board_power.go is %q, want the library's", files[shim+"board_power.go"])
	}
	want := strings.NewReplacer(
		"type command struct {\n", "type command struct {\n\tboardCommand    uint32\n",
		"\t\treturn \"\", err\n\t}\n", "\t\treturn \"\", err\n\t}\n\tif command.boardCommand != 0 {\n"+
			"\t\treturn \"\", runBoardCommand(ctx, command.boardCommand)\n\t}\n",
		"\tswitch remaining[0] {\n", "\tswitch remaining[0] {\n\tcase \"board-full-power-cycle\":\n"+
			"\t\treturn command{boardCommand: boardCycle}, nil\n\tcase \"board-prepare-host-reset\":\n"+
			"\t\treturn command{boardCommand: boardPrepareReset}, nil\n").Replace(client)
	if files[shim+"client.go"] != want {
		t.Errorf("client.go with the board power commands:\n%s\nwant:\n%s", files[shim+"client.go"], want)
	}
	if !strings.Contains(files["VM-SOURCE.md"], "the board power commands") ||
		!strings.Contains(files["VM-SOURCE.md"], "board_power_controller from vmctl-library `"+library[1]+"`") {
		t.Errorf("VM-SOURCE.md does not name the board power parts:\n%s", files["VM-SOURCE.md"])
	}

	// A shim the three places do not fit fails the build; it does not ship a shim without the commands.
	if _, out, err = build(vmctl[1], library[1]); err == nil || !strings.Contains(out, "does not take the board power commands") {
		t.Errorf("build-vm-source.sh accepted a BMC shim of another layout: %v\n%s", err, out)
	}
	// A vmctl that has the commands keeps its own shim.
	files, out, err = build(vmctl[2], library[1])
	if err != nil {
		t.Fatalf("build-vm-source.sh: %v\n%s", err, out)
	}
	if files[shim+"board_power.go"] != "package virsh // vmctl's own\n" || files[shim+"client.go"] != client ||
		strings.Contains(files["VM-SOURCE.md"], "the board power commands") {
		t.Errorf("a vmctl with its own board power commands got the library's:\n%s", files["VM-SOURCE.md"])
	}
}
