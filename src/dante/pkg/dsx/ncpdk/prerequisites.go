// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
	"gopkg.in/yaml.v3"
)

// Inventory generates the Ansible inventory deployctl reads: hosts.yml and
// group_vars/all from the collection, group_vars/<dsx_env>/vars.yml from
// Values plus the sealed secrets, and group_vars/<site>/main.yml with the
// connectivity mode.
type Inventory struct {
	// Values are the environment's plain inventory values; they override
	// DefaultInventoryValues.
	Values map[string]any
	// NGCAPIKey is sealed with ansible-vault as nvcr_auth_token. Empty
	// writes an empty token.
	NGCAPIKey string
}

// DefaultInventoryValues are the environment values for a lab site without
// single sign-on or NVIDIA's token service: Argo CD keeps its local admin.
func DefaultInventoryValues() map[string]any {
	return map[string]any{
		"argocd_sso_enabled": false, "argocd_admin_enabled": true,
		"argocd_oidc_client_id": "unused", "argocd_oidc_tenant_id": "unused", "argocd_rbac_admin_group_ids": []any{},
		"argocd_redis_ha_enabled": false, "argocd_apps_revision": "main", "argocd_apps_repo_creds": []any{},
		"nvcr_auth_token_dsx": "", "carbide_ssa_token_url": "", "carbide_ssa_client_id": "", "carbide_ssa_client_secret": "",
		"datahall_bmc_password": "", "datahall_dpu_uefi_password": "", "datahall_host_uefi_password": "",
	}
}

// sealedInventoryKeys are written by the generator from secrets, never from Values.
var sealedInventoryKeys = []string{"nvcr_auth_token", "argocd_oidc_client_secret"}

// ArgocdRepository is one Argo CD repository secret in the argocd namespace.
type ArgocdRepository struct {
	Name       string `json:"name"`
	SecretName string `json:"secret_name"`
	URL        string `json:"url"`
	Type       string `json:"type"`
	EnableOCI  bool   `json:"enable_oci"`
	Username   string `json:"username,omitempty"`
	Password   string `json:"password,omitempty"`
}

// Manifest is one prerequisite Kubernetes manifest.
type Manifest struct {
	Name     string `json:"name"`
	Content  string `json:"content"`
	AfterCRD string `json:"after_crd,omitempty"`
}

var (
	inventoryKey = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,127}$`)
	k8sName      = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	crdName      = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)+$`)
)

const maxManifestBytes = 1 << 20

// InventoryValues merges Values over the defaults.
func (i Inventory) InventoryValues() map[string]any {
	values := DefaultInventoryValues()
	for key, value := range i.Values {
		values[key] = value
	}
	return values
}

func validatePrerequisites(req DeployRequest) error {
	if inv := req.Inventory; inv != nil {
		if !siteName.MatchString(req.DSXEnv) || strings.Contains(req.DSXEnv, "..") {
			return fmt.Errorf("inventory generation needs dsx_env, the inventory environment folder")
		}
		for key := range inv.Values {
			if !inventoryKey.MatchString(key) {
				return fmt.Errorf("inventory value %q is not an Ansible variable name", key)
			}
			for _, sealed := range sealedInventoryKeys {
				if key == sealed {
					return fmt.Errorf("inventory value %s is generated and sealed by the task; do not set it", key)
				}
			}
		}
		if strings.ContainsAny(inv.NGCAPIKey, "\x00\r\n") {
			return fmt.Errorf("the NGC API key must be one line")
		}
	}
	seen := map[string]bool{}
	for _, r := range req.ArgocdRepositories {
		if !k8sName.MatchString(r.SecretName) {
			return fmt.Errorf("argocd_repositories %q: secret name %q is not a Kubernetes name", r.Name, r.SecretName)
		}
		if seen[r.SecretName] {
			return fmt.Errorf("argocd_repositories: secret %s is listed twice", r.SecretName)
		}
		seen[r.SecretName] = true
		if r.Type != "helm" && r.Type != "git" {
			return fmt.Errorf("argocd_repositories %q: type must be helm or git", r.Name)
		}
		if strings.TrimSpace(r.URL) == "" || strings.ContainsAny(r.URL, " \t\r\n\x00") {
			return fmt.Errorf("argocd_repositories %q needs a url", r.Name)
		}
		if !r.EnableOCI {
			if u, err := url.Parse(r.URL); err != nil || u.Scheme == "" || u.Host == "" {
				return fmt.Errorf("argocd_repositories %q: url must be a URL; an OCI registry path needs enable_oci", r.Name)
			}
		}
		if (r.Username == "") != (r.Password == "") {
			return fmt.Errorf("argocd_repositories %q needs both username and password, or neither", r.Name)
		}
		if strings.ContainsAny(r.Name+r.Username+r.Password, "\x00\r\n") {
			return fmt.Errorf("argocd_repositories %q: name, username and password must be one line", r.Name)
		}
	}
	names := map[string]bool{}
	for _, m := range req.PrerequisiteManifests {
		if !k8sName.MatchString(m.Name) || names[m.Name] {
			return fmt.Errorf("prerequisite manifest name %q must be a unique DNS label", m.Name)
		}
		names[m.Name] = true
		if strings.TrimSpace(m.Content) == "" || len(m.Content) > maxManifestBytes || strings.ContainsRune(m.Content, 0) {
			return fmt.Errorf("prerequisite manifest %s must be YAML text of at most %d bytes", m.Name, maxManifestBytes)
		}
		var doc any
		if err := yaml.Unmarshal([]byte(m.Content), &doc); err != nil {
			return fmt.Errorf("prerequisite manifest %s is not YAML: %w", m.Name, err)
		}
		if m.AfterCRD != "" && !crdName.MatchString(m.AfterCRD) {
			return fmt.Errorf("prerequisite manifest %s: after_crd %q is not a CRD name such as kinds.group.example.com", m.Name, m.AfterCRD)
		}
	}
	if len(req.ArgocdRepositories)+len(req.PrerequisiteManifests) > 0 {
		if err := validateDir("kubeconfig path", req.Connectivity.KubeconfigPath); err != nil {
			return err
		}
	}
	if req.CRDTimeoutSeconds < 0 || req.CRDTimeoutSeconds > 4*3600 {
		return fmt.Errorf("crd_timeout_seconds must be between 0 and 14400")
	}
	return nil
}

