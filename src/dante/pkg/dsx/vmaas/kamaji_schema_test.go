// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestKamajiDataStoreSchemaGuards(t *testing.T) {
	output, err := exec.Command("python3", "assets/test_kamaji_datastore_schema.py").CombinedOutput()
	if err != nil {
		t.Fatalf("schema guards: %v\n%s", err, output)
	}
}
func TestPreparedChartIsInstalledAfterPreparation(t *testing.T) {
	dir := t.TempDir()
	events := filepath.Join(dir, "events")
	stub := `#!/usr/bin/env python3
import json,os,pathlib,sys
args=sys.argv[1:]
with open(os.environ['EVENTS'],'a') as f:f.write(json.dumps(args)+'\n')
if args[0]=='pull':
 path=pathlib.Path(args[args.index('--untardir')+1])/'kamaji';path.mkdir();(path/'fixture').write_text('selected-chart')
elif args[0]=='status':print('{}')
elif args[0]=='upgrade':
 assert pathlib.Path(args[3],'fixture').read_text()=='selected-chart'
 assert '--version' not in args
else:raise AssertionError(args)
`
	if err := os.WriteFile(filepath.Join(dir, "helm"), []byte(stub), 0755); err != nil {
		t.Fatal(err)
	}
	script, _ := releaseScript(release{name: "kamaji", namespace: "test", chartRef: "repo/kamaji", version: "1.4.0", prepareChartScript: `test "$(cat "$chart_dir/kamaji/fixture")" = selected-chart
printf 'prepared\n' >> "$EVENTS"
`})
	cmd := exec.Command("bash", "-eu", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "EVENTS="+events)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	raw, err := os.ReadFile(events)
	if err != nil {
		t.Fatal(err)
	}
	log := string(raw)
	if strings.Count(log, `"pull"`) != 1 || strings.Index(log, "prepared") > strings.Index(log, `"upgrade"`) {
		t.Fatal(log)
	}
	if !strings.Contains(log, `"--version", "1.4.0"`) {
		t.Fatal(log)
	}
}
func TestKamajiDataStoreReadinessIsCurrent(t *testing.T) {
	begin := strings.Index(kamajiReadyScript, `if [ "${DANTE_KAMAJI_DATASTORE_READY_REQUIRED`)
	if begin < 0 {
		t.Fatal("readiness block missing")
	}
	for _, tc := range []struct {
		name, ready, observed, required, waitExit string
		fails                                     bool
	}{
		{"ready", "true", "2", "1", "0", false},
		{"not-ready", "false", "2", "1", "0", true},
		{"stale", "true", "1", "1", "0", true},
		{"wait-failed", "true", "2", "1", "1", true},
		{"old-chart", "false", "1", "0", "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			stub := `#!/bin/sh
if [ "$2" = wait ]; then exit "$WAIT_EXIT"; fi
printf '{"metadata":{"generation":2},"status":{"ready":%s,"observedGeneration":%s}}' "$READY" "$OBSERVED"
`
			if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte(stub), 0755); err != nil {
				t.Fatal(err)
			}
			command := exec.Command("bash", "-eu", "-c", "ds=default\n"+kamajiReadyScript[begin:])
			command.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DANTE_KAMAJI_DATASTORE_READY_REQUIRED="+tc.required, "WAIT_EXIT="+tc.waitExit, "READY="+tc.ready, "OBSERVED="+tc.observed)
			output, err := command.CombinedOutput()
			if (err != nil) != tc.fails {
				t.Fatalf("err=%v output=%s", err, output)
			}
		})
	}
}
