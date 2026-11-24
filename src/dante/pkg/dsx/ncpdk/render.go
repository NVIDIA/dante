// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
	"gopkg.in/yaml.v3"
)

//go:embed render.sh
var renderScript string

var (
	clusterName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	roleName     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	pinnedImage  = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(:[0-9]+)?/[a-z0-9._/-]+(:[A-Za-z0-9._-]+)?@sha256:[0-9a-f]{64}$`)
	relativePath = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
	localImage   = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*:[A-Za-z0-9._-]{1,128}$`)
)

type RenderResult = ncpdk_types.RenderResult

// OAuth is the site's token issuer for spec.authServices.oauth.
type OAuth struct {
	IssuerURL string
	JWKSURL   string
	TokenURL  string
	Audience  string
}

// SiteBootstrapKeycloak points the NICo REST site agent bootstrap at a
// Keycloak client. The bootstrap job does not read spec.authServices.
type SiteBootstrapKeycloak struct {
	URL      string
	Realm    string
	ClientID string
}

// RenderRequest describes one cluster's materialize specification and the
// site repository the render lands in.
type RenderRequest struct {
	SiteRepoDir       string
	ClusterName       string
	ClusterRole       string
	MaterializerImage string
	// MaterializerArchive is an image archive on the target that holds
	// MaterializerImage (install-ncpdk-tools builds it); the render loads it
	// when the image is not there yet. Without it the image is pulled and
	// must be pinned by digest.
	MaterializerArchive string
	DSXRepo             string
	DSXRepoPath         string
	DSXRepoRef          string
	HelmRepo            string
	OCIRepo             string
	ImageRepo           string
	VaultAddress        string
	VaultNamespace      string
	OAuth               OAuth
	SiteBootstrap       *SiteBootstrapKeycloak
	// SecretStoreCA is the secret store's CA (PEM). The overrides of its
	// clients that are not set are filled with it; see secretStoreTrust.
	SecretStoreCA string
	// Apps and Overrides merge into spec.apps and spec.overrides; Spec adds
	// any other spec fields. DANTE-generated fields win.
	Apps      map[string]any
	Overrides map[string]any
	Spec      map[string]any
	Commit    bool
	// SiteFiles are written to clusters/<cluster>/files/<path> before the
	// materializer runs; SBOM applications that read site files (such as
	// NICo's nicoCore.siteFiles) take them from there.
	SiteFiles []SiteFile
}

// SiteFile is one file under clusters/<cluster>/files in the site repository.
type SiteFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Site file bounds.
const (
	maxSiteFiles     = 64
	maxSiteFileBytes = 1 << 20
)

func validateSiteFiles(files []SiteFile) error {
	if len(files) > maxSiteFiles {
		return fmt.Errorf("at most %d site files are allowed", maxSiteFiles)
	}
	seen := map[string]bool{}
	for _, f := range files {
		if !relativePath.MatchString(f.Path) || strings.Contains(f.Path, "..") {
			return fmt.Errorf("site file path %q must be a relative path under the cluster's files folder", f.Path)
		}
		if seen[f.Path] {
			return fmt.Errorf("site file %s is listed twice", f.Path)
		}
		seen[f.Path] = true
		if len(f.Content) > maxSiteFileBytes || strings.ContainsRune(f.Content, 0) {
			return fmt.Errorf("site file %s must be text of at most %d bytes", f.Path, maxSiteFileBytes)
		}
	}
	return nil
}

// SpecPath is the materialize specification's path inside the site repository.
func (r RenderRequest) SpecPath() string {
	return path.Join("clusters", r.ClusterName, "materialize.cluster-spec.yaml")
}

