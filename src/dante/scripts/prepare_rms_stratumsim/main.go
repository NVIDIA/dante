// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Command prepare_rms_stratumsim prepares a private, repeatable CI workspace
// from the generated NICo configuration and the committed RMS/StratumSIM
// add-on template. It adds the standalone RMS and StratumSIM tasks around the
// deploy-nico and destroy-nico orchestrators. It performs no remote I/O.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/assets"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_deploy"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	rmsconfig "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_rms/types"
	simconfig "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_stratum_sim/types"
	assetconfig "github.com/nvidia/dante/src/dante/tasks/dsx/prepare_rms_stratumsim_assets/types"
	"gopkg.in/yaml.v3"
)

const (
	configName     = "dante-nico-rms-stratumsim.yaml"
	datasetName    = "equipment.yaml"
	chartName      = "rms-chart.tgz"
	registryName   = "registry-config.json"
	identityName   = ".rms-stratumsim-prepared.json"
	maxConfigBytes = 1 << 20

	deployTask     = "deploy-nico"
	destroyTask    = "destroy-nico"
	rmsDeployTask  = "deploy-rms"
	rmsDestroyTask = "destroy-rms"
	baseWorkflow   = "deploy-and-destroy-nico-microk8s"
)

// standaloneAddons are registered tasks rather than deploy-nico/destroy-nico
// stages, so they are composed as separate workflow steps.
var standaloneAddons = []string{"prepare-rms-stratumsim-assets", "deploy-stratum-sim", rmsDeployTask, rmsDestroyTask, "destroy-stratum-sim"}

// The add-on deploy steps need the cluster that deploy-nico creates, and
// deploy-rms installs the chart staged by prepare-rms-stratumsim-assets,
// so they follow deploy-nico in this order. Teardown first removes NICo's
// applications, then these add-ons, then the remaining NICo infrastructure.
var (
	addonDeploySteps  = []string{"prepare-rms-stratumsim-assets", "deploy-stratum-sim", rmsDeployTask}
	addonDestroySteps = []string{rmsDestroyTask, "destroy-stratum-sim"}
)

type options struct {
	Template     string
	BaseConfig   string
	Workspace    string
	TargetHost   string
	RemoteUser   string
	ExecMode     string
	IACDirectory string
	Workflow     string
	SelfTarget   bool
}

type identity struct {
	Version         int    `json:"version"`
	TargetHost      string `json:"target_host"`
	RemoteUser      string `json:"remote_user"`
	Kubeconfig      string `json:"kubeconfig"`
	ExecMode        string `json:"exec_mode"`
	ConfigSHA256    string `json:"config_sha256"`
	DeployValidated bool   `json:"deploy_validated"`
	BaseSHA256      string `json:"base_sha256"`
	SelfTarget      bool   `json:"self_target"`
}

type runtimeValues struct {
	StratumImage            string
	DatasetFile             string
	DatasetYAML             string
	Racks                   []string
	ChartArchive            string
	RMSRepository           string
	RMSTag                  string
	RegistryConfig          string
	StratumSourceRepository string
	StratumSourceRevision   string
	RMSSourceRepository     string
	RMSSourceRevision       string
	StratumCacheImage       cachetypes.Reference
	RMSCacheImage           cachetypes.Reference
}

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "prepare RMS/StratumSIM workspace:", err)
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	var opts options
	flags := flag.NewFlagSet("prepare_rms_stratumsim", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.Template, "template", "", "Committed workspace template")
	flags.StringVar(&opts.BaseConfig, "base-config", "", "Generated canonical NICo workspace configuration")
	flags.StringVar(&opts.Workspace, "workspace", "", "Private destination workspace")
	flags.StringVar(&opts.TargetHost, "target-host", "", "SSH target host")
	flags.StringVar(&opts.RemoteUser, "remote-user", "", "Remote account used in default paths")
	flags.StringVar(&opts.ExecMode, "exec-mode", "standard", "standard or dry-run")
	flags.StringVar(&opts.IACDirectory, "iac-directory", "", "Absolute repository IAC directory")
	flags.StringVar(&opts.Workflow, "workflow", "", "RMS/StratumSIM deploy or destroy workflow")
	flags.BoolVar(&opts.SelfTarget, "self-target", false, "Use the NICo configuration with vm_lifecycle: false")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	reused, err := prepare(opts, getenv)
	if err != nil {
		return err
	}
	if reused {
		fmt.Fprintln(stdout, "Reusing the prepared RMS/StratumSIM workspace")
	} else {
		fmt.Fprintln(stdout, "Prepared the RMS/StratumSIM workspace")
	}
	return nil
}

var remoteUserPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)

