// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_kube_users

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"gotest.tools/v3/assert"

	types "github.com/nvidia/dante/src/dante/tasks/create_kube_users/types"
)

func TestRoleForAccess(t *testing.T) {
	assert.Equal(t, roleForAccess(types.UserAccessAdmin), "cluster-admin")
	assert.Equal(t, roleForAccess(types.UserAccessReadOnly), "view")
	assert.Equal(t, roleForAccess(types.UserAccessEdit), "edit")
}

func TestSanitizeK8sName(t *testing.T) {
	out := sanitizeK8sName("Dev.User:One_Test")
	assert.Equal(t, out, "dev-user-one-test")
}

func TestBuildServiceAccountManifest(t *testing.T) {
	manifest, err := buildServiceAccountManifest("pentest-admin", "default")
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(manifest, "kind: ServiceAccount"))
	assert.Assert(t, strings.Contains(manifest, "name: pentest-admin"))
	assert.Assert(t, strings.Contains(manifest, "namespace: default"))
}

func TestBuildLegacyTokenSecretManifest(t *testing.T) {
	manifest, err := buildLegacyTokenSecretManifest("pentest-admin-token", "pentest-admin", "default")
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(manifest, "kind: Secret"))
	assert.Assert(t, strings.Contains(manifest, "type: kubernetes.io/service-account-token"))
	assert.Assert(t, strings.Contains(manifest, "kubernetes.io/service-account.name: pentest-admin"))
}

func TestBuildRBACManifestClusterScopeUsesServiceAccountSubject(t *testing.T) {
	user := types.UserConfig{
		Name:                    "dev-admin",
		ServiceAccountNamespace: "default",
		Access:                  types.UserAccessAdmin,
		Scope:                   types.UserScopeCluster,
	}

	manifest, bindingNames, err := buildRBACManifest(user, "dev-admin", "default")
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(manifest, "kind: ClusterRoleBinding"))
	assert.Assert(t, strings.Contains(manifest, "kind: ServiceAccount"))
	assert.Assert(t, strings.Contains(manifest, "namespace: default"))
	assert.Assert(t, strings.Contains(manifest, "name: cluster-admin"))
	assert.Assert(t, strings.Contains(manifest, "name: dante-dev-admin-admin-cluster"))
	assert.Equal(t, len(bindingNames), 1)
}

func TestBuildRBACManifestNamespaceScope(t *testing.T) {
	user := types.UserConfig{
		Name:                    "dev-reader",
		ServiceAccountNamespace: "identity",
		Access:                  types.UserAccessReadOnly,
		Scope:                   types.UserScopeNamespace,
		Namespaces:              []string{"default", "tools"},
	}

	manifest, bindingNames, err := buildRBACManifest(user, "dev-reader", "identity")
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(manifest, "kind: RoleBinding"))
	assert.Assert(t, strings.Contains(manifest, "namespace: default"))
	assert.Assert(t, strings.Contains(manifest, "namespace: tools"))
	assert.Assert(t, strings.Contains(manifest, "kind: ServiceAccount"))
	assert.Assert(t, strings.Contains(manifest, "name: view"))
	assert.Equal(t, len(bindingNames), 2)
}

func TestBuildUserKubeconfigEmbeddedToken(t *testing.T) {
	base := kubeconfigFile{
		APIVersion:     "v1",
		Kind:           "Config",
		CurrentContext: "dev",
	}
	base.Clusters = append(base.Clusters, struct {
		Name    string "yaml:\"name\""
		Cluster struct {
			Server                   string "yaml:\"server\""
			CertificateAuthorityData string "yaml:\"certificate-authority-data,omitempty\""
		} "yaml:\"cluster\""
	}{
		Name: "dev-cluster",
		Cluster: struct {
			Server                   string "yaml:\"server\""
			CertificateAuthorityData string "yaml:\"certificate-authority-data,omitempty\""
		}{
			Server:                   "https://example.cluster",
			CertificateAuthorityData: "ZmFrZS1jYQ==",
		},
	})
	base.Contexts = append(base.Contexts, struct {
		Name    string "yaml:\"name\""
		Context struct {
			Cluster   string "yaml:\"cluster\""
			User      string "yaml:\"user\""
			Namespace string "yaml:\"namespace,omitempty\""
		} "yaml:\"context\""
	}{
		Name: "dev",
		Context: struct {
			Cluster   string "yaml:\"cluster\""
			User      string "yaml:\"user\""
			Namespace string "yaml:\"namespace,omitempty\""
		}{
			Cluster: "dev-cluster",
			User:    "base",
		},
	})

	cfg, err := buildUserKubeconfig(base, "alice", "test-token", "default")
	assert.NilError(t, err)
	assert.Equal(t, cfg["kind"], "Config")

	users := cfg["users"].([]map[string]any)
	user := users[0]["user"].(map[string]any)
	assert.Equal(t, user["token"], "test-token")
}

func TestValidateUserRequiresName(t *testing.T) {
	task := Task{
		conf: types.Config{
			DefaultNamespace:        "default",
			ServiceAccountNamespace: "identity",
		},
	}

	_, err := task.validateUser(types.UserConfig{
		Access: types.UserAccessReadOnly,
		Scope:  types.UserScopeCluster,
	})
	assert.Assert(t, err != nil)
	assert.Assert(t, strings.Contains(err.Error(), "required name"))
}

func TestValidateUserDefaultServiceAccountNamespace(t *testing.T) {
	task := Task{
		conf: types.Config{
			DefaultNamespace:        "default",
			ServiceAccountNamespace: "identity",
		},
	}
	user, err := task.validateUser(types.UserConfig{
		Name:   "dev-reader",
		Access: types.UserAccessReadOnly,
		Scope:  types.UserScopeCluster,
	})
	assert.NilError(t, err)
	assert.Equal(t, user.ServiceAccountNamespace, "identity")
}

func TestParseTokenExpiry(t *testing.T) {
	exp := time.Date(2026, time.February, 21, 18, 0, 0, 0, time.UTC)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix())))
	token := header + "." + payload + ".sig"

	parsed, err := parseTokenExpiry(token)
	assert.NilError(t, err)
	assert.Equal(t, parsed.UTC(), exp)
}
