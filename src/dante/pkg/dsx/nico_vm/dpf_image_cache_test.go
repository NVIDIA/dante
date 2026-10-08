// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestPatchedBMCCacheDistinguishesMissingFromDenied(t *testing.T) {
	for _, architecture := range []struct {
		name, uname, wrongPlatform string
	}{
		{"amd64", "x86_64", "linux/arm64"},
		{"arm64", "aarch64", "linux/amd64"},
	} {
		for _, selection := range []string{"implicit", "canonical", "revision-only", "explicit-alias", "local", "other-repository", "other-revision"} {
			eligible := selection == "implicit" || selection == "canonical" || selection == "revision-only" || selection == "explicit-alias"
			modes := []string{"hit"}
			if eligible {
				modes = []string{"hit", "missing", "denied", "wrong-platform", "wrong-identity", "corrupt"}
			}
			for _, mode := range modes {
				t.Run(architecture.name+"/"+selection+"/"+mode, func(t *testing.T) {
					root := t.TempDir()
					bin := filepath.Join(root, "bin")
					bmc := filepath.Join(root, "examples/nico-local")
					for _, dir := range []string{bin, bmc, filepath.Join(root, "dante")} {
						if err := os.MkdirAll(dir, 0755); err != nil {
							t.Fatal(err)
						}
					}
					helper, err := os.ReadFile("assets/adapter/image-cache.sh")
					if err != nil {
						t.Fatal(err)
					}
					if err = os.WriteFile(filepath.Join(root, "dante/image-cache.sh"), helper, 0600); err != nil {
						t.Fatal(err)
					}
					fixtures := map[string]string{
						filepath.Join(bmc, "image-reference.sh"): "#!/bin/sh\nprintf 'localhost:5000/nico/bmc-mock:nico-local\\n'\n",
						filepath.Join(bmc, "build-bmc-mock.sh"):  "#!/bin/sh\nprintf 'BUILD\\n' >>\"$DPF_CACHE_LOG\"\n",
						filepath.Join(bin, "skopeo"):             "#!/bin/sh\nexit 0\n",
						filepath.Join(bin, "uname"):              "#!/bin/sh\n[ \"$1\" = -m ] || exit 1\nprintf '%s\\n' \"$DPF_CACHE_UNAME\"\n",
						filepath.Join(bin, "docker"): `#!/bin/bash
printf '%s\n' "$*" >>"$DPF_CACHE_LOG"
if [[ $1 == manifest ]]; then
 case "$DPF_CACHE_MODE" in
 missing) echo 'manifest unknown' >&2; exit 1;;
 denied) echo 'unauthorized: authentication required' >&2; exit 1;;
 esac
fi
if [[ $1 == pull && $DPF_CACHE_MODE == corrupt ]]; then echo 'content digest mismatch' >&2; exit 1; fi
if [[ $1 == image ]]; then
 if [[ ${4:-} == *Config.Labels* && $DPF_CACHE_MODE == wrong-identity ]]; then echo 'different-revision wrong-patch'; exit 0; fi
 if [[ ${4:-} == *Config.Labels* ]]; then printf '%s %s\n' "$DANTE_DPF_BMC_SOURCE_REVISION" "$DANTE_DPF_BMC_PATCH_SHA256"; exit 0; fi
 if [[ $DPF_CACHE_MODE == wrong-platform ]]; then
  printf '%s\n' "$DPF_CACHE_WRONG_PLATFORM"
 else
  printf '%s\n' "$DPF_CACHE_PLATFORM"
 fi
fi
`,
					}
					for path, body := range fixtures {
						if err = os.WriteFile(path, []byte(body), 0755); err != nil {
							t.Fatal(err)
						}
					}
					cache := cachetypes.Config{Repository: "nvcr.io/org/team"}
					if selection == "explicit-alias" {
						cache.Images = map[string]cachetypes.Reference{"nico-dpf-bmc-mock": {Tag: "selected-bundle.1"}}
					}
					env, err := DPFImageCacheEnvironment(cache, "")
					if err != nil {
						t.Fatal(err)
					}
					log := filepath.Join(root, "commands")
					cmd := exec.Command("bash", "assets/adapter/build-bmc.sh")
					cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DANTE_DPF_SOURCE="+root, "DANTE_DPF_RUNTIME="+root, "DANTE_DPF_REGISTRY=localhost:5000", "DANTE_DPF_REPOSITORY=nico", "DPF_CACHE_MODE="+mode, "DPF_CACHE_LOG="+log)
					cmd.Env = append(cmd.Env, "DPF_CACHE_UNAME="+architecture.uname, "DPF_CACHE_PLATFORM=linux/"+architecture.name, "DPF_CACHE_WRONG_PLATFORM="+architecture.wrongPlatform)
					switch selection {
					case "canonical":
						cmd.Env = append(cmd.Env, "NICO_BMC_SOURCE_REPOSITORY="+DefaultBMCSourceRepository, "NICO_BMC_SOURCE_REVISION="+DefaultBMCSourceRevision)
					case "revision-only":
						cmd.Env = append(cmd.Env, "NICO_BMC_SOURCE_REVISION="+DefaultBMCSourceRevision)
					case "local":
						cmd.Env = append(cmd.Env, "NICO_BMC_SOURCE_PATH="+filepath.Join(root, "local-source"))
					case "other-repository":
						cmd.Env = append(cmd.Env, "NICO_BMC_SOURCE_REPOSITORY=https://example.invalid/custom.git", "NICO_BMC_SOURCE_REVISION="+DefaultBMCSourceRevision)
					case "other-revision":
						cmd.Env = append(cmd.Env, "NICO_BMC_SOURCE_REVISION="+strings.Repeat("a", 40))
					}
					for key, value := range env {
						cmd.Env = append(cmd.Env, key+"="+value)
					}
					output, err := cmd.CombinedOutput()
					if (err != nil) != (mode == "denied" || mode == "wrong-platform" || mode == "wrong-identity" || mode == "corrupt") {
						t.Fatalf("unexpected result: %v %s", err, output)
					}
					if mode == "wrong-identity" && (!strings.Contains(string(output), "expected "+DefaultBMCSourceRevision) ||
						!strings.Contains(string(output), "actual different-revision wrong-patch")) {
						t.Fatalf("identity mismatch omitted expected or actual labels: %s", output)
					}
					data, err := os.ReadFile(log)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(string(data), "BUILD\n") != (mode == "missing" || !eligible) {
						t.Fatalf("wrong source fallback: %s", data)
					}
					if eligible && mode != "denied" && mode != "missing" && !strings.Contains(string(data), "pull --platform linux/"+architecture.name+" ") {
						t.Fatalf("pull did not select the host architecture: %s", data)
					}
					if !eligible && strings.Contains(string(data), "manifest inspect") {
						t.Fatalf("custom source used the pinned cache: %s", data)
					}
					if mode == "missing" && !strings.Contains(string(data), "image inspect --format {{.Os}}/{{.Architecture}} localhost:5000/nico/bmc-mock:nico-local") {
						t.Fatalf("source output platform was not checked: %s", data)
					}
					if (mode == "denied" || mode == "wrong-platform" || mode == "wrong-identity" || mode == "corrupt") && strings.Contains(string(data), "push ") {
						t.Fatalf("failed cache lookup published an image: %s", data)
					}
				})
			}
		}
	}

}

