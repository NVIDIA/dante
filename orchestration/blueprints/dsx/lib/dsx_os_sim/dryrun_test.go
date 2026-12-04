// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// dryRunEvents switches the exec mode to dry-run for one test and returns a reader for the recorded action events.
func dryRunEvents(t *testing.T) func() []dante_exec.RecordEvent {
	t.Helper()
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() { dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile = previousMode, previousRecord })
	record := filepath.Join(t.TempDir(), "actions.jsonl")
	dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile = "dry-run", record
	return func() []dante_exec.RecordEvent {
		t.Helper()
		file, err := os.Open(record)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		var events []dante_exec.RecordEvent
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			var event dante_exec.RecordEvent
			if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
				t.Fatal(err)
			}
			events = append(events, event)
		}
		return events
	}
}

func dryRunSite() types.Site {
	enabled := true
	site := types.Site{WorkDir: "/var/lib/dsx-site", Operator: "ubuntu", HostKind: "host",
		Registry: "registry.example.com/dsx-site", RegistryUser: "robot", RegistryToken: "registry-secret-value",
		GitToken: "git-secret-value", RedfishPassword: strings.Repeat("ab", 32),
		TPMCAKeyFile: "/nonexistent/tpm-ca.key", TPMCACertFile: "/nonexistent/tpm-ca.crt"}
	site.HostContainer = types.HostContainer{Enabled: &enabled, Name: "dsx-site-host", Image: "localhost/dsx-site-host:24.04",
		BaseImage: "docker.io/library/ubuntu:24.04"}
	return site
}

func TestNewClientFollowsExecMode(t *testing.T) {
	dryRunEvents(t)
	if !NewClient(nil, types.Site{}).DryRun {
		t.Fatal("NewClient ignores dry-run exec mode")
	}
	dante_exec.DefaultExecMode = "normal"
	if NewClient(nil, types.Site{}).DryRun {
		t.Fatal("NewClient sets DryRun outside dry-run exec mode")
	}
}

func TestDryRunRecordsActionsWithoutSSHOrInputFiles(t *testing.T) {
	events := dryRunEvents(t)
	// A nil SSH client and missing TPM files prove that dry-run neither connects nor reads inputs.
	client := NewClient(nil, dryRunSite())
	digest, err := client.Stage()
	if err != nil {
		t.Fatal(err)
	}
	_, want, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	if digest != want {
		t.Fatalf("Stage digest = %s, want %s", digest, want)
	}
	if err := client.EnsureHostContainer(digest); err != nil {
		t.Fatal(err)
	}
	if out, err := client.Run(digest, "dsx-site.sh", nil, "vms", "bmcs"); err != nil || out != "" {
		t.Fatalf("Run = %q, %v", out, err)
	}
	if _, err := client.RunOnHost(digest, "validate-host.sh", map[string]string{"DSX_SITE_FIX": "false"}); err != nil {
		t.Fatal(err)
	}
	if err := client.RemoveHostContainer(digest); err != nil {
		t.Fatal(err)
	}
	recorded := events()
	var actions []string
	for _, event := range recorded {
		actions = append(actions, event.Action)
		payload, _ := event.Payload.(string)
		for _, secret := range []string{"registry-secret-value", "git-secret-value", strings.Repeat("ab", 32)} {
			if strings.Contains(payload, secret) {
				t.Errorf("%s payload leaks a secret: %s", event.Action, payload)
			}
		}
		if !strings.Contains(payload, digest) {
			t.Errorf("%s payload lacks the asset digest: %s", event.Action, payload)
		}
	}
	wantActions := []string{"stage dsx-site assets", "start dsx-site host container", "run dsx-site script",
		"run dsx-site script", "remove dsx-site host container"}
	if strings.Join(actions, ",") != strings.Join(wantActions, ",") {
		t.Fatalf("actions = %v, want %v", actions, wantActions)
	}
	stage, _ := recorded[0].Payload.(string)
	for _, name := range []string{"git-token", "redfish-password", "registry-auth.json", "tpm-ca-cert", "tpm-ca-key"} {
		if !strings.Contains(stage, name) {
			t.Errorf("stage payload lacks input %s: %s", name, stage)
		}
	}
	run, _ := recorded[2].Payload.(string)
	for _, part := range []string{`"script":"dsx-site.sh"`, `"args":["vms","bmcs"]`, `"host_container":true`} {
		if !strings.Contains(run, part) {
			t.Errorf("run payload lacks %s: %s", part, run)
		}
	}
	onHost, _ := recorded[3].Payload.(string)
	for _, part := range []string{`"script":"validate-host.sh"`, `"DSX_SITE_FIX":"false"`, `"host_container":false`} {
		if !strings.Contains(onHost, part) {
			t.Errorf("host run payload lacks %s: %s", part, onHost)
		}
	}
}

func TestDryRunHostContainerDisabledRecordsNothing(t *testing.T) {
	events := dryRunEvents(t)
	client := NewClient(nil, types.Site{WorkDir: "/var/lib/dsx-site"})
	if err := client.EnsureHostContainer("abc"); err != nil {
		t.Fatal(err)
	}
	if err := client.RemoveHostContainer("abc"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dante_exec.DefaultRecordFile); !os.IsNotExist(err) {
		t.Fatalf("disabled host container recorded events: %v", events())
	}
}

// A dry run records host_ksm on the script runs when it is on, and not otherwise.
func TestDryRunRecordsHostKSMOnlyWhenOn(t *testing.T) {
	events := dryRunEvents(t)
	on := true
	for _, site := range []types.Site{{WorkDir: "/var/lib/dsx-site"}, {WorkDir: "/var/lib/dsx-site", HostKSM: &on}} {
		if _, err := NewClient(nil, site).Run("digest", "dsx-site.sh", nil, "all"); err != nil {
			t.Fatal(err)
		}
	}
	recorded := events()
	if len(recorded) != 2 {
		t.Fatalf("recorded %d events, want 2", len(recorded))
	}
	without, _ := recorded[0].Payload.(string)
	with, _ := recorded[1].Payload.(string)
	if strings.Contains(without, "host_ksm") {
		t.Errorf("payload names host_ksm although it is off: %s", without)
	}
	if !strings.Contains(with, `"host_ksm":true`) {
		t.Errorf("payload lacks host_ksm although it is on: %s", with)
	}
}
