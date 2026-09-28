// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_nemoclaw_vm

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	dante_aws "github.com/nvidia/dante/src/dante/pkg/aws"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw/metrics"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	ssh_types "github.com/nvidia/dante/src/dante/pkg/ssh/types"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	tasktypes "github.com/nvidia/dante/src/dante/tasks/types"
	xssh "golang.org/x/crypto/ssh"
)

const (
	TaskName                = "provision-nemoclaw-vm"
	Description             = "Provisions a NemoClaw VM via OpenTofu. AWS is supported in the current implementation"
	defaultAWSModule        = "one_shots/aws/nemoclaw-vm"
	defaultAWSUser          = "ubuntu"
	defaultSSHCheckTimeout  = 10 * time.Minute
	defaultSSMTunnelTimeout = 5 * time.Minute
	sshRetryInterval        = 5 * time.Second
	ipLookupTimeout         = 5 * time.Second
	sshMethodAuto           = "auto"
	sshMethodDirect         = "direct"
	sshMethodAWSSSM         = "aws-ssm"
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
	publicIPURLs []string
}

type outputEnvelope struct {
	Value any `json:"value"`
}

type vmInfo struct {
	Name                     string
	PublicIP                 string
	PublicDNS                string
	PrivateIP                string
	Zone                     string
	InstanceID               string
	SSMTarget                string
	SSMEnabled               bool
	AssociatePublicIPAddress bool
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
	ID               string `json:"id"`
	PublicIP         string `json:"public_ip"`
	PublicDNS        string `json:"public_dns"`
	PrivateIP        string `json:"private_ip"`
	AvailabilityZone string `json:"availability_zone"`
}