// prerequisiteEnv is the deploy script's environment for the inventory,
// repositories and manifests. It travels with the script over SSH standard
// input, never on a command line.
func prerequisiteEnv(req DeployRequest) (map[string]string, error) {
	env := map[string]string{"DSX_ENV": req.DSXEnv, "INVENTORY_GENERATE": "false",
		"REPOSITORIES_JSON": "[]", "MANIFESTS_JSON": "[]", "CRD_TIMEOUT_SECONDS": fmt.Sprint(req.CRDTimeoutSeconds)}
	if req.CRDTimeoutSeconds == 0 {
		env["CRD_TIMEOUT_SECONDS"] = "1800"
	}
	if inv := req.Inventory; inv != nil {
		values, err := yaml.Marshal(inv.InventoryValues())
		if err != nil {
			return nil, fmt.Errorf("encode inventory values: %w", err)
		}
		env["INVENTORY_GENERATE"], env["INVENTORY_VALUES_YAML"], env["NGC_API_KEY"] = "true", string(values), inv.NGCAPIKey
	}
	if len(req.ArgocdRepositories) > 0 {
		data, err := json.Marshal(req.ArgocdRepositories)
		if err != nil {
			return nil, err
		}
		env["REPOSITORIES_JSON"] = string(data)
	}
	if len(req.PrerequisiteManifests) > 0 {
		data, err := json.Marshal(req.PrerequisiteManifests)
		if err != nil {
			return nil, err
		}
		env["MANIFESTS_JSON"] = string(data)
	}
	return env, nil
}

// SecretStoreCAManifest is the prerequisite manifest of a render's CA Secret:
// each namespace and the Secret in it. The Secret carries the site's DANTE
// labels, so destroy-ncpdk-site deletes it; the namespaces stay.
func SecretStoreCAManifest(site string, ca ncpdk_types.SecretStoreCA) Manifest {
	labels := map[string]any{"app.kubernetes.io/managed-by": "dante", "dante.nvidia.com/ncpdk-site": site}
	var docs []string
	for _, namespace := range ca.Namespaces {
		for _, object := range []map[string]any{
			{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": namespace}},
			{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": ca.Secret, "namespace": namespace, "labels": labels},
				"stringData": map[string]any{"ca.crt": ca.PEM}},
		} {
			data, _ := yaml.Marshal(object)
			docs = append(docs, string(data))
		}
	}
	return Manifest{Name: ca.Secret, Content: strings.Join(docs, "---\n")}
}

// ManifestFile names a local manifest file for ReadManifests.
type ManifestFile struct {
	Path     string
	Name     string
	AfterCRD string
}

var nonLabel = regexp.MustCompile(`[^a-z0-9-]+`)

// ReadManifests reads manifest files, relative paths from workspaceDir. A
// manifest's name defaults to its file name as a DNS label.
func ReadManifests(workspaceDir string, files []ManifestFile) ([]Manifest, error) {
	var out []Manifest
	for _, m := range files {
		if m.Path == "" {
			return nil, fmt.Errorf("a prerequisite manifest needs path")
		}
		file := m.Path
		if !filepath.IsAbs(file) && workspaceDir != "" {
			file = filepath.Join(workspaceDir, file)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read prerequisite manifest: %w", err)
		}
		name := m.Name
		if name == "" {
			base := strings.TrimSuffix(filepath.Base(m.Path), filepath.Ext(m.Path))
			name = strings.Trim(nonLabel.ReplaceAllString(strings.ToLower(base), "-"), "-")
			if len(name) > 63 {
				name = strings.Trim(name[:63], "-")
			}
		}
		out = append(out, Manifest{Name: name, Content: string(data), AfterCRD: m.AfterCRD})
	}
	return out, nil
}
