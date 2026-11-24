// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package ncpdk installs and runs the NVIDIA Control Plane Deployment Kit
// (NCPDK) on a target host: the kit checkout, deployctl, the DSX Ansible
// Collection's environment, the SBOM materializer, and deployctl runs.
package ncpdk

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim"
	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/pinned"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

// The DSX Ansible Collection release and commit that NCPDK imports at the
// snapshot DANTE validates against.
const (
	DefaultCollectionsRelease = "3.1.3"
	DefaultCollectionsCommit  = "081d76d16f301799446fde2f384861a23b9ad9df"
	// DefaultPythonVersion is the oldest interpreter the collection accepts.
	DefaultPythonVersion = "3.12"
)

//go:embed install.sh
var installSource string

// installScript is the script with the artifact catalog's functions (from
// the dsx-site assets) and the pinned-download helpers.
var installScript = pinned.With(dsx_os_sim.CatalogScript() + "\n" + installSource)

var (
	commitSHA     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	gitRef        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)
	releaseName   = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	pythonVersion = regexp.MustCompile(`^3\.[0-9]{1,2}(\.[0-9]{1,2})?$`)
	// catalogRepository is an OCI repository prefix: a registry host[:port] and lowercase path segments.
	catalogRepository = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(:[0-9]{1,5})?(/[a-z0-9][a-z0-9._-]*)+$`)
	imageReference    = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:-]*(:[A-Za-z0-9._-]+)?(@sha256:[0-9a-f]{64})?$`)
)

type (
	InstallResult = ncpdk_types.InstallResult
	HostTool      = ncpdk_types.HostTool
)

var (
	toolName   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	sha256Hex  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	memberPath = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
)

// InstallRequest selects the NCPDK snapshot and the deployctl release to build.
type InstallRequest struct {
	Dir                 string
	NCPDKRepository     string
	NCPDKRef            string
	CollectionsRelease  string
	CollectionsCommit   string
	DeployctlRepository string
	DeployctlVersion    string
	// PythonVersion is the interpreter uv uses for the collection's environment.
	PythonVersion string
	// Optional mirrors for the build's downloads.
	GoProxy string
	UVIndex string
	// HostTools are downloaded, checked and linked into /usr/local/bin
	// before the install when the host lacks them.
	HostTools []HostTool
	// Credentials for private https:// repositories. They reach git through
	// an askpass helper in the remote environment, never a URL or argument.
	NCPDKGitUser, NCPDKGitToken         string
	DeployctlGitUser, DeployctlGitToken string
	// Materializer builds the SBOM materializer image from the checkout's
	// dsx-sbom Dockerfile, as it is. DeployctlImage, when set, is that
	// Dockerfile's DEPLOYCTL_IMAGE build argument; empty keeps its default.
	Materializer   bool
	DeployctlImage string
	// Catalog is the artifact registry that deployctl and the materializer
	// image are pulled from before they are built; empty builds them here.
	Catalog Catalog
}

// Catalog is an OCI repository prefix for built artifacts, as deploy-dsx-site
// uses it: a missing artifact is built and, with Publish, pushed.
type Catalog struct {
	Registry      string
	RegistryUser  string
	RegistryToken string
	TLSVerify     bool
	Publish       bool
}

// authFile returns the podman auth file content for the catalog's login, or
// an empty string without one.
func (c Catalog) authFile() (string, error) {
	if c.Registry == "" || c.RegistryUser == "" || c.RegistryToken == "" {
		return "", nil
	}
	host := strings.SplitN(c.Registry, "/", 2)[0]
	auth := base64.StdEncoding.EncodeToString([]byte(c.RegistryUser + ":" + c.RegistryToken))
	doc, err := json.Marshal(map[string]any{"auths": map[string]any{host: map[string]string{"auth": auth}}})
	return string(doc), err
}

// remote runs a script on the target host and returns its output.
type remote interface {
	Run(ctx context.Context, script string, env map[string]string) ([]byte, error)
}

type sshRemote struct{ client dante_ssh.Client }

func (r sshRemote) Run(ctx context.Context, script string, env map[string]string) ([]byte, error) {
	return dante_ssh.RunSupervisedScriptStreamingWithEnv(ctx, r.client, script, env)
}

// Client runs NCPDK operations on one host.
type Client struct {
	DryRun bool
	remote remote
}

// NewClient runs against the workflow's SSH target. Dry-run follows the
// process execution mode.
func NewClient(sshClient dante_ssh.Client) Client {
	return Client{DryRun: dante_exec.DefaultExecMode == "dry-run", remote: sshRemote{client: sshClient}}
}

func validateDir(label, dir string) error {
	if !path.IsAbs(dir) || path.Clean(dir) != dir || dir == "/" || strings.ContainsAny(dir, " \t\r\n\x00'\"$`\\") {
		return fmt.Errorf("%s must be a clean absolute path without spaces or shell metacharacters", label)
	}
	return nil
}

