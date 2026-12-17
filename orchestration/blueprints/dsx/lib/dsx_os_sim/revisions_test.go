// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
)

const (
	pinnedVmctl    = "6cd8f106de1c65d39f05c1862e44fd1a0f469d61"
	pinnedLibrary  = "43e37c16142d4dc7a97b675511533e252aaf20c2"
	pinnedInfraSim = "6860b1dfcea28878cc983a362fab330982d43138"
	// The infrasim_builder snapshot of package-snapshots.json: the lock commit's commit time.
	pinnedBuilderSnapshot = "20261211T050445Z"
	pinnedQemuBuildID     = "07dc07c51707ca5c4b6ea0588d30a6826e2db3f5f79aa11b27438688919f725c"
	otherVmctl            = "238470b4dae2e52416ffab948fcaef27b1196938"
	otherLibrary          = "87b00865735ab000a77629afb03ece0ce37744ed"
	otherInfraSim         = "eab6b5a188ac1a9f967154b43b1b9ac8aa1de05a"
	otherQemuBuildID      = "abababababababababababababababababababababababababababababababab"
)

// revisionHarness runs functions of the embedded dsx-site.sh (the script without its final `main "$@"`) against
// stubbed host commands. vm reports the native QEMU build ID in VM_BUILD_ID, as `vm host setup` prints it. vmctl's
// native QEMU and Go roots are directories of the test, so the host's installed builds do not matter.
func revisionHarness(t *testing.T) (*destroyHarness, string) {
	t.Helper()
	for _, tool := range []string{"python3", "sha256sum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
	h := newDestroyHarness(t, "exit 0\n")
	for _, name := range []string{"site/native-devices-arm64.lock.json", "site/rack-sim/stratumsim-arm64.lock.json",
		"site/package-snapshots.json"} {
		content, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(h.root, "assets", name)), 0o755); err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(h.root, "assets", name), string(content))
	}
	for _, dir := range []string{"work/dsx-site/catalog", "work/dsx-site/source/dante-vm/build/bin"} {
		if err := os.MkdirAll(filepath.Join(h.root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// sudo runs its command as the test user: after "as_operator" for as_operator, and after -n otherwise.
	h.write(filepath.Join(h.stubs, "sudo"), "#!/bin/bash\nif [[ \" $* \" == *' as_operator '* ]]; then\n"+
		"  while [[ $1 != as_operator ]]; do shift; done\n  shift\nfi\n[[ $1 == -n ]] && shift\nexec \"$@\"\n")
	h.write(filepath.Join(h.root, "work/dsx-site/source/dante-vm/build/bin/vm"),
		"#!/bin/sh\necho \"Native QEMU: /usr/local/lib/vm/qemu (build $VM_BUILD_ID)\"\n")
	script, err := os.ReadFile(filepath.Join(h.root, "assets/dsx-site.sh"))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.TrimSuffix(strings.TrimRight(string(script), "\n"), `main "$@"`)
	if body == strings.TrimRight(string(script), "\n") {
		t.Fatal(`dsx-site.sh no longer ends with main "$@"`)
	}
	for name, dir := range map[string]string{"VM_NATIVE_QEMU_ROOT=/usr/local/lib/vm/qemu": "qemu", "VM_GO_ROOT=/usr/local/lib/vm/go": "go"} {
		if !strings.Contains(body, "readonly "+name+"\n") {
			t.Fatalf("dsx-site.sh no longer sets %s", name)
		}
		body = strings.Replace(body, "readonly "+name+"\n", "readonly "+strings.SplitN(name, "=", 2)[0]+"="+filepath.Join(h.root, dir)+"\n", 1)
	}
	library := filepath.Join(h.root, "assets/dsx-site-functions.sh")
	h.write(library, body)
	return h, library
}

// runFunctions sources the dsx-site.sh functions and runs snippet with the harness environment and env.
func runFunctions(t *testing.T, h *destroyHarness, library, snippet string, env ...string) (string, error) {
	t.Helper()
	command := exec.Command("bash", "-c", "set -euo pipefail; source \"$1\"\n"+snippet, "test", library)
	command.Env = append([]string{
		"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
		"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
		"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
		"DSX_SITE_OPERATOR=operator",
	}, env...)
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	err := command.Run()
	return output.String(), err
}

// The revision settings select what each source stage fetches: the commits the VM source is built from, and the
// catalog tags of the VM source, the native-device inputs and the InfraSim image. A pin keeps its tag, also when a
// setting names it; another commit is named in full, so commits with the same prefix never share a tag.
func TestSourceRevisionsSelectCommitsAndCatalogTags(t *testing.T) {
	site := readAsset(t, "assets/dsx-site.sh")
	sourceDigest := readonlyValue(t, site, "dsx-site.sh", "VM_SOURCE_SHA256", "[0-9a-f]{64}")
	// Each catalog lookup prints its name, tag and build arguments, then ends its subshell.
	const snippet = `catalog_get() { printf 'catalog %s %s %s\n' "$1" "$2" "${*:4}"; exit 0; }
( stage_source )
( stage_native_devices )
( fetch_native_input mlx5OptionRom "$STATE/rom" )
( fetch_native_input rshimLoader "$STATE/loader" )
( load_stratumsim "$ASSETS/rack-sim/stratumsim-arm64.lock.json" InfraSim )
# build_vm_source hands its commits to build-vm-source.sh.
build_vm_source "$STATE/vm-source.tar.gz"
cat "$STATE/vm-source-arguments"
`
	samePrefix := otherVmctl[:12] + strings.Repeat("0", 28)
	for _, test := range []struct {
		name                       string
		env                        []string
		vmctl, library             string // the commits given to build-vm-source.sh
		vmctlTag, libraryTag, qemu string
		infraSim, infraSimImage    string
	}{
		{"empty settings keep the pins", nil, pinnedVmctl, pinnedLibrary, "6cd8f106de1c", "43e37c16142d", pinnedQemuBuildID,
			pinnedInfraSim, "localhost/stratumsim:6860b1df"},
		{"settings that name the pins keep the pins' tags",
			[]string{"DSX_SITE_VMCTL_REVISION=" + pinnedVmctl, "DSX_SITE_VMCTL_LIBRARY_REVISION=" + pinnedLibrary,
				"DSX_SITE_INFRASIM_COMMIT=" + pinnedInfraSim},
			pinnedVmctl, pinnedLibrary, "6cd8f106de1c", "43e37c16142d", pinnedQemuBuildID, pinnedInfraSim, "localhost/stratumsim:6860b1df"},
		{"vmctl only", []string{"DSX_SITE_VMCTL_REVISION=" + otherVmctl},
			otherVmctl, pinnedLibrary, otherVmctl, "43e37c16142d", otherQemuBuildID, pinnedInfraSim, "localhost/stratumsim:6860b1df"},
		{"vmctl with the prefix of another commit", []string{"DSX_SITE_VMCTL_REVISION=" + samePrefix},
			samePrefix, pinnedLibrary, samePrefix, "43e37c16142d", otherQemuBuildID, pinnedInfraSim, "localhost/stratumsim:6860b1df"},
		{"vmctl-library only", []string{"DSX_SITE_VMCTL_LIBRARY_REVISION=" + otherLibrary},
			pinnedVmctl, otherLibrary, "6cd8f106de1c", otherLibrary, pinnedQemuBuildID, pinnedInfraSim, "localhost/stratumsim:6860b1df"},
		{"all settings",
			[]string{"DSX_SITE_VMCTL_REVISION=" + otherVmctl, "DSX_SITE_VMCTL_LIBRARY_REVISION=" + otherLibrary,
				"DSX_SITE_INFRASIM_COMMIT=" + otherInfraSim},
			otherVmctl, otherLibrary, otherVmctl, otherLibrary, otherQemuBuildID, otherInfraSim, "localhost/stratumsim:" + otherInfraSim},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, library := revisionHarness(t)
			// git clone makes the clone directory and names its origin in it; build-vm-source.sh records the origins of
			// the clones it gets and the commits.
			h.write(filepath.Join(h.stubs, "git"), "#!/bin/bash\n[[ $1 == clone ]] && mkdir -p \"$4\" && echo \"$3\" >\"$4/origin\"\nexit 0\n")
			h.write(filepath.Join(h.root, "assets/site/build-vm-source.sh"),
				"printf 'build-vm-source %s %s %s %s %s %s\\n' \"$(<\"$1/origin\")\" \"$2\" \"$(<\"$3/origin\")\" \"$4\" "+
					"\"$VM_SOURCE_VMCTL_FROM\" \"$VM_SOURCE_LIBRARY_FROM\" >\"$(dirname \"$5\")/vm-source-arguments\"\ntouch \"$5\"\n")
			h.write(filepath.Join(h.stubs, "podman"), "#!/bin/sh\nexit 1\n")
			// The vm of another vmctl commit reports another native QEMU build.
			out, err := runFunctions(t, h, library, snippet, append([]string{"VM_BUILD_ID=" + test.qemu}, test.env...)...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			sourceTag := "vmctl-" + test.vmctlTag + "-library-" + test.libraryTag
			if test.vmctl == pinnedVmctl && test.library == pinnedLibrary {
				sourceTag += "-sha256-" + sourceDigest
			}
			for _, want := range []string{
				"catalog vm-source " + sourceTag + " build_vm_source",
				"catalog native-nativeQemu " + test.qemu + " build_native_qemu",
				"catalog native-mlx5OptionRom vmctl-library-" + test.libraryTag + " build_mlx5_rom",
				"catalog native-rshimLoader vmctl-library-" + test.libraryTag + " build_rshim_loader",
				"catalog stratumsim " + test.infraSim + " build_stratumsim " + test.infraSim + " " + test.infraSimImage + " " +
					builderSnapshot(test.infraSim),
				"build-vm-source https://github.com/NVIDIA/vmctl.git " + test.vmctl + " https://github.com/NVIDIA/vmctl-library.git " +
					test.library + " " + from(test.vmctl, pinnedVmctl, "vmctl_revision") + " " +
					from(test.library, pinnedLibrary, "vmctl_library_revision"),
			} {
				if !strings.Contains(out, want+"\n") {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
		})
	}
}

// A pinned build names its VM source by the pins and the reference digest, in the catalog and in the local cache, so
// an archive an earlier recipe stored under the pins alone is never picked up for them.
func TestPinnedVMSourceSkipsCacheEntriesWithoutTheExpectedDigest(t *testing.T) {
	site := readAsset(t, "assets/dsx-site.sh")
	h, functions := revisionHarness(t)
	pins := "vmctl-" + pinnedVmctl[:12] + "-library-" + pinnedLibrary[:12]
	digest := readonlyValue(t, site, "dsx-site.sh", "VM_SOURCE_SHA256", "[0-9a-f]{64}")
	catalog := filepath.Join(h.root, "work/dsx-site/catalog")
	h.write(filepath.Join(catalog, "vm-source-"+pins+".tar.gz"), "stale archive\n")
	const snippet = `catalog_get() {
  if [[ -e $3 ]]; then fail "picked up the stale VM source at $3"; fi
  printf 'catalog %s %s %s\n' "$1" "$2" "$3"
  exit 0
}
stage_source`
	// A stock unit builds from the same pins, so it asks for the same archive.
	for _, env := range [][]string{nil, {"DSX_SITE_STOCK_DPU_BMC_UNITS=dh3"}} {
		out, err := runFunctions(t, h, functions, snippet, env...)
		if err != nil {
			t.Fatalf("stage_source with %v: %v\n%s", env, err, out)
		}
		tag := pins + "-sha256-" + digest
		want := "catalog vm-source " + tag + " " + filepath.Join(catalog, "vm-source-"+tag+".tar.gz")
		if !strings.Contains(out, want+"\n") {
			t.Errorf("stage_source output with %v lacks %q:\n%s", env, want, out)
		}
	}
}

// from is the source that VM-SOURCE.md names for a commit: main for the pin, the setting otherwise.
func from(commit, pin, setting string) string {
	if commit == pin {
		return "main"
	}
	return setting
}

// build_stratumsim fetches the commit it builds and names the builder image after it: by 12 characters for the
// lock's build, as before, and in full for an infrasim_commit build.
func TestInfraSimBuildFetchesTheSelectedCommit(t *testing.T) {
	for _, test := range []struct {
		name, commit, builder string
		env                   []string
	}{
		{"lock", pinnedInfraSim, pinnedInfraSim[:12], nil},
		{"infrasim_commit", otherInfraSim, otherInfraSim, []string{"DSX_SITE_INFRASIM_COMMIT=" + otherInfraSim}},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, library := revisionHarness(t)
			calls := filepath.Join(h.root, "calls")
			// git and podman record their calls. git keeps the fetched commit and reports it as HEAD after the checkout
			// of FETCH_HEAD; the builder build fails.
			state := filepath.Join(h.root, "git-")
			h.write(filepath.Join(h.stubs, "git"), "#!/bin/bash\necho \"git $*\" >>"+calls+"\ncase $* in\n"+
				"  *'fetch -q --depth 1 origin '*) echo \"${@: -1}\" >"+state+"fetched ;;\n"+
				"  *'checkout -q --detach FETCH_HEAD') cp "+state+"fetched "+state+"head; echo 'FROM docker.io/library/ubuntu:24.04@sha256:0 AS base' >Dockerfile.infrasim-rust-builder ;;\n"+
				"  *'rev-parse HEAD') cat "+state+"head 2>/dev/null ;;\nesac\nexit 0\n")
			// The builder's base image reports noble, the lock's snapshot release.
			h.write(filepath.Join(h.stubs, "podman"), "#!/bin/bash\necho \"podman $*\" >>"+calls+"\n"+
				"[[ $1 == run ]] && { printf noble; exit 0; }\nexit 1\n")
			bundle := filepath.Join(h.root, "ca-certificates.crt")
			h.write(bundle, "test-ca\n")
			// The test user cannot hand files to another user.
			install, err := exec.LookPath("install")
			if err != nil {
				t.Skip("install is unavailable")
			}
			h.write(filepath.Join(h.stubs, "install"), "#!/bin/bash\nargs=()\nwhile (($#)); do\n"+
				"  case $1 in -o|-g) shift 2 ;; *) args+=(\"$1\"); shift ;; esac\ndone\nexec "+install+" \"${args[@]}\"\n")
			h.write(filepath.Join(h.stubs, "chown"), "#!/bin/sh\nexit 0\n")
			out, err := runFunctions(t, h, library, `load_stratumsim "$ASSETS/rack-sim/stratumsim-arm64.lock.json" InfraSim`,
				append([]string{"DSX_SITE_STRATUM_REPOSITORY=https://git.example.com/stratum.git",
					"DSX_SITE_BUILDER_CA_BUNDLE=" + bundle}, test.env...)...)
			if err == nil || !strings.Contains(out, "the builder image did not build") {
				t.Fatalf("load_stratumsim did not reach the builder build: %v\n%s", err, out)
			}
			recorded, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"fetch -q --depth 1 origin " + test.commit + "\n",
				"-t localhost/stratumsim-rust-builder:" + test.builder + " "} {
				if !strings.Contains(string(recorded), want) {
					t.Errorf("no call with %q:\n%s", want, recorded)
				}
			}
		})
	}
}

