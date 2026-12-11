// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Ubuntu 24.04 (noble) selects the snapshot, the apt suites and the two package locks; other releases, Ubuntu 22.04
// (jammy) among them, and non-Ubuntu systems with an Ubuntu codename fail before apt changes anything.
func TestOuterReleaseSelectsSnapshotAndLocks(t *testing.T) {
	h, library := revisionHarness(t)
	assetsDir := filepath.Join(h.root, "assets/site")
	for _, test := range []struct {
		codename, snapshot, lock, baremetalLock string
	}{
		{"noble", "20261201T000000Z", "ubuntu-outer-noble.packages", "ubuntu-outer-baremetal-noble.packages"},
	} {
		snippet := `select_outer_release ubuntu "$1"; printf '%s\n' "$OUTER_SNAPSHOT" "$OUTER_PACKAGE_LOCK" "$OUTER_BAREMETAL_LOCK"; ` +
			`outer_apt_sources "$1"`
		out, err := runFunctions(t, h, library, "set -- "+test.codename+"\n"+snippet)
		if err != nil {
			t.Fatalf("%s: %v\n%s", test.codename, err, out)
		}
		want := strings.Join([]string{test.snapshot, filepath.Join(assetsDir, test.lock), filepath.Join(assetsDir, test.baremetalLock),
			"Types: deb",
			"URIs: https://snapshot.ubuntu.com/ubuntu/" + test.snapshot + "/",
			"Suites: " + test.codename + " " + test.codename + "-updates " + test.codename + "-security",
			"Components: main universe restricted multiverse",
			"Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg", ""}, "\n")
		if out != want {
			t.Errorf("%s: got\n%s\nwant\n%s", test.codename, out, want)
		}
		for _, lock := range []string{test.lock, test.baremetalLock} {
			if _, err := assets.ReadFile("assets/site/" + lock); err != nil {
				t.Errorf("%s: the archive lacks %s: %v", test.codename, lock, err)
			}
		}
	}
	for _, release := range [][2]string{{"ubuntu", "jammy"}, {"ubuntu", "focal"}, {"ubuntu", "plucky"}, {"ubuntu", ""},
		{"debian", "bookworm"}, {"pop", "noble"}, {"linuxmint", "jammy"}, {"", "noble"}} {
		out, err := runFunctions(t, h, library, `select_outer_release "`+release[0]+`" "`+release[1]+`"; echo selected`)
		if err == nil || strings.Contains(out, "selected") ||
			!strings.Contains(out, "dsx-site needs Ubuntu 24.04 (noble)") {
			t.Errorf("%q: select_outer_release accepted the release: %v\n%s", release, err, out)
		}
	}
}