func validateRepository(label, repository string) error {
	if strings.HasPrefix(repository, "-") || strings.ContainsAny(repository, " \t\r\n\x00") {
		return fmt.Errorf("%s is not a Git repository URL", label)
	}
	if u, err := url.Parse(repository); err == nil && (u.Scheme == "https" || u.Scheme == "ssh" || u.Scheme == "file") && u.Path != "" {
		// A password in the URL would reach git's command line and its errors; tokens have their own settings.
		if _, hasPassword := u.User.Password(); hasPassword || (u.Scheme == "https" && u.User != nil) || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("%s must not carry credentials; use the token settings", label)
		}
		return nil
	}
	if strings.HasPrefix(repository, "git@") && strings.Contains(repository, ":") {
		return nil
	}
	return fmt.Errorf("%s must be an https://, ssh://, file:// or git@host: URL", label)
}

// ValidateInstall checks a request without connecting to the host.
func ValidateInstall(req InstallRequest) error {
	if err := validateDir("NCPDK install dir", req.Dir); err != nil {
		return err
	}
	if err := validateRepository("NCPDK repository", req.NCPDKRepository); err != nil {
		return err
	}
	if !commitSHA.MatchString(req.NCPDKRef) {
		return fmt.Errorf("NCPDK ref must be a full 40-character commit, so the snapshot is reproducible")
	}
	if !releaseName.MatchString(req.CollectionsRelease) {
		return fmt.Errorf("collections release %q is not a release number such as %s", req.CollectionsRelease, DefaultCollectionsRelease)
	}
	if !commitSHA.MatchString(req.CollectionsCommit) {
		return fmt.Errorf("collections commit must be a full 40-character commit")
	}
	if err := validateRepository("deployctl repository", req.DeployctlRepository); err != nil {
		return err
	}
	if strings.TrimSpace(req.DeployctlVersion) == "" {
		return fmt.Errorf("deployctl version is required: NCPDK does not pin one, so name the release tag or commit to build")
	}
	if !gitRef.MatchString(req.DeployctlVersion) || strings.Contains(req.DeployctlVersion, "..") {
		return fmt.Errorf("deployctl version %q is not a tag or commit", req.DeployctlVersion)
	}
	if !pythonVersion.MatchString(req.PythonVersion) {
		return fmt.Errorf("python version %q must be a version such as %s", req.PythonVersion, DefaultPythonVersion)
	}
	for label, cred := range map[string][2]string{
		"NCPDK": {req.NCPDKRepository, req.NCPDKGitToken}, "deployctl": {req.DeployctlRepository, req.DeployctlGitToken},
	} {
		if cred[1] != "" && !strings.HasPrefix(cred[0], "https://") {
			return fmt.Errorf("a %s Git token works only with an https:// repository", label)
		}
	}
	seen := map[string]bool{}
	for _, tool := range req.HostTools {
		if !toolName.MatchString(tool.Name) || seen[tool.Name] {
			return fmt.Errorf("host tool name %q must be a unique simple command name", tool.Name)
		}
		seen[tool.Name] = true
		if u, err := url.Parse(tool.URL); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.ContainsAny(tool.URL, " \t\r\n'\"$`\\") {
			return fmt.Errorf("host tool %s: url must be an https:// URL", tool.Name)
		}
		if !sha256Hex.MatchString(tool.SHA256) {
			return fmt.Errorf("host tool %s: sha256 must be the download's 64-character SHA-256", tool.Name)
		}
		switch tool.Archive {
		case "":
			if tool.Member != "" {
				return fmt.Errorf("host tool %s: member needs archive tar or tree", tool.Name)
			}
		case "tar", "tree":
			if !memberPath.MatchString(tool.Member) || strings.Contains("/"+tool.Member+"/", "/../") || strings.Contains("/"+tool.Member+"/", "/./") {
				return fmt.Errorf("host tool %s: member must be a relative path inside the archive", tool.Name)
			}
		default:
			return fmt.Errorf("host tool %s: archive must be empty, tar or tree", tool.Name)
		}
	}
	if r := req.Catalog.Registry; r != "" && (!catalogRepository.MatchString(r) || strings.Contains(r, "..")) {
		return fmt.Errorf("registry %q must be an OCI repository prefix such as registry.example.com/team/dsx-site", r)
	}
	if (req.Catalog.RegistryUser == "") != (req.Catalog.RegistryToken == "") {
		return fmt.Errorf("registry_user and registry_token go together")
	}
	if req.Catalog.Publish && req.Catalog.Registry == "" {
		return fmt.Errorf("artifact_publish needs registry")
	}
	if req.DeployctlImage != "" && !req.Materializer {
		return fmt.Errorf("deployctl_image is the materializer build's argument; it needs build_materializer")
	}
	if req.DeployctlImage != "" && !imageReference.MatchString(req.DeployctlImage) {
		return fmt.Errorf("deployctl_image %q is not an image reference", req.DeployctlImage)
	}
	for label, value := range map[string]string{"Go proxy": req.GoProxy, "uv index": req.UVIndex} {
		if value == "" {
			continue
		}
		if u, err := url.Parse(value); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return fmt.Errorf("%s must be an http(s) URL", label)
		}
	}
	return nil
}