// ValidateRender checks a request without connecting to the host.
func ValidateRender(req RenderRequest) error {
	if err := validateDir("site repository dir", req.SiteRepoDir); err != nil {
		return err
	}
	if !clusterName.MatchString(req.ClusterName) {
		return fmt.Errorf("cluster name %q must be a DNS label", req.ClusterName)
	}
	if !roleName.MatchString(req.ClusterRole) {
		return fmt.Errorf("cluster role %q is not a role name", req.ClusterRole)
	}
	if req.MaterializerArchive != "" {
		if err := validateDir("materializer archive", req.MaterializerArchive); err != nil {
			return err
		}
		if !localImage.MatchString(req.MaterializerImage) {
			return fmt.Errorf("materializer image %q is not the name:tag of the image in the archive", req.MaterializerImage)
		}
	} else if !pinnedImage.MatchString(req.MaterializerImage) {
		return fmt.Errorf("materializer image must be pinned by digest (repository[:tag]@sha256:<64 hex>), or come with install-ncpdk-tools' image archive")
	}
	if err := validateSiteRepository(req.DSXRepo); err != nil {
		return err
	}
	if !relativePath.MatchString(req.DSXRepoPath) || strings.Contains(req.DSXRepoPath, "..") {
		return fmt.Errorf("dsx_repo_path must be a relative path")
	}
	if !gitRef.MatchString(req.DSXRepoRef) {
		return fmt.Errorf("dsx_repo_ref %q is not a branch, tag or commit", req.DSXRepoRef)
	}
	if strings.TrimSpace(req.ImageRepo) == "" {
		return fmt.Errorf("image_repo is required: the catalog declares no default registry")
	}
	if u, err := url.Parse(req.VaultAddress); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("vault address must be an http(s) URL; without it the render keeps a default the site cannot use")
	}
	oauth := []string{req.OAuth.IssuerURL, req.OAuth.JWKSURL, req.OAuth.TokenURL}
	if req.OAuth != (OAuth{}) {
		for _, value := range oauth {
			if u, err := url.Parse(value); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("oauth issuer, JWKS and token URLs must all be http(s) URLs")
			}
		}
		if strings.TrimSpace(req.OAuth.Audience) == "" {
			return fmt.Errorf("oauth audience is required with the other oauth settings")
		}
	}
	if b := req.SiteBootstrap; b != nil && (b.URL == "" || b.Realm == "" || b.ClientID == "") {
		return fmt.Errorf("site bootstrap Keycloak needs url, realm and client_id")
	}
	if err := validateSiteFiles(req.SiteFiles); err != nil {
		return err
	}
	_, err := MaterializeSpec(req)
	return err
}

// validateSiteRepository checks the URL Argo CD reads the render from. Besides
// the forms a checkout accepts, a site may serve its repository read-only from
// the host with git daemon (git://) or plain HTTP.
func validateSiteRepository(repository string) error {
	if strings.HasPrefix(repository, "-") || strings.ContainsAny(repository, " \t\r\n\x00") {
		return fmt.Errorf("dsx_repo is not a Git repository URL")
	}
	if u, err := url.Parse(repository); err == nil && (u.Scheme == "git" || u.Scheme == "http") && u.Host != "" && u.Path != "" {
		return nil
	}
	return validateRepository("dsx_repo", repository)
}

