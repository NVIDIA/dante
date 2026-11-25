// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deprovision_nemoclaw_vm

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	dante_aws "github.com/nvidia/dante/src/dante/pkg/aws"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deprovision_nemoclaw_vm/types"
	tasktypes "github.com/nvidia/dante/src/dante/tasks/types"
)

const (
	TaskName         = "deprovision-nemoclaw-vm"
	Description      = "Deprovisions a NemoClaw VM via OpenTofu. AWS is supported in the current implementation"
	defaultAWSModule = "one_shots/aws/nemoclaw-vm"
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

type terraformState struct {
	Resources []terraformStateResource `json:"resources"`
}

type terraformStateResource struct {
	Type      string                           `json:"type"`
	Instances []terraformStateResourceInstance `json:"instances"`
}

type terraformStateResourceInstance struct {
	Attributes terraformStateResourceAttributes `json:"attributes"`
}

type terraformStateResourceAttributes struct {
	ID string `json:"id"`
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeprovisionNemoclawVm,
		clients:      conf.Clients(),
		workflowConf: conf,
	}
	t.validateOptions()
	return t, nil
}

func (t *Task) validateOptions() {
	if t.conf.Provider == "" {
		log.Suggestion("provider is required", &t.workflowConf, &t.workflowConf.Tasks.DeprovisionNemoclawVm.Provider, "aws")
	}
	if t.conf.Name == "" {
		log.Suggestion("name is required", &t.workflowConf, &t.workflowConf.Tasks.DeprovisionNemoclawVm.Name, "nemoclaw-vm")
	}
	if strings.TrimSpace(t.conf.PublicKey) == "" && strings.TrimSpace(t.workflowConf.Global.WorkspaceDir) == "" {
		log.Suggestion("public_key is required when global.workspace_dir is unavailable to read the workspace-generated key", &t.workflowConf, &t.workflowConf.Tasks.DeprovisionNemoclawVm.PublicKey, "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB")
	}
}

// Run removes the provisioned NemoClaw VM while preserving shared network resources used outside this task.
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip) {
		log.Notice("OK: DeprovisionVM skipped")
		return r, nil
	}

	module, err := t.resolveModule(r)
	if err != nil {
		return r, err
	}

	publicKey, err := t.resolvePublicKey()
	if err != nil {
		return r, err
	}

	creds, err := loadCSPCredentials(t.workflowConf.Global.WorkspaceDir, t.conf.CSPCredentialsFile)
	if err != nil {
		return r, err
	}
	awsEnv := t.awsEnvironment(creds)
	if consoleURL := t.consoleURL(r); consoleURL != "" {
		log.Notice("NemoClaw VM console", "url", consoleURL)
	}
	err = withTemporaryEnv(awsEnv, func() error {
		tc, err := tofu.NewClient(t.tofuConfig(r))
		if err != nil {
			return fmt.Errorf("failed to init tofu client for deprovision-nemoclaw-vm: %w", err)
		}
		if err := tc.Init(tofu.InitRequest{Module: module}); err != nil {
			return fmt.Errorf("failed to init tofu module %q: %w", module, err)
		}
		if err := t.detachSharedNetworkResources(tc, module); err != nil {
			return fmt.Errorf("failed to detach shared NemoClaw network resources from state: %w", err)
		}
		if err := tc.Destroy(tofu.DestroyRequest{
			Module:   module,
			Args:     t.buildArgs(publicKey),
			VarFiles: t.resolveVarFiles(),
		}); err != nil {
			return fmt.Errorf("failed to destroy tofu for deprovision-nemoclaw-vm: %w", err)
		}
		return nil
	})
	if err != nil {
		return r, err
	}

	r.DeprovisionNemoclawVm = &types.Result{
		Name:      t.conf.Name,
		Provider:  strings.ToLower(strings.TrimSpace(t.conf.Provider)),
		IACModule: module,
		StateFile: t.effectiveStateFile(r),
		TFVars:    kvpsToMap(t.conf.TFVars),
	}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) resolveModule(r tasks.WorkflowResults) (string, error) {
	provider := strings.ToLower(strings.TrimSpace(t.conf.Provider))
	if provider != "aws" {
		return "", fmt.Errorf("provider %q is not implemented yet; only aws is currently supported", t.conf.Provider)
	}
	if strings.TrimSpace(t.conf.IACModule) != "" {
		return t.conf.IACModule, nil
	}
	if r.ProvisionNemoclawVm != nil && strings.TrimSpace(r.ProvisionNemoclawVm.IACModule) != "" {
		return r.ProvisionNemoclawVm.IACModule, nil
	}
	return defaultAWSModule, nil
}

func (t Task) tofuConfig(r tasks.WorkflowResults) tofu.Config {
	conf := t.clients.Tofu
	conf.StateFile = t.effectiveStateFile(r)
	return conf
}

