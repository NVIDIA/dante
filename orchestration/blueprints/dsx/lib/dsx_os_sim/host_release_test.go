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

// The host's Ubuntu codename selects the snapshot, the apt suites and the two package locks; other releases and
// non-Ubuntu systems with an Ubuntu codename fail before apt changes anything.
func TestOuterReleaseSelectsSnapshotAndLocks(t *testing.T) {
	h, library := revisionHarness(t)
	assetsDir := filepath.Join(h.root, "assets/site")
	for _, test := range []struct {
		codename, snapshot, lock, baremetalLock string
	}{
		{"jammy", "20261022T000000Z", "ubuntu-outer.packages", "ubuntu-outer-baremetal.packages"},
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
	for _, release := range [][2]string{{"ubuntu", "focal"}, {"ubuntu", "plucky"}, {"ubuntu", ""}, {"debian", "bookworm"},
		{"pop", "noble"}, {"linuxmint", "jammy"}, {"", "noble"}} {
		out, err := runFunctions(t, h, library, `select_outer_release "`+release[0]+`" "`+release[1]+`"; echo selected`)
		if err == nil || strings.Contains(out, "selected") ||
			!strings.Contains(out, "dsx-site needs Ubuntu 22.04 (jammy) or 24.04 (noble)") {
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
	for _, release := range []struct{ file, curl string }{{"ubuntu-outer.packages", "libcurl4"},
		{"ubuntu-outer-noble.packages", "libcurl4t64"}} {
		lock := readLock(t, release.file)
		for _, names := range append(sources, []string{"curl", release.curl}) {
			for _, name := range names {
				if lock[name] == "" {
					t.Errorf("%s lacks %s", release.file, name)
				} else if lock[name] != lock[names[0]] {
					t.Errorf("%s pins %s=%s but %s=%s", release.file, name, lock[name], names[0], lock[names[0]])
				}
			}
		}
	}
}

// stage_host_prerequisites installs a release's two locks together, so a package must be in only one of them.
func TestOuterLocksDoNotOverlap(t *testing.T) {
	for lockName, baremetalName := range map[string]string{"ubuntu-outer.packages": "ubuntu-outer-baremetal.packages",
		"ubuntu-outer-noble.packages": "ubuntu-outer-baremetal-noble.packages"} {
		lock := readLock(t, lockName)
		for name := range readLock(t, baremetalName) {
			if _, ok := lock[name]; ok {
				t.Errorf("%s and %s both pin %s", lockName, baremetalName, name)
			}
		}
	}
}

// The noble locks pin the jammy locks' packages under their noble names, plus apparmor (the AppArmor 4.0 policy ABI).
func TestNobleLocksPinTheJammyPackages(t *testing.T) {
	renamed := map[string]string{"libcurl4": "libcurl4t64", "libusbredirparser1": "libusbredirparser1t64"}
	added := map[string]bool{"apparmor": true}
	for jammyName, nobleName := range map[string]string{"ubuntu-outer.packages": "ubuntu-outer-noble.packages",
		"ubuntu-outer-baremetal.packages": "ubuntu-outer-baremetal-noble.packages"} {
		jammy, noble := readLock(t, jammyName), readLock(t, nobleName)
		for name, version := range jammy {
			if strings.Contains(version, "24.04") {
				t.Errorf("%s pins %s=%s, a noble version", jammyName, name, version)
			}
			if target, ok := renamed[name]; ok {
				name = target
			}
			if _, ok := noble[name]; !ok {
				t.Errorf("%s lacks %s", nobleName, name)
			}
		}
		for name, version := range noble {
			if strings.Contains(version, "22.04") {
				t.Errorf("%s pins %s=%s, a jammy version", nobleName, name, version)
			}
			if added[name] {
				continue
			}
			jammyName := name
			for old, target := range renamed {
				if target == name {
					jammyName = old
				}
			}
			if _, ok := jammy[jammyName]; !ok {
				t.Errorf("%s pins %s, which the jammy lock does not", nobleName, name)
			}
		}
	}
	if _, ok := readLock(t, "ubuntu-outer-noble.packages")["apparmor"]; !ok {
		t.Error("ubuntu-outer-noble.packages lacks apparmor")
	}
}

// validate-host.sh accepts Ubuntu 22.04 and 24.04 for a native dsx-site, and any Ubuntu from 22.04 in container mode.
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
	release := func(id, version, codename string) string {
		return "ID=" + id + "\nVERSION_ID=\"" + version + "\"\nVERSION_CODENAME=" + codename + "\nPRETTY_NAME=\"" + id + " " + version + "\"\n"
	}
	for _, test := range []struct {
		release, container, want string
	}{
		{release("ubuntu", "22.04", "jammy"), "false", check("PASS", "ubuntu 22.04")},
		{release("ubuntu", "24.04", "noble"), "false", check("PASS", "ubuntu 24.04")},
		{release("ubuntu", "20.04", "focal"), "false",
			check("FAIL", "need Ubuntu 22.04 or 24.04, found ubuntu 20.04 (or enable host_container)")},
		{release("ubuntu", "25.04", "plucky"), "false", check("FAIL", "need Ubuntu 22.04 or 24.04, found ubuntu 25.04 (or enable host_container)")},
		{release("debian", "12", "bookworm"), "false", check("FAIL", "need Ubuntu 22.04 or 24.04, found debian 12 (or enable host_container)")},
		// Container mode is unchanged: the host only needs Ubuntu 22.04 or later.
		{release("ubuntu", "24.04", "noble"), "true", check("PASS", "ubuntu 24.04 (dsx-site runs in an Ubuntu 22.04 container)")},
		{release("ubuntu", "20.04", "focal"), "true", check("FAIL", "need Ubuntu 22.04 or later, found ubuntu 20.04")},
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
}
