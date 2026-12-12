// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
)

func TestArchiveIsDeterministicAndComplete(t *testing.T) {
	first, firstSum, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	second, secondSum, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	if firstSum != secondSum || !bytes.Equal(first, second) {
		t.Fatalf("archive is not deterministic: %s != %s", firstSum, secondSum)
	}
	files := archiveFiles(t, first)
	modes := map[string]int64{}
	for name, file := range files {
		modes[name] = file.mode
	}
	for _, name := range []string{"dsx-site.sh", "catalog.sh", "validate-host.sh", "host-container/Containerfile",
		"host-container/host-container.sh", "site/build-vm-source.sh", "site/stack-arm64.yaml",
		"site/start-dsx-site-stacks.sh", "site/node-first-boot.sh", "site/build-bmc-image-guest.sh",
		"site/dpf-bfcfg/make-bfcfg-suffix.py",
		"dante/nico-local/bmc/run-bmc.sh", "dante/nico-local/bmc-mock/Containerfile",
		"dante/nico-local/bmc-mock/source.env", "site/dpu-bmc-proxy/go.mod", "site/dpu-bmc-proxy/main.go",
		"site/dpu-bmc-proxy/power.go", "site/dpu-bmc-proxy/native.go"} {
		if _, ok := modes[name]; !ok {
			t.Errorf("archive lacks %s", name)
		}
	}
	for name, want := range map[string]int64{"dsx-site.sh": 0o755, "site/rack-sim/publish-rack.py": 0o755,
		"host-container/Containerfile": 0o644, "site/stack-arm64.yaml": 0o644, "site/ubuntu-outer-noble.packages.license": 0o644} {
		if modes[name] != want {
			t.Errorf("%s mode = %o, want %o", name, modes[name], want)
		}
	}
	for name := range files {
		// vmctl #330 merged the BMC shim forms; the VM source carries no vmctl patch.
		if strings.HasPrefix(name, "site/") && strings.HasSuffix(name, ".patch") {
			t.Errorf("archive carries a vmctl patch: %s", name)
		}
		if strings.HasPrefix(name, "site/") && strings.HasSuffix(name, ".txt") && strings.Contains(name, ".go") {
			t.Errorf("archive keeps the stored name of a dsx-site Go source: %s", name)
		}
		if strings.HasSuffix(name, ".tar.gz") {
			t.Errorf("archive embeds an opaque tarball: %s", name)
		}
		// DANTE main has no hardware-only run.sh, DPU shim or custom DPF DPU image inputs; the site uses none.
		if name == "dante/nico-local/run.sh" || strings.HasPrefix(name, "dante/nico-dpf/") ||
			strings.HasPrefix(name, "dante/dpu-shim/") {
			t.Errorf("archive carries a removed DANTE input: %s", name)
		}
	}
}

type archiveFile struct {
	mode    int64
	content []byte
}

func archiveFiles(t *testing.T, archive []byte) map[string]archiveFile {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]archiveFile{}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		files[header.Name] = archiveFile{mode: header.Mode, content: content}
	}
	return files
}

func TestArchiveEmbedsNoCertificate(t *testing.T) {
	archive, _, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	for name, file := range archiveFiles(t, archive) {
		if strings.Contains(string(file.content), "BEGIN "+"CERTIFICATE") {
			t.Errorf("%s embeds a certificate", name)
		}
	}
}