func TestPublicCNIBasePullIsolatesRegistryCredentials(t *testing.T) {
	for _, mode := range []string{"success", "failed"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "bin")
			credentialDir := filepath.Join(root, "docker-auth")
			for _, directory := range []string{bin, credentialDir} {
				if err := os.MkdirAll(directory, 0700); err != nil {
					t.Fatal(err)
				}
			}
			credentialPath := filepath.Join(credentialDir, "config.json")
			credentialContents := []byte(`{"auths":{"nvcr.io":{"auth":"test-placeholder"}}}`)
			if err := os.WriteFile(credentialPath, credentialContents, 0600); err != nil {
				t.Fatal(err)
			}
			stub := `#!/bin/bash
set -euo pipefail
[[ $1 == --config && $2 != "$DOCKER_CONFIG" && -d $2 && ! -e $2/config.json ]]
[[ $3 == pull && $4 == --platform && $5 == linux/arm64 ]]
[[ $6 == nvcr.io/nvidia/doca/ovs-cni-plugin@sha256:162caeb599709a48bd847beadd9ea158b657158b64a7313ef9d9ea8862ead41e ]]
printf '%s' "$2" >"$DPF_ANONYMOUS_CONFIG_LOG"
[[ $DPF_PULL_MODE == success ]]
`
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0755); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(root, "anonymous-config-path")
			cmd := exec.Command("bash", "-c", `set -euo pipefail
source assets/adapter/image-cache.sh
dante_dpf_pull_public_cni nvcr.io/nvidia/doca/ovs-cni-plugin@sha256:162caeb599709a48bd847beadd9ea158b657158b64a7313ef9d9ea8862ead41e
`)
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DOCKER_CONFIG="+credentialDir,
				"DANTE_DPF_IMAGE_CACHE_HELPERS=", "DPF_ANONYMOUS_CONFIG_LOG="+log, "DPF_PULL_MODE="+mode)
			output, err := cmd.CombinedOutput()
			if (err != nil) != (mode == "failed") {
				t.Fatalf("public base pull hid failure or did not isolate credentials: %v %s", err, output)
			}
			path, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(string(path)); !os.IsNotExist(err) {
				t.Fatalf("anonymous Docker configuration was not removed: %v", err)
			}
			preserved, err := os.ReadFile(credentialPath)
			if err != nil || string(preserved) != string(credentialContents) {
				t.Fatalf("publication credentials were changed: %v", err)
			}
		})
	}
}
