// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gopkg.in/yaml.v3"
	"gotest.tools/v3/assert"
)

func TestVirtualizationDefaultImagesPreserveEmbeddedManifests(t *testing.T) {
	kv, cdi, cr, err := virtualizationManifests(TenantVirtualizationRequest{PullSecretName: "existing-secret"})
	assert.NilError(t, err)
	assert.Equal(t, kv, strings.ReplaceAll(kubevirtOperatorManifest, "DANTE_PULL_SECRET_NAME", "existing-secret"))
	assert.Equal(t, cdi, cdiOperatorManifest)
	assert.Equal(t, cr, cdiCRManifest)
}

func TestVirtualizationMirrorsKeepPinnedVersionsAndConfigureCDIAuth(t *testing.T) {
	const destination = "nvcr.io/0494871591892252/devtech-core"
	kv, cdi, cr, err := virtualizationManifests(TenantVirtualizationRequest{PullSecretName: "mirror-secret", KubeVirtImageRepositoryPrefix: destination, CDIImageRepositoryPrefix: destination})
	assert.NilError(t, err)
	for _, test := range []struct {
		manifest, version, oldPrefix string
		names                        []string
	}{
		{kv, kubevirtImageVersion, VMaaSImageRepositoryPrefix, []string{"virt-operator", "virt-api", "virt-controller", "virt-handler", "virt-launcher"}},
		{cdi, cdiImageVersion, "quay.io/kubevirt", []string{"cdi-operator", "cdi-controller", "cdi-importer", "cdi-cloner", "cdi-apiserver", "cdi-uploadserver", "cdi-uploadproxy"}},
	} {
		values := manifestScalars(t, test.manifest)
		for _, name := range test.names {
			assert.Assert(t, values[destination+"/"+name+":"+test.version], "missing mirrored %s", name)
			assert.Assert(t, !values[test.oldPrefix+"/"+name+":"+test.version], "old source remains for %s", name)
		}
	}
	var resource struct {
		Spec struct {
			Config struct {
				ImagePullSecrets []struct {
					Name string `yaml:"name"`
				} `yaml:"imagePullSecrets"`
			} `yaml:"config"`
		} `yaml:"spec"`
	}
	assert.NilError(t, yaml.Unmarshal([]byte(cr), &resource))
	assert.Equal(t, len(resource.Spec.Config.ImagePullSecrets), 1)
	assert.Equal(t, resource.Spec.Config.ImagePullSecrets[0].Name, "mirror-secret")
	decoder := yaml.NewDecoder(strings.NewReader(cdi))
	operators := 0
	for {
		var doc struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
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
		err := decoder.Decode(&doc)
		if err == io.EOF {
			break
		}
		assert.NilError(t, err)
		if doc.Kind == "Deployment" && doc.Metadata.Name == "cdi-operator" {
			operators++
			assert.Equal(t, len(doc.Spec.Template.Spec.ImagePullSecrets), 1)
			assert.Equal(t, doc.Spec.Template.Spec.ImagePullSecrets[0].Name, "mirror-secret")
		}
	}
	assert.Equal(t, operators, 1)
}

func TestImageMirrorsDoNotRewriteUnknownImagesOrTags(t *testing.T) {
	original := "images:\n  selected: quay.io/kubevirt/cdi-operator:v1.63.0\n  anotherVersion: quay.io/kubevirt/cdi-operator:v2.0.0\n  anotherImage: quay.io/kubevirt/custom:v1.63.0\n"
	rendered, err := mirrorOperatorImages(original, "quay.io/kubevirt", "nvcr.io/org/team", "v1.63.0", []string{"cdi-operator"})
	assert.NilError(t, err)
	values := manifestScalars(t, rendered)
	for _, ref := range []string{"nvcr.io/org/team/cdi-operator:v1.63.0", "quay.io/kubevirt/cdi-operator:v2.0.0", "quay.io/kubevirt/custom:v1.63.0"} {
		assert.Assert(t, values[ref])
	}
	_, err = mirrorOperatorImages(original, "quay.io/kubevirt", "nvcr.io/org/team", "v1.63.0", []string{"cdi-absent"})
	assert.ErrorContains(t, err, "absent from the operator manifest")
}

func TestInvalidVirtualizationMirrorFailsBeforeStaging(t *testing.T) {
	for _, prefix := range []string{"https://nvcr.io/org/team", "nvcr.io/user:password@org/team", "nvcr.io/org/team/nested", "nvcr.io/org/team\nother"} {
		t.Run(prefix, func(t *testing.T) {
			invocations, actions := hostQEMUTestExecution(t, "dry-run")
			err := InstallTenantVirtualization(nico.NewClient(""), TenantVirtualizationRequest{CDIImageRepositoryPrefix: prefix})
			assert.Assert(t, err != nil)
			for _, path := range []string{invocations, actions} {
				_, err := os.Stat(path)
				assert.Assert(t, os.IsNotExist(err), "invalid mirror staged commands")
			}
		})
	}
}

func manifestScalars(t *testing.T, manifest string) map[string]bool {
	t.Helper()
	result := map[string]bool{}
	decoder := yaml.NewDecoder(strings.NewReader(manifest))
	for {
		var doc yaml.Node
		err := decoder.Decode(&doc)
		if err == io.EOF {
			break
		}
		assert.NilError(t, err)
		var visit func(*yaml.Node)
		visit = func(n *yaml.Node) {
			if n.Kind == yaml.ScalarNode {
				result[n.Value] = true
			}
			for _, child := range n.Content {
				visit(child)
			}
		}
		visit(&doc)
	}
	return result
}

func TestKamajiCfsslPinTargetsBundledEtcdJob(t *testing.T) {
	values, err := kamajiValues(KamajiRequest{}.withDefaults())
	assert.NilError(t, err)
	var config struct {
		Etcd struct {
			Jobs struct {
				Cfssl struct {
					Tag string `yaml:"tag"`
				} `yaml:"cfssl"`
			} `yaml:"jobs"`
		} `yaml:"kamaji-etcd"`
	}
	assert.NilError(t, yaml.Unmarshal([]byte(values), &config))
	assert.Equal(t, config.Etcd.Jobs.Cfssl.Tag, KamajiCfsslTag)
}