// Every dsx-site asset carries the SPDX header in its own comment syntax, or a .license sidecar when its format has no
// comments (JSON, package lists).
func TestAssetsCarryLicenses(t *testing.T) {
	err := fs.WalkDir(assets, "assets", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || strings.HasSuffix(name, ".license") {
			return walkErr
		}
		content, err := assets.ReadFile(name)
		if err != nil {
			return err
		}
		if strings.Contains(string(content), "SPDX-License-Identifier: Apache-2.0") {
			return nil
		}
		sidecar, err := assets.ReadFile(name + ".license")
		if err != nil || !strings.Contains(string(sidecar), "SPDX-License-Identifier: Apache-2.0") {
			t.Errorf("%s has no SPDX header and no .license sidecar", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestArchiveScriptsParse(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	archive, _, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	for name, file := range archiveFiles(t, archive) {
		if !strings.HasSuffix(name, ".sh") {
			continue
		}
		command := exec.Command(bash, "-n")
		command.Stdin = bytes.NewReader(file.content)
		if output, err := command.CombinedOutput(); err != nil {
			t.Errorf("%s does not parse: %v\n%s", name, err, output)
		}
	}
}

func TestEnvForcesContainerHostKind(t *testing.T) {
	enabled := true
	site := types.Site{WorkDir: "/var/lib/dsx-site", HostKind: "host"}
	site.HostContainer.Enabled = &enabled
	env := NewClient(nil, site).env("abc")
	if env["DSX_SITE_HOST_KIND"] != "container" {
		t.Fatalf("DSX_SITE_HOST_KIND = %q, want container", env["DSX_SITE_HOST_KIND"])
	}
	if env["DSX_SITE_ASSETS_DIR"] != "/var/lib/dsx-site/assets/abc" || env["DSX_SITE_INPUTS_DIR"] != "/var/lib/dsx-site/inputs" {
		t.Fatalf("unexpected directories: %q %q", env["DSX_SITE_ASSETS_DIR"], env["DSX_SITE_INPUTS_DIR"])
	}
}

// The host container's base image is pinned by digest, and the Containerfile and host-container.sh fall back to the
// same reference as the task default.
func TestHostContainerBaseImageIsPinned(t *testing.T) {
	var site types.Site
	if err := defaults.Set(&site); err != nil {
		t.Fatal(err)
	}
	base := site.HostContainer.BaseImage
	if !regexp.MustCompile(`^docker\.io/library/ubuntu:24\.04@sha256:[0-9a-f]{64}$`).MatchString(base) {
		t.Fatalf("base_image default %q is not an Ubuntu 24.04 digest", base)
	}
	for name, want := range map[string]string{"assets/host-container/Containerfile": "ARG BASE_IMAGE=" + base + "\n",
		"assets/host-container/host-container.sh": "DSX_SITE_HOST_CONTAINER_BASE_IMAGE:-" + base + "}"} {
		content, err := assets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), want) {
			t.Errorf("%s lacks %q", name, want)
		}
	}
}

// The router image's exact pins (debian-router.packages) resolve only in a dated Debian snapshot: the scripts fall
// back to the same snapshot service as the task default, and the guest build reads the dated archive.
func TestRouterImageUsesDatedDebianSnapshot(t *testing.T) {
	var site types.Site
	if err := defaults.Set(&site); err != nil {
		t.Fatal(err)
	}
	env := NewClient(nil, site).env("abc")
	if env["DSX_SITE_DEBIAN_SNAPSHOT_URL"] != site.DebianSnapshotURL {
		t.Fatalf("DSX_SITE_DEBIAN_SNAPSHOT_URL = %q, want %q", env["DSX_SITE_DEBIAN_SNAPSHOT_URL"], site.DebianSnapshotURL)
	}
	fallback := regexp.QuoteMeta("DSX_SITE_DEBIAN_SNAPSHOT_URL:-" + site.DebianSnapshotURL + "}")
	for name, patterns := range map[string][]string{
		"assets/dsx-site.sh":                {fallback},
		"assets/site/build-vmctl-images.sh": {fallback, `(?m)^readonly debian_trixie_snapshot=\$\{DSX_SITE_SNAPSHOT_DEBIAN_TRIXIE:\?`},
		"assets/site/build-dpu-image-guest.sh": {
			regexp.QuoteMeta(`trixie "$work/rootfs.tar" "$DEBIAN_SNAPSHOT_URL/$DEBIAN_TRIXIE_SNAPSHOT/"`)},
	} {
		content, err := assets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, pattern := range patterns {
			if !regexp.MustCompile(pattern).Match(content) {
				t.Errorf("%s lacks %s", name, pattern)
			}
		}
	}
}

// The operator is honored on a host, and rejected in the host container, whose image has only the user ubuntu.
func TestSiteValidateOperator(t *testing.T) {
	enabled := true
	container := types.Site{Operator: "sim"}
	container.HostContainer.Enabled = &enabled
	defaultContainer := types.Site{}
	defaultContainer.HostContainer.Enabled = &enabled
	for name, test := range map[string]struct {
		site  types.Site
		valid bool
	}{
		"default":                 {types.Site{}, true},
		"other user on a host":    {types.Site{Operator: "sim"}, true},
		"root":                    {types.Site{Operator: "root"}, false},
		"not a user name":         {types.Site{Operator: "sim; reboot"}, false},
		"other user, container":   {container, false},
		"default user, container": {defaultContainer, true},
	} {
		if err := test.site.Validate(); (err == nil) != test.valid {
			t.Errorf("%s: Validate() = %v, want valid=%t", name, err, test.valid)
		}
	}
	if _, err := NewClient(nil, container).Stage(); err == nil || !strings.Contains(err.Error(), "host container") {
		t.Errorf("Stage() = %v, want the host container operator error", err)
	}
}

// package_snapshots takes known names with snapshot timestamps only, and each date reaches the scripts as
// DSX_SITE_SNAPSHOT_<NAME>; a name that is not set leaves package-snapshots.json's default.
func TestSitePackageSnapshots(t *testing.T) {
	for name, test := range map[string]struct {
		snapshots map[string]string
		valid     bool
	}{
		"none":              {nil, true},
		"every name":        {map[string]string{"outer_noble": "20261201T000000Z", "guest_noble": "20261022T000000Z", "guest_jammy": "20261022T000000Z", "debian_trixie": "20261120T000000Z", "edk2": "20261201T000000Z", "infrasim_builder": "20261211T050445Z"}, true},
		"unknown name":      {map[string]string{"router": "20261120T000000Z"}, false},
		"date without time": {map[string]string{"edk2": "20261201"}, false},
		"other format":      {map[string]string{"edk2": "2026-12-01T00:00:00Z"}, false},
	} {
		if err := (types.Site{PackageSnapshots: test.snapshots}).Validate(); (err == nil) != test.valid {
			t.Errorf("%s: Validate() = %v, want valid=%t", name, err, test.valid)
		}
	}
	env := NewClient(nil, types.Site{PackageSnapshots: map[string]string{"infrasim_builder": "20261211T050445Z"}}).env("digest")
	if env["DSX_SITE_SNAPSHOT_INFRASIM_BUILDER"] != "20261211T050445Z" {
		t.Errorf("DSX_SITE_SNAPSHOT_INFRASIM_BUILDER = %q, want the package_snapshots date", env["DSX_SITE_SNAPSHOT_INFRASIM_BUILDER"])
	}
	for name := range env {
		if strings.HasPrefix(name, "DSX_SITE_SNAPSHOT_") && name != "DSX_SITE_SNAPSHOT_INFRASIM_BUILDER" {
			t.Errorf("%s is set without a package_snapshots date", name)
		}
	}
}

// The endpoint inventory belongs to the configured operator, not to a fixed user.
func TestAccessPublisherHonorsOperator(t *testing.T) {
	content, err := assets.ReadFile("assets/site/publish-dsx-site-access.sh")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "ubuntu") || !strings.Contains(string(content), `chown "$operator:$operator_group"`) {
		t.Error("publish-dsx-site-access.sh does not assign the endpoint inventory to the configured operator")
	}
}

// A source revision setting is empty or a full lowercase commit SHA; Stage rejects anything else before it stages.
func TestSiteValidateRevisions(t *testing.T) {
	commit := strings.Repeat("0123456789", 4)
	for name, test := range map[string]struct {
		site  types.Site
		valid bool
	}{
		"empty":                    {types.Site{}, true},
		"full commits":             {types.Site{VmctlRevision: commit, VmctlLibraryRevision: commit, InfraSimCommit: commit}, true},
		"vmctl branch":             {types.Site{VmctlRevision: "main"}, false},
		"vmctl abbreviated":        {types.Site{VmctlRevision: commit[:12]}, false},
		"vmctl-library upper case": {types.Site{VmctlLibraryRevision: strings.ToUpper("abcdef") + commit[6:]}, false},
		"vmctl-library too long":   {types.Site{VmctlLibraryRevision: commit + "0"}, false},
		"infrasim whitespace":      {types.Site{InfraSimCommit: commit + "\n"}, false},
		"infrasim shell":           {types.Site{InfraSimCommit: commit[:39] + ";"}, false},
	} {
		if err := test.site.Validate(); (err == nil) != test.valid {
			t.Errorf("%s: Validate() = %v, want valid=%t", name, err, test.valid)
		}
	}
	if _, err := NewClient(nil, types.Site{InfraSimCommit: "main"}).Stage(); err == nil || !strings.Contains(err.Error(), "infrasim_commit") {
		t.Errorf("Stage() = %v, want the infrasim_commit error", err)
	}
}

// The scripts get a source revision variable only when its setting is set; otherwise dsx-site.sh keeps its pins.
func TestEnvPassesSourceRevisionsOnlyWhenSet(t *testing.T) {
	names := []string{"DSX_SITE_VMCTL_REVISION", "DSX_SITE_VMCTL_LIBRARY_REVISION", "DSX_SITE_INFRASIM_COMMIT"}
	env := NewClient(nil, types.Site{}).env("digest")
	for _, name := range names {
		if value, ok := env[name]; ok {
			t.Errorf("env has %s=%q without its setting", name, value)
		}
	}
	site := types.Site{VmctlRevision: strings.Repeat("a", 40), VmctlLibraryRevision: strings.Repeat("b", 40),
		InfraSimCommit: strings.Repeat("c", 40)}
	env = NewClient(nil, site).env("digest")
	for index, name := range names {
		if want := strings.Repeat(string(rune('a'+index)), 40); env[name] != want {
			t.Errorf("env %s = %q, want %q", name, env[name], want)
		}
	}
}

// The scripts get DSX_SITE_HOST_KSM only when host_ksm is on: without the setting, and with it off, their environment
// is the one they had before the setting existed, and dsx-site.sh leaves the host's KSM and the stack alone.
func TestEnvPassesHostKSMOnlyWhenOn(t *testing.T) {
	off, on := false, true
	plain := NewClient(nil, types.Site{}).env("digest")
	for name, site := range map[string]types.Site{"unset": {}, "false": {HostKSM: &off}} {
		env := NewClient(nil, site).env("digest")
		if value, ok := env["DSX_SITE_HOST_KSM"]; ok {
			t.Errorf("host_ksm %s: env has DSX_SITE_HOST_KSM=%q", name, value)
		}
		if len(env) != len(plain) {
			t.Errorf("host_ksm %s: env has %d variables, want %d", name, len(env), len(plain))
		}
		for key, value := range plain {
			if env[key] != value {
				t.Errorf("host_ksm %s: env %s = %q, want %q", name, key, env[key], value)
			}
		}
	}
	env := NewClient(nil, types.Site{HostKSM: &on}).env("digest")
	if env["DSX_SITE_HOST_KSM"] != "true" {
		t.Errorf("host_ksm true: DSX_SITE_HOST_KSM = %q, want true", env["DSX_SITE_HOST_KSM"])
	}
	if len(env) != len(plain)+1 {
		t.Errorf("host_ksm true: env has %d variables, want %d", len(env), len(plain)+1)
	}
}

// The scripts get DSX_SITE_NVOS_PASSWORD_EXPIRED and DSX_SITE_LITE_ON_POWER_SHELVES only when their settings are on,
// and both settings are off by default (NICo before 2.5 handles neither).
func TestEnvPassesTheNICo25InfraSimSettingsOnlyWhenOn(t *testing.T) {
	off, on := false, true
	plain := NewClient(nil, types.Site{}).env("digest")
	for name, c := range map[string]struct {
		variable string
		site     func(*bool) types.Site
	}{
		"nvos_password_expired": {"DSX_SITE_NVOS_PASSWORD_EXPIRED", func(v *bool) types.Site { return types.Site{NVOSPasswordExpired: v} }},
		"lite_on_power_shelves": {"DSX_SITE_LITE_ON_POWER_SHELVES", func(v *bool) types.Site { return types.Site{LiteOnPowerShelves: v} }},
	} {
		for _, v := range []*bool{nil, &off} {
			env := NewClient(nil, c.site(v)).env("digest")
			if value, ok := env[c.variable]; ok || len(env) != len(plain) {
				t.Errorf("%s %v: %s=%q, %d variables, want none and %d", name, v, c.variable, value, len(env), len(plain))
			}
		}
		env := NewClient(nil, c.site(&on)).env("digest")
		if env[c.variable] != "true" || len(env) != len(plain)+1 {
			t.Errorf("%s true: %s = %q with %d variables, want true and %d", name, c.variable, env[c.variable], len(env), len(plain)+1)
		}
	}
	var site types.Site
	if err := defaults.Set(&site); err != nil {
		t.Fatal(err)
	}
	if site.NVOSPasswordExpired == nil || *site.NVOSPasswordExpired || site.LiteOnPowerShelves == nil || *site.LiteOnPowerShelves ||
		site.NVOSPasswordExpiredEnabled() || site.LiteOnPowerShelvesEnabled() {
		t.Fatalf("defaults: nvos_password_expired %v, lite_on_power_shelves %v, want false", site.NVOSPasswordExpired, site.LiteOnPowerShelves)
	}
}

// The scripts get DSX_SITE_NTP_SERVER only when site_ntp_server is on, and the setting is off by default.
func TestEnvPassesSiteNTPServerOnlyWhenOn(t *testing.T) {
	off, on := false, true
	plain := NewClient(nil, types.Site{}).env("digest")
	for name, site := range map[string]types.Site{"unset": {}, "false": {SiteNTPServer: &off}} {
		env := NewClient(nil, site).env("digest")
		if value, ok := env["DSX_SITE_NTP_SERVER"]; ok || len(env) != len(plain) {
			t.Errorf("site_ntp_server %s: DSX_SITE_NTP_SERVER=%q, %d variables, want none and %d", name, value, len(env), len(plain))
		}
	}
	env := NewClient(nil, types.Site{SiteNTPServer: &on}).env("digest")
	if env["DSX_SITE_NTP_SERVER"] != "true" || len(env) != len(plain)+1 {
		t.Errorf("site_ntp_server true: DSX_SITE_NTP_SERVER = %q with %d variables, want true and %d",
			env["DSX_SITE_NTP_SERVER"], len(env), len(plain)+1)
	}
	// A stock DPU BMC unit turns the server on by itself: its firmware has no clock of its own.
	stock := types.Site{StockDPUBMC: types.StockDPUBMC{Units: []string{"dh3"}, FirmwareHostFile: "/firmware.fwpkg"}}
	if env := NewClient(nil, stock).env("digest"); env["DSX_SITE_NTP_SERVER"] != "true" {
		t.Errorf("stock_dpu_bmc.units without site_ntp_server: DSX_SITE_NTP_SERVER = %q, want true", env["DSX_SITE_NTP_SERVER"])
	}
	var site types.Site
	if err := defaults.Set(&site); err != nil {
		t.Fatal(err)
	}
	if site.SiteNTPServer == nil || *site.SiteNTPServer || site.NTPServerEnabled() || (types.Site{}).NTPServerEnabled() {
		t.Fatalf("site_ntp_server default = %v, want false", site.SiteNTPServer)
	}
}

// host_ksm is off unless the configuration turns it on.
func TestHostKSMDefaultsToOff(t *testing.T) {
	var site types.Site
	if err := defaults.Set(&site); err != nil {
		t.Fatal(err)
	}
	if site.HostKSM == nil || *site.HostKSM || site.KSMEnabled() {
		t.Fatalf("host_ksm default = %v, want false", site.HostKSM)
	}
	if (types.Site{}).KSMEnabled() {
		t.Fatal("KSMEnabled is true without the setting")
	}
}
