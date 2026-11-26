// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package dpf

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dpf/types"
)

func TestServiceCredentialPreservesExistingValue(t *testing.T) {
	root := t.TempDir()
	fake := filepath.Join(root, "kubectl")
	body := `#!/usr/bin/env python3
import base64,json,os,pathlib,sys
p=pathlib.Path(os.environ['CREDENTIAL_FIXTURE'])
a=sys.argv[1:]
if a[0]=='get':
 if p.exists(): print(p.read_text() if a[-1]=='json' else 'secret/hbn-user-password')
elif a[0]=='create':
 source=next(x.split('=',2)[2] for x in a if x.startswith('--from-file='))
 p.write_text(json.dumps({'data':{'password':base64.b64encode(pathlib.Path(source).read_bytes()).decode()}}))
elif a[0]!='label': sys.exit(99)
`
	if err := os.WriteFile(fake, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	conf := testDeployConfig(root)
	conf.KubectlPath = fake
	conf.ServiceCredentials = []types.ServiceCredential{{Name: "hbn-user-password", Namespace: "dpf-operator-system", Key: "password"}}
	script, _, err := deployScript(conf)
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(script, "credential_name=")
	end := strings.Index(script[start:], " --overwrite\n") + start + len(" --overwrite\n")
	script = "set -euo pipefail\ndpf_work=" + shellQuote(root) + "\n" + script[start:end]
	fixture := filepath.Join(root, "secret.json")
	run := func() {
		t.Helper()
		cmd := exec.Command("bash", "-c", script)
		cmd.Env = append(os.Environ(), "CREDENTIAL_FIXTURE="+fixture)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("credential setup: %v: %s", err, out)
		}
	}
	run()
	before, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	run()
	after, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("existing credential rotated")
	}
	if _, err := os.Stat(filepath.Join(root, "credential")); !os.IsNotExist(err) {
		t.Fatal("temporary credential remains")
	}
}