// MaterializeSpec renders the cluster's materialize specification.
func MaterializeSpec(req RenderRequest) ([]byte, error) {
	spec := map[string]any{}
	for key, value := range req.Spec {
		spec[key] = value
	}
	spec["blueprint"] = "oci://" + req.MaterializerImage
	spec["clusterRole"] = req.ClusterRole
	spec["dsxRepo"], spec["dsxRepoPath"], spec["dsxRepoRef"] = req.DSXRepo, req.DSXRepoPath, req.DSXRepoRef
	for key, value := range map[string]string{"helmRepo": req.HelmRepo, "ociRepo": req.OCIRepo, "imageRepo": req.ImageRepo} {
		if value != "" {
			spec[key] = value
		}
	}
	spec["vault"] = map[string]any{"address": req.VaultAddress, "namespace": req.VaultNamespace}
	if req.OAuth != (OAuth{}) {
		spec["authServices"] = map[string]any{"oauth": map[string]any{
			"issuerURL": req.OAuth.IssuerURL, "jwksURL": req.OAuth.JWKSURL, "tokenURL": req.OAuth.TokenURL, "audience": req.OAuth.Audience,
		}}
	}
	if len(req.Apps) > 0 {
		spec["apps"] = req.Apps
	}
	overrides := map[string]any{}
	for key, value := range req.Overrides {
		overrides[key] = value
	}
	if b := req.SiteBootstrap; b != nil {
		bootstrap, _ := overrides["nicoRestSiteAgentBootstrap"].(map[string]any)
		merged := map[string]any{}
		for key, value := range bootstrap {
			merged[key] = value
		}
		merged["ssa"] = map[string]any{"enabled": false}
		merged["keycloak"] = map[string]any{"enabled": true, "url": b.URL, "realm": b.Realm, "clientId": b.ClientID}
		overrides["nicoRestSiteAgentBootstrap"] = merged
	}
	secretStoreTrust(req, overrides)
	if len(overrides) > 0 {
		spec["overrides"] = overrides
	}
	document := map[string]any{
		"apiVersion": "deployctl.nvidia.com/v1",
		"kind":       "Cluster",
		"metadata":   map[string]any{"name": req.ClusterName},
		"spec":       spec,
	}
	data, err := yaml.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("encode materialize specification: %w", err)
	}
	if strings.Contains(string(data), "\x00") {
		return nil, fmt.Errorf("materialize specification contains NUL")
	}
	return data, nil
}

// SecretStoreCASecret is the Secret that holds the secret store's CA as ca.crt.
const SecretStoreCASecret = "dante-secret-store-ca"

// secretStoreTrust gives the secret store's clients its CA through their SBOM
// overrides, each unless it is set: Vault Secrets Operator and SPIRE (in
// dsx-identity) name SecretStoreCASecret, the event bus issuer takes the PEM
// in base64. It returns the namespaces that need the Secret.
func secretStoreTrust(req RenderRequest, overrides map[string]any) []string {
	if req.SecretStoreCA == "" {
		return nil
	}
	var namespaces []string
	if setUnset(overrides, SecretStoreCASecret, "vaultSecretsOperator", "defaultVaultConnection", "caCertSecret") {
		namespaces = append(namespaces, appNamespace(req.Apps, "vaultSecretsOperator", "vault-secrets-operator-system"))
	}
	if setUnset(overrides, map[string]any{"type": "Secret", "name": SecretStoreCASecret}, "dsxIdentity", "spire", "spire-server", "upstreamAuthority", "vault", "caCert") {
		namespaces = append(namespaces, appNamespace(req.Apps, "dsxIdentity", "dsx-identity"))
	}
	setUnset(overrides, base64.StdEncoding.EncodeToString([]byte(req.SecretStoreCA)), "eventBusResources", "vault", "caBundle")
	return namespaces
}

// setUnset sets value at the keys unless a value is there, copying the maps on
// the way so that the configured ones stay unchanged. It reports whether it set it.
func setUnset(m map[string]any, value any, keys ...string) bool {
	current, ok := m[keys[0]]
	if len(keys) == 1 {
		if ok && current != nil && current != "" {
			return false
		}
		m[keys[0]] = value
		return true
	}
	child, isMap := current.(map[string]any)
	if current != nil && !isMap {
		return false
	}
	copied := map[string]any{}
	for key, v := range child {
		copied[key] = v
	}
	if !setUnset(copied, value, keys[1:]...) {
		return false
	}
	m[keys[0]] = copied
	return true
}

// appNamespace is spec.apps.<app>.namespace, or the SBOM's default.
func appNamespace(apps map[string]any, app, fallback string) string {
	if entry, ok := apps[app].(map[string]any); ok {
		if namespace, ok := entry["namespace"].(string); ok && namespace != "" {
			return namespace
		}
	}
	return fallback
}

// PlannedRender returns the paths a render request produces.
func PlannedRender(req RenderRequest) RenderResult {
	return RenderResult{
		SiteRepoDir: req.SiteRepoDir, SiteFiles: len(req.SiteFiles),
		SpecPath:  path.Join(req.SiteRepoDir, req.SpecPath()),
		OutputDir: path.Join(req.SiteRepoDir, "materialized_files", req.ClusterName),
	}
}

