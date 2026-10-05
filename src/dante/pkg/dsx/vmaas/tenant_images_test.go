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

	imagetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
	"gopkg.in/yaml.v3"
)

func mirroredTenantRequest() TenantControlPlaneRequest {
	r := TenantControlPlaneRequest{}.withDefaults()
	r.Images = imagetypes.TenantImages{ControlPlaneRepository: "nvcr.io/org/team", CoreDNSRepository: "nvcr.io/org/team", CoreDNSTag: "v1.14.2", KonnectivityServerRepository: "nvcr.io/org/team/proxy-server", KonnectivityAgentRepository: "nvcr.io/org/team/proxy-agent", PullSecretName: "tenant-images"}
	return r
}

func TestTenantImageOverridesUseSupportedCRFieldsAndPreserveVersions(t *testing.T) {
	req := mirroredTenantRequest()
	manifest, err := tenantControlPlaneManifest(req)
	if err != nil {
		t.Fatal(err)
	}
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(manifest), &document); err != nil {
		t.Fatal(err)
	}
	root := document.Content[0]
	for _, item := range []struct {
		keys []string
		want string
	}{
		{[]string{"spec", "controlPlane", "deployment", "registrySettings", "registry"}, "nvcr.io/org/team"},
		{[]string{"spec", "controlPlane", "deployment", "serviceAccountName"}, "dante-tenant-images"},
		{[]string{"spec", "kubernetes", "version"}, req.KubernetesVersion},
		{[]string{"spec", "addons", "coreDNS", "imageRepository"}, "nvcr.io/org/team"},
		{[]string{"spec", "addons", "coreDNS", "imageTag"}, "v1.14.2"},
		{[]string{"spec", "addons", "konnectivity", "server", "image"}, "nvcr.io/org/team/proxy-server"},
		{[]string{"spec", "addons", "konnectivity", "server", "version"}, req.KonnectivityVersion},
		{[]string{"spec", "addons", "konnectivity", "agent", "image"}, "nvcr.io/org/team/proxy-agent"},
	} {
		if got := nodeValue(root, item.keys...); got != item.want {
			t.Errorf("%v=%q want %q", item.keys, got, item.want)
		}
	}
	bootstrap, err := tenantBootstrapManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(bootstrap, "addons:") {
		t.Fatal("bootstrap must not wait for addons before credentials exist")
	}
	if !strings.Contains(bootstrap, "nvcr.io/org/team") {
		t.Fatal("bootstrap lost control-plane image selection")
	}
	base, err := tenantControlPlaneManifest(TenantControlPlaneRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(base, "registrySettings:") || strings.Contains(base, "dante-tenant-images") {
		t.Fatal("empty image options changed defaults")
	}
	for _, edit := range []func(*TenantControlPlaneRequest){
		func(r *TenantControlPlaneRequest) { r.Images.CoreDNSTag = "" },
		func(r *TenantControlPlaneRequest) { r.Images.ControlPlaneRepository = "https://nvcr.io/org/team" },
		func(r *TenantControlPlaneRequest) {
			r.Images.KonnectivityAgentRepository = "nvcr.io/org/team/agent:wrong"
		},
		func(r *TenantControlPlaneRequest) { r.Images.PullSecretName = "bad/name" },
	} {
		r := req
		edit(&r)
		if _, err := tenantControlPlaneManifest(r); err == nil {
			t.Fatal("invalid image configuration accepted")
		}
	}
}