// PlannedInstall returns the paths an install request produces.
func PlannedInstall(req InstallRequest) InstallResult {
	collections := path.Join(req.Dir, "ncpdk", "dsx-ansible-collections")
	planned := InstallResult{
		NCPDKDir: path.Join(req.Dir, "ncpdk"), NCPDKCommit: req.NCPDKRef,
		CollectionsDir: collections, CollectionSource: path.Join(collections, "nvidia", "dsx"),
		Blueprint:          path.Join(collections, "deployctl", "cluster-bootstrap", "blueprint-oss-common-service.yaml"),
		CollectionsRelease: req.CollectionsRelease, CollectionsCommit: req.CollectionsCommit,
		DeployctlPath: path.Join(req.Dir, "deployctl", "bin", "deployctl"), DeployctlVersion: req.DeployctlVersion,
	}
	if req.Materializer {
		// The tag also names the host's architecture, which only the run sees.
		planned.MaterializerImage = "dante-ncpdk-materializer:dry-run"
		planned.MaterializerArchive = path.Join(req.Dir, "catalog", "ncpdk-materializer-dry-run.tar")
	}
	return planned
}

// Install checks out NCPDK, verifies its collection import, builds
// deployctl and prepares the collection's environment. In dry-run it returns
// the planned paths without touching the host.
func (c Client) Install(ctx context.Context, req InstallRequest) (InstallResult, error) {
	if err := ValidateInstall(req); err != nil {
		return InstallResult{}, err
	}
	planned := PlannedInstall(req)
	if c.DryRun {
		planned.Validation = "dry-run"
		return planned, nil
	}
	if c.remote == nil {
		return planned, fmt.Errorf("NCPDK client is not connected")
	}
	tools, err := json.Marshal(req.HostTools)
	if err != nil {
		return planned, err
	}
	auth, err := req.Catalog.authFile()
	if err != nil {
		return planned, err
	}
	output, err := c.remote.Run(ctx, installScript, map[string]string{
		"NCPDK_DIR": req.Dir, "NCPDK_REPOSITORY": req.NCPDKRepository, "NCPDK_REF": req.NCPDKRef,
		"COLLECTIONS_COMMIT": req.CollectionsCommit, "COLLECTIONS_RELEASE": req.CollectionsRelease,
		"DEPLOYCTL_REPOSITORY": req.DeployctlRepository, "DEPLOYCTL_VERSION": req.DeployctlVersion,
		"PYTHON_VERSION": req.PythonVersion, "GOPROXY_URL": req.GoProxy, "UV_INDEX": req.UVIndex,
		"HOST_TOOLS":     string(tools),
		"NCPDK_GIT_USER": req.NCPDKGitUser, "NCPDK_GIT_TOKEN": req.NCPDKGitToken,
		"DEPLOYCTL_GIT_USER": req.DeployctlGitUser, "DEPLOYCTL_GIT_TOKEN": req.DeployctlGitToken,
		"MATERIALIZER": fmt.Sprint(req.Materializer), "DEPLOYCTL_IMAGE": req.DeployctlImage,
		"DSX_SITE_REGISTRY": strings.TrimSuffix(req.Catalog.Registry, "/"), "DSX_SITE_REGISTRY_AUTH_JSON": auth,
		"DSX_SITE_REGISTRY_TLS_VERIFY": fmt.Sprint(req.Catalog.TLSVerify), "DSX_SITE_ARTIFACT_PUBLISH": fmt.Sprint(req.Catalog.Publish),
	})
	if err != nil {
		return planned, fmt.Errorf("install NCPDK tools: %w", err)
	}
	var result InstallResult
	if err := decodeMarker(output, "NCPDK_INSTALL_RESULT ", &result); err != nil {
		return planned, err
	}
	result.Validation = "installed"
	return result, nil
}

// decodeMarker reads the JSON object on the last output line that starts
// with marker.
func decodeMarker(output []byte, marker string, out any) error {
	var payload string
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for scanner.Scan() {
		if line := scanner.Text(); strings.HasPrefix(line, marker) {
			payload = strings.TrimPrefix(line, marker)
		}
	}
	if payload == "" {
		return fmt.Errorf("the remote script reported no %sline", marker)
	}
	if err := json.Unmarshal([]byte(payload), out); err != nil {
		return fmt.Errorf("decode %sline: %w", marker, err)
	}
	return nil
}
