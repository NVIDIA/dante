// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	_ "embed"
	"fmt"
	"path"
	"regexp"
	"strings"

	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
	"gopkg.in/yaml.v3"
)

//go:embed deploy.sh
var deployScript string

// Actions that a deploy request runs.
const (
	ActionValidate = "validate"
	ActionPreview  = "preview"
	ActionApply    = "apply"
	ActionCheck    = "check"
	ActionDelete   = "delete"
	ActionEnroll   = "enroll"
	// ActionPrepare writes the generated inventory, the Argo CD repository
	// secrets and the prerequisite manifests without running deployctl.
	ActionPrepare = "prepare"
)

var (
	siteName      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
	selectorRegex = regexp.MustCompile(`^(\.\.\.)?[A-Za-z][A-Za-z0-9_-]{0,63}(\.\.\.)?$`)
	sshAlias      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,127}$`)
)

type DeployResult = ncpdk_types.DeployResult

// Connectivity is the cluster specification's connectivity block.
type Connectivity struct {
	Mode                    string
	KubeconfigPath          string
	IdentityPath            string
	TargetKubeconfigContext string
	SSHJumpHost             string
	KubeApiserverLocalPort  int
}

// DeployRequest runs one action of the OSS common-services blueprint.
type DeployRequest struct {
	Action           string
	CollectionsDir   string
	CollectionSource string
	Blueprint        string
	Deployctl        string
	SpecPath         string
	InventoryRoot    string
	// VaultPasswordFile is the Ansible Vault password file's path on the target.
	VaultPasswordFile string
	Site              string
	DSXEnv            string
	ArgocdURL         string
	CarbideURL        string
	Connectivity      Connectivity
	// Components becomes spec.components as given: per-component enabled and parameters.
	Components  map[string]any
	Selector    string
	ForceBulk   bool
	SummaryFile string
	// CAFile is a trusted copy of the cluster's root CA on the target, for enroll.
	CAFile string
	// ConfirmSite must equal Site for delete.
	ConfirmSite string
	// Inventory, when set, generates InventoryRoot before the action.
	Inventory *Inventory
	// ArgocdRepositories become Argo CD repository secrets before apply.
	ArgocdRepositories []ArgocdRepository
	// PrerequisiteManifests are applied to the cluster before apply; those
	// with AfterCRD are applied while apply runs, once that CRD exists.
	PrerequisiteManifests []Manifest
	// CRDTimeoutSeconds bounds the wait for a manifest's AfterCRD.
	CRDTimeoutSeconds int
}

// ValidateDeploy checks a request without connecting to the host.
func ValidateDeploy(req DeployRequest) error {
	switch req.Action {
	case ActionValidate, ActionPreview, ActionApply, ActionCheck, ActionDelete, ActionEnroll, ActionPrepare:
	default:
		return fmt.Errorf("action %q must be one of validate, preview, prepare, apply, check, delete or enroll", req.Action)
	}
	if !siteName.MatchString(req.Site) {
		return fmt.Errorf("site %q is not a site name", req.Site)
	}
	for label, dir := range map[string]string{
		"collections dir": req.CollectionsDir, "collection source": req.CollectionSource, "blueprint": req.Blueprint,
		"deployctl": req.Deployctl, "cluster spec path": req.SpecPath, "inventory root": req.InventoryRoot,
		"kubeconfig path": req.Connectivity.KubeconfigPath, "identity path": req.Connectivity.IdentityPath,
	} {
		if err := validateDir(label, dir); err != nil {
			return err
		}
	}
	if req.Connectivity.IdentityPath == req.Connectivity.KubeconfigPath {
		return fmt.Errorf("the identity document must be a different file from the kubeconfig")
	}
	switch req.Connectivity.Mode {
	case "direct":
	case "proxy":
		if !sshAlias.MatchString(req.Connectivity.SSHJumpHost) {
			return fmt.Errorf("proxy connectivity needs ssh_jump_host, an alias from the SSH user's ~/.ssh/config")
		}
	default:
		return fmt.Errorf("connectivity mode must be direct or proxy")
	}
	if p := req.Connectivity.KubeApiserverLocalPort; p < 0 || p > 65535 {
		return fmt.Errorf("kube API server local port is out of range")
	}
	if req.Selector != "" && !selectorRegex.MatchString(req.Selector) {
		return fmt.Errorf("selector %q must be a component key, with an optional leading or trailing \"...\"", req.Selector)
	}
	if req.Action == ActionApply || req.Action == ActionCheck || req.Action == ActionDelete || req.Action == ActionEnroll || req.Inventory != nil {
		if err := validateDir("vault password file", req.VaultPasswordFile); err != nil {
			return err
		}
	}
	if req.Action == ActionApply || req.Action == ActionCheck || req.Action == ActionDelete {
		if err := validateDir("summary file", req.SummaryFile); err != nil {
			return err
		}
	}
	if req.Action == ActionApply && strings.TrimSpace(req.ArgocdURL) == "" {
		return fmt.Errorf("argocd_url is required to apply the blueprint")
	}
	if req.Action == ActionDelete {
		if req.Selector == "" {
			return fmt.Errorf("delete needs a component selector; deployctl deletes one component at a time")
		}
		if strings.Contains(req.Selector, "...") && !req.ForceBulk {
			return fmt.Errorf("delete selector %q selects several components and needs force_bulk", req.Selector)
		}
		if req.ConfirmSite != req.Site {
			return fmt.Errorf("delete needs confirm_site set to the site name %q", req.Site)
		}
	}
	if req.Action == ActionEnroll {
		if err := validateDir("CA file", req.CAFile); err != nil {
			return err
		}
	}
	if err := validatePrerequisites(req); err != nil {
		return err
	}
	_, err := ClusterSpec(req)
	return err
}

// ClusterSpec renders the deployctl cluster specification for the OSS
// common-services blueprint, with the collection taken from the local
// NCPDK checkout so no NGC access is needed.
func ClusterSpec(req DeployRequest) ([]byte, error) {
	connectivity := map[string]any{
		"mode": req.Connectivity.Mode, "kubeconfigPath": req.Connectivity.KubeconfigPath,
		"identityPath": req.Connectivity.IdentityPath, "targetKubeconfigContext": req.Connectivity.TargetKubeconfigContext,
		"sshJumpHost": req.Connectivity.SSHJumpHost,
	}
	if req.Connectivity.KubeApiserverLocalPort > 0 {
		connectivity["kubeApiserverLocalPort"] = req.Connectivity.KubeApiserverLocalPort
	}
	spec := map[string]any{
		"blueprint": req.Blueprint, "dsxCollectionSource": req.CollectionSource,
		"site": req.Site, "connectivity": connectivity,
	}
	for key, value := range map[string]string{"dsxEnv": req.DSXEnv, "argocdUrl": req.ArgocdURL, "carbideUrl": req.CarbideURL} {
		if value != "" {
			spec[key] = value
		}
	}
	if len(req.Components) > 0 {
		spec["components"] = req.Components
	}
	data, err := yaml.Marshal(map[string]any{
		"apiVersion": "dsx.nvidia.com/v1", "kind": "Cluster",
		"metadata": map[string]any{"name": req.Site}, "spec": spec,
	})
	if err != nil {
		return nil, fmt.Errorf("encode cluster specification: %w", err)
	}
	return data, nil
}

// PlannedDeploy returns what a request reports without running it.
func PlannedDeploy(req DeployRequest) DeployResult {
	result := DeployResult{Action: req.Action, Site: req.Site, SpecPath: req.SpecPath, Selector: req.Selector}
	switch req.Action {
	case ActionApply, ActionCheck, ActionDelete:
		result.SummaryFile = req.SummaryFile
	case ActionEnroll:
		result.IdentityPath = req.Connectivity.IdentityPath
	}
	return result
}

// Deploy writes the cluster specification and runs the action from the
// collection's folder and environment. In dry-run it validates the request
// and the generated specification without touching the host.
func (c Client) Deploy(ctx context.Context, req DeployRequest) (DeployResult, error) {
	if err := ValidateDeploy(req); err != nil {
		return DeployResult{}, err
	}
	planned := PlannedDeploy(req)
	if c.DryRun {
		planned.Validation = "dry-run"
		return planned, nil
	}
	if c.remote == nil {
		return planned, fmt.Errorf("NCPDK client is not connected")
	}
	spec, _ := ClusterSpec(req)
	prereqs, err := prerequisiteEnv(req)
	if err != nil {
		return planned, err
	}
	env := map[string]string{
		"ACTION": req.Action, "COLLECTIONS_DIR": req.CollectionsDir, "DEPLOYCTL": req.Deployctl,
		"SPEC_PATH": req.SpecPath, "SPEC_YAML": string(spec), "SITE": req.Site, "SELECTOR": req.Selector,
		"FORCE_BULK": fmt.Sprint(req.ForceBulk), "SUMMARY_FILE": req.SummaryFile, "INVENTORY_ROOT": req.InventoryRoot,
		"VAULT_PASSWORD_FILE": req.VaultPasswordFile, "CA_FILE": req.CAFile, "KUBECONFIG_PATH": req.Connectivity.KubeconfigPath,
		"CONNECTIVITY_MODE": req.Connectivity.Mode, "SSH_JUMP_HOST": req.Connectivity.SSHJumpHost,
		"TARGET_CONTEXT": req.Connectivity.TargetKubeconfigContext, "IDENTITY_PATH": req.Connectivity.IdentityPath,
	}
	for key, value := range prereqs {
		env[key] = value
	}
	output, err := c.remote.Run(ctx, deployScript, env)
	if err != nil {
		return planned, fmt.Errorf("deployctl %s for %s: %w", req.Action, req.Site, err)
	}
	var result DeployResult
	if err := decodeMarker(output, "NCPDK_DEPLOY_RESULT ", &result); err != nil {
		return planned, err
	}
	result.Validation = map[string]string{ActionEnroll: "enrolled", ActionValidate: "validated", ActionPreview: "previewed", ActionPrepare: "prepared"}[req.Action]
	if result.Validation == "" {
		result.Validation = req.Action + "-succeeded"
	}
	return result, nil
}

// DefaultSpecPath is where a site's generated cluster specification lives.
func DefaultSpecPath(siteConfigDir, site string) string {
	return path.Join(siteConfigDir, "configs", site, "cluster-spec.yaml")
}
