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

func TestBMCStagingTransportPreservesTLSAndFailureBoundaries(t *testing.T) {
	for _, architecture := range []string{"arm64", "amd64"} {
		for _, mode := range []string{"hit", "missing", "denied", "source-wrong-platform", "source-failed", "staging-failed"} {
			t.Run(architecture+"/"+mode, func(t *testing.T) {
				root := t.TempDir()
				bin := filepath.Join(root, "bin")
				bmc := filepath.Join(root, "examples/nico-local")
				for _, directory := range []string{bin, bmc, filepath.Join(root, "dante")} {
					if err := os.MkdirAll(directory, 0755); err != nil {
						t.Fatal(err)
					}
				}
				helper, err := os.ReadFile("assets/adapter/image-cache.sh")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "dante/image-cache.sh"), helper, 0600); err != nil {
					t.Fatal(err)
				}
				fixtures := map[string]string{
					filepath.Join(bmc, "image-reference.sh"): "#!/bin/sh\nprintf '%s/bmc-mock:nico-local\\n' \"$1\"\n",
					filepath.Join(bmc, "build-bmc-mock.sh"): `#!/bin/sh
printf 'BUILD\n' >>"$BMC_TEST_LOG"
[ "$BMC_TEST_MODE" != source-failed ] || exit 41
`,
					filepath.Join(bin, "uname"): "#!/bin/sh\nprintf '%s\\n' \"$BMC_TEST_ARCH\"\n",
					filepath.Join(bin, "docker"): `#!/bin/bash
set -euo pipefail
printf 'DOCKER %s\n' "$*" >>"$BMC_TEST_LOG"
case "$1" in
 manifest)
  case "$BMC_TEST_MODE" in
   missing|source-*) echo 'manifest unknown' >&2; exit 1 ;;
   denied) echo 'unauthorized: authentication required' >&2; exit 1 ;;
  esac ;;
 image)
  if [[ ${4:-} == *Config.Labels* ]]; then printf '%s %s\n' "$DANTE_DPF_BMC_SOURCE_REVISION" "$DANTE_DPF_BMC_PATCH_SHA256"; exit 0; fi
  if [[ $BMC_TEST_MODE == source-wrong-platform ]]; then echo linux/wrong;
  else printf 'linux/%s\n' "$BMC_TEST_ARCH"; fi ;;
 pull) [[ $* == "pull --platform linux/$BMC_TEST_ARCH $BMC_TEST_REMOTE" ]] ;;
 push) [[ $2 == "$BMC_TEST_REMOTE" ]] ;;
 tag) ;;
 *) exit 91 ;;
esac
`,
					filepath.Join(bin, "skopeo"): `#!/bin/bash
set -euo pipefail
printf 'SKOPEO %s\n' "$*" >>"$BMC_TEST_LOG"
[[ $* == 'copy --dest-no-creds --dest-tls-verify=false docker-daemon:192.0.2.1:32000/nico/bmc-mock:nico-local docker://192.0.2.1:32000/nico/bmc-mock:nico-local' ]]
[[ $BMC_TEST_MODE != staging-failed ]] || exit 23
`,
				}
				for name, content := range fixtures {
					if err := os.WriteFile(name, []byte(content), 0755); err != nil {
						t.Fatal(err)
					}
				}
				environment, err := DPFImageCacheEnvironment(cachetypes.Config{Repository: "nvcr.io/org/team"}, "")
				if err != nil {
					t.Fatal(err)
				}
				log := filepath.Join(root, "calls")
				remote := environment["DANTE_DPF_BMC_CACHE_IMAGE"]
				command := exec.Command("bash", "assets/adapter/build-bmc.sh")
				command.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"),
					"DANTE_DPF_SOURCE="+root, "DANTE_DPF_RUNTIME="+root,
					"DANTE_DPF_REGISTRY=192.0.2.1:32000", "DANTE_DPF_REPOSITORY=nico",
					"BMC_TEST_ARCH="+architecture, "BMC_TEST_MODE="+mode,
					"BMC_TEST_LOG="+log, "BMC_TEST_REMOTE="+remote)
				for key, value := range environment {
					command.Env = append(command.Env, key+"="+value)
				}
				output, runErr := command.CombinedOutput()
				wantSuccess := mode == "hit" || mode == "missing"
				if (runErr == nil) != wantSuccess {
					t.Fatalf("unexpected result: %v\n%s", runErr, output)
				}
				data, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				calls := string(data)
				wantBuild := mode == "missing" || strings.HasPrefix(mode, "source-")
				if strings.Contains(calls, "BUILD\n") != wantBuild {
					t.Fatalf("incorrect source fallback: %s", calls)
				}
				wantStaging := wantSuccess || mode == "staging-failed"
				if strings.Contains(calls, "SKOPEO ") != wantStaging {
					t.Fatalf("incorrect staging publication: %s", calls)
				}
				if strings.Contains(calls, "DOCKER push "+remote) != (mode == "missing") {
					t.Fatalf("incorrect authenticated cache publication: %s", calls)
				}
				if strings.Contains(calls, "DOCKER push 192.0.2.1") ||
					strings.Contains(calls, "DOCKER pull --platform linux/"+architecture+" 192.0.2.1") {
					t.Fatalf("HTTP staging used Docker transport: %s", calls)
				}
			})
		}
	}
}