// builderSnapshot is the APT_SNAPSHOT argument that load_stratumsim gives build_stratumsim for an InfraSim commit: the
// infrasim_builder snapshot for the lock's commit, empty for another commit.
func builderSnapshot(commit string) string {
	if commit == pinnedInfraSim {
		return pinnedBuilderSnapshot
	}
	return ""
}

// The builder of the InfraSim lock's commit installs exact Ubuntu package versions, which the live archive drops
// after the next update. Its build gets, on every RUN step, the apt sources of the infrasim_builder snapshot
// (ubuntu_snapshot_url) for the release of the builder's base image, through read-only mounts over the base image's
// sources, and the host's CA bundle for the HTTPS snapshot service. A base image on another Ubuntu release takes that
// release's snapshot; one that is not an Ubuntu release keeps its own sources, with a warning. Another commit
// (infrasim_commit) keeps its base image's sources unless package_snapshots sets infrasim_builder.
func TestInfraSimBuilderUsesItsSnapshot(t *testing.T) {
	const mirror = "https://mirror.example.com/ubuntu"
	source := func(release, snapshot string) string {
		return "Types: deb\nURIs: " + mirror + "/" + snapshot + "/\nSuites: " + release + " " + release + "-updates " +
			release + "-security\nComponents: main universe restricted multiverse\n" +
			"Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg\n"
	}
	const builds = "the builder image did not build"
	for _, test := range []struct {
		name    string
		env     []string
		sources string // the snapshot source the builder build sees; empty: no mounts
		fails   string
		warns   bool
	}{
		{"lock", nil, source("noble", pinnedBuilderSnapshot), builds, false},
		{"another release", []string{"RELEASE=resolute"}, source("resolute", pinnedBuilderSnapshot), builds, false},
		{"not an Ubuntu release", []string{"RELEASE=none"}, "", builds, true},
		{"infrasim_commit", []string{"DSX_SITE_INFRASIM_COMMIT=" + otherInfraSim}, "", builds, false},
		{"infrasim_commit with a package_snapshots date", []string{"DSX_SITE_INFRASIM_COMMIT=" + otherInfraSim,
			"DSX_SITE_SNAPSHOT_INFRASIM_BUILDER=20261211T050445Z", "RELEASE=resolute"},
			source("resolute", "20261211T050445Z"), builds, false},
		{"package_snapshots date for the lock", []string{"DSX_SITE_SNAPSHOT_INFRASIM_BUILDER=20261211T050445Z"},
			source("noble", "20261211T050445Z"), builds, false},
		{"invalid package_snapshots date", []string{"DSX_SITE_SNAPSHOT_INFRASIM_BUILDER=2026-12-01"}, "",
			"is not a snapshot timestamp", false},
		{"no CA bundle", nil, "", "no CA bundle", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, library := revisionHarness(t)
			calls, seen := filepath.Join(h.root, "calls"), filepath.Join(h.root, "sources")
			// The host's CA bundle; the "no CA bundle" case names a file that does not exist.
			bundle := filepath.Join(h.root, "ca-certificates.crt")
			if test.fails != "no CA bundle" {
				h.write(bundle, "test-ca\n")
			}
			state := filepath.Join(h.root, "git-")
			h.write(filepath.Join(h.stubs, "git"), "#!/bin/bash\ncase $* in\n"+
				"  *'fetch -q --depth 1 origin '*) echo \"${@: -1}\" >"+state+"fetched ;;\n"+
				"  *'checkout -q --detach FETCH_HEAD') cp "+state+"fetched "+state+"head; echo 'FROM docker.io/library/ubuntu:24.04@sha256:0 AS base' >Dockerfile.stratumsim-rust-builder ;;\n"+
				"  *'rev-parse HEAD') cat "+state+"head 2>/dev/null ;;\nesac\nexit 0\n")
			// podman run reports the base image's release (RELEASE, none: not Ubuntu); podman build records the files
			// mounted over the apt sources and fails.
			h.write(filepath.Join(h.stubs, "podman"), "#!/bin/bash\necho \"podman $*\" >>"+calls+"\n"+
				"[[ $1 == run ]] && { [[ ${RELEASE:-noble} == none ]] && exit 1; printf %s \"${RELEASE:-noble}\"; exit 0; }\n"+
				"[[ $1 == build ]] || exit 1\nfor a in \"$@\"; do\n  case $a in\n"+
				"    *:/etc/apt/sources.list.d/ubuntu.sources:ro) cat \"${a%%:*}\" >>"+seen+" ;;\n"+
				"    *:/etc/apt/sources.list:ro) [[ ! -s ${a%%:*} ]] && echo empty-sources-list >>"+seen+" ;;\n"+
				"    *:/etc/apt/dsx-site-ca.crt:ro) echo \"ca $(cat \"${a%%:*}\")\" >>"+seen+" ;;\n"+
				"    *:/etc/apt/apt.conf.d/99dsx-site-ca:ro) cat \"${a%%:*}\" >>"+seen+" ;;\n"+
				"  esac\ndone\nexit 1\n")
			install, err := exec.LookPath("install")
			if err != nil {
				t.Skip("install is unavailable")
			}
			h.write(filepath.Join(h.stubs, "install"), "#!/bin/bash\nargs=()\nwhile (($#)); do\n"+
				"  case $1 in -o|-g) shift 2 ;; *) args+=(\"$1\"); shift ;; esac\ndone\nexec "+install+" \"${args[@]}\"\n")
			h.write(filepath.Join(h.stubs, "chown"), "#!/bin/sh\nexit 0\n")
			out, err := runFunctions(t, h, library, `load_stratumsim "$ASSETS/rack-sim/stratumsim-arm64.lock.json" InfraSim`,
				append([]string{"DSX_SITE_STRATUM_REPOSITORY=https://git.example.com/stratum.git",
					"DSX_SITE_UBUNTU_SNAPSHOT_URL=" + mirror, "DSX_SITE_BUILDER_CA_BUNDLE=" + bundle}, test.env...)...)
			if err == nil || !strings.Contains(out, test.fails) {
				t.Fatalf("load_stratumsim did not fail with %q: %v\n%s", test.fails, err, out)
			}
			if warned := strings.Contains(out, "WARNING: the builder's base image is not an Ubuntu release"); warned != test.warns {
				t.Errorf("warning = %t, want %t:\n%s", warned, test.warns, out)
			}
			recorded, _ := os.ReadFile(calls)
			if test.fails != builds {
				if strings.Contains(string(recorded), "podman build") {
					t.Errorf("the builder build ran:\n%s", recorded)
				}
				return
			}
			got, _ := os.ReadFile(seen)
			want := ""
			if test.sources != "" {
				want = test.sources + "empty-sources-list\nca test-ca\nAcquire::https::CaInfo \"/etc/apt/dsx-site-ca.crt\";\n"
			}
			if string(got) != want {
				t.Errorf("builder apt sources = %q, want %q\ncalls:\n%s", got, want, recorded)
			}
			if mounted := strings.Contains(string(recorded), "/etc/apt/sources.list.d/ubuntu.sources:ro"); mounted != (test.sources != "") {
				t.Errorf("apt source mounts = %t, want %t:\n%s", mounted, test.sources != "", recorded)
			}
		})
	}
}