func readLock(t *testing.T, file string) map[string]string {
	t.Helper()
	content, err := assets.ReadFile("assets/site/" + file)
	if err != nil {
		t.Fatal(err)
	}
	// The entry format that stage_host_prerequisites accepts.
	entry := regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*=[A-Za-z0-9][A-Za-z0-9.+:~_-]*$`)
	lock := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
		if !entry.MatchString(line) {
			t.Fatalf("%s: invalid entry %q", file, line)
		}
		name, version, _ := strings.Cut(line, "=")
		if _, ok := lock[name]; ok {
			t.Fatalf("%s: %s is pinned twice", file, name)
		}
		lock[name] = version
	}
	return lock
}

// Packages built from one source must be pinned at one version, or apt cannot install the lock.
func TestOuterLocksPinOneVersionPerSource(t *testing.T) {
	sources := [][]string{
		{"openssh-client", "openssh-server", "openssh-sftp-server"},
		{"qemu-system-arm", "qemu-system-x86", "qemu-user-binfmt", "qemu-utils"},
		{"ovmf", "qemu-efi-aarch64"},
		{"ipxe", "ipxe-qemu"},
		{"swtpm", "swtpm-tools"},
	}
	const file = "ubuntu-outer-noble.packages"
	lock := readLock(t, file)
	for _, names := range append(sources, []string{"curl", "libcurl4t64"}) {
		for _, name := range names {
			if lock[name] == "" {
				t.Errorf("%s lacks %s", file, name)
			} else if lock[name] != lock[names[0]] {
				t.Errorf("%s pins %s=%s but %s=%s", file, name, lock[name], names[0], lock[names[0]])
			}
		}
	}
}

// stage_host_prerequisites installs the two locks together, so a package must be in only one of them.
func TestOuterLocksDoNotOverlap(t *testing.T) {
	lock := readLock(t, "ubuntu-outer-noble.packages")
	for name := range readLock(t, "ubuntu-outer-baremetal-noble.packages") {
		if _, ok := lock[name]; ok {
			t.Errorf("ubuntu-outer-noble.packages and ubuntu-outer-baremetal-noble.packages both pin %s", name)
		}
	}
}

// The host locks are Ubuntu 24.04 locks only: no 22.04 lock is left in the assets, no pin is a 22.04 version, and the
// noble lock has apparmor (the AppArmor 4.0 policy ABI).
func TestOuterLocksAreNobleOnly(t *testing.T) {
	for _, name := range []string{"ubuntu-outer.packages", "ubuntu-outer-baremetal.packages"} {
		if _, err := assets.ReadFile("assets/site/" + name); err == nil {
			t.Errorf("the assets still carry the Ubuntu 22.04 lock %s", name)
		}
	}
	for _, file := range []string{"ubuntu-outer-noble.packages", "ubuntu-outer-baremetal-noble.packages"} {
		for name, version := range readLock(t, file) {
			if strings.Contains(version, "22.04") {
				t.Errorf("%s pins %s=%s, a jammy version", file, name, version)
			}
		}
	}
	if _, ok := readLock(t, "ubuntu-outer-noble.packages")["apparmor"]; !ok {
		t.Error("ubuntu-outer-noble.packages lacks apparmor")
	}
}

// validate-host.sh accepts only Ubuntu 24.04 for a native dsx-site, and Ubuntu 24.04 or later in container mode. An
// Ubuntu 22.04 host fails in both modes.
func TestValidateHostOSCheck(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	realDpkg, err := exec.LookPath("dpkg")
	if err != nil {
		t.Skip("dpkg is unavailable")
	}
	dir := t.TempDir()
	stubs := filepath.Join(dir, "stubs")
	if err := os.MkdirAll(stubs, 0o755); err != nil {
		t.Fatal(err)
	}
	osRelease := filepath.Join(dir, "os-release")
	script, err := assets.ReadFile("assets/validate-host.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(script, []byte(". /etc/os-release\n")) {
		t.Fatal("validate-host.sh no longer reads /etc/os-release")
	}
	script = bytes.Replace(script, []byte(". /etc/os-release\n"), []byte(". "+osRelease+"\n"), 1)
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "validate-host.sh"), string(script))
	// The host commands that change or probe the machine; dpkg reports an arm64 host and compares versions.
	write(filepath.Join(stubs, "dpkg"), "#!/bin/sh\n[ \"$1\" = --print-architecture ] && { echo arm64; exit 0; }\nexec "+realDpkg+" \"$@\"\n")
	for _, name := range []string{"modprobe", "dmesg", "docker", "aa-status", "sysctl"} {
		write(filepath.Join(stubs, name), "#!/bin/sh\nexit 1\n")
	}
	// One report line, as validate-host.sh prints it.
	check := func(result, detail string) string { return fmt.Sprintf("%s %-22s %s", result, "os", detail) }
	nativeOS := func(found string) string {
		return "need Ubuntu 24.04 (noble), found " + found + " (on a later Ubuntu release, enable host_container)"
	}
	release := func(id, version, codename string) string {
		return "ID=" + id + "\nVERSION_ID=\"" + version + "\"\nVERSION_CODENAME=" + codename + "\nPRETTY_NAME=\"" + id + " " + version + "\"\n"
	}
	for _, test := range []struct {
		release, container, want string
	}{
		{release("ubuntu", "24.04", "noble"), "false", check("PASS", "ubuntu 24.04")},
		{release("ubuntu", "22.04", "jammy"), "false", check("FAIL", nativeOS("ubuntu 22.04"))},
		{release("ubuntu", "20.04", "focal"), "false", check("FAIL", nativeOS("ubuntu 20.04"))},
		{release("ubuntu", "25.04", "plucky"), "false", check("FAIL", nativeOS("ubuntu 25.04"))},
		{release("debian", "12", "bookworm"), "false", check("FAIL", nativeOS("debian 12"))},
		{release("pop", "24.04", "noble"), "false", check("FAIL", nativeOS("pop 24.04"))},
		// In container mode the host needs Ubuntu 24.04 or later; the container is Ubuntu 24.04.
		{release("ubuntu", "24.04", "noble"), "true", check("PASS", "ubuntu 24.04 (dsx-site runs in an Ubuntu 24.04 container)")},
		{release("ubuntu", "25.04", "plucky"), "true", check("PASS", "ubuntu 25.04 (dsx-site runs in an Ubuntu 24.04 container)")},
		{release("ubuntu", "22.04", "jammy"), "true", check("FAIL", "need Ubuntu 24.04 or later, found ubuntu 22.04")},
		{release("ubuntu", "20.04", "focal"), "true", check("FAIL", "need Ubuntu 24.04 or later, found ubuntu 20.04")},
	} {
		write(osRelease, test.release)
		command := exec.Command(bash, filepath.Join(dir, "validate-host.sh"))
		command.Env = []string{"PATH=" + stubs + ":" + os.Getenv("PATH"), "DSX_SITE_CONTAINER=" + test.container,
			"DSX_SITE_WORK_DIR=" + filepath.Join(dir, "work"), "DSX_SITE_OPERATOR=dsx-site-test-operator"}
		out, _ := command.CombinedOutput()
		var line string
		for _, l := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(l, "PASS os ") || strings.HasPrefix(l, "FAIL os ") {
				line = l
			}
		}
		if line != test.want {
			t.Errorf("%q container=%s: os line %q, want %q\n%s", test.release, test.container, line, test.want, out)
		}
	}
	// With fix: true, a host whose OS dsx-site does not support is not changed: no package, user, group or device
	// setting is applied after the failed os check.
	changes := filepath.Join(dir, "changes")
	for _, name := range []string{"apt-get", "useradd", "usermod", "chgrp", "chmod", "systemctl", "aa-complain"} {
		write(filepath.Join(stubs, name), "#!/bin/sh\necho \"$0 $*\" >>"+changes+"\nexit 0\n")
	}
	for _, container := range []string{"false", "true"} {
		write(osRelease, release("ubuntu", "22.04", "jammy"))
		command := exec.Command(bash, filepath.Join(dir, "validate-host.sh"))
		command.Env = []string{"PATH=" + stubs + ":" + os.Getenv("PATH"), "DSX_SITE_CONTAINER=" + container, "DSX_SITE_FIX=true",
			"DSX_SITE_WORK_DIR=" + filepath.Join(dir, "work"), "DSX_SITE_OPERATOR=dsx-site-test-operator"}
		out, err := command.CombinedOutput()
		if err == nil {
			t.Errorf("container=%s: an Ubuntu 22.04 host passed with fix: true\n%s", container, out)
		}
		if !strings.Contains(string(out), "the host OS is not supported: no setting is changed") {
			t.Errorf("container=%s: no note that the fixes were skipped\n%s", container, out)
		}
		if made, err := os.ReadFile(changes); err == nil && len(made) > 0 {
			t.Errorf("container=%s: fix: true changed an unsupported host:\n%s", container, made)
		}
	}
}

// host-container.sh start refuses a host older than Ubuntu 24.04 before it touches Docker: in the container,
// host_prerequisites would see the container's Ubuntu 24.04, not the host's release.
func TestHostContainerChecksTheHostRelease(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	if _, err := exec.LookPath("dpkg"); err != nil {
		t.Skip("dpkg is unavailable")
	}
	dir := t.TempDir()
	stubs := filepath.Join(dir, "stubs")
	if err := os.MkdirAll(stubs, 0o755); err != nil {
		t.Fatal(err)
	}
	osRelease := filepath.Join(dir, "os-release")
	script, err := assets.ReadFile("assets/host-container/host-container.sh")
	if err != nil {
		t.Fatal(err)
	}
	const line = "readonly OS_RELEASE=/etc/os-release\n"
	if !bytes.Contains(script, []byte(line)) {
		t.Fatal("host-container.sh no longer reads /etc/os-release")
	}
	script = bytes.Replace(script, []byte(line), []byte("readonly OS_RELEASE="+osRelease+"\n"), 1)
	if err := os.WriteFile(filepath.Join(dir, "host-container.sh"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(dir, "docker-calls")
	for name, body := range map[string]string{"docker": "echo \"$*\" >>" + calls + "\nexit 1", "modprobe": "exit 0"} {
		if err := os.WriteFile(filepath.Join(stubs, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		id, version string
		allowed     bool
	}{
		{"ubuntu", "22.04", false},
		{"ubuntu", "20.04", false},
		{"debian", "12", false},
		{"ubuntu", "24.04", true},
		{"ubuntu", "25.04", true},
	} {
		_ = os.Remove(calls)
		release := "NAME=Linux\nID=" + test.id + "\nVERSION_ID=\"" + test.version + "\"\nPRETTY_NAME=\"" + test.id + " " + test.version + "\"\n"
		if err := os.WriteFile(osRelease, []byte(release), 0o644); err != nil {
			t.Fatal(err)
		}
		command := exec.Command(bash, filepath.Join(dir, "host-container.sh"), "start")
		command.Env = []string{"PATH=" + stubs + ":" + os.Getenv("PATH"), "DSX_SITE_WORK_DIR=" + filepath.Join(dir, "work")}
		out, _ := command.CombinedOutput()
		refused := strings.Contains(string(out), "the host container needs an Ubuntu 24.04 or later host")
		_, err := os.Stat(calls)
		if refused == test.allowed || (err == nil) != test.allowed {
			t.Errorf("%s %s: refused=%t, Docker called=%t, want allowed=%t\n%s", test.id, test.version, refused, err == nil, test.allowed, out)
		}
	}
}
