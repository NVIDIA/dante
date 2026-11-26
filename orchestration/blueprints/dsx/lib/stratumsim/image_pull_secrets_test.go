// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
	"gotest.tools/v3/assert"
)

func TestImagePullSecretSelectionUsesActualImageAndPreservesExplicitSecrets(t *testing.T) {
	for _, tc := range []struct {
		name, image, key string
		existing         []string
		managed          bool
	}{
		{name: "nvcr", image: "nvcr.io/org/team/dsx-stratumsim:version", key: "key", managed: true},
		{name: "digest", image: "nvcr.io/org/image@sha256:" + strings.Repeat("a", 64), key: "key", managed: true},
		{name: "explicit", image: "nvcr.io/org/image:version", key: "key", existing: []string{"custom-registry"}},
		{name: "no key", image: "nvcr.io/org/image:version"},
		{name: "blank key", image: "nvcr.io/org/image:version", key: "  "},
		{name: "local image", image: "localhost:5000/stratumsim:version", key: "key"},
		{name: "other registry", image: "registry.example/org/image:version", key: "key", existing: []string{"existing"}},
		{name: "lookalike registry", image: "nvcr.io.example/org/image:version", key: "key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, needsManagedImagePullSecret(tc.image, tc.key, tc.existing), tc.managed)
			if tc.managed {
				return
			}
			// A nil remote transport fails if an explicit or unrelated registry
			// accidentally attempts to create or replace a credential.
			got, err := PrepareImagePullSecrets(nico.NewRemoteClient(nil, ""), tc.image, "stratumsim", tc.key, tc.existing)
			assert.NilError(t, err)
			assert.DeepEqual(t, got, tc.existing)
			legacy, err := NewRemoteClient(nil, "").PrepareImagePullSecrets(tc.image, "stratumsim", tc.key, tc.existing)
			assert.NilError(t, err)
			assert.DeepEqual(t, legacy, tc.existing)
			if len(got) != 0 {
				got[0] = "changed"
				assert.Assert(t, tc.existing[0] != "changed")
			}
		})
	}
}

func TestImagePullSecretsDryRunPreservesNamespaceOrderAndHidesKey(t *testing.T) {
	previous, previousRecord := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = previous, previousRecord })
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	key := "private-test-ngc-credential"
	image := "nvcr.io/org/team/dsx-stratumsim:version"
	for _, legacy := range []bool{false, true} {
		var secrets []string
		var err error
		if legacy {
			secrets, err = NewRemoteClient(nil, "/remote/kubeconfig").PrepareImagePullSecrets(image, "", key, nil)
		} else {
			secrets, err = PrepareImagePullSecrets(nico.NewRemoteClient(nil, "/remote/kubeconfig"), image, "", key, nil)
		}
		assert.NilError(t, err)
		assert.DeepEqual(t, secrets, []string{managedImagePullSecret})
	}
	record, err := os.ReadFile(danteexec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(string(record), key))
	assert.Assert(t, !strings.Contains(string(record), base64.StdEncoding.EncodeToString([]byte("$oauthtoken:"+key))))
	decoder := json.NewDecoder(strings.NewReader(string(record)))
	var actions []string
	for {
		var event danteexec.RecordEvent
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		assert.NilError(t, err)
		actions = append(actions, event.Action)
	}
	assert.DeepEqual(t, actions, []string{"prepare DSX image-pull secret", "ssh run script", "prepare DSX image-pull secret"})
}

func TestStratumSIMNamespacePreparationRefusesForeignOwnership(t *testing.T) {
	for _, state := range []string{"missing", "owned", "foreign", "raced"} {
		t.Run(state, func(t *testing.T) {
			dir := t.TempDir()
			fake := `#!/bin/sh
set -eu
case "$*" in
  'kubectl get namespace stratumsim')
    [ "$STRATUM_TEST_STATE" != missing ] && [ "$STRATUM_TEST_STATE" != raced ] ;;
  'kubectl get namespace stratumsim -o '* )
    if [ "$STRATUM_TEST_STATE" = owned ]; then printf DANTE; else printf somebody-else; fi ;;
  'kubectl create -f -')
    if [ "$STRATUM_TEST_STATE" = raced ]; then exit 1; fi
    cat > "$STRATUM_TEST_DIR/created.json" ;;
  *) exit 91 ;;
esac
`
			assert.NilError(t, os.WriteFile(filepath.Join(dir, "microk8s"), []byte(fake), 0755))
			command := exec.Command("bash", "-c", "set -eu\n"+stratumSIMPrepareNamespaceScript("stratumsim"))
			command.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "STRATUM_TEST_STATE="+state, "STRATUM_TEST_DIR="+dir)
			output, err := command.CombinedOutput()
			if state == "foreign" || state == "raced" {
				assert.Assert(t, err != nil, "%s", output)
			} else {
				assert.NilError(t, err, "%s", output)
			}
			created, readErr := os.ReadFile(filepath.Join(dir, "created.json"))
			if state != "missing" {
				assert.Assert(t, os.IsNotExist(readErr), "existing or raced namespace must not be adopted")
				return
			}
			assert.NilError(t, readErr)
			var namespace map[string]any
			assert.NilError(t, json.Unmarshal(created, &namespace))
			assert.Equal(t, namespace["kind"], "Namespace")
			metadata := namespace["metadata"].(map[string]any)
			assert.Equal(t, metadata["name"], "stratumsim")
			assert.Equal(t, metadata["labels"].(map[string]any)[stratumSIMManagedByLabel], stratumSIMManagedByValue)
		})
	}
}

func TestStratumSIMPrivateImagesRenderPodCredentialsWithoutAnonymousProbe(t *testing.T) {
	for _, secrets := range [][]string{nil, {managedImagePullSecret}, {"custom-registry", "proxy-registry"}} {
		req := normalizeStratumSIMRequest(StratumSIMRequest{Image: "nvcr.io/org/team/dsx-stratumsim:version", ImagePullSecrets: secrets})
		assert.NilError(t, validateStratumSIMRequest(req))
		manifest, err := stratumSIMManifest(req)
		assert.NilError(t, err)
		decoder := yaml.NewDecoder(strings.NewReader(string(manifest)))
		found := false
		for {
			var document struct {
				Kind string `yaml:"kind"`
				Spec struct {
					Template struct {
						Spec struct {
							ImagePullSecrets []struct {
								Name string `yaml:"name"`
							} `yaml:"imagePullSecrets"`
						} `yaml:"spec"`
					} `yaml:"template"`
				} `yaml:"spec"`
			}
			if err := decoder.Decode(&document); err == io.EOF {
				break
			} else {
				assert.NilError(t, err)
			}
			if document.Kind != "Deployment" {
				continue
			}
			found = true
			var names []string
			for _, secret := range document.Spec.Template.Spec.ImagePullSecrets {
				names = append(names, secret.Name)
			}
			assert.DeepEqual(t, names, secrets)
		}
		assert.Assert(t, found)
		preflight := stratumSIMRegistryPreflight(req)
		assert.Equal(t, strings.Contains(preflight, "curl"), len(secrets) == 0)
		if len(secrets) == 0 {
			assert.Assert(t, strings.Contains(preflight, `[ "${status}" = 200 ]`))
		}
	}
	req := normalizeStratumSIMRequest(StratumSIMRequest{Image: "nvcr.io/org/image:version", ImagePullSecrets: []string{"invalid/name"}})
	assert.ErrorContains(t, validateStratumSIMRequest(req), "image-pull secrets")
}