// Every exact Ubuntu and Debian package version that the deploy installs or downloads comes from a dated snapshot,
// never from a live archive: the live archive keeps only a package's newest version, so a pin stops resolving after
// the next update. The guest image builders' apt sources and the router's mmdebstrap mirror name a dated snapshot, and
// no script downloads a pool file from a live mirror.
func TestExactVersionsComeFromDatedSnapshots(t *testing.T) {
	live := regexp.MustCompile(`(?i)(ubuntu_ports_url|ubuntu_archive_url|debian_url|ports\.ubuntu\.com|archive\.ubuntu\.com|deb\.debian\.org)[^\n]*/pool/`)
	err := fs.WalkDir(assets, "assets", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".sh") {
			return err
		}
		content, err := assets.ReadFile(path)
		if err != nil {
			return err
		}
		if match := live.Find(content); match != nil {
			t.Errorf("%s downloads a pool file from a live archive: %s", path, match)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A dated snapshot source: the snapshot service's URL, then the snapshot timestamp (both variables).
	dated := regexp.MustCompile(`(?i)\$\{?[a-z_]*snapshot_url\}?/\$\{?[a-z_]*_snapshot\}?/`)
	for _, file := range []string{"build-vmctl-images.sh", "build-dpu-image-guest.sh", "build-bmc-image-guest.sh"} {
		content, err := assets.ReadFile("assets/site/" + file)
		if err != nil {
			t.Fatal(err)
		}
		sources := 0
		for _, line := range strings.Split(string(content), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "URIs:") {
				continue
			}
			sources++
			if !dated.MatchString(line) {
				t.Errorf("%s: an apt source that is not a dated snapshot: %s", file, strings.TrimSpace(line))
			}
		}
		if sources == 0 {
			t.Errorf("%s has no apt source", file)
		}
	}
	// No script writes a snapshot date: every date comes from package_snapshot (package-snapshots.json, or the
	// package_snapshots setting).
	literal := regexp.MustCompile(`[0-9]{8}T[0-9]{6}Z`)
	err = fs.WalkDir(assets, "assets", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".sh") {
			return err
		}
		content, err := assets.ReadFile(path)
		if err != nil {
			return err
		}
		if match := literal.Find(content); match != nil {
			t.Errorf("%s writes the snapshot date %s; take it from package_snapshot", path, match)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The router image's Debian root file system (mmdebstrap's mirror argument).
	dpu, err := assets.ReadFile("assets/site/build-dpu-image-guest.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dpu), `trixie "$work/rootfs.tar" "$DEBIAN_SNAPSHOT_URL/$DEBIAN_TRIXIE_SNAPSHOT/"`) {
		t.Error("build-dpu-image-guest.sh: the router's mmdebstrap mirror is not the dated Debian snapshot")
	}
}