func validateOptions(opts options) error {
	if !filepath.IsAbs(opts.Template) || !filepath.IsAbs(opts.BaseConfig) || opts.Workspace == "" {
		return errors.New("absolute --template and --base-config paths and --workspace are required")
	}
	if strings.TrimSpace(opts.TargetHost) == "" || strings.ContainsAny(opts.TargetHost, "\x00\r\n\t ") {
		return errors.New("--target-host must be a host name or address")
	}
	if !remoteUserPattern.MatchString(opts.RemoteUser) {
		return errors.New("--remote-user must be a valid remote account name")
	}
	if opts.ExecMode != "standard" && opts.ExecMode != "dry-run" {
		return errors.New("--exec-mode must be standard or dry-run")
	}
	if !filepath.IsAbs(opts.IACDirectory) {
		return errors.New("--iac-directory must be absolute")
	}
	switch opts.Workflow {
	case "deploy-nico-rms-stratumsim", "destroy-nico-rms-stratumsim", "deploy-and-destroy-nico-rms-stratumsim":
	default:
		return errors.New("unsupported RMS/StratumSIM workflow")
	}
	return nil
}

func requestedIdentity(opts options, getenv func(string) string) (identity, error) {
	kubeconfig := getenv("DSX_KUBECONFIG_PATH")
	if kubeconfig == "" {
		kubeconfig = "/home/" + opts.RemoteUser + "/.kube/config"
	}
	if !path.IsAbs(kubeconfig) || strings.ContainsAny(kubeconfig, "\x00\r\n") {
		return identity{}, errors.New("DSX_KUBECONFIG_PATH must be an absolute remote path")
	}
	return identity{Version: 4, TargetHost: opts.TargetHost, RemoteUser: opts.RemoteUser, Kubeconfig: kubeconfig, ExecMode: opts.ExecMode, SelfTarget: opts.SelfTarget}, nil
}

