// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

func TestKamajiDataStoreSchemaGuards(t *testing.T) {
	output, err := exec.Command("python3", "assets/test_kamaji_datastore_schema.py").CombinedOutput()
	if err != nil {
		t.Fatalf("schema guards: %v\n%s", err, output)
	}
}

func TestKamajiDPFKubeletCompatibilityGuards(t *testing.T) {
	output, err := exec.Command("python3", "assets/test_kamaji_dpf_kubelet.py").CombinedOutput()
	if err != nil {
		t.Fatalf("DPF kubelet compatibility: %v\n%s", err, output)
	}
}

func TestKamajiDPFPreparationAndPostcheckSurroundHelmUpgrade(t *testing.T) {
	for _, removeProof := range []bool{false, true} {
		t.Run(map[bool]string{false: "proof-preserved", true: "missing-postcheck-proof"}[removeProof], func(t *testing.T) {
			dir := t.TempDir()
			helper := `#!/usr/bin/env python3
import json,os,pathlib,sys
args=sys.argv[1:]
if args[0]=='pull':
 chart=pathlib.Path(args[args.index('--untardir')+1])/'kamaji';(chart/'crds').mkdir(parents=True)
 status={'type':'object','properties':{}}
 fields={'configurationJSONPatches':{'type':'array','items':{'type':'object'}}}
 for name,properties in [('datastores',{'status':status}),('tenantcontrolplanes',{'spec':{'properties':{'kubernetes':{'properties':{'kubelet':{'properties':fields}}}}}})]:
  crd={'kind':'CustomResourceDefinition','metadata':{'name':name+'.kamaji.clastix.io','uid':'crd-uid','resourceVersion':'1'},'spec':{'group':'kamaji.clastix.io','versions':[{'name':'v1alpha1','served':True,'storage':True,'schema':{'openAPIV3Schema':{'properties':properties}}}]}}
  (chart/'crds'/('kamaji.clastix.io_'+name+'.yaml')).write_text(json.dumps(crd))
 pathlib.Path(os.environ['CHART_PATH']).write_text(str(chart))
elif args[0]=='status': print('{}')
elif args[0]=='upgrade':
 chart=pathlib.Path(args[3]);state=chart.parent/'dante-kamaji-dpf-state.json'
 assert state.is_file() and not json.loads(state.read_text())['required']
 assert state.stat().st_mode & 0o777 == 0o600
 assert '--version' not in args
 pathlib.Path(os.environ['UPGRADED']).write_text('upgraded')
else:raise AssertionError(args)
`
			kubectl := `#!/usr/bin/env python3
import os,pathlib,sys
args=sys.argv[1:]
assert args.pop(0)=='kubectl'
if args[0]=='-n':args=args[2:]
chart=pathlib.Path(pathlib.Path(os.environ['CHART_PATH']).read_text())
if args[:2]==['get','crd']:
 name=args[2]
 if name=='dpuclusters.provisioning.dpu.nvidia.com':sys.exit(0)
 print((chart/'crds'/('kamaji.clastix.io_'+name.split('.')[0]+'.yaml')).read_text());sys.exit(0)
assert pathlib.Path(os.environ['UPGRADED']).is_file(),args
if args[0] in ('wait','rollout'):sys.exit(0)
if args[:2]==['get','pods']:print('kamaji-test')
elif args[:2]==['get','pod']:print('Running' if 'phase' in args[-1] else '0')
elif args[:2]==['get','statefulset']:pass
elif args[:2]==['get','datastore']:
 pathlib.Path(os.environ['READY']).write_text('ready')
 if os.environ['REMOVE_PROOF']=='true':(chart.parent/'dante-kamaji-dpf-state.json').unlink(missing_ok=True)
 print('{}')
else:raise AssertionError(args)
`
			for name, body := range map[string]string{"helm": helper, "microk8s": kubectl, "sleep": "#!/bin/sh\nexit 0\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0755); err != nil {
					t.Fatal(err)
				}
			}
			originalPath := os.Getenv("PATH")
			invocations, _ := hostQEMUTestExecution(t, "standard")
			captureDir := filepath.Dir(invocations)
			capture := `#!/usr/bin/env python3
import json,os,pathlib,sys
pathlib.Path(__file__).with_name('captured.json').write_text(json.dumps({'args':sys.argv[1:],'environment':{k:v for k,v in os.environ.items() if k.startswith('DANTE_')}}))
`
			if err := os.WriteFile(filepath.Join(captureDir, "bash"), []byte(capture), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", captureDir+":"+originalPath)
			if err := DeployKamaji(nico.NewClient(""), KamajiRequest{}); err != nil {
				t.Fatal(err)
			}
			capturedBytes, err := os.ReadFile(filepath.Join(captureDir, "captured.json"))
			if err != nil {
				t.Fatal(err)
			}
			var captured struct {
				Args        []string          `json:"args"`
				Environment map[string]string `json:"environment"`
			}
			if err := json.Unmarshal(capturedBytes, &captured); err != nil || len(captured.Args) != 2 || captured.Args[0] != "-c" {
				t.Fatalf("capturing actual DeployKamaji script: %v", err)
			}
			// Execute the actual public-client script against fake external tools.
			command := exec.Command("/bin/bash", "-eu", "-c", captured.Args[1])
			command.Env = append(os.Environ(), "PATH="+dir+":"+originalPath, "TMPDIR="+dir, "CHART_PATH="+filepath.Join(dir, "chart-path"), "UPGRADED="+filepath.Join(dir, "upgraded"), "READY="+filepath.Join(dir, "ready"), "REMOVE_PROOF="+map[bool]string{false: "false", true: "true"}[removeProof])
			for key, value := range captured.Environment {
				command.Env = append(command.Env, key+"="+value)
			}
			output, err := command.CombinedOutput()
			if (err != nil) != removeProof {
				t.Fatalf("removeProof=%v err=%v output=%s", removeProof, err, output)
			}
			if _, err := os.Stat(filepath.Join(dir, "ready")); err != nil {
				t.Fatal("actual DeployKamaji readiness was not executed before the postcheck")
			}
		})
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