// The VMaaS worker's edk2 package comes from the pool of the edk2 snapshot.
func TestVmaasEdk2ComesFromItsSnapshot(t *testing.T) {
	content, err := assets.ReadFile("assets/site/vmaas-worker-kvm.lock.json")
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Edk2 struct{ Version string } `json:"edk2"`
	}
	if err := json.Unmarshal(content, &lock); err != nil {
		t.Fatal(err)
	}
	snapshot := packageSnapshots(t)["edk2"]
	h, library := revisionHarness(t)
	calls := filepath.Join(h.root, "curl-calls")
	h.write(filepath.Join(h.stubs, "curl"), "#!/bin/bash\necho \"${@: -1}\" >>"+calls+"\n")
	const mirror = "https://mirror.example.com/ubuntu"
	out, err := runFunctions(t, h, library, `resolve_snapshots; build_vmaas_edk2 "$STATE/edk2.deb" `+lock.Edk2.Version+` "$SNAPSHOT_EDK2"`,
		"DSX_SITE_UBUNTU_SNAPSHOT_URL="+mirror)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	recorded, _ := os.ReadFile(calls)
	want := mirror + "/" + snapshot + "/pool/main/e/edk2/qemu-efi-aarch64_" + lock.Edk2.Version + "_all.deb\n"
	if !strings.HasSuffix(string(recorded), want) {
		t.Errorf("build_vmaas_edk2 fetched %q, want %q", recorded, want)
	}
}