func (t Task) effectiveStateFile(r tasks.WorkflowResults) string {
	if strings.TrimSpace(t.conf.StateFile) != "" {
		return t.conf.StateFile
	}
	if r.ProvisionNemoclawVm != nil && strings.TrimSpace(r.ProvisionNemoclawVm.StateFile) != "" {
		return r.ProvisionNemoclawVm.StateFile
	}
	return t.clients.Tofu.StateFile
}

func (t Task) buildArgs(publicKey string) map[string]any {
	args := make(map[string]any)
	for key, value := range kvpsToMap(t.conf.TFVars) {
		args[key] = value
	}
	args["name"] = t.conf.Name
	args["public_key"] = publicKey
	// Destroy workflows often run from a different network than provision. When
	// allowed_cidrs is omitted, leave the Terraform variable unset so the module
	// can use its own defaults instead of failing Dante-side validation.
	if len(t.conf.AllowedCIDRs) > 0 {
		args["allowed_cidrs"] = t.conf.AllowedCIDRs
	}
	args["instance_type"] = t.conf.InstanceType
	args["tags"] = kvpsToMap(t.conf.Tags)
	if strings.TrimSpace(t.clients.AWS.Region) != "" {
		args["region"] = t.clients.AWS.Region
	}
	return args
}

// resolvePublicKey returns the configured public_key, or reads the workspace-
// generated key written by provision-nemoclaw-vm at
// <workspace_dir>/.dante/ssh/<sanitized name>_id_ed25519.pub when the field is
// empty.
func (t Task) resolvePublicKey() (string, error) {
	if strings.TrimSpace(t.conf.PublicKey) != "" {
		return strings.TrimSpace(t.conf.PublicKey), nil
	}
	workspaceDir := strings.TrimSpace(t.workflowConf.Global.WorkspaceDir)
	if workspaceDir == "" {
		return "", fmt.Errorf("public_key is empty and global.workspace_dir is unset; cannot resolve workspace-generated key")
	}
	publicKeyPath := filepath.Join(workspaceDir, ".dante", "ssh", sanitizeFileComponent(t.conf.Name)+"_id_ed25519.pub")
	content, err := os.ReadFile(publicKeyPath)
	if err != nil {
		return "", fmt.Errorf("failed to read workspace public key %q (run provision-nemoclaw-vm first or set public_key explicitly): %w", publicKeyPath, err)
	}
	return strings.TrimSpace(string(content)), nil
}

func sanitizeFileComponent(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "nemoclaw_vm"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", " ", "_", "\t", "_")
	return replacer.Replace(value)
}

// detachSharedNetworkResources removes shared AWS networking objects from state before destroying per-VM resources.
func (t Task) detachSharedNetworkResources(tc tofu.Client, module string) error {
	if module != defaultAWSModule {
		return nil
	}

	resources, err := tc.StateList(tofu.StateListRequest{Module: module})
	if err != nil {
		return err
	}
	if len(resources) > 0 {
		log.DebugText("Tofu deprovision-nemoclaw-vm state list", strings.Join(resources, "\n"))
	}

	sharedResources := sharedNetworkResources(resources)
	if len(sharedResources) == 0 {
		return nil
	}

	log.Notice("Detaching shared NemoClaw network resources from state before destroy", "count", len(sharedResources))
	return tc.StateRm(tofu.StateRmRequest{
		Module:    module,
		Resources: sharedResources,
	})
}

// sharedNetworkResources filters tofu state addresses that represent reusable AWS networking primitives.
func sharedNetworkResources(resources []string) []string {
	prefixes := []string{
		"aws_vpc.shared",
		"aws_subnet.shared",
		"aws_internet_gateway.shared",
		"aws_default_route_table.shared",
	}

	var shared []string
	for _, resource := range resources {
		for _, prefix := range prefixes {
			if strings.HasPrefix(resource, prefix) {
				shared = append(shared, resource)
				break
			}
		}
	}
	return shared
}

func (t Task) resolveVarFiles() []string {
	path := strings.TrimSpace(t.conf.TFVarsFile)
	if path == "" {
		return nil
	}
	if !filepath.IsAbs(path) && strings.TrimSpace(t.workflowConf.Global.WorkspaceDir) != "" {
		path = filepath.Join(t.workflowConf.Global.WorkspaceDir, path)
	}
	if absPath, err := filepath.Abs(path); err == nil {
		path = absPath
	}
	return []string{path}
}

func (t Task) consoleURL(r tasks.WorkflowResults) string {
	region := strings.TrimSpace(t.clients.AWS.Region)
	if region == "" {
		return ""
	}

	instanceID, err := t.loadInstanceIDFromStateFile(r)
	if err != nil {
		log.Warn("Failed to build console URL for deprovisioned NemoClaw VM", "error", err)
		return ""
	}
	if instanceID == "" {
		return ""
	}

	return fmt.Sprintf("https://%s.console.aws.amazon.com/ec2/home?region=%s#InstanceDetails:instanceId=%s", region, region, instanceID)
}