func readRuntime(getenv func(string) string, deploy bool) (runtimeValues, error) {
	var values runtimeValues
	if !deploy {
		return values, nil
	}
	values.StratumImage = getenv("DSX_STRATUMSIM_IMAGE")
	values.DatasetFile = getenv("DSX_STRATUMSIM_DATASET_FILE")
	values.DatasetYAML = getenv("DSX_STRATUMSIM_DATASET_YAML")
	values.ChartArchive = getenv("DSX_RMS_CHART_ARCHIVE")
	values.RMSRepository = getenv("DSX_RMS_IMAGE_REPOSITORY")
	values.RMSTag = getenv("DSX_RMS_IMAGE_TAG")
	for _, item := range []struct{ name, value string }{
		{"DSX_STRATUMSIM_IMAGE", values.StratumImage},
		{"DSX_RMS_CHART_ARCHIVE", values.ChartArchive}, {"DSX_RMS_IMAGE_REPOSITORY", values.RMSRepository}, {"DSX_RMS_IMAGE_TAG", values.RMSTag},
	} {
		if strings.TrimSpace(item.value) == "" {
			return values, fmt.Errorf("%s is required for deployment", item.name)
		}
	}
	if (values.DatasetFile == "") == (values.DatasetYAML == "") {
		return values, errors.New("exactly one of DSX_STRATUMSIM_DATASET_FILE or DSX_STRATUMSIM_DATASET_YAML is required for deployment")
	}
	if values.DatasetFile != "" && !filepath.IsAbs(values.DatasetFile) {
		return values, errors.New("DSX_STRATUMSIM_DATASET_FILE must be an absolute path to a regular file on the GitHub runner")
	}
	if len(values.DatasetYAML) > api.MaxDatasetBytes {
		return values, errors.New("DSX_STRATUMSIM_DATASET_YAML exceeds the 32 MiB limit")
	}
	if !filepath.IsAbs(values.ChartArchive) || !strings.HasSuffix(values.ChartArchive, ".tgz") {
		return values, errors.New("DSX_RMS_CHART_ARCHIVE must be an absolute path to a packaged .tgz Helm chart on the GitHub runner")
	}
	values.RegistryConfig = getenv("DSX_SIM_REGISTRY_CONFIG_JSON")
	if len(values.RegistryConfig) > assets.MaxRegistryConfigBytes || (values.RegistryConfig != "" && !json.Valid([]byte(values.RegistryConfig))) {
		return values, errors.New("DSX_SIM_REGISTRY_CONFIG_JSON must be valid JSON no larger than 1 MiB")
	}
	if raw := getenv("DSX_STRATUMSIM_RACKS"); raw != "" {
		for _, rack := range strings.Split(raw, ",") {
			rack = strings.TrimSpace(rack)
			if rack == "" {
				return values, errors.New("DSX_STRATUMSIM_RACKS contains an empty label")
			}
			values.Racks = append(values.Racks, rack)
		}
	}
	var err error
	values.StratumCacheImage, err = taggedCacheImage(values.StratumImage)
	if err != nil {
		return values, fmt.Errorf("DSX_STRATUMSIM_IMAGE: %w", err)
	}
	values.RMSCacheImage, err = taggedCacheImage(values.RMSRepository + ":" + values.RMSTag)
	if err != nil {
		return values, fmt.Errorf("DSX_RMS_IMAGE_REPOSITORY/TAG: %w", err)
	}
	values.StratumSourceRepository = getenv("DSX_STRATUM_REPOSITORY")
	values.StratumSourceRevision = getenv("DSX_STRATUM_REVISION")
	if values.StratumSourceRepository == "" {
		values.StratumSourceRepository = "ssh://git@gitlab-master.nvidia.com:12051/dcgm/stratum/stratum.git"
	}
	if values.StratumSourceRevision == "" {
		const revision = "7e3296a19ec584055b52c52e4f5ea60454ee4361"
		if values.StratumCacheImage.Tag != revision && values.StratumCacheImage.Tag != revision[:12] {
			return values, errors.New("DSX_STRATUM_REVISION must identify the source for the configured StratumSIM image tag before source fallback can be enabled")
		}
		values.StratumSourceRevision = revision
	}
	values.RMSSourceRepository = getenv("DSX_RMS_REPOSITORY")
	values.RMSSourceRevision = getenv("DSX_RMS_REVISION")
	if values.RMSSourceRepository == "" {
		values.RMSSourceRepository = rms_deploy.DefaultRepository
	} else if regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`).MatchString(values.RMSSourceRepository) {
		values.RMSSourceRepository = "https://github.com/" + values.RMSSourceRepository + ".git"
	}
	if values.RMSSourceRevision == "" {
		const revision = "5db9c6b3c3805a8549920111c097358d67b4c2c4"
		if values.RMSTag != revision && values.RMSTag != revision[:12] {
			return values, errors.New("DSX_RMS_REVISION must identify the source for the configured RMS image tag before source fallback can be enabled")
		}
		values.RMSSourceRevision = revision
	}
	for variable, revision := range map[string]string{"DSX_STRATUM_REVISION": values.StratumSourceRevision, "DSX_RMS_REVISION": values.RMSSourceRevision} {
		if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(revision) {
			return values, fmt.Errorf("%s must be a full immutable source commit", variable)
		}
	}
	return values, nil
}

func taggedCacheImage(image string) (cachetypes.Reference, error) {
	if strings.Contains(image, "@") {
		return cachetypes.Reference{}, errors.New("source fallback requires an explicit image tag; a digest cannot be used as a publication tag")
	}
	repository, tag, ok := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	if !ok || repository == "" || tag == "" || strings.EqualFold(tag, "latest") || strings.EqualFold(tag, "main") {
		return cachetypes.Reference{}, errors.New("source fallback requires an explicit immutable image tag")
	}
	slash := strings.LastIndex(image, "/")
	if slash < 1 {
		return cachetypes.Reference{}, errors.New("image must include its registry and repository")
	}
	ref := cachetypes.Reference{Repository: image[:slash], Path: repository, Tag: tag}
	_, err := (cachetypes.Config{Images: map[string]cachetypes.Reference{"image": ref}}).Resolve("image", "", "")
	return ref, err
}

func prepare(opts options, getenv func(string) string) (bool, error) {
	if err := validateOptions(opts); err != nil {
		return false, err
	}
	wanted, err := requestedIdentity(opts, getenv)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(opts.Workspace, 0700); err != nil {
		return false, errors.New("cannot create destination workspace")
	}
	root, err := os.OpenRoot(opts.Workspace)
	if err != nil {
		return false, errors.New("cannot open destination workspace")
	}
	defer root.Close()
	deploy := opts.Workflow != "destroy-nico-rms-stratumsim"
	if existing, err := readWorkspaceFile(root, configName, maxConfigBytes); err == nil {
		if err := verifyReuse(root, wanted, existing, deploy); err != nil {
			return false, err
		}
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("cannot read prepared config: %w", err)
	}
	// A sidecar without its final config is an interrupted preparation. Keep
	// its target boundary rather than repurposing that workspace implicitly.
	if previous, err := readWorkspaceFile(root, identityName, maxConfigBytes); err == nil {
		var saved identity
		if json.Unmarshal(previous, &saved) != nil || !sameTarget(saved, wanted) {
			return false, errors.New("interrupted preparation belongs to another target or execution mode; use a new workspace")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("cannot read preparation identity: %w", err)
	}
	values, err := readRuntime(getenv, deploy)
	if err != nil {
		return false, err
	}
	baseBytes, err := readRegularFile(opts.BaseConfig, maxConfigBytes)
	if err != nil {
		return false, fmt.Errorf("read generated NICo configuration: %w", err)
	}
	document, err := decodeDocument(baseBytes)
	if err != nil {
		return false, err
	}
	wanted.BaseSHA256 = checksum(baseBytes)
	addonBytes, err := readRegularFile(opts.Template, maxConfigBytes)
	if err != nil {
		return false, fmt.Errorf("read add-on template: %w", err)
	}
	addons, err := decodeDocument(addonBytes)
	if err != nil {
		return false, err
	}
	if err := compose(document, addons, opts.SelfTarget); err != nil {
		return false, err
	}
	var dataset, chart []byte
	if deploy {
		if values.DatasetYAML != "" {
			dataset = []byte(values.DatasetYAML)
			err = validateDataset(dataset, values.Racks)
		} else {
			dataset, err = readDataset(values.DatasetFile, values.Racks)
		}
		if err != nil {
			return false, err
		}
		chart, err = readRegularFile(values.ChartArchive, assets.MaxChartBytes)
		if err != nil {
			return false, fmt.Errorf("read packaged RMS chart: %w", err)
		}
	}
	if err := render(document, opts, wanted, values, deploy); err != nil {
		return false, err
	}
	var encoded bytes.Buffer
	encoder := yaml.NewEncoder(&encoded)
	encoder.SetIndent(2)
	if err := encoder.Encode(document); err != nil {
		return false, errors.New("cannot encode prepared workspace")
	}
	if err := encoder.Close(); err != nil {
		return false, errors.New("cannot finish prepared workspace")
	}
	if encoded.Len() > maxConfigBytes {
		return false, errors.New("prepared workspace exceeds size limit")
	}
	if deploy {
		if err := atomicWrite(root, datasetName, dataset); err != nil {
			return false, fmt.Errorf("stage dataset: %w", err)
		}
		if err := atomicWrite(root, chartName, chart); err != nil {
			return false, fmt.Errorf("stage packaged chart: %w", err)
		}
		if values.RegistryConfig != "" {
			if err := atomicWrite(root, registryName, []byte(values.RegistryConfig)); err != nil {
				return false, fmt.Errorf("stage registry configuration: %w", err)
			}
		}
		if err := validateDeployment(document, opts.Workspace); err != nil {
			return false, err
		}
	}
	wanted.ConfigSHA256 = checksum(encoded.Bytes())
	wanted.DeployValidated = deploy
	metadata, _ := json.MarshalIndent(wanted, "", "  ")
	metadata = append(metadata, '\n')
	if err := atomicWrite(root, identityName, metadata); err != nil {
		return false, fmt.Errorf("stage preparation identity: %w", err)
	}
	// Publishing config last is the commit point. A failed dataset validation
	// or stage never creates a configuration that the runner could execute.
	if err := atomicWrite(root, configName, encoded.Bytes()); err != nil {
		return false, fmt.Errorf("publish prepared config: %w", err)
	}
	return false, nil
}

func sameTarget(one, two identity) bool {
	return one.Version == two.Version && one.TargetHost == two.TargetHost && one.RemoteUser == two.RemoteUser && one.Kubeconfig == two.Kubeconfig && one.ExecMode == two.ExecMode && one.SelfTarget == two.SelfTarget
}

func verifyReuse(root *os.Root, wanted identity, config []byte, deploy bool) error {
	data, err := readWorkspaceFile(root, identityName, maxConfigBytes)
	if err != nil {
		return errors.New("existing config has no readable preparation identity; use a new workspace")
	}
	var saved identity
	if json.Unmarshal(data, &saved) != nil {
		return errors.New("existing workspace preparation identity is invalid; use a new workspace")
	}
	if saved.Version != wanted.Version {
		return errors.New("existing workspace uses an older RMS task schema; generate a new workspace and retain the old one for teardown with its original Dante version")
	}
	if !sameTarget(saved, wanted) {
		return errors.New("existing workspace target, remote user, kubeconfig, or execution mode differs; use a new workspace")
	}
	if saved.ConfigSHA256 == "" || saved.ConfigSHA256 != checksum(config) {
		return errors.New("prepared config changed after publication; use a new workspace")
	}
	if deploy && !saved.DeployValidated {
		return errors.New("workspace was prepared for destroy only; use a new workspace for deployment")
	}
	return nil
}

// Use the same local validation as real tasks before a runnable configuration
// exists. Explicit dry-run clients have no remote transport or record file.
func validateDeployment(document *yaml.Node, workspace string) error {
	assetNode, err := lookup(document.Content[0], "tasks", "prepare-rms-stratumsim-assets")
	if err != nil {
		return err
	}
	var asset assetconfig.Config
	if assetNode.Decode(&asset) != nil {
		return errors.New("invalid asset preparation configuration")
	}
	_, err = (&assets.Client{DryRun: true}).Prepare(context.Background(), assets.Request{
		WorkspaceDir: workspace, ChartArchive: asset.ChartArchive, ChartPath: asset.ChartPath,
		RegistryConfigFile: asset.RegistryConfigFile, ImagePullSecret: asset.ImagePullSecret,
		Namespaces: asset.Namespaces, TimeoutSeconds: asset.TimeoutSeconds,
	})
	if err != nil {
		return fmt.Errorf("validate deployment assets: %w", err)
	}
	simNode, err := lookup(document.Content[0], "tasks", "deploy-stratum-sim")
	if err != nil {
		return err
	}
	var sim simconfig.Config
	if simNode.Decode(&sim) != nil {
		return errors.New("invalid StratumSIM task configuration")
	}
	_, err = stratumsim.NewEquipmentClient(nil, nil, true).Deploy(context.Background(), stratumsim.Request{
		Workspace: workspace, Namespace: sim.Namespace, Name: sim.Name,
		Image: sim.Image, DatasetFile: sim.DatasetFile, Racks: sim.Racks,
		ImagePullSecrets: sim.ImagePullSecrets, CPURequest: sim.CPURequest, CPULimit: sim.CPULimit,
		MemoryRequest: sim.MemoryRequest, MemoryLimit: sim.MemoryLimit, TimeoutSeconds: sim.TimeoutSeconds,
	})
	if err != nil {
		return fmt.Errorf("validate StratumSIM deployment settings: %w", err)
	}
	rmsNode, err := lookup(document.Content[0], "tasks", rmsDeployTask)
	if err != nil {
		return err
	}
	var conf rmsconfig.Config
	if rmsNode.Decode(&conf) != nil {
		return errors.New("invalid RMS task configuration")
	}
	err = rms_deploy.ValidateRequest(rms_deploy.Request{
		Repository: conf.Repository, Revision: conf.Revision, SourcePath: conf.SourcePath,
		ChartPath: conf.ChartPath, ValuesPath: conf.ValuesPath, Values: conf.Values, ImageRepository: conf.ImageRepository, ImageTag: conf.ImageTag,
		Namespace: conf.Namespace, Release: conf.Release, DatabaseMode: conf.DatabaseMode, ImagePullSecret: conf.ImagePullSecret,
		Insecure: conf.Insecure != nil && *conf.Insecure, WaitTimeoutSeconds: conf.WaitTimeoutSeconds,
	})
	if err != nil {
		return fmt.Errorf("validate RMS deployment settings: %w", err)
	}
	return nil
}

func checksum(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func decodeDocument(data []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document, extra yaml.Node
	if decoder.Decode(&document) != nil || decoder.Decode(&extra) != io.EOF {
		return nil, errors.New("template must be one valid YAML document")
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("template must be a YAML mapping")
	}
	return &document, nil
}

func taskName(node *yaml.Node) (string, error) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		return node.Value, nil
	}
	name, err := lookup(node, "name")
	if err != nil || name.Kind != yaml.ScalarNode || name.Tag != "!!str" {
		return "", errors.New("workflow steps must be task names or mappings with a name")
	}
	return name.Value, nil
}

func stringNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

// Compose from the generated NICo configuration. The NICo stages run inside
// the deploy-nico and destroy-nico orchestrators. The RMS and StratumSIM tasks
// are standalone and are added as separate workflow steps around the
// orchestrators, in the same way the canonical configuration places the mock
// AI-factory data tasks.
func compose(document, addons *yaml.Node, selfTarget bool) error {
	root := document.Content[0]
	tasks, err := lookup(root, "tasks")
	if err != nil || tasks.Kind != yaml.MappingNode {
		return errors.New("base config must define NICo task settings")
	}
	for _, name := range []string{deployTask, destroyTask} {
		task, err := lookup(tasks, name)
		if err != nil || task.Kind != yaml.MappingNode {
			return fmt.Errorf("base config must define the %s task", name)
		}
		vm, err := lookup(task, "vm_lifecycle")
		if err != nil || vm.Kind != yaml.ScalarNode {
			return fmt.Errorf("base %s must set vm_lifecycle explicitly", name)
		}
		if vm.Value != strconv.FormatBool(!selfTarget) {
			return errors.New("base config VM lifecycle does not match --self-target")
		}
	}
	for _, name := range standaloneAddons {
		if _, err := lookup(tasks, name); err == nil {
			return fmt.Errorf("base config already defines add-on task %s", name)
		}
		node, err := lookup(addons.Content[0], "tasks", name)
		if err != nil || node.Kind != yaml.MappingNode {
			return fmt.Errorf("add-on template must define task %s", name)
		}
		tasks.Content = append(tasks.Content, stringNode(name), node)
	}
	// The combined base defers analysis to destroy-nico. The RMS deploy-only
	// workflow must still analyze its run, so deploy-nico analyzes with the
	// same settings; in the combined workflow the later destroy-nico analysis
	// replaces it in the run's analysis directory.
	analysis, err := lookup(tasks, destroyTask, "analyze-nico-run")
	if err != nil || analysis.Kind != yaml.MappingNode {
		return errors.New("base destroy-nico must configure analyze-nico-run")
	}
	var copied yaml.Node
	if encoded, err := yaml.Marshal(analysis); err != nil || yaml.Unmarshal(encoded, &copied) != nil {
		return errors.New("cannot copy the NICo analysis settings")
	}
	deployNico, _ := lookup(tasks, deployTask)
	replaced := false
	for i := 0; i < len(deployNico.Content); i += 2 {
		if deployNico.Content[i].Value == "analyze-nico-run" {
			deployNico.Content[i+1], replaced = copied.Content[0], true
		}
	}
	if !replaced {
		deployNico.Content = append(deployNico.Content, stringNode("analyze-nico-run"), copied.Content[0])
	}

	workflows, err := lookup(root, "workflows")
	if err != nil || workflows.Kind != yaml.MappingNode {
		return errors.New("base config must define workflows")
	}
	combined, err := lookup(workflows, baseWorkflow)
	if err != nil || combined.Kind != yaml.SequenceNode {
		return errors.New("base config must define the canonical combined NICo workflow")
	}
	var deploySteps, destroySteps []*yaml.Node
	destroying := false
	deploys, destroys := 0, 0
	for i, step := range combined.Content {
		name, err := taskName(step)
		if err != nil {
			return err
		}
		// The first destroy- step starts the teardown, as destroy-mock-aifactory-data
		// must run before destroy-nico removes the databases it cleans.
		destroying = destroying || strings.HasPrefix(name, "destroy-")
		switch name {
		case deployTask:
			if destroying {
				return errors.New("canonical NICo workflow deploys after its teardown boundary")
			}
			deploys++
			deploySteps = append(deploySteps, step)
			for _, name := range addonDeploySteps {
				deploySteps = append(deploySteps, stringNode(name))
			}
			continue
		case destroyTask:
			if i != len(combined.Content)-1 {
				return errors.New("canonical NICo teardown must be the terminal step")
			}
			destroys++
			for _, phase := range []string{"applications", "infrastructure"} {
				phased, err := teardownPhase(step, phase)
				if err != nil {
					return err
				}
				destroySteps = append(destroySteps, phased)
				if phase == "applications" {
					for _, name := range addonDestroySteps {
						destroySteps = append(destroySteps, stringNode(name))
					}
				}
			}
			continue
		}
		if destroying {
			destroySteps = append(destroySteps, step)
		} else {
			deploySteps = append(deploySteps, step)
		}
	}
	if deploys != 1 || destroys != 1 {
		return errors.New("canonical NICo workflow must run deploy-nico and destroy-nico exactly once")
	}
	// Do not retain a combined workflow that silently omits the new services.
	for i := 0; i < len(workflows.Content); i += 2 {
		if workflows.Content[i].Value == baseWorkflow {
			workflows.Content = append(workflows.Content[:i], workflows.Content[i+2:]...)
			break
		}
	}
	for _, workflow := range []struct {
		name  string
		steps []*yaml.Node
	}{
		{"deploy-nico-rms-stratumsim", deploySteps},
		{"destroy-nico-rms-stratumsim", destroySteps},
		{"deploy-and-destroy-nico-rms-stratumsim", append(append([]*yaml.Node{}, deploySteps...), destroySteps...)},
	} {
		steps := append([]*yaml.Node{}, workflow.steps...)
		workflows.Content = append(workflows.Content, stringNode(workflow.name), &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: steps})
	}
	// Destructive steps stop after any teardown failure, so a failed RMS
	// uninstall cannot be followed by a cluster reset. Diagnostics and
	// analysis are always-run stages inside the orchestrators.
	for i := 0; i < len(tasks.Content); i += 2 {
		name := tasks.Content[i].Value
		if strings.HasPrefix(name, "destroy-") || strings.HasPrefix(name, "deregister-") || strings.HasPrefix(name, "uninstall-") {
			if err := set(root, "healthy", "tasks", name, "run_when"); err != nil {
				return err
			}
		}
	}
	return set(root, false, "tasks", destroyTask, "best_effort")
}

// Retain reviewed inline overrides except the required teardown safety controls.
func teardownPhase(step *yaml.Node, phase string) (*yaml.Node, error) {
	var copied yaml.Node
	if step.Kind == yaml.ScalarNode {
		copied = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{stringNode("name"), stringNode(destroyTask)}}
	} else {
		raw, err := yaml.Marshal(step)
		if err != nil {
			return nil, err
		}
		var document yaml.Node
		if err := yaml.Unmarshal(raw, &document); err != nil {
			return nil, err
		}
		copied = *document.Content[0]
	}
	if err := set(&copied, phase, "config", "phase"); err != nil {
		return nil, err
	}
	if err := set(&copied, false, "config", "best_effort"); err != nil {
		return nil, err
	}
	if err := set(&copied, "healthy", "config", "run_when"); err != nil {
		return nil, err
	}
	return &copied, nil
}

func readDataset(name string, racks []string) ([]byte, error) {
	data, err := readRegularFile(name, api.MaxDatasetBytes)
	if err != nil {
		return nil, fmt.Errorf("read dataset: %w", err)
	}
	if err := validateDataset(data, racks); err != nil {
		return nil, err
	}
	return data, nil
}

func validateDataset(data []byte, racks []string) error {
	dataset, err := api.ParseDataset(data)
	if err != nil {
		return fmt.Errorf("validate dataset: %w", err)
	}
	if _, err := api.SelectRacks(dataset, racks); err != nil {
		return fmt.Errorf("validate rack selection: %w", err)
	}
	return nil
}

func readRegularFile(name string, limit int64) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, errors.New("file is not available")
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("file must be regular and within the size limit")
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, errors.New("file cannot be opened")
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("file must be regular and within the size limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("file cannot be read within the size limit")
	}
	return data, nil
}

func readWorkspaceFile(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("workspace file must be a bounded regular file")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("workspace file exceeds the size limit")
	}
	return data, nil
}

func atomicWrite(root *os.Root, name string, data []byte) error {
	if info, err := root.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return errors.New("refusing to replace a non-regular workspace file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot inspect destination workspace file")
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		return errors.New("cannot allocate a temporary filename")
	}
	temporary := ".prepare-" + hex.EncodeToString(random[:]) + ".tmp"
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create temporary workspace file")
	}
	defer root.Remove(temporary)
	if _, err = file.Write(data); err != nil {
		_ = file.Close()
		return errors.New("cannot write temporary workspace file")
	}
	if err = file.Sync(); err != nil {
		_ = file.Close()
		return errors.New("cannot sync temporary workspace file")
	}
	if err = file.Close(); err != nil {
		return errors.New("cannot close temporary workspace file")
	}
	if err = root.Rename(temporary, name); err != nil {
		return errors.New("cannot publish workspace file")
	}
	return nil
}

func lookup(root *yaml.Node, keys ...string) (*yaml.Node, error) {
	node := root
	for _, key := range keys {
		if node.Kind != yaml.MappingNode {
			return nil, errors.New("template path is not a mapping")
		}
		var found *yaml.Node
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				if found != nil {
					return nil, errors.New("template contains duplicate mapping keys")
				}
				found = node.Content[i+1]
			}
		}
		if found == nil {
			return nil, errors.New("template path is absent")
		}
		node = found
	}
	return node, nil
}

func set(root *yaml.Node, value any, keys ...string) error {
	node := root
	for _, key := range keys {
		if node.Kind != yaml.MappingNode {
			return errors.New("template override path is not a mapping")
		}
		var found *yaml.Node
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				if found != nil {
					return errors.New("template contains duplicate mapping keys")
				}
				found = node.Content[i+1]
			}
		}
		if found == nil {
			found = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, found)
		}
		node = found
	}
	var replacement yaml.Node
	if err := replacement.Encode(value); err != nil {
		return errors.New("cannot encode a workspace value")
	}
	// Runtime strings are always quoted. In particular, tag names, host:port
	// values and '#' never become YAML numbers, keys or comments.
	quoteStrings(&replacement)
	replacement.HeadComment, replacement.LineComment, replacement.FootComment = node.HeadComment, node.LineComment, node.FootComment
	*node = replacement
	return nil
}

func quoteStrings(node *yaml.Node) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		node.Style = yaml.DoubleQuotedStyle
	}
	for _, child := range node.Content {
		quoteStrings(child)
	}
}

func render(document *yaml.Node, opts options, target identity, values runtimeValues, deploy bool) error {
	root := document.Content[0]
	rmsNode, err := lookup(root, "tasks", rmsDeployTask)
	if err != nil {
		return err
	}
	var rmsConfig rmsconfig.Config
	if err := rmsNode.Decode(&rmsConfig); err != nil {
		return errors.New("invalid RMS task configuration")
	}
	insecure := rmsConfig.Insecure != nil && *rmsConfig.Insecure
	simNamespace, err := lookup(root, "tasks", "deploy-stratum-sim", "namespace")
	if err != nil || simNamespace.Kind != yaml.ScalarNode {
		return errors.New("simulator namespace must be configured")
	}
	secretNamespaces := []string{simNamespace.Value}
	if simNamespace.Value != rmsConfig.Namespace {
		secretNamespaces = append(secretNamespaces, rmsConfig.Namespace)
	}
	labOutput, err := lookup(root, "tasks", deployTask, "prepare-nico-lab-config", "output_path")
	if err != nil || labOutput.Kind != yaml.ScalarNode || !path.IsAbs(labOutput.Value) || strings.ContainsAny(labOutput.Value, "\x00\r\n") {
		return errors.New("base NICo lab output_path must be an absolute remote path")
	}
	// Stage the chart beside, not inside, the lab worktree, which the
	// prepare-nico-lab-config stage of deploy-nico replaces on every run.
	chartPath := path.Join(path.Dir(labOutput.Value), ".dante-rms", "rack-manager.tgz")
	type override struct {
		keys  []string
		value any
	}
	entries := []override{
		{[]string{"ssh", "ip_address"}, opts.TargetHost},
		{[]string{"k8s", "kubeconfig_path"}, target.Kubeconfig},
		{[]string{"global", "exec_mode"}, opts.ExecMode},
		{[]string{"tofu", "iac_directory"}, opts.IACDirectory},
		// The applications phase uninstalls NICo before RMS; keep the live
		// caller check enabled so an incomplete cleanup cannot remove RMS.
		{[]string{"tasks", rmsDestroyTask, "clients_detached"}, false},
		{[]string{"tasks", rmsDestroyTask, "namespace"}, rmsConfig.Namespace},
		{[]string{"tasks", rmsDestroyTask, "release"}, rmsConfig.Release},
		{[]string{"tasks", "prepare-rms-stratumsim-assets", "namespaces"}, secretNamespaces},
		{[]string{"tasks", deployTask, "prepare-nico-lab-config", "rms", "api_url"}, rms_deploy.APIURL(rmsConfig.Namespace, insecure)},
		{[]string{"tasks", deployTask, "prepare-nico-lab-config", "rms", "enforce_tls"}, !insecure},
		{[]string{"tasks", deployTask, "deploy-nico-prerequisites", "environment", "NICO_SKIP_RMS"}, "true"},
		{[]string{"tasks", deployTask, "deploy-nico-microk8s", "kubeconfig_path"}, target.Kubeconfig},
		{[]string{"tasks", "prepare-rms-stratumsim-assets", "chart_path"}, chartPath},
		{[]string{"tasks", rmsDeployTask, "chart_path"}, chartPath},
	}
	// destroy-nico-vms reads its kubeconfig. deploy-nico-vms ignores it with a
	// warning, so update it only in an older workspace that still sets it.
	if _, err := lookup(root, "tasks", destroyTask, "destroy-nico-vms"); err == nil {
		entries = append(entries, override{[]string{"tasks", destroyTask, "destroy-nico-vms", "kubeconfig_path"}, target.Kubeconfig})
	}
	if _, err := lookup(root, "tasks", deployTask, "deploy-nico-vms", "kubeconfig_path"); err == nil {
		entries = append(entries, override{[]string{"tasks", deployTask, "deploy-nico-vms", "kubeconfig_path"}, target.Kubeconfig})
	}
	if deploy {
		secrets := []string{}
		registryFile, pullSecret := "", ""
		if values.RegistryConfig != "" {
			pullSecret, registryFile = "dante-simulator-registry", registryName
			secrets = append(secrets, pullSecret)
		}
		entries = append(entries,
			override{[]string{"tasks", "prepare-rms-stratumsim-assets", "chart_archive"}, chartName},
			override{[]string{"tasks", "prepare-rms-stratumsim-assets", "registry_config_file"}, registryFile},
			override{[]string{"tasks", "prepare-rms-stratumsim-assets", "image_pull_secret"}, "dante-simulator-registry"},
			override{[]string{"tasks", "deploy-stratum-sim", "image"}, values.StratumImage},
			override{[]string{"tasks", "deploy-stratum-sim", "build_image"}, true},
			override{[]string{"tasks", "deploy-stratum-sim", "build", "repository"}, values.StratumSourceRepository},
			override{[]string{"tasks", "deploy-stratum-sim", "build", "revision"}, values.StratumSourceRevision},
			override{[]string{"tasks", "deploy-stratum-sim", "image_registry", "images", "stratumsim"}, values.StratumCacheImage},
			override{[]string{"tasks", "deploy-stratum-sim", "dataset_file"}, datasetName},
			override{[]string{"tasks", "deploy-stratum-sim", "racks"}, values.Racks},
			override{[]string{"tasks", "deploy-stratum-sim", "image_pull_secrets"}, secrets},
			override{[]string{"tasks", rmsDeployTask, "image_repository"}, ""},
			override{[]string{"tasks", rmsDeployTask, "image_tag"}, ""},
			override{[]string{"tasks", rmsDeployTask, "repository"}, values.RMSSourceRepository},
			override{[]string{"tasks", rmsDeployTask, "revision"}, values.RMSSourceRevision},
			override{[]string{"tasks", rmsDeployTask, "source_path"}, path.Join(path.Dir(labOutput.Value), ".dante-rms", "source")},
			override{[]string{"tasks", rmsDeployTask, "image_registry", "images", "rms"}, values.RMSCacheImage},
			override{[]string{"tasks", rmsDeployTask, "image_pull_secret"}, pullSecret},
		)
	}
	for _, entry := range entries {
		if err := set(root, entry.value, entry.keys...); err != nil {
			return err
		}
	}
	// diagnose-nico and validate-nico run inside deploy-nico, before the
	// standalone RMS and StratumSIM tasks create their namespaces, so their
	// namespace lists are left as generated. deploy-stratum-sim and
	// deploy-rms wait for and validate their own rollouts.
	return nil
}