// packageSnapshots reads package-snapshots.json: the dsx-site default of each package_snapshots name.
func packageSnapshots(t *testing.T) map[string]string {
	t.Helper()
	content, err := assets.ReadFile("assets/site/package-snapshots.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshots map[string]string
	if err := json.Unmarshal(content, &snapshots); err != nil {
		t.Fatal(err)
	}
	delete(snapshots, "schema")
	return snapshots
}

// package-snapshots.json has a valid date for every package_snapshots name and no other name.
func TestPackageSnapshotsHaveEveryName(t *testing.T) {
	snapshots := packageSnapshots(t)
	timestamp := regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z$`)
	for _, name := range types.PackageSnapshotNames {
		if !timestamp.MatchString(snapshots[name]) {
			t.Errorf("package-snapshots.json: %s is %q, not a snapshot timestamp", name, snapshots[name])
		}
		delete(snapshots, name)
	}
	for name := range snapshots {
		t.Errorf("package-snapshots.json: %s is not a package_snapshots name", name)
	}
}

// The InfraSim source names its builder Dockerfile, the Dockerfile's revision argument and the Bazel image targets
// after itself: stratumsim before InfraSim's rename, infrasim after it. build_stratumsim uses the names of the checkout
// and fails before any build when the checkout has neither builder Dockerfile.
func TestInfraSimBuildUsesTheSourceNames(t *testing.T) {
	for _, test := range []struct {
		name, dockerfile string
		want             []string
		fails            string
	}{
		{"stratumsim", "Dockerfile.stratumsim-rust-builder", []string{
			"/source/Dockerfile.stratumsim-rust-builder ", "--build-arg STRATUMSIM_BUILDER_REVISION=" + otherInfraSim + " ",
			"//bazel/images:stratumsim_image_oci_tarball_linux_arm64\n",
			"bazel-bin/bazel/images/stratumsim_image_load_linux_arm64/tarball.tar "}, "the Bazel build failed"},
		{"infrasim", "Dockerfile.infrasim-rust-builder", []string{
			"/source/Dockerfile.infrasim-rust-builder ", "--build-arg INFRASIM_BUILDER_REVISION=" + otherInfraSim + " ",
			"//bazel/images:infrasim_image_oci_tarball_linux_arm64\n",
			"bazel-bin/bazel/images/infrasim_image_load_linux_arm64/tarball.tar "}, "the Bazel build failed"},
		{"neither", "", nil, "has no Dockerfile.infrasim-rust-builder or Dockerfile.stratumsim-rust-builder"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := exec.LookPath("tar"); err != nil {
				t.Skip("tar is unavailable")
			}
			h, library := revisionHarness(t)
			calls := filepath.Join(h.root, "calls")
			state := filepath.Join(h.root, "git-")
			checkout := "cp " + state + "fetched " + state + "head"
			if test.dockerfile != "" {
				checkout += "; echo 'FROM scratch' >" + test.dockerfile
			}
			h.write(filepath.Join(h.stubs, "git"), "#!/bin/bash\ncase $* in\n"+
				"  *'fetch -q --depth 1 origin '*) echo \"${@: -1}\" >"+state+"fetched ;;\n"+
				"  *'checkout -q --detach FETCH_HEAD') "+checkout+" ;;\n"+
				"  *'rev-parse HEAD') cat "+state+"head 2>/dev/null ;;\nesac\nexit 0\n")
			// The builder image builds; the Bazel run, the next step, fails after its call is recorded.
			h.write(filepath.Join(h.stubs, "podman"), "#!/bin/bash\necho \"podman $*\" >>"+calls+"\n"+
				"case $1 in image) exit 1 ;; build) exit 0 ;; esac\nexit 1\n")
			install, err := exec.LookPath("install")
			if err != nil {
				t.Skip("install is unavailable")
			}
			h.write(filepath.Join(h.stubs, "install"), "#!/bin/bash\nargs=()\nwhile (($#)); do\n"+
				"  case $1 in -o|-g) shift 2 ;; *) args+=(\"$1\"); shift ;; esac\ndone\nexec "+install+" \"${args[@]}\"\n")
			h.write(filepath.Join(h.stubs, "chown"), "#!/bin/sh\nexit 0\n")
			out, err := runFunctions(t, h, library, `load_stratumsim "$ASSETS/rack-sim/stratumsim-arm64.lock.json" InfraSim`,
				"DSX_SITE_STRATUM_REPOSITORY=https://git.example.com/stratum.git", "DSX_SITE_INFRASIM_COMMIT="+otherInfraSim)
			if err == nil || !strings.Contains(out, test.fails) {
				t.Fatalf("load_stratumsim did not stop with %q: %v\n%s", test.fails, err, out)
			}
			recorded, _ := os.ReadFile(calls)
			if test.dockerfile == "" && len(recorded) > 0 {
				t.Errorf("podman ran without a builder Dockerfile:\n%s", recorded)
			}
			for _, want := range test.want {
				if !strings.Contains(string(recorded), want) {
					t.Errorf("no call with %q:\n%s", want, recorded)
				}
			}
		})
	}
}

// The digest-keyed stage markers belong to one VM source. Before a stage other than health and destroy, a run with
// other vmctl or vmctl-library commits than the previous run (the pins, without a record) removes them, for every
// digest, and the bring-up completion, also on a return to an earlier commit. InfraSim markers name their commit and
// stay.
func TestVMSourceChangeRunsTheStagesAgain(t *testing.T) {
	h, library := revisionHarness(t)
	// Every digest-keyed marker family, for this digest (abc) and another one (def) that a later run would reuse.
	staged := []string{"bringup-complete"}
	for _, family := range []string{"source", "dante-hardware", "runtime", "bmc-image", "dante-topology-images", "topology"} {
		staged = append(staged, family+"-abc", family+"-def")
	}
	infraSim := "stratumsim-" + pinnedInfraSim + "-" + strings.Repeat("1", 64)
	vmctl := "DSX_SITE_VMCTL_REVISION="
	for step, test := range []struct {
		stage string
		env   []string
		keep  bool
	}{
		{"source", nil, true}, // a host that ran the pins before the record existed
		{"source", nil, true},
		{"source", []string{vmctl + otherVmctl}, false},
		{"source", []string{vmctl + otherVmctl}, true},
		{"health", nil, true}, // health and destroy act on what is deployed
		{"destroy", nil, true},
		{"source", []string{vmctl + strings.Repeat("1", 40)}, false},
		{"source", []string{vmctl + strings.Repeat("1", 40), "DSX_SITE_VMCTL_LIBRARY_REVISION=" + otherLibrary}, false},
		{"source", nil, false}, // back to the pins
		{"source", []string{"DSX_SITE_INFRASIM_COMMIT=" + otherInfraSim}, true},
	} {
		for _, marker := range append(staged, infraSim) {
			h.write(filepath.Join(h.root, "work/dsx-site/markers", marker), "")
		}
		// main runs the stage after the VM source check; the stages themselves do nothing here.
		snippet := "stage_source() { :; }; stage_health() { :; }; stage_destroy() { :; }; main " + test.stage
		if out, err := runFunctions(t, h, library, snippet, test.env...); err != nil {
			t.Fatalf("step %d: %v\n%s", step, err, out)
		}
		for _, marker := range staged {
			if h.exists("markers/"+marker) != test.keep {
				t.Errorf("step %d %s %v: marker %s kept = %t, want %t", step, test.stage, test.env, marker, !test.keep, test.keep)
			}
		}
		if !h.exists("markers/" + infraSim) {
			t.Errorf("step %d %s %v: removed the InfraSim marker", step, test.stage, test.env)
		}
	}
	// While guests of the previous VM source run, a run with other commits stops before any stage and keeps the markers.
	h.qemu(h.state)
	out, err := runFunctions(t, h, library, "stage_source() { echo source ran; }; main source", vmctl+otherVmctl)
	if err == nil || !strings.Contains(out, "run destroy-dsx-site before this deploy") || strings.Contains(out, "source ran") {
		t.Errorf("a VM source change with running guests did not stop: %v\n%s", err, out)
	}
	if !h.exists("markers/source-abc") {
		t.Error("a refused VM source change removed the markers")
	}
}

// The BMC image embeds the vmctl BMC shim, so its catalog tag changes with each vmctl and vmctl-library commit.
func TestBMCImageTagFollowsVmctlRevisions(t *testing.T) {
	h, library := revisionHarness(t)
	for _, name := range []string{"assets/site/build-vmctl-images.sh", "assets/site/create-vmctl-image-artifact.py",
		"assets/site/vm-nico-node-bootstrap.service", "assets/site/ubuntu-bmc.packages", "assets/site/build-dante-bmc-image.sh",
		"assets/site/build-bmc-image-guest.sh",
		"assets/site/vm-nico-bmc-reset-network.conf",
		"work/dsx-site/source/dante-nico-vm/nico-local/bmc/reset-network.sh",
		"work/dsx-site/source/dante-nico-vm/nico-local/bmc/vm-bmc-reset-network.service",
		"work/dsx-site/source/dante-nico-vm/nico-local/bmc/run-bmc.sh", "work/dsx-site/source/dante-nico-vm/nico-local/bmc/first-boot.sh",
		"work/dsx-site/source/dante-nico-vm/nico-local/bmc/vm-nico-bmc.service", "work/dsx-site/source/dante-nico-vm/nico-local/bmc-mock/adapter"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(h.root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(h.root, name), name)
	}
	tags := map[string]string{}
	for _, env := range [][]string{
		nil,
		{"DSX_SITE_VMCTL_REVISION=" + otherVmctl},
		{"DSX_SITE_VMCTL_LIBRARY_REVISION=" + otherLibrary},
		{"DSX_SITE_VMCTL_REVISION=" + otherVmctl, "DSX_SITE_VMCTL_LIBRARY_REVISION=" + otherLibrary},
		// Commits that share the 12-character prefix of another commit.
		{"DSX_SITE_VMCTL_REVISION=" + otherVmctl[:12] + strings.Repeat("0", 28)},
		{"DSX_SITE_VMCTL_LIBRARY_REVISION=" + otherLibrary[:12] + strings.Repeat("0", 28)},
	} {
		out, err := runFunctions(t, h, library, "vmctl_image_tag bmc", env...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", env, err, out)
		}
		tag := strings.TrimSpace(out)
		if previous, ok := tags[tag]; ok {
			t.Errorf("%v and %s give the same BMC image tag %s", env, previous, tag)
		}
		tags[tag] = strings.Join(env, " ")
	}
	// The default tag of these inputs; settings that name the pins give it too. It moved from
	// ba63eefd7c3818de42e338f1b76e8722 to 88c33960dc408d33d2a143d32de0e5c2, to f22743c9606ab5866a20e90ccacc4058, to
	// 5d47eaa649bde732d5f03a8862547c2f, to de0ffc421860865b146caa68e2405d41, to d4f24b24d94614fa8b0398c6e288c8a6 and
	// then to this value with the pins: the image embeds the BMC shim of the pinned vmctl, so every site's BMC image
	// is a new image after a pin move.
	const defaultTag = "38973eab8af98c7522ba2b003326bc24"
	for _, env := range [][]string{nil, {"DSX_SITE_VMCTL_REVISION=" + pinnedVmctl, "DSX_SITE_VMCTL_LIBRARY_REVISION=" + pinnedLibrary}} {
		if out, err := runFunctions(t, h, library, "vmctl_image_tag bmc", env...); err != nil || strings.TrimSpace(out) != defaultTag {
			t.Errorf("%v: BMC image tag %q, want %s: %v", env, strings.TrimSpace(out), defaultTag, err)
		}
	}
}

// The lock's native QEMU build belongs to the pinned vmctl: another build of the pinned vmctl is refused, and a
// vmctl_revision setting fetches the build that its vmctl reports.
func TestNativeQemuBuildFollowsVmctlRevision(t *testing.T) {
	h, library := revisionHarness(t)
	build := otherQemuBuildID
	out, err := runFunctions(t, h, library, "stage_native_devices", "VM_BUILD_ID="+build)
	if err == nil || !strings.Contains(out, "does not match this vmctl's build") {
		t.Errorf("stage_native_devices accepted another build of the pinned vmctl: %v\n%s", err, out)
	}
	out, err = runFunctions(t, h, library, `catalog_get() { printf 'catalog %s %s\n' "$1" "$2"; exit 0; }
stage_native_devices`, "VM_BUILD_ID="+build, "DSX_SITE_VMCTL_REVISION="+otherVmctl)
	if err != nil || !strings.Contains(out, "catalog native-nativeQemu "+build+"\n") {
		t.Errorf("stage_native_devices did not fetch the build of vmctl_revision: %v\n%s", err, out)
	}
	// An installed build is used as it is: the stage goes on to the mlx5 option ROM without fetching a native QEMU.
	if err := os.MkdirAll(filepath.Join(h.root, "qemu", build), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err = runFunctions(t, h, library, `catalog_get() { printf 'catalog %s %s\n' "$1" "$2"; exit 0; }
mkdir -p "$VM_GO_ROOT/$GO_VERSION"
stage_native_devices`, "VM_BUILD_ID="+build, "DSX_SITE_VMCTL_REVISION="+otherVmctl)
	if err != nil || strings.Contains(out, "catalog native-nativeQemu") || !strings.Contains(out, "catalog native-mlx5OptionRom ") {
		t.Errorf("stage_native_devices did not use the installed build %s: %v\n%s", build, err, out)
	}
}

// An InfraSim build from infrasim_commit has no reference archive or image ID; its load reports no difference from
// the lock. The lock's own build still reports one.
func TestInfraSimCommitSkipsTheReferenceComparison(t *testing.T) {
	for name, test := range map[string]struct {
		env           []string
		image, marker string
		logs          bool
	}{
		"lock": {nil, "localhost/stratumsim:6860b1df",
			"stratumsim-" + pinnedInfraSim + "-d6693753120c31b25a6598c1bffc207ff8dfdcf1e38c37121071e63b9fead9f3", true},
		"infrasim_commit": {[]string{"DSX_SITE_INFRASIM_COMMIT=" + otherInfraSim}, "localhost/stratumsim:" + otherInfraSim,
			"stratumsim-" + otherInfraSim, false},
		// The lock's commit as a setting is the lock's build: the same image name and the same checks.
		"infrasim_commit of the lock": {[]string{"DSX_SITE_INFRASIM_COMMIT=" + pinnedInfraSim}, "localhost/stratumsim:6860b1df",
			"stratumsim-" + pinnedInfraSim + "-d6693753120c31b25a6598c1bffc207ff8dfdcf1e38c37121071e63b9fead9f3", true},
	} {
		t.Run(name, func(t *testing.T) {
			h, library := revisionHarness(t)
			// The archive provides only the expected image; its ID is not the reference ID.
			h.write(filepath.Join(h.stubs, "podman"), "#!/bin/bash\nflag="+filepath.Join(h.root, "loaded")+"\n"+
				"case $1 in\n  load) touch \"$flag\" ;;\n"+
				"  image) if [[ $2 == exists ]]; then [[ -f $flag && $3 == "+test.image+" ]]; exit; fi; echo "+
				strings.Repeat("f", 64)+" ;;\nesac\n")
			out, err := runFunctions(t, h, library, `catalog_get() { printf 'archive\n' >"$3"; }
load_stratumsim "$ASSETS/rack-sim/stratumsim-arm64.lock.json" InfraSim`, test.env...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if lines := strings.Split(strings.TrimSpace(out), "\n"); lines[len(lines)-1] != test.image {
				t.Errorf("load_stratumsim did not return %s:\n%s", test.image, out)
			}
			for _, message := range []string{"archive differs from the dsx-site reference", "image ID differs from the dsx-site reference"} {
				if logged := strings.Contains(out, message); logged != test.logs {
					t.Errorf("%q logged = %t, want %t:\n%s", message, logged, test.logs, out)
				}
			}
			if !h.exists("markers/" + test.marker) {
				t.Errorf("no marker %s", test.marker)
			}
		})
	}
}

// The catalog tag of an InfraSim archive names the commit, not the image name. An archive of infrasim_commit that names
// its image by the short tag, as main publishes it for a lock of that commit, loads under the full-commit name.
func TestInfraSimLoadTagsTheLoadedImage(t *testing.T) {
	expected := "localhost/stratumsim:" + otherInfraSim
	for name, test := range map[string]struct {
		loaded string
		tagged bool
	}{
		"short name":    {"localhost/stratumsim:" + otherInfraSim[:8], true},
		"expected name": {expected, false},
	} {
		t.Run(name, func(t *testing.T) {
			h, library := revisionHarness(t)
			names, calls := filepath.Join(h.root, "names"), filepath.Join(h.root, "podman-calls")
			// podman load reports the image the archive provides; podman tag adds a name.
			h.write(filepath.Join(h.stubs, "podman"), "#!/bin/bash\necho \"podman $*\" >>"+calls+"\n"+
				"case $1 in\n  load) echo 'Loaded image: "+test.loaded+"'; echo "+test.loaded+" >>"+names+" ;;\n"+
				"  tag) echo \"$3\" >>"+names+" ;;\n"+
				"  image) if [[ $2 == exists ]]; then grep -qxF -- \"$3\" "+names+" 2>/dev/null; exit; fi; echo "+
				strings.Repeat("f", 64)+" ;;\nesac\n")
			out, err := runFunctions(t, h, library, `catalog_get() { printf 'archive\n' >"$3"; }
load_stratumsim "$ASSETS/rack-sim/stratumsim-arm64.lock.json" InfraSim`, "DSX_SITE_INFRASIM_COMMIT="+otherInfraSim)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if lines := strings.Split(strings.TrimSpace(out), "\n"); lines[len(lines)-1] != expected {
				t.Errorf("load_stratumsim did not return %s:\n%s", expected, out)
			}
			recorded, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			if tagged := strings.Contains(string(recorded), "podman tag "+test.loaded+" "+expected+"\n"); tagged != test.tagged {
				t.Errorf("podman tag %s %s = %t, want %t:\n%s", test.loaded, expected, tagged, test.tagged, recorded)
			}
			if !h.exists("markers/stratumsim-" + otherInfraSim) {
				t.Errorf("no marker stratumsim-%s", otherInfraSim)
			}
		})
	}
}

// The VM source is not patched: the source stage accepts a vmctl commit with the BMC shim forms of vmctl #330 and
// stops on a vmctl commit without them.
func TestSourceStageRequiresVmctl330(t *testing.T) {
	for name, test := range map[string]struct {
		client   string
		accepted bool
	}{
		"with #330":   {"\"boot-once-network\"\nif remaining[0] == \"update-device\" {}\n", true},
		"before #330": {"\"boot-once-network\"\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			h, library := revisionHarness(t)
			// A VM source with every feature that the stage checks; git records the patch commands.
			tree := filepath.Join(h.root, "vm-source")
			for name, content := range map[string]string{
				"go.mod":               "module github.com/NVIDIA/vmctl\n",
				"devices/rshim/go.mod": "module github.com/NVIDIA/vmctl-library/devices/rshim\n",
				"library/bmc/shims/virsh/internal/client.go":  test.client,
				"internal/domain/machine.go":                  "NetbootProtocolHTTP\n",
				"internal/clients/qemu/tpm.go":                "func manufactureTPM() {}\n",
				"internal/cli/stack.go":                       "func (c *CLI) stackIdentity() {}\n",
				"library/bmc/shims/virsh/internal/restart.go": "VM_BMC_GRACEFUL_RESTART_FORCE_AFTER\n",
				"VM-SOURCE.md":                                "- vmctl `" + otherVmctl + "` (vmctl_revision)\n",
			} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(tree, name)), 0o755); err != nil {
					t.Fatal(err)
				}
				h.write(filepath.Join(tree, name), content)
			}
			calls := filepath.Join(h.root, "git-calls")
			h.write(filepath.Join(h.stubs, "git"), "#!/bin/bash\necho \"git $*\" >>"+calls+"\n")
			h.write(filepath.Join(h.stubs, "chown"), "#!/bin/sh\n")
			out, err := runFunctions(t, h, library, `catalog_get() { tar -czf "$3" -C "$VM_SOURCE_TREE" .; }
mkdir -p "$DANTE_HARDWARE/nico-local/bmc" && install -m 0755 /dev/null "$DANTE_HARDWARE/nico-local/bmc/run-bmc.sh"
touch "$MARKERS/dante-hardware-$PAYLOAD_SHA256"
stage_source`, "VM_SOURCE_TREE="+tree, "DSX_SITE_VMCTL_REVISION="+otherVmctl)
			if !test.accepted {
				if err == nil || !strings.Contains(out, "VM source of vmctl_revision predates vmctl #330") {
					t.Errorf("the stage accepted a vmctl commit without #330: %v\n%s", err, out)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if recorded, _ := os.ReadFile(calls); strings.Contains(string(recorded), "apply ") {
				t.Errorf("the stage patched the VM source:\n%s\n%s", recorded, out)
			}
			if strings.Contains(out, "digest differs from the dsx-site reference") {
				t.Errorf("the VM source of vmctl_revision was compared with the pins' reference:\n%s", out)
			}
			if !strings.Contains(out, "staged the VM source of vmctl_revision (vmctl "+otherVmctl[:12]+")") {
				t.Errorf("the stage did not name vmctl_revision:\n%s", out)
			}
		})
	}
}

// A site with a stock DPU BMC unit builds from the dsx-site pins and their native-device lock, as a site without one
// does: the pins have the BlueField-3 BMC board and the devices a stock unit needs. A revision setting replaces its
// pin for both.
func TestStockDPUBMCUnitBuildsFromTheSitePins(t *testing.T) {
	h, library := revisionHarness(t)
	units := "DSX_SITE_STOCK_DPU_BMC_UNITS=dh3"
	other := strings.Repeat("c", 40)
	for name, test := range map[string]struct {
		env                           []string
		vmctl, library, vmctlTag, tag string
	}{
		"no stock unit": {nil, pinnedVmctl, pinnedLibrary, pinnedVmctl[:12], pinnedLibrary[:12]},
		"a stock unit":  {[]string{units}, pinnedVmctl, pinnedLibrary, pinnedVmctl[:12], pinnedLibrary[:12]},
		"a stock unit and vmctl_revision": {[]string{units, "DSX_SITE_VMCTL_REVISION=" + other},
			other, pinnedLibrary, other, pinnedLibrary[:12]},
		"a stock unit and vmctl_library_revision": {[]string{units, "DSX_SITE_VMCTL_LIBRARY_REVISION=" + other},
			pinnedVmctl, other, pinnedVmctl[:12], other},
	} {
		out, err := runFunctions(t, h, library,
			`echo "$VMCTL_REVISION $VMCTL_LIBRARY_REVISION $VMCTL_TAG $VMCTL_LIBRARY_TAG $NATIVE_DEVICES_LOCK"`, test.env...)
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		fields := strings.Fields(out)
		want := []string{test.vmctl, test.library, test.vmctlTag, test.tag}
		if len(fields) != 5 || strings.Join(fields[:4], " ") != strings.Join(want, " ") ||
			!strings.HasSuffix(fields[4], "site/native-devices-arm64.lock.json") {
			t.Errorf("%s: selected %q, want %q and the site's native-device lock", name, out, want)
		}
	}
}

// The native-device reference digests are the ones of the pins' builds. A build from another vmctl or vmctl-library
// commit is not compared with them; a build of the pins still is.
func TestNativeInputsSkipTheReferenceForOtherCommits(t *testing.T) {
	library := "DSX_SITE_VMCTL_LIBRARY_REVISION="
	for name, test := range map[string]struct {
		env      []string
		compared map[string]bool
	}{
		"pins":                   {nil, map[string]bool{"nativeQemu": true, "mlx5OptionRom": true, "rshimLoader": true}},
		"pins as settings":       {[]string{"DSX_SITE_VMCTL_REVISION=" + pinnedVmctl, library + pinnedLibrary}, map[string]bool{"nativeQemu": true, "mlx5OptionRom": true, "rshimLoader": true}},
		"vmctl_revision":         {[]string{"DSX_SITE_VMCTL_REVISION=" + otherVmctl}, map[string]bool{"nativeQemu": false, "mlx5OptionRom": true, "rshimLoader": true}},
		"vmctl_library_revision": {[]string{library + otherLibrary}, map[string]bool{"nativeQemu": true, "mlx5OptionRom": false, "rshimLoader": false}},
	} {
		t.Run(name, func(t *testing.T) {
			h, functions := revisionHarness(t)
			for key, compared := range test.compared {
				out, err := runFunctions(t, h, functions, `catalog_get() { printf 'build\n' >"$3"; }
fetch_native_input `+key+` "$CATALOG/input" `+pinnedQemuBuildID, test.env...)
				if err != nil {
					t.Fatalf("%s: %v\n%s", key, err, out)
				}
				if logged := strings.Contains(out, key+" digest differs from the dsx-site reference"); logged != compared {
					t.Errorf("%s compared = %t, want %t:\n%s", key, logged, compared, out)
				}
			}
		})
	}
}

// dsx-site.sh refuses a revision setting that is not a full commit SHA before it does anything.
func TestSourceRevisionsMustBeFullCommits(t *testing.T) {
	h := newDestroyHarness(t, "exit 0\n")
	for name, env := range map[string]string{
		"branch":              "DSX_SITE_VMCTL_REVISION=main",
		"abbreviated":         "DSX_SITE_VMCTL_LIBRARY_REVISION=43e37c16",
		"upper case":          "DSX_SITE_INFRASIM_COMMIT=" + strings.ToUpper(otherInfraSim),
		"shell metacharacter": "DSX_SITE_INFRASIM_COMMIT=" + otherInfraSim[:39] + ";",
		"41 characters":       "DSX_SITE_VMCTL_REVISION=" + otherVmctl + "0",
		"trailing newline":    "DSX_SITE_VMCTL_LIBRARY_REVISION=" + otherLibrary + "\n",
	} {
		command := exec.Command("bash", filepath.Join(h.root, "assets/dsx-site.sh"), "source")
		command.Env = []string{
			"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
			"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
			"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
			"DSX_SITE_OPERATOR=operator", env,
		}
		out, err := command.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "must be empty or a full 40-character commit SHA") {
			t.Errorf("%s: dsx-site.sh accepted %s: %v\n%s", name, env, err, out)
		}
		if strings.Contains(string(out), "stage source: start") || h.exists("markers/vm-source") {
			t.Errorf("%s: dsx-site.sh started before it rejected %s:\n%s", name, env, out)
		}
	}
}

func TestInfraSimServiceSettings(t *testing.T) {
	site := readAsset(t, "assets/dsx-site.sh")
	for _, setting := range []string{"NVOS_PASSWORD_EXPIRED", "LITE_ON_POWER_SHELVES"} {
		if !strings.Contains(site, "readonly "+setting+"=${DSX_SITE_"+setting+":-false}") {
			t.Errorf("missing default for %s", setting)
		}
	}
	start := strings.Index(site, "stage_rack() {")
	if start < 0 {
		t.Fatal("missing rack stage")
	}
	stage, _, _ := strings.Cut(site[start:], "\n}")
	settings := `printf 'NVOS_PASSWORD_EXPIRED=%s\nLITE_ON_POWER_SHELVES=%s\n' "$NVOS_PASSWORD_EXPIRED" "$LITE_ON_POWER_SHELVES" \
    > /var/lib/dsx-site-rack/settings`
	if !strings.Contains(stage, settings) {
		t.Error("rack stage does not write both InfraSim settings")
	}
}

func TestInfraSimExpiresTheFactoryPasswordOnlyWithTheSetting(t *testing.T) {
	script := readAsset(t, "assets/site/rack-sim/rack-sim-up.sh")
	start := strings.Index(script, "expired=()")
	run := strings.Index(script, "podman run -d --name rack-sim ")
	if start < 0 || run < start {
		t.Fatal("missing rack password setup before container startup")
	}
	line, _, _ := strings.Cut(strings.ReplaceAll(script[run:], "\\\n", " "), "\n")
	if !strings.Contains(line, `"${expired[@]}"`) {
		t.Fatal("rack-sim starts without the expired-password arguments")
	}
	const flags = "-e STRATUMSIM_NVOS_ADMIN_PASSWORD_EXPIRED=1 -e INFRASIM_NVOS_ADMIN_PASSWORD_EXPIRED=1"
	for setting, want := range map[string]string{"true": flags, "false": "", "": ""} {
		cmd := exec.Command("bash", "-c", "set -euo pipefail\n"+script[start:run]+`printf '%s' "${expired[*]}"`)
		cmd.Env = append(os.Environ(), "RACK_SIM_NVOS_PASSWORD_EXPIRED="+setting)
		if output, err := cmd.CombinedOutput(); err != nil || string(output) != want {
			t.Errorf("rack setting %q: got %q (%v), want %q", setting, output, err, want)
		}
	}
}

// shelfTypes counts the power shelves of an InfraSim configuration by type and firmware version.
func shelfTypes(t *testing.T, config []byte) map[string]int {
	t.Helper()
	var doc struct {
		Equipment []struct {
			Type     string `json:"type"`
			Firmware string `json:"firmware_version"`
		} `json:"equipment"`
	}
	if err := json.Unmarshal(config, &doc); err != nil {
		t.Fatalf("the configuration is not JSON: %v", err)
	}
	types := map[string]int{}
	for _, e := range doc.Equipment {
		if strings.Contains(e.Type, "power-shelf") {
			types[fmt.Sprintf("%s %q", e.Type, e.Firmware)]++
		}
	}
	return types
}

// The rack must select a shelf type and firmware that NICo can ingest.
func TestLiteOnPowerShelvesSelectTheAuthoredShelfType(t *testing.T) {
	const (
		delta  = `vera-rubin-power-shelf-110kw-delta "3.3.8"`
		liteOn = `vera-rubin-power-shelf-110kw-liteon "2.3.4"`
	)
	up := readAsset(t, "assets/site/rack-sim/rack-sim-up.sh")
	var lines []string
	for _, line := range strings.Split(up, "\n") {
		if strings.HasPrefix(line, "shelf=") || strings.HasPrefix(line, "vendor=") ||
			strings.HasPrefix(line, "[[ ${RACK_SIM_LITE_ON_POWER_SHELVES:-false} != true ]]") {
			lines = append(lines, line)
		}
	}
	if len(lines) != 3 || !strings.Contains(up, `sed "s/$shelf/$vendor/g" "$dir/rack.json" |`) {
		t.Fatalf("rack-sim-up.sh no longer selects the shelf type with shelf, vendor and sed (%d lines)", len(lines))
	}
	rack := filepath.Join(t.TempDir(), "rack.json")
	if err := os.WriteFile(rack, []byte(readAsset(t, "assets/site/rack-sim/rack.json")), 0o644); err != nil {
		t.Fatal(err)
	}
	for setting, want := range map[string]string{"true": liteOn, "false": delta, "": delta} {
		command := exec.Command("bash", "-c", "set -euo pipefail\n"+strings.Join(lines, "\n")+"\n"+
			`sed "s/$shelf/$vendor/g" "$1"`, "test", rack)
		command.Env = append(os.Environ(), "RACK_SIM_LITE_ON_POWER_SHELVES="+setting)
		output, err := command.Output()
		if err != nil {
			t.Fatalf("rack setting %q: %v", setting, err)
		}
		if got := shelfTypes(t, output); len(got) != 1 || got[want] != 4 {
			t.Errorf("rack setting %q: power shelves %v, want 4 %s", setting, got, want)
		}
	}
}

func TestRedfishSerialRewritesMatchBothInfraSimNames(t *testing.T) {
	proxy := readAsset(t, "assets/site/rack-sim/redfish-identity-proxy.py")
	const check = `
for prefix in (b"STRATUMSIM", b"INFRASIM"):
    for kind in (b"CHS", b"SYS"):
        serial = b"-".join((prefix, kind, b"RACK-SHELF-0123456789ABCDEF"))
        expected = b"SIM-" + hashlib.sha256(serial).hexdigest()[:16].upper().encode()
        assert SERIAL.sub(short, serial) == expected, serial
        assert SERIAL.sub(short, expected) == expected, expected
`
	cmd := exec.Command("python3", "-c", "__name__ = 'rack_proxy'\n"+proxy+"\n"+check)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("rack serial rewrite: %v\n%s", err, output)
	}
}