func (t Task) loadInstanceIDFromStateFile(r tasks.WorkflowResults) (string, error) {
	stateFile := strings.TrimSpace(t.effectiveStateFile(r))
	if stateFile == "" {
		return "", nil
	}

	content, err := os.ReadFile(stateFile)
	if err != nil {
		return "", fmt.Errorf("failed to read state file %q: %w", stateFile, err)
	}

	var state terraformState
	if err := json.Unmarshal(content, &state); err != nil {
		return "", fmt.Errorf("failed to parse state file %q: %w", stateFile, err)
	}

	for _, resource := range state.Resources {
		if resource.Type != "aws_instance" {
			continue
		}
		for _, instance := range resource.Instances {
			if strings.TrimSpace(instance.Attributes.ID) != "" {
				return strings.TrimSpace(instance.Attributes.ID), nil
			}
		}
	}

	return "", nil
}

func kvpsToMap(items []tasktypes.KVP) map[string]string {
	if len(items) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" {
			continue
		}
		out[item.Key] = item.Value
	}
	return out
}

func boolValue(v *bool) bool {
	return v != nil && *v
}

func (t Task) awsEnvironment(creds map[string]string) map[string]string {
	env := make(map[string]string)
	for key, value := range creds {
		env[key] = value
	}
	for key, value := range dante_aws.Environment(t.clients.AWS) {
		env[key] = value
	}
	if len(env) == 0 {
		return nil
	}
	return env
}

var cspCredentialEnvKeys = []string{
	"AWS_ACCESS_KEY_ID",
	"AWS_SECRET_ACCESS_KEY",
	"AWS_SESSION_TOKEN",
	"AWS_REGION",
	"AWS_DEFAULT_REGION",
	"AWS_PROFILE",
	"AWS_CREDENTIAL_EXPIRATION",
}

func loadCSPCredentials(workspaceDir, path string) (map[string]string, error) {
	creds, err := loadCredentialsFile(workspaceDir, path)
	if err != nil {
		return nil, err
	}
	if len(creds) > 0 {
		return creds, nil
	}
	return loadCredentialsFromEnv(), nil
}

func loadCredentialsFromEnv() map[string]string {
	creds := make(map[string]string)
	for _, key := range cspCredentialEnvKeys {
		value, ok := os.LookupEnv(key)
		if ok && strings.TrimSpace(value) != "" {
			creds[key] = value
		}
	}
	if len(creds) == 0 {
		return nil
	}
	return creds
}

// loadCredentialsFile parses a workspace-local env file containing KEY=VALUE
// pairs such as AWS_ACCESS_KEY_ID and returns the exported variables.
func loadCredentialsFile(workspaceDir, path string) (map[string]string, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}

	if !filepath.IsAbs(path) && strings.TrimSpace(workspaceDir) != "" {
		path = filepath.Join(workspaceDir, path)
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open csp_credentials_file %q: %w", path, err)
	}
	defer file.Close()

	creds := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for lineNum := 1; scanner.Scan(); lineNum++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}

		key, rawValue, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("failed to parse csp_credentials_file %q: line %d is not KEY=VALUE", path, lineNum)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, fmt.Errorf("failed to parse csp_credentials_file %q: line %d is missing a key name", path, lineNum)
		}
		value, err := parseEnvValue(strings.TrimSpace(rawValue))
		if err != nil {
			return nil, fmt.Errorf("failed to parse value for %s in csp_credentials_file %q: %w", key, path, err)
		}
		if value != "" {
			creds[key] = value
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read csp_credentials_file %q: %w", path, err)
	}
	if len(creds) == 0 {
		return nil, fmt.Errorf("csp_credentials_file %q did not contain any key-value pairs", path)
	}
	return creds, nil
}

// withTemporaryEnv sets environment variables for the duration of fn and then
// restores the previous process environment values.
func withTemporaryEnv(values map[string]string, fn func() error) error {
	if len(values) == 0 {
		return fn()
	}

	type priorValue struct {
		value string
		ok    bool
	}
	prior := make(map[string]priorValue, len(values))
	for key, value := range values {
		current, ok := os.LookupEnv(key)
		prior[key] = priorValue{value: current, ok: ok}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("failed to set environment variable %s: %w", key, err)
		}
	}
	defer func() {
		for key, oldValue := range prior {
			if oldValue.ok {
				_ = os.Setenv(key, oldValue.value)
				continue
			}
			_ = os.Unsetenv(key)
		}
	}()

	return fn()
}

func parseEnvValue(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		value, err := strconv.Unquote(raw)
		if err != nil {
			return "", err
		}
		return value, nil
	}
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		return raw[1 : len(raw)-1], nil
	}
	return raw, nil
}