// Render writes the materialize specification into the site repository,
// runs the materializer image, rejects unresolved template keys, and commits
// the result when asked. In dry-run it validates the request and returns the
// planned paths without touching the host.
func (c Client) Render(ctx context.Context, req RenderRequest) (RenderResult, error) {
	if err := ValidateRender(req); err != nil {
		return RenderResult{}, err
	}
	planned := PlannedRender(req)
	if c.DryRun {
		planned.Validation = "dry-run"
		return planned, nil
	}
	if c.remote == nil {
		return planned, fmt.Errorf("NCPDK client is not connected")
	}
	spec, _ := MaterializeSpec(req)
	siteFiles, err := json.Marshal(req.SiteFiles)
	if err != nil {
		return planned, err
	}
	output, err := c.remote.Run(ctx, renderScript, map[string]string{
		"SITE_REPO_DIR": req.SiteRepoDir, "CLUSTER_NAME": req.ClusterName, "SPEC_PATH": req.SpecPath(),
		"SPEC_YAML": string(spec), "MATERIALIZER_IMAGE": req.MaterializerImage, "MATERIALIZER_ARCHIVE": req.MaterializerArchive,
		"COMMIT":          fmt.Sprint(req.Commit),
		"SITE_FILES_JSON": string(siteFiles),
	})
	if err != nil {
		return planned, fmt.Errorf("render %s: %w", req.ClusterName, err)
	}
	var result RenderResult
	if err := decodeMarker(output, "NCPDK_RENDER_RESULT ", &result); err != nil {
		return planned, err
	}
	result.Validation = "rendered"
	overrides := map[string]any{}
	for key, value := range req.Overrides {
		overrides[key] = value
	}
	if namespaces := secretStoreTrust(req, overrides); len(namespaces) > 0 {
		result.SecretStoreCA = &ncpdk_types.SecretStoreCA{Secret: SecretStoreCASecret, Namespaces: namespaces, PEM: req.SecretStoreCA}
	}
	return result, nil
}

// ReadCA reads a PEM CA certificate file on the target. In dry-run it returns "".
func (c Client) ReadCA(ctx context.Context, file string) (string, error) {
	if c.DryRun {
		return "", nil
	}
	if c.remote == nil {
		return "", fmt.Errorf("NCPDK client is not connected")
	}
	output, err := c.remote.Run(ctx, `cat -- "$CA_FILE"`, map[string]string{"CA_FILE": file})
	if block, _ := pem.Decode(output); err != nil || block == nil || block.Type != "CERTIFICATE" {
		return "", fmt.Errorf("read the secret store's CA %s: not a PEM certificate (%v)", file, err)
	}
	return string(output), nil
}

//go:embed commit_render.sh
var commitRenderScript string

// CommitRender commits a render that Render wrote with Commit false, and
// sets the result's commit and changed. render-ncpdk-site calls it after the
// pull preflight passes. In dry-run it changes nothing.
func (c Client) CommitRender(ctx context.Context, req RenderRequest, result *RenderResult) error {
	if c.DryRun {
		return nil
	}
	if c.remote == nil {
		return fmt.Errorf("NCPDK client is not connected")
	}
	output, err := c.remote.Run(ctx, commitRenderScript, map[string]string{
		"SITE_REPO_DIR": req.SiteRepoDir, "CLUSTER_NAME": req.ClusterName, "SPEC_PATH": req.SpecPath(), "MATERIALIZER_IMAGE": req.MaterializerImage,
	})
	if err != nil {
		return fmt.Errorf("commit the render of %s: %w", req.ClusterName, err)
	}
	var committed struct {
		Commit  string `json:"commit"`
		Changed bool   `json:"changed"`
	}
	if err := decodeMarker(output, "NCPDK_COMMIT_RESULT ", &committed); err != nil {
		return err
	}
	result.Commit, result.Changed = committed.Commit, committed.Changed
	return nil
}