type phaseMetric struct {
	DurationMS int64  `json:"duration_ms"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
}

type provisionFailureMetric struct {
	Phase          string `json:"phase,omitempty"`
	ExitCode       int    `json:"exit_code,omitempty"`
	StderrTail     string `json:"stderr_tail,omitempty"`
	Recoverability string `json:"recoverability,omitempty"`
}

type provisionMetrics struct {
	Task              string                  `json:"task"`
	Status            string                  `json:"status"`
	StartedAt         string                  `json:"started_at"`
	EndedAt           string                  `json:"ended_at"`
	DurationMS        int64                   `json:"duration_ms"`
	Phases            map[string]phaseMetric  `json:"phases"`
	RequestedCapacity map[string]any          `json:"requested_capacity"`
	ActualCapacity    json.RawMessage         `json:"actual_capacity,omitempty"`
	Network           map[string]any          `json:"network"`
	CostPlacement     map[string]any          `json:"cost_placement"`
	Idempotency       map[string]any          `json:"idempotency"`
	Failure           *provisionFailureMetric `json:"failure,omitempty"`
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.ProvisionNemoclawVm,
		clients:      conf.Clients(),
		workflowConf: conf,
	}
	t.validateOptions()
	return t, nil
}

// validateOptions reports missing provision inputs while allowing workspace-generated SSH keys.
func (t *Task) validateOptions() {
	if t.conf.Provider == "" {
		log.Suggestion("provider is required", &t.workflowConf, &t.workflowConf.Tasks.ProvisionNemoclawVm.Provider, "aws")
	}
	if t.conf.Name == "" {
		log.Suggestion("name is required", &t.workflowConf, &t.workflowConf.Tasks.ProvisionNemoclawVm.Name, "nemoclaw-vm")
	}
	if strings.TrimSpace(t.conf.PublicKey) == "" && strings.TrimSpace(t.workflowConf.Global.WorkspaceDir) == "" {
		log.Suggestion("public_key is required when global.workspace_dir is unavailable for generated SSH keys", &t.workflowConf, &t.workflowConf.Tasks.ProvisionNemoclawVm.PublicKey, "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB")
	}
	switch t.normalizedSSHConnectionMethod() {
	case sshMethodAuto, sshMethodDirect, sshMethodAWSSSM:
	default:
		log.Suggestion("ssh_connection_method must be auto, direct, or aws-ssm", &t.workflowConf, &t.workflowConf.Tasks.ProvisionNemoclawVm.SSHConnectionMethod, sshMethodAuto)
	}
}

// Run provisions the VM, discovers SSH ingress, verifies access, and records connection details.
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip) {
		log.Notice("OK: ProvisionVM skipped")
		return r, nil
	}
	metricsPath := t.metricsPath()
	metrics := newProvisionMetrics(t, metricsPath)
	metrics.Network["ssh_readiness_timeout_seconds"] = int(t.sshReadinessTimeout().Seconds())
	metrics.Network["ssh_connection_method_config"] = t.normalizedSSHConnectionMethod()
	metrics.Network["ssm_tunnel_timeout_seconds"] = int(t.ssmTunnelTimeout().Seconds())
	fail := func(phase string, err error) (tasks.WorkflowResults, error) {
		metrics.markFailure(phase, err)
		if writeErr := t.writeProvisionMetrics(metricsPath, metrics); writeErr != nil {
			log.Warn("Failed to write provision-nemoclaw-vm metrics", "path", metricsPath, "error", writeErr)
		}
		t.publishProvisionMetrics(metrics)
		return r, err
	}

	module, err := t.resolveModule()
	if err != nil {
		return fail("resolve_module", err)
	}
	metrics.Network["iac_module"] = module

	creds, err := loadCSPCredentials(t.workflowConf.Global.WorkspaceDir, t.conf.CSPCredentialsFile)
	if err != nil {
		return fail("load_credentials", err)
	}
	awsEnv := t.awsEnvironment(creds)
	publicKey, generatedPrivateKeyPath, err := t.resolveSSHKeyMaterial()
	if err != nil {
		return fail("resolve_ssh_key", err)
	}
	allowedCIDRs, err := t.resolveAllowedCIDRs()
	if err != nil {
		return fail("resolve_allowed_cidrs", err)
	}
	metrics.Network["allowed_cidrs"] = allowedCIDRs

	applyArgs := t.buildArgs(publicKey, allowedCIDRs)
	varFiles := t.resolveVarFiles()
	var info vmInfo
	var planOutput []byte
	err = withTemporaryEnv(awsEnv, func() error {
		tc, err := tofu.NewClient(t.tofuConfig())
		if err != nil {
			return fmt.Errorf("failed to init tofu client for provision-nemoclaw-vm: %w", err)
		}
		if err := metrics.measurePhase("tofu_init", func() error {
			return tc.Init(tofu.InitRequest{Module: module})
		}); err != nil {
			return fmt.Errorf("failed to init tofu module %q: %w", module, err)
		}
		if dante_exec.DefaultExecMode != "dry-run" {
			if err := metrics.measurePhase("plan", func() error {
				planOutput, err = tc.Plan(tofu.PlanRequest{
					Module:   module,
					Args:     applyArgs,
					VarFiles: varFiles,
				})
				return err
			}); err != nil {
				return fmt.Errorf("failed to plan tofu for provision-nemoclaw-vm: %w", err)
			}
		} else {
			metrics.Phases["plan"] = phaseMetric{Status: "skipped"}
		}
		if err := metrics.measurePhase("apply", func() error {
			return tc.Apply(tofu.ApplyRequest{
				Module:   module,
				Args:     applyArgs,
				VarFiles: varFiles,
			})
		}); err != nil {
			return fmt.Errorf("failed to apply tofu for provision-nemoclaw-vm: %w", err)
		}
		if err := metrics.measurePhase("output_parsing", func() error {
			info, err = t.loadVMInfo(tc, module)
			return err
		}); err != nil {
			return err
		}
		t.logProvisioningContext(info)
		return nil
	})
	if err != nil {
		return fail(metrics.failedPhase(), err)
	}
	sshMethod := t.selectedSSHConnectionMethod(info)
	sshHost := sshReadinessHost(info)
	sshPort := 22
	if sshMethod == sshMethodAWSSSM {
		if err := metrics.measurePhase("ssm_ssh_tunnel", func() error {
			sshHost, sshPort, err = t.startSSMSSHForward(info, awsEnv)
			return err
		}); err != nil {
			return fail("ssm_ssh_tunnel", err)
		}
		if err := metrics.measurePhase("ssh_readiness", func() error {
			return t.verifySSHAccess(module, sshEndpointString(sshHost, sshPort), generatedPrivateKeyPath)
		}); err != nil {
			return fail("ssh_readiness", err)
		}
	} else if sshHost == "" {
		// Private-only EC2 instances intentionally have no public SSH endpoint.
		// Provision should still succeed and publish SSM/private metadata unless
		// the operator explicitly selected the AWS SSM transport above.
		metrics.Phases["ssh_readiness"] = phaseMetric{Status: "skipped"}
		log.Notice("Skipping direct SSH readiness because the VM has no public SSH endpoint", "private_ip", info.PrivateIP, "ssm_target", info.SSMTarget)
	} else if err := metrics.measurePhase("ssh_readiness", func() error {
		return t.verifySSHAccess(module, sshHost, generatedPrivateKeyPath)
	}); err != nil {
		return fail("ssh_readiness", err)
	}
	sshEndpoint := sshEndpointString(sshHost, sshPort)
	metrics.ActualCapacity = t.collectActualCapacity(module, sshEndpoint, generatedPrivateKeyPath)
	metrics.populateSuccess(info, planOutput, sshMethod, sshHost, sshPort, sshEndpoint)

	name := strings.TrimSpace(info.Name)
	if name == "" {
		name = t.conf.Name
	}
	r.ProvisionNemoclawVm = &types.Result{
		Name:                     name,
		Provider:                 strings.ToLower(strings.TrimSpace(t.conf.Provider)),
		Region:                   t.clients.AWS.Region,
		PublicIP:                 info.PublicIP,
		PrivateIP:                info.PrivateIP,
		Hostname:                 firstNonEmpty(sshEndpoint, hostnameOrIP(info)),
		SSHConnectionMethod:      sshMethod,
		SSHHost:                  sshHost,
		SSHPort:                  sshPort,
		InstanceID:               info.InstanceID,
		SSMTarget:                info.SSMTarget,
		SSMEnabled:               info.SSMEnabled,
		AssociatePublicIPAddress: info.AssociatePublicIPAddress,
		IACModule:                module,
		StateFile:                t.effectiveStateFile(),
		TFVars:                   kvpsToMap(t.conf.TFVars),
		Metrics:                  metricsPath,
	}
	metrics.markSuccess()
	if writeErr := t.writeProvisionMetrics(metricsPath, metrics); writeErr != nil {
		log.Warn("Failed to write provision-nemoclaw-vm metrics", "path", metricsPath, "error", writeErr)
	}
	t.publishProvisionMetrics(metrics)
	if sshCommand := t.sshCommand(module, sshEndpoint, generatedPrivateKeyPath); sshCommand != "" {
		log.Notice("SSH into NemoClaw VM", "cmd", sshCommand)
	}
	if strings.TrimSpace(info.SSMTarget) != "" {
		log.Notice("NemoClaw VM SSM target", "target", info.SSMTarget)
	}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}

func newProvisionMetrics(t Task, metricsPath string) *provisionMetrics {
	startedAt := time.Now().UTC()
	tfvars := kvpsToMap(t.conf.TFVars)
	requested := map[string]any{
		"cloud":         strings.ToLower(strings.TrimSpace(t.conf.Provider)),
		"region":        t.clients.AWS.Region,
		"instance_type": t.conf.InstanceType,
		"disk_size":     firstNonEmpty(tfvars["disk_size"], tfvars["root_volume_size"], tfvars["volume_size"]),
		"gpu_type":      firstNonEmpty(tfvars["gpu_type"], tfvars["accelerator_type"]),
		"gpu_count":     firstNonEmpty(tfvars["gpu_count"], tfvars["accelerator_count"]),
		"vcpu":          firstNonEmpty(tfvars["vcpu"], tfvars["vcpus"]),
		"ram":           firstNonEmpty(tfvars["ram"], tfvars["memory"], tfvars["memory_gb"]),
		"tfvars":        tfvars,
	}
	return &provisionMetrics{
		Task:              TaskName,
		Status:            "running",
		StartedAt:         startedAt.Format(time.RFC3339Nano),
		Phases:            map[string]phaseMetric{},
		RequestedCapacity: requested,
		Network: map[string]any{
			"metrics_path": metricsPath,
		},
		CostPlacement: map[string]any{
			"region":                t.clients.AWS.Region,
			"instance_hourly_price": nil,
			"quota_failure_reason":  nil,
		},
		Idempotency: map[string]any{},
	}
}

func (m *provisionMetrics) measurePhase(name string, fn func() error) error {
	start := time.Now()
	err := fn()
	metric := phaseMetric{
		DurationMS: time.Since(start).Milliseconds(),
		Status:     "success",
	}
	if err != nil {
		metric.Status = "failed"
		metric.Error = err.Error()
	}
	m.Phases[name] = metric
	return err
}

func (m *provisionMetrics) failedPhase() string {
	for _, phase := range []string{"tofu_init", "plan", "apply", "output_parsing", "ssm_ssh_tunnel", "ssh_readiness"} {
		if m.Phases[phase].Status == "failed" {
			return phase
		}
	}
	return ""
}

func (m *provisionMetrics) markFailure(phase string, err error) {
	endedAt := time.Now().UTC()
	m.Status = "failed"
	m.EndedAt = endedAt.Format(time.RFC3339Nano)
	m.DurationMS = durationSinceRFC3339Nano(m.StartedAt, endedAt)
	m.Idempotency["result"] = "failed"
	m.Failure = &provisionFailureMetric{
		Phase:          phase,
		StderrTail:     err.Error(),
		Recoverability: "Inspect the failed phase and rerun; provisioning tasks are intended to converge through OpenTofu state.",
	}
}

func (m *provisionMetrics) populateSuccess(info vmInfo, planOutput []byte, sshMethod, sshHost string, sshPort int, sshEndpoint string) {
	m.Network["public_ip"] = info.PublicIP
	m.Network["private_ip"] = info.PrivateIP
	m.Network["public_dns"] = info.PublicDNS
	m.Network["hostname"] = hostnameOrIP(info)
	m.Network["ssh_connection_method"] = sshMethod
	m.Network["ssh_host"] = sshHost
	m.Network["ssh_port"] = sshPort
	m.Network["ssh_endpoint"] = sshEndpoint
	m.Network["instance_id"] = info.InstanceID
	m.Network["ssm_target"] = info.SSMTarget
	m.Network["ssm_enabled"] = info.SSMEnabled
	m.Network["associate_public_ip_address"] = info.AssociatePublicIPAddress
	if phase, ok := m.Phases["ssh_readiness"]; ok {
		m.Network["ssh_readiness_status"] = phase.Status
		m.Network["ssh_ready_time_ms"] = phase.DurationMS
	}
	m.CostPlacement["availability_zone"] = info.Zone
	m.CostPlacement["instance_id"] = info.InstanceID
	m.Idempotency["plan_summary"] = planSummary(string(planOutput))
	m.Idempotency["result"] = idempotencyResultFromPlan(string(planOutput))
}

func (m *provisionMetrics) markSuccess() {
	endedAt := time.Now().UTC()
	m.Status = "success"
	m.EndedAt = endedAt.Format(time.RFC3339Nano)
	m.DurationMS = durationSinceRFC3339Nano(m.StartedAt, endedAt)
}

func (t Task) writeProvisionMetrics(path string, metrics *provisionMetrics) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content, err := json.MarshalIndent(metrics, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(content, '\n'), 0o644)
}

func (t Task) publishProvisionMetrics(metrics *provisionMetrics) {
	content, err := json.Marshal(metrics)
	if err != nil {
		log.Warn("Failed to marshal provision-nemoclaw-vm metrics for stats.json", "error", err)
		return
	}
	log.DebugText("Local provision-nemoclaw-vm metrics JSON", string(content))
	if err := nemoclawmetrics.PublishJSON(TaskName, content); err != nil {
		log.Warn("Failed to publish provision-nemoclaw-vm metrics to stats.json", "error", err)
	}
}

func (t Task) metricsPath() string {
	workspaceDir := strings.TrimSpace(t.workflowConf.Global.WorkspaceDir)
	if workspaceDir == "" {
		workspaceDir = os.TempDir()
	}
	return filepath.Join(workspaceDir, ".dante", "nemoclaw", "provision", "metrics.json")
}

func (t Task) collectActualCapacity(module, host, generatedPrivateKeyPath string) json.RawMessage {
	if dante_exec.DefaultExecMode == "dry-run" || strings.TrimSpace(host) == "" {
		return nil
	}
	configs, err := t.sshConfigsForProvisionedVM(module, host, generatedPrivateKeyPath)
	if err != nil {
		return nil
	}
	for _, conf := range configs {
		client, err := dante_ssh.Connect(conf)
		if err != nil {
			continue
		}
		output, err := dante_ssh.CombinedOutput(client, actualCapacityScript())
		client.Close()
		if len(output) > 0 {
			log.Info("Remote provision-nemoclaw-vm actual capacity output captured", "bytes", len(output))
			log.DebugText("Remote provision-nemoclaw-vm actual capacity stdout/stderr", string(output))
		}
		if err != nil {
			continue
		}
		trimmed := strings.TrimSpace(string(output))
		if trimmed == "" || !json.Valid([]byte(trimmed)) {
			continue
		}
		return json.RawMessage(trimmed)
	}
	return nil
}

func (t Task) resolveModule() (string, error) {
	provider := strings.ToLower(strings.TrimSpace(t.conf.Provider))
	if provider != "aws" {
		return "", fmt.Errorf("provider %q is not implemented yet; only aws is currently supported", t.conf.Provider)
	}
	if strings.TrimSpace(t.conf.IACModule) != "" {
		return t.conf.IACModule, nil
	}
	return defaultAWSModule, nil
}

func (t Task) tofuConfig() tofu.Config {
	conf := t.clients.Tofu
	if strings.TrimSpace(t.conf.StateFile) != "" {
		conf.StateFile = t.conf.StateFile
	}
	return conf
}

func (t Task) effectiveStateFile() string {
	if strings.TrimSpace(t.conf.StateFile) != "" {
		return t.conf.StateFile
	}
	return t.clients.Tofu.StateFile
}

// buildArgs converts task config into tofu variables, including computed SSH ingress CIDRs.
func (t Task) buildArgs(publicKey string, allowedCIDRs []string) map[string]any {
	args := make(map[string]any)
	for key, value := range kvpsToMap(t.conf.TFVars) {
		args[key] = value
	}
	args["name"] = t.conf.Name
	args["public_key"] = publicKey
	args["allowed_cidrs"] = allowedCIDRs
	args["instance_type"] = t.conf.InstanceType
	args["tags"] = kvpsToMap(t.conf.Tags)
	if strings.TrimSpace(t.clients.AWS.Region) != "" {
		args["region"] = t.clients.AWS.Region
	}
	return args
}

// resolveAllowedCIDRs merges operator access CIDRs with the default module allowed CIDRs.
func (t Task) resolveAllowedCIDRs() ([]string, error) {
	// Explicit SSM transport does not require inbound network access. Pass an
	// empty list to Terraform instead of discovering and opening the operator IP.
	if t.normalizedSSHConnectionMethod() == sshMethodAWSSSM && len(t.conf.AllowedCIDRs) == 0 {
		return []string{}, nil
	}

	baseCIDRs, err := t.resolveClientAllowedCIDRs()
	if err != nil {
		return nil, err
	}

	module, err := t.resolveModule()
	if err != nil {
		return nil, err
	}
	if module != defaultAWSModule {
		return uniqueCIDRs(baseCIDRs), nil
	}

	defaultCIDRs, err := t.loadDefaultAllowedCIDRs()
	if err != nil {
		return nil, err
	}
	return uniqueCIDRs(append(defaultCIDRs, baseCIDRs...)), nil
}

// resolveClientAllowedCIDRs chooses the operator SSH ingress CIDR from config, env, or public IP discovery.
func (t Task) resolveClientAllowedCIDRs() ([]string, error) {
	if len(t.conf.AllowedCIDRs) > 0 {
		return append([]string(nil), t.conf.AllowedCIDRs...), nil
	}
	if cidr := strings.TrimSpace(os.Getenv("DANTE_SSH_ALLOWED_CIDR")); cidr != "" {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return nil, fmt.Errorf("DANTE_SSH_ALLOWED_CIDR %q is not a valid CIDR: %w", cidr, err)
		}
		log.Notice("Using SSH ingress CIDR from environment", "cidr", cidr)
		return []string{cidr}, nil
	}

	if ip := strings.TrimSpace(os.Getenv("DANTE_CLIENT_PUBLIC_IP")); ip != "" {
		cidr, err := cidrForIP(ip)
		if err != nil {
			return nil, fmt.Errorf("DANTE_CLIENT_PUBLIC_IP %q is not a valid IP address: %w", ip, err)
		}
		log.Notice("Using detected client SSH ingress CIDR from environment", "cidr", cidr)
		return []string{cidr}, nil
	}

	cidr, err := t.discoverClientCIDR()
	if err != nil {
		return nil, err
	}
	log.Notice("Detected client SSH ingress CIDR", "cidr", cidr)
	return []string{cidr}, nil
}

// loadDefaultAllowedCIDRs reads the bundled CIDR manifest used by the default AWS module.
func (t Task) loadDefaultAllowedCIDRs() ([]string, error) {
	iacDir := strings.TrimSpace(t.clients.Tofu.IACDirectory)
	if iacDir == "" {
		return nil, fmt.Errorf("tofu.iac_directory is required to load the default allowed CIDRs")
	}

	manifestPath := filepath.Join(iacDir, defaultAWSModule, "allowed_cidrs.json")
	content, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read default allowed CIDRs %q: %w", manifestPath, err)
	}

	cidrs := []string{}
	if err := json.Unmarshal(content, &cidrs); err != nil {
		return nil, fmt.Errorf("failed to parse default allowed CIDRs %q: %w", manifestPath, err)
	}

	return uniqueCIDRs(cidrs), nil
}

// discoverClientCIDR calls public IP lookup endpoints and converts the first valid response to a host CIDR.
func (t Task) discoverClientCIDR() (string, error) {
	urls := t.publicIPURLs
	if len(urls) == 0 {
		urls = []string{
			"https://checkip.amazonaws.com",
			"https://api.ipify.org",
			"https://ifconfig.me/ip",
		}
	}

	client := http.Client{Timeout: ipLookupTimeout}
	var lastErr error
	for _, endpoint := range urls {
		resp, err := client.Get(endpoint)
		if err != nil {
			lastErr = fmt.Errorf("request to %s failed: %w", endpoint, err)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 128))
		closeErr := resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("failed to read response from %s: %w", endpoint, readErr)
			continue
		}
		if closeErr != nil {
			lastErr = fmt.Errorf("failed to close response body from %s: %w", endpoint, closeErr)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			lastErr = fmt.Errorf("request to %s returned status %d", endpoint, resp.StatusCode)
			continue
		}
		cidr, err := cidrForIP(strings.TrimSpace(string(body)))
		if err != nil {
			lastErr = fmt.Errorf("response from %s did not contain a valid public IP: %w", endpoint, err)
			continue
		}
		return cidr, nil
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("no public IP discovery endpoints configured")
	}
	return "", fmt.Errorf("failed to determine client SSH ingress CIDR automatically; set tasks.provision-nemoclaw-vm.allowed_cidrs, DANTE_SSH_ALLOWED_CIDR, or DANTE_CLIENT_PUBLIC_IP: %w", lastErr)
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

// dryRunVMInfo returns deterministic, machine-independent VM metadata for dry-run
// snapshots. In dry-run mode `terraform apply` is mocked and never writes real
// state, so reading a state file would either fail (absent in CI) or leak
// machine-local fixture values into the snapshot. Synthesizing fixed values keeps
// the recorded dry-run actions identical across machines and CI.
func (t Task) dryRunVMInfo() vmInfo {
	zone := "us-west-2a"
	if region := strings.TrimSpace(t.clients.AWS.Region); region != "" {
		zone = region + "a"
	}
	return vmInfo{
		InstanceID: "i-dante-dry-run-nemoclaw",
		SSMTarget:  "i-dante-dry-run-nemoclaw",
		PrivateIP:  "10.0.0.10",
		Zone:       zone,
	}
}

func (t Task) loadVMInfo(tc tofu.Client, module string) (vmInfo, error) {
	if dante_exec.DefaultExecMode == "dry-run" {
		return t.dryRunVMInfo(), nil
	}
	out, err := tc.Output(tofu.OutputRequest{Module: module})
	if err != nil {
		return vmInfo{}, fmt.Errorf("failed to collect tofu outputs for provision-nemoclaw-vm: %w", err)
	}
	if len(out) > 0 {
		log.Info("Tofu provision-nemoclaw-vm output JSON captured", "bytes", len(out))
		log.DebugText("Tofu provision-nemoclaw-vm output JSON", string(out))
	}
	if len(strings.TrimSpace(string(out))) == 0 || strings.TrimSpace(string(out)) == "{}" {
		return t.loadVMInfoFromState()
	}
	outputs := map[string]outputEnvelope{}
	if err := json.Unmarshal(out, &outputs); err != nil {
		return vmInfo{}, fmt.Errorf("failed to parse tofu outputs for provision-nemoclaw-vm: %w", err)
	}

	info := vmInfo{
		Name:                     stringOutput(outputs, "name"),
		PublicIP:                 stringOutput(outputs, "ip"),
		PublicDNS:                stringOutput(outputs, "public_dns"),
		PrivateIP:                stringOutput(outputs, "private_ip"),
		Zone:                     stringOutput(outputs, "availability_zone"),
		InstanceID:               stringOutput(outputs, "instance_id"),
		SSMTarget:                stringOutput(outputs, "ssm_target"),
		SSMEnabled:               boolOutput(outputs, "ssm_enabled"),
		AssociatePublicIPAddress: boolOutput(outputs, "associate_public_ip_address"),
	}
	if info.InstanceID == "" {
		stateInfo, err := t.loadVMInfoFromState()
		if err != nil {
			return vmInfo{}, err
		}
		if info.PublicIP == "" {
			info.PublicIP = stateInfo.PublicIP
		}
		if info.PublicDNS == "" {
			info.PublicDNS = stateInfo.PublicDNS
		}
		if info.PrivateIP == "" {
			info.PrivateIP = stateInfo.PrivateIP
		}
		if info.Zone == "" {
			info.Zone = stateInfo.Zone
		}
		if info.InstanceID == "" {
			info.InstanceID = stateInfo.InstanceID
		}
	}
	if info.SSMTarget == "" {
		info.SSMTarget = info.InstanceID
	}
	return info, nil
}

func (t Task) verifySSHAccess(module, host, generatedPrivateKeyPath string) error {
	if dante_exec.DefaultExecMode == "dry-run" || strings.TrimSpace(host) == "" {
		return nil
	}

	configs, err := t.sshConfigsForProvisionedVM(module, host, generatedPrivateKeyPath)
	if err != nil {
		return err
	}

	timeout := t.sshReadinessTimeout()
	deadline := time.Now().Add(timeout)
	lastErr := error(nil)
	attempt := 1
	for {
		for _, conf := range configs {
			client, err := dante_ssh.Connect(conf)
			if err != nil {
				lastErr = fmt.Errorf("ssh connect failed for %s@%s: %w", conf.User, conf.IPAddress, err)
				continue
			}

			output, err := dante_ssh.CombinedOutput(client, "printf DANTE_SSH_OK")
			client.Close()
			if len(output) > 0 {
				log.DebugText("Remote provision-nemoclaw-vm ssh verification stdout/stderr", string(output))
			}
			if err != nil {
				lastErr = fmt.Errorf("ssh command failed for %s@%s: %w", conf.User, conf.IPAddress, err)
				continue
			}
			if strings.TrimSpace(string(output)) != "DANTE_SSH_OK" {
				lastErr = fmt.Errorf("unexpected ssh verification output for %s@%s: %q", conf.User, conf.IPAddress, strings.TrimSpace(string(output)))
				continue
			}

			log.Notice("Confirmed SSH access to provisioned VM", "host", conf.IPAddress, "user", conf.User)
			return nil
		}

		if time.Now().After(deadline) {
			break
		}

		log.Info("Waiting for SSH access to provisioned VM", "host", host, "attempt", attempt, "error", lastErr)
		time.Sleep(sshRetryInterval)
		attempt++
	}

	return fmt.Errorf("failed to confirm SSH access to provisioned VM %s within %s: %w", host, timeout, lastErr)
}

func (t Task) sshReadinessTimeout() time.Duration {
	if t.conf.SSHReadinessTimeoutSeconds <= 0 {
		return defaultSSHCheckTimeout
	}
	return time.Duration(t.conf.SSHReadinessTimeoutSeconds) * time.Second
}

func (t Task) ssmTunnelTimeout() time.Duration {
	if t.conf.SSMTunnelTimeoutSeconds <= 0 {
		return defaultSSMTunnelTimeout
	}
	return time.Duration(t.conf.SSMTunnelTimeoutSeconds) * time.Second
}

func (t Task) normalizedSSHConnectionMethod() string {
	method := strings.ToLower(strings.TrimSpace(t.conf.SSHConnectionMethod))
	if method == "" {
		return sshMethodAuto
	}
	return method
}

func (t Task) selectedSSHConnectionMethod(info vmInfo) string {
	method := t.normalizedSSHConnectionMethod()
	switch method {
	case sshMethodAWSSSM, sshMethodDirect:
		return method
	case sshMethodAuto:
		if (info.SSMEnabled || t.tfvarBool("enable_ssm")) && strings.TrimSpace(ssmTarget(info)) != "" {
			return sshMethodAWSSSM
		}
		return sshMethodDirect
	default:
		return sshMethodDirect
	}
}

func (t Task) startSSMSSHForward(info vmInfo, awsEnv map[string]string) (string, int, error) {
	target := ssmTarget(info)
	if strings.TrimSpace(target) == "" {
		return "", 0, fmt.Errorf("AWS SSM SSH transport requires an SSM target or EC2 instance ID")
	}
	localHost := strings.TrimSpace(t.conf.SSMLocalHost)
	if localHost == "" {
		localHost = "127.0.0.1"
	}
	remotePort := t.conf.SSMRemotePort
	if remotePort <= 0 {
		remotePort = 22
	}

	timeout := t.ssmTunnelTimeout()
	deadline := time.Now().Add(timeout)
	lastErr := error(nil)
	attempt := 1
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		forward, err := dante_ssh.StartSSMPortForward(context.Background(), dante_ssh.SSMPortForwardRequest{
			Target:         target,
			Region:         awsRegionForCLI(t.clients.AWS.Region, awsEnv),
			Profile:        awsProfileForCLI(t.clients.AWS.Profile, awsEnv),
			Env:            awsEnv,
			LocalHost:      localHost,
			LocalPort:      t.conf.SSMLocalPort,
			RemotePort:     remotePort,
			StartupTimeout: minDuration(15*time.Second, remaining),
		})
		if err == nil {
			return forward.LocalHost, forward.LocalPort, nil
		}
		lastErr = err
		log.Info("Waiting for AWS SSM SSH tunnel", "target", target, "attempt", attempt, "error", err)
		time.Sleep(minDuration(sshRetryInterval, time.Until(deadline)))
		attempt++
	}
	return "", 0, fmt.Errorf("failed to start AWS SSM SSH tunnel to %s within %s: %w", target, timeout, lastErr)
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func (t Task) tfvarBool(key string) bool {
	for _, kvp := range t.conf.TFVars {
		if strings.EqualFold(strings.TrimSpace(kvp.Key), key) {
			switch strings.ToLower(strings.TrimSpace(kvp.Value)) {
			case "1", "true", "yes", "y", "on":
				return true
			}
		}
	}
	return false
}

func (t Task) sshConfigsForProvisionedVM(module, host, generatedPrivateKeyPath string) ([]ssh_types.Config, error) {
	base := t.workflowConf.SSH
	base.IPAddress = host
	if strings.TrimSpace(generatedPrivateKeyPath) != "" {
		base.SSHKeyPath = generatedPrivateKeyPath
		base.Password = ""
	}
	if strings.TrimSpace(base.SSHKeyPath) == "" && strings.TrimSpace(base.Password) == "" {
		keyPath, err := t.inferPrivateKeyPath()
		if err != nil {
			return nil, err
		}
		base.SSHKeyPath = keyPath
	}
	if strings.TrimSpace(base.SSHKeyPath) == "" && strings.TrimSpace(base.Password) == "" {
		return nil, fmt.Errorf("ssh verification requires either ssh.ssh_key_path, ssh.password, or a local private key matching public_key")
	}

	users := t.sshUsers(module)
	configs := make([]ssh_types.Config, 0, len(users))
	for _, user := range users {
		conf := base
		conf.User = user
		configs = append(configs, conf)
	}
	return configs, nil
}

func (t Task) resolveSSHKeyMaterial() (string, string, error) {
	if strings.TrimSpace(t.conf.PublicKey) != "" {
		return strings.TrimSpace(t.conf.PublicKey), "", nil
	}
	return t.ensureGeneratedSSHKeyPair()
}

func (t Task) ensureGeneratedSSHKeyPair() (string, string, error) {
	workspaceDir := strings.TrimSpace(t.workflowConf.Global.WorkspaceDir)
	if workspaceDir == "" {
		return "", "", fmt.Errorf("global.workspace_dir is required to generate a workspace-local SSH keypair")
	}

	privateKeyPath := filepath.Join(workspaceDir, ".dante", "ssh", sanitizeFileComponent(t.conf.Name)+"_id_ed25519")
	publicKeyPath := privateKeyPath + ".pub"
	if content, err := os.ReadFile(publicKeyPath); err == nil {
		if privateKey, err := os.ReadFile(privateKeyPath); err == nil {
			if strings.Contains(string(privateKey), "OPENSSH PRIVATE KEY") {
				if _, err := xssh.ParsePrivateKey(privateKey); err == nil {
					return strings.TrimSpace(string(content)), privateKeyPath, nil
				}
				log.Debug("Regenerating workspace SSH keypair because the existing OpenSSH private key could not be parsed", "private_key", privateKeyPath, "error", err)
			} else {
				log.Debug("Regenerating workspace SSH keypair because the existing private key is not OpenSSH format", "private_key", privateKeyPath)
			}
		} else if !os.IsNotExist(err) {
			log.Debug("Regenerating workspace SSH keypair because the existing private key could not be read", "private_key", privateKeyPath, "error", err)
		}
	}

	if err := os.MkdirAll(filepath.Dir(privateKeyPath), 0o755); err != nil {
		return "", "", fmt.Errorf("failed to create workspace SSH key directory: %w", err)
	}

	publicKey, privateKeyPEM, err := generateSSHKeyPair()
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(privateKeyPath, privateKeyPEM, 0o600); err != nil {
		return "", "", fmt.Errorf("failed to write generated private key %q: %w", privateKeyPath, err)
	}
	if err := os.WriteFile(publicKeyPath, []byte(publicKey+"\n"), 0o644); err != nil {
		return "", "", fmt.Errorf("failed to write generated public key %q: %w", publicKeyPath, err)
	}

	log.Notice("Generated workspace SSH keypair for provisioned VM", "private_key", privateKeyPath, "public_key", publicKeyPath)
	return publicKey, privateKeyPath, nil
}

func (t Task) sshUsers(module string) []string {
	seen := map[string]bool{}
	users := make([]string, 0, 2)
	add := func(user string) {
		user = strings.TrimSpace(user)
		if user == "" || seen[user] {
			return
		}
		seen[user] = true
		users = append(users, user)
	}

	if module == defaultAWSModule {
		add(defaultAWSUser)
		add(t.workflowConf.SSH.User)
	} else {
		add(t.workflowConf.SSH.User)
		add(defaultAWSUser)
	}
	return users
}

func (t Task) inferPrivateKeyPath() (string, error) {
	publicKey := strings.TrimSpace(t.conf.PublicKey)
	if publicKey == "" {
		return "", nil
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve home directory for ssh key inference: %w", err)
	}

	pubFiles, err := filepath.Glob(filepath.Join(homeDir, ".ssh", "*.pub"))
	if err != nil {
		return "", fmt.Errorf("failed to inspect ~/.ssh for matching public keys: %w", err)
	}
	for _, pubFile := range pubFiles {
		content, err := os.ReadFile(pubFile)
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(content)) != publicKey {
			continue
		}
		privateKeyPath := strings.TrimSuffix(pubFile, ".pub")
		if _, err := os.Stat(privateKeyPath); err == nil {
			return privateKeyPath, nil
		}
	}

	return "", nil
}

func (t Task) sshCommand(module, host, generatedPrivateKeyPath string) string {
	if strings.TrimSpace(host) == "" {
		return ""
	}
	configs, err := t.sshConfigsForProvisionedVM(module, host, generatedPrivateKeyPath)
	if err != nil || len(configs) == 0 {
		return ""
	}

	conf := configs[0]
	host, port := sshCommandHostPort(conf.IPAddress, conf.Port)
	portArg := ""
	if port > 0 && port != 22 {
		portArg = fmt.Sprintf(" -p %d", port)
	}
	if strings.TrimSpace(conf.SSHKeyPath) != "" {
		return fmt.Sprintf("ssh -i %s%s %s@%s", shellQuoteForCommand(conf.SSHKeyPath), portArg, conf.User, host)
	}
	return fmt.Sprintf("ssh%s %s@%s", portArg, conf.User, host)
}

func sshCommandHostPort(endpoint string, configuredPort int) (string, int) {
	host := strings.TrimSpace(endpoint)
	port := configuredPort
	if port <= 0 {
		port = 22
	}
	if parsedHost, parsedPort, err := net.SplitHostPort(host); err == nil {
		if parsedPortValue, convErr := strconv.Atoi(parsedPort); convErr == nil {
			host = parsedHost
			port = parsedPortValue
		}
	}
	return host, port
}

func (t Task) consoleURL(info vmInfo) string {
	region := strings.TrimSpace(t.clients.AWS.Region)
	if region == "" {
		return ""
	}

	if strings.TrimSpace(info.InstanceID) == "" {
		return ""
	}

	return fmt.Sprintf("https://%s.console.aws.amazon.com/ec2/home?region=%s#InstanceDetails:instanceId=%s", region, region, info.InstanceID)
}

// logProvisioningContext prints operator-facing AWS context after a successful provision.
func (t Task) logProvisioningContext(info vmInfo) {
	if consoleURL := t.consoleURL(info); consoleURL != "" {
		log.Notice("NemoClaw VM console", "url", consoleURL)
	}
	t.logTaggedRunningVMs()
}

// logTaggedRunningVMs lists currently running DANTE-tagged VMs to make duplicate deployments visible.
func (t Task) logTaggedRunningVMs() {
	client := dante_aws.NewClient(t.clients.AWS)
	resp, err := client.ListInstancesByTags(context.Background(), dante_aws.ListInstancesByTagsRequest{
		Tags:   t.inventoryTags(),
		States: []string{"running"},
	})
	if err != nil {
		log.Info("Failed to list running DANTE-tagged VMs", "error", err)
		return
	}
	if len(resp.Instances) == 0 {
		log.Notice("No running DANTE-tagged VMs found")
		return
	}

	log.Notice("Running DANTE-tagged VMs", "count", len(resp.Instances))
	for _, instance := range resp.Instances {
		fields := []any{
			"instance_id", instance.InstanceID,
			"state", instance.State,
		}
		if strings.TrimSpace(instance.Name) != "" {
			fields = append(fields, "name", instance.Name)
		}
		if strings.TrimSpace(instance.InstanceType) != "" {
			fields = append(fields, "instance_type", instance.InstanceType)
		}
		if strings.TrimSpace(instance.PublicIP) != "" {
			fields = append(fields, "public_ip", instance.PublicIP)
		}
		if strings.TrimSpace(instance.PublicDNSName) != "" {
			fields = append(fields, "public_dns", instance.PublicDNSName)
		}
		log.Notice("DANTE VM", fields...)
	}
}

// inventoryTags returns the tag set used when searching for related DANTE-managed VMs.
func (t Task) inventoryTags() map[string]string {
	tags := map[string]string{
		"ManagedBy": "dante",
	}
	for key, value := range kvpsToMap(t.conf.Tags) {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" || key == "Name" {
			continue
		}
		tags[key] = value
	}
	return tags
}

func (t Task) loadVMInfoFromState() (vmInfo, error) {
	stateFile := strings.TrimSpace(t.effectiveStateFile())
	if stateFile == "" {
		return vmInfo{}, nil
	}

	content, err := os.ReadFile(stateFile)
	if err != nil {
		return vmInfo{}, fmt.Errorf("failed to read state file %q: %w", stateFile, err)
	}

	var state terraformState
	if err := json.Unmarshal(content, &state); err != nil {
		return vmInfo{}, fmt.Errorf("failed to parse state file %q: %w", stateFile, err)
	}

	var info vmInfo
	for _, resource := range state.Resources {
		if resource.Type == "aws_instance" {
			if len(resource.Instances) == 0 {
				continue
			}
			instance := resource.Instances[0]
			if strings.TrimSpace(instance.Attributes.ID) != "" {
				info.InstanceID = strings.TrimSpace(instance.Attributes.ID)
			}
			if strings.TrimSpace(instance.Attributes.PublicIP) != "" {
				info.PublicIP = strings.TrimSpace(instance.Attributes.PublicIP)
			}
			if strings.TrimSpace(instance.Attributes.PublicDNS) != "" {
				info.PublicDNS = strings.TrimSpace(instance.Attributes.PublicDNS)
			}
			if strings.TrimSpace(instance.Attributes.PrivateIP) != "" {
				info.PrivateIP = strings.TrimSpace(instance.Attributes.PrivateIP)
			}
			if strings.TrimSpace(instance.Attributes.AvailabilityZone) != "" {
				info.Zone = strings.TrimSpace(instance.Attributes.AvailabilityZone)
			}
		}
	}

	if info.SSMTarget == "" {
		info.SSMTarget = info.InstanceID
	}
	return info, nil
}

func stringOutput(outputs map[string]outputEnvelope, key string) string {
	output, ok := outputs[key]
	if !ok {
		return ""
	}
	value, ok := output.Value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

func boolOutput(outputs map[string]outputEnvelope, key string) bool {
	output, ok := outputs[key]
	if !ok {
		return false
	}
	value, ok := output.Value.(bool)
	if !ok {
		return false
	}
	return value
}

func hostnameOrIP(info vmInfo) string {
	if strings.TrimSpace(info.PublicDNS) != "" {
		return info.PublicDNS
	}
	if strings.TrimSpace(info.PublicIP) != "" {
		return info.PublicIP
	}
	return info.PrivateIP
}

func ssmTarget(info vmInfo) string {
	if strings.TrimSpace(info.SSMTarget) != "" {
		return strings.TrimSpace(info.SSMTarget)
	}
	return strings.TrimSpace(info.InstanceID)
}

func sshEndpointString(host string, port int) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if port <= 0 || port == 22 {
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func sshReadinessHost(info vmInfo) string {
	if strings.TrimSpace(info.PublicDNS) != "" {
		return info.PublicDNS
	}
	return strings.TrimSpace(info.PublicIP)
}

func actualCapacityScript() string {
	return `python3 - <<'PY'
import json
import os
import platform
import shutil
import subprocess

def run(args):
    try:
        return subprocess.check_output(args, text=True, stderr=subprocess.DEVNULL).strip()
    except Exception:
        return ""

gpus = []
gpu_csv = run(["nvidia-smi", "--query-gpu=name,memory.total,memory.used,memory.free,driver_version", "--format=csv,noheader,nounits"])
for line in gpu_csv.splitlines():
    parts = [part.strip() for part in line.split(",")]
    if len(parts) >= 5:
        gpus.append({
            "name": parts[0],
            "vram_total_mib": int(parts[1]) if parts[1].isdigit() else None,
            "vram_used_mib": int(parts[2]) if parts[2].isdigit() else None,
            "vram_free_mib": int(parts[3]) if parts[3].isdigit() else None,
            "driver_version": parts[4],
        })

cuda_version = ""
smi = run(["nvidia-smi"])
marker = "CUDA Version:"
if marker in smi:
    cuda_version = smi.split(marker, 1)[1].split("|", 1)[0].strip()

meminfo = {}
try:
    with open("/proc/meminfo", "r", encoding="utf-8") as fh:
        for line in fh:
            key, value = line.split(":", 1)
            meminfo[key] = int(value.strip().split()[0]) * 1024
except Exception:
    pass

disk = shutil.disk_usage("/")
print(json.dumps({
    "hostname": platform.node(),
    "cpu_count": os.cpu_count(),
    "memory_total_bytes": meminfo.get("MemTotal"),
    "memory_available_bytes": meminfo.get("MemAvailable"),
    "disk_root_total_bytes": disk.total,
    "disk_root_used_bytes": disk.used,
    "disk_root_free_bytes": disk.free,
    "gpu_count": len(gpus),
    "gpus": gpus,
    "cuda_version": cuda_version,
}, sort_keys=True))
PY`
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func durationSinceRFC3339Nano(startedAt string, endedAt time.Time) int64 {
	start, err := time.Parse(time.RFC3339Nano, startedAt)
	if err != nil {
		return 0
	}
	return endedAt.Sub(start).Milliseconds()
}

func planSummary(output string) string {
	output = strings.TrimSpace(output)
	if output == "" {
		return ""
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Plan:") || strings.Contains(line, "No changes.") {
			return line
		}
	}
	return ""
}

func idempotencyResultFromPlan(output string) string {
	summary := planSummary(output)
	switch {
	case summary == "":
		return "unknown"
	case strings.Contains(summary, "No changes."):
		return "no-op"
	case strings.Contains(summary, " to add") || strings.Contains(summary, " to change") || strings.Contains(summary, " to destroy"):
		return "changed"
	default:
		return "unknown"
	}
}

// cidrForIP converts a single IPv4 or IPv6 address into the narrowest host CIDR.
func cidrForIP(raw string) (string, error) {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return "", fmt.Errorf("invalid IP address %q", raw)
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String() + "/32", nil
	}
	return ip.String() + "/128", nil
}

// uniqueCIDRs trims, de-duplicates, and preserves the first occurrence of each CIDR.
func uniqueCIDRs(cidrs []string) []string {
	seen := make(map[string]bool, len(cidrs))
	result := make([]string, 0, len(cidrs))
	for _, cidr := range cidrs {
		cidr = strings.TrimSpace(cidr)
		if cidr == "" || seen[cidr] {
			continue
		}
		seen[cidr] = true
		result = append(result, cidr)
	}
	return result
}

func generateSSHKeyPair() (string, []byte, error) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", nil, fmt.Errorf("failed to generate ed25519 SSH keypair: %w", err)
	}

	sshPublicKey, err := xssh.NewPublicKey(publicKey)
	if err != nil {
		return "", nil, fmt.Errorf("failed to encode generated SSH public key: %w", err)
	}
	privateKeyPEMBlock, err := xssh.MarshalPrivateKey(privateKey, "")
	if err != nil {
		return "", nil, fmt.Errorf("failed to marshal generated SSH private key: %w", err)
	}
	privateKeyPEM := pem.EncodeToMemory(privateKeyPEMBlock)

	return strings.TrimSpace(string(xssh.MarshalAuthorizedKey(sshPublicKey))), privateKeyPEM, nil
}

func sanitizeFileComponent(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "nemoclaw_vm"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", " ", "_", "\t", "_")
	return replacer.Replace(value)
}

func shellQuoteForCommand(value string) string {
	if value == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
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

func awsRegionForCLI(region string, env map[string]string) string {
	if strings.TrimSpace(region) != "" {
		return strings.TrimSpace(region)
	}
	if value := strings.TrimSpace(env["AWS_REGION"]); value != "" {
		return value
	}
	return strings.TrimSpace(env["AWS_DEFAULT_REGION"])
}

func awsProfileForCLI(profile string, env map[string]string) string {
	if strings.TrimSpace(profile) != "" {
		return strings.TrimSpace(profile)
	}
	return strings.TrimSpace(env["AWS_PROFILE"])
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