func TestTenantCredentialBootstrapDoesNotWaitForAddonReadiness(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new", true: "existing"}[existing], func(t *testing.T) {
			directory := t.TempDir()
			stub := `#!/usr/bin/env python3
import base64,json,os,sys
from pathlib import Path
a=sys.argv[1:]; entry={"args":a}
if "apply" in a: entry["stdin"]=sys.stdin.read()
if "--patch-file" in a: entry["patch"]=json.loads(Path(a[a.index("--patch-file")+1]).read_text())
with open(os.environ["CALLS"],"a") as f: f.write(json.dumps(entry)+"\n")
if "get" in a and "tenantcontrolplane" in a:
 if os.environ["EXISTING"]=="yes": print("tenantcontrolplane/tenant")
elif "get" in a and "secret" in a:
 name=a[a.index("secret")+1]
 if name=="tenant-admin-kubeconfig": print(json.dumps({"data":{"admin.conf":base64.b64encode(b"clusters: []\n").decode()}}))
 else: print(json.dumps({"apiVersion":"v1","kind":"Secret","metadata":{"name":name},"type":"kubernetes.io/dockerconfigjson","data":{".dockerconfigjson":"e30="}}))
elif "get" in a and "serviceaccount" in a:
 print(json.dumps({"metadata":{"resourceVersion":"7"},"imagePullSecrets":[{"name":"keep-existing"}]}))
elif "get" in a and "--raw" in a: print("ok")
`
			if err := os.WriteFile(filepath.Join(directory, "microk8s"), []byte(stub), 0700); err != nil {
				t.Fatal(err)
			}
			req := mirroredTenantRequest()
			full, err := tenantControlPlaneManifest(req)
			if err != nil {
				t.Fatal(err)
			}
			bootstrap, err := tenantBootstrapManifest(full)
			if err != nil {
				t.Fatal(err)
			}
			command := exec.Command("bash", "-c", tenantImageCredentialsScript)
			state := "no"
			if existing {
				state = "yes"
			}
			command.Env = append(os.Environ(), "PATH="+directory+":"+os.Getenv("PATH"), "CALLS="+filepath.Join(directory, "calls"), "EXISTING="+state, "TMPDIR="+directory, "DANTE_TENANT_NAMESPACE=dsx-ll-tenant-0", "DANTE_TENANT_NAME=tenant", "DANTE_IMAGE_SECRET=tenant-images", "DANTE_IMAGE_SERVICE_ACCOUNT=dante-tenant-images", "DANTE_KUBECONFIG_SECRET=tenant-admin-kubeconfig", "DANTE_TCP_TIMEOUT=1", "DANTE_TCP_BOOTSTRAP="+bootstrap)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("bootstrap: %v\n%s", err, output)
			}
			data, err := os.ReadFile(filepath.Join(directory, "calls"))
			if err != nil {
				t.Fatal(err)
			}
			var appliedTCP, readyCall, secretCall, patches int
			for index, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				var entry struct {
					Args  []string `json:"args"`
					Stdin string   `json:"stdin"`
					Patch []struct {
						Value json.RawMessage `json:"value"`
					} `json:"patch"`
				}
				if err := json.Unmarshal([]byte(line), &entry); err != nil {
					t.Fatal(err)
				}
				args := strings.Join(entry.Args, " ")
				if strings.Contains(entry.Stdin, "kind: TenantControlPlane") {
					appliedTCP++
					if strings.Contains(entry.Stdin, "addons:") {
						t.Fatal("addons enabled before credentials")
					}
				}
				if strings.Contains(args, "get --raw /readyz") {
					readyCall = index
				}
				if strings.Contains(entry.Stdin, `"kind": "Secret"`) && strings.Contains(args, "--kubeconfig") {
					secretCall = index
				}
				if strings.Contains(args, "patch serviceaccount") {
					patches++
					if len(entry.Patch) != 2 || !strings.Contains(string(entry.Patch[1].Value), "keep-existing") || !strings.Contains(string(entry.Patch[1].Value), "tenant-images") {
						t.Fatal("existing service-account pull references lost")
					}
				}
				if strings.Contains(args, "rollout") || strings.Contains(args, "get pods") {
					t.Fatal("credential bootstrap waited for workload scheduling")
				}
			}
			expected := 1
			if existing {
				expected = 0
			}
			if appliedTCP != expected || readyCall == 0 || secretCall <= readyCall || patches != 2 {
				t.Fatalf("incorrect API/credential ordering: tcp=%d ready=%d secret=%d patches=%d", appliedTCP, readyCall, secretCall, patches)
			}
		})
	}
}

func TestJumpServerAcceptsExplicitMirrorAndSecret(t *testing.T) {
	manifest, err := jumpServerManifest(JumpServerRequest{TenantNamespace: "tenant", TenantName: "tenant", Image: "nvcr.io/org/team/ubuntu:24.04", PullSecretName: "tenant-images"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(manifest, "nvcr.io/org/team/ubuntu:24.04") || !strings.Contains(manifest, "imagePullSecrets:") {
		t.Fatal("jump server mirror or credentials absent")
	}
	if _, err := jumpServerManifest(JumpServerRequest{Image: "bad\nimage"}); err == nil {
		t.Fatal("invalid jump image accepted")
	}
}
