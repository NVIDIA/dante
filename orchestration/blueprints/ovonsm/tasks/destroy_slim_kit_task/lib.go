// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_slim_kit_task

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_slim_kit_task/types"
)

const (
	TaskName           = "destroy-slim-kit-task"
	Description        = "Uninstalls the slim Kit Helm release"
	valuesFileName     = "values.yaml"
	helmRenderFileName = "helm-rendered.yaml"
	renderPlaceholder  = "placeholder"
)

//go:embed all:chart
var embeddedChart embed.FS

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing destroy-slim-kit-task")

	// Copy the task-specific workflow config once during initialization.
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DestroySlimKitTask,
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Skip {
		log.Notice("skipping destroy-slim-kit-task")
		return r, nil
	}

	ctx := stats.StartTrace("destroy_slim_kit_task_execution",
		stats.WithDescription("Duration of destroy-slim-kit-task execution"),
		stats.WithTraceUnit("s"))
	success := false
	defer func() {
		stats.StopTrace(ctx,
			stats.Attribute{Key: "task", Value: TaskName},
			stats.Attribute{Key: "namespace", Value: cfg.Namespace},
			stats.Attribute{Key: "success", Value: success})
	}()

	runCounter := stats.NewCounter("destroy_slim_kit_task_runs",
		stats.WithDescription("Number of destroy-slim-kit-task executions"))
	runCounter.Record(ctx, 1,
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: cfg.Namespace})

	replicasGauge := stats.NewGauge("destroy_slim_kit_task_render_replicas",
		stats.WithDescription("Replica count used to stage destroy-slim-kit-task Helm artifacts"),
		stats.WithUnits("pods"))
	replicasGauge.Record(ctx, float64(cfg.Replicas),
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: cfg.Namespace})

	startIndexGauge := stats.NewGauge("destroy_slim_kit_task_start_index",
		stats.WithDescription("Configured start index for destroy-slim-kit-task staging"))
	startIndexGauge.Record(ctx, float64(cfg.StartIndex),
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: cfg.Namespace})

	// Validate inputs before any filesystem or cluster work starts.
	if err := cfg.Validate(); err != nil {
		log.Error("destroy-slim-kit-task validation failed", "error", err)
		recordDestroySlimKitFailure(ctx, cfg.Namespace, "validation")
		return r, err
	}
	logRunCommands(t.workflowConf, TaskName)
	if cfg.HelmReleaseName == "" {
		cfg.HelmReleaseName = "slim-kit"
	}

	if err := os.MkdirAll(cfg.WorkDir, 0o755); err != nil {
		recordDestroySlimKitFailure(ctx, cfg.Namespace, "create_workdir")
		return r, wrapError("failed to create work dir "+cfg.WorkDir, err)
	}

	// Stage the chart and rendered manifest in the workspace before uninstall so the run always leaves behind inspectable artifacts.
	manifestPath, err := stageHelmArtifacts(cfg)
	if err != nil {
		recordDestroySlimKitFailure(ctx, cfg.Namespace, "stage_helm_artifacts")
		return r, err
	}

	// Use the shared kubeconfig resolution path so destroy behaves like the other Helm and kubectl-based tasks.
	// Use the workflow-resolved kubeconfig so destroy behaves like the rest of Dante tasks.
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		recordDestroySlimKitFailure(ctx, cfg.Namespace, "create_kubectl_client")
		return r, wrapError("failed to create kubectl client", err)
	}
	// Capture the current cluster view before delete so log.json shows what was about to be removed.
	if err := printKubectlGetOutputs(k, cfg.Namespace, "before delete"); err != nil {
		log.Warn("Failed to query slim kit runtime info before delete", "error", err)
	}

	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	log.Notice("Uninstalling slim kit Helm release", "release", cfg.HelmReleaseName, "namespace", cfg.Namespace)
	// Uninstall only the release-managed resources; the namespace and unrelated objects are intentionally left alone.
	if err := h.Uninstall(helm.UninstallRequest{
		Name:      cfg.HelmReleaseName,
		Namespace: cfg.Namespace,
	}); err != nil {
		recordDestroySlimKitFailure(ctx, cfg.Namespace, "uninstall_helm_release")
		return r, wrapError("helm uninstall failed", err)
	}
	// Capture the post-delete view so the report shows the resulting state as well.
	if err := printKubectlGetOutputs(k, cfg.Namespace, "after delete"); err != nil {
		log.Warn("Failed to query slim kit runtime info after delete", "error", err)
	}
	log.Notice("Deleted slim kit manifest resources", "path", manifestPath, "namespace", cfg.Namespace)

	r.DestroySlimKitTask = &types.Result{
		Namespace:    cfg.Namespace,
		ManifestPath: manifestPath,
	}
	successCounter := stats.NewCounter("destroy_slim_kit_task_successes",
		stats.WithDescription("Number of successful destroy-slim-kit-task executions"))
	successCounter.Record(ctx, 1,
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: cfg.Namespace})
	success = true
	return r, nil
}

func recordDestroySlimKitFailure(ctx context.Context, namespace, phase string) {
	failureCounter := stats.NewCounter("destroy_slim_kit_task_failures",
		stats.WithDescription("Number of failed destroy-slim-kit-task executions"))
	failureCounter.Record(ctx, 1,
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: namespace},
		stats.Attribute{Key: "phase", Value: phase})
}

func stageHelmArtifacts(cfg types.Config) (string, error) {
	// Stage the same chart structure used by deploy so operators can compare rendered output against what was originally installed.
	workspaceChartPath := filepath.Join(cfg.WorkDir, "chart")
	if err := extractEmbeddedChart(embeddedChart, "chart", workspaceChartPath); err != nil {
		return "", wrapError("failed to copy slim kit helm chart into workspace", err)
	}
	log.Notice("Copied slim kit Helm chart into workspace", "path", workspaceChartPath)

	values := buildHelmValues(cfg)
	valuesPath := filepath.Join(cfg.WorkDir, valuesFileName)
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return "", wrapError("failed to write slim kit helm values "+valuesPath, err)
	}
	chartValuesPath := filepath.Join(workspaceChartPath, valuesFileName)
	if err := dante_yaml.WriteYAMLFile(chartValuesPath, values); err != nil {
		return "", wrapError("failed to write slim kit workspace chart values "+chartValuesPath, err)
	}
	log.Notice("Wrote slim kit helm values", "path", valuesPath)
	log.Notice("Wrote slim kit workspace chart values", "path", chartValuesPath)

	renderedPath := filepath.Join(cfg.WorkDir, helmRenderFileName)
	if err := renderHelmChart(cfg.HelmReleaseName, workspaceChartPath, cfg.Namespace, chartValuesPath, renderedPath); err != nil {
		return "", err
	}
	log.Notice("Rendered slim kit Helm chart", "path", renderedPath)
	return renderedPath, nil
}

func buildHelmValues(cfg types.Config) map[string]any {
	// Destroy only needs enough values to render the bundled chart for inspection
	// before uninstall. The release removal itself depends only on namespace and
	// Helm release name.
	return map[string]any{
		"namespace":              cfg.Namespace,
		"image":                  renderPlaceholder,
		"replicas":               cfg.Replicas,
		"startIndex":             cfg.StartIndex,
		"enableClusterIPService": true,
		"enableNodePortService":  true,
	}
}

func renderHelmChart(releaseName, chartPath, namespace, valuesPath, outputPath string) error {
	// Render before uninstall so the workspace contains the exact chart output that corresponds to the values used for staging.
	args := []string{"template", releaseName, chartPath}
	if namespace != "" {
		args = append(args, "--namespace", namespace)
	}
	if valuesPath != "" {
		args = append(args, "-f", valuesPath)
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		_ = dante_exec.RecordActionEvent("helm Template", map[string]any{
			"release_name": releaseName,
			"chart_path":   chartPath,
			"namespace":    namespace,
			"values_path":  valuesPath,
			"output_path":  outputPath,
		})
	}
	cmd := dante_exec.Command("helm", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if stderrText := strings.TrimSpace(stderr.String()); stderrText != "" {
			return wrapError("failed to render slim kit helm chart (stderr: "+stderrText+")", err)
		}
		return wrapError("failed to render slim kit helm chart", err)
	}
	if err := os.WriteFile(outputPath, out, 0o644); err != nil {
		return wrapError("failed to write rendered helm chart "+outputPath, err)
	}
	return nil
}

func extractEmbeddedChart(embedFS embed.FS, srcDir, dstDir string) error {
	// Rebuild the workspace chart directory on each run to avoid stale templates from previous executions.
	if err := os.RemoveAll(dstDir); err != nil {
		return err
	}
	return fs.WalkDir(embedFS, srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relPath, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}
		targetPath := filepath.Join(dstDir, relPath)
		if d.IsDir() {
			return os.MkdirAll(targetPath, 0o755)
		}
		data, err := embedFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}
		return os.WriteFile(targetPath, data, 0o644)
	})
}

func printKubectlGetOutputs(k kubectl.Client, namespace, phase string) error {
	// Record the raw pod listing exactly as kubectl returns it for log.json and stdout.
	podStdout, podStderr, err := k.Exec("get", "pods", "-n", namespace, "-l", "app.kubernetes.io/name=kit-app", "-o", "wide")
	if err != nil {
		return wrapError("failed to get pods output; stderr: "+string(podStderr), err)
	}
	podsOutput := strings.TrimSpace(string(podStdout))
	log.Info("kubectl get pods output", "namespace", namespace, "phase", phase, "selector", "app.kubernetes.io/name=kit-app", "format", "wide", "output", podsOutput)

	// Record the raw service listing so the delete report shows the service state transition too.
	serviceStdout, serviceStderr, err := k.Exec("get", "services", "-n", namespace, "-l", "app.kubernetes.io/name=kit-app", "-o", "wide")
	if err != nil {
		return wrapError("failed to get services output; stderr: "+string(serviceStderr), err)
	}
	servicesOutput := strings.TrimSpace(string(serviceStdout))
	log.Info("kubectl get services output", "namespace", namespace, "phase", phase, "selector", "app.kubernetes.io/name=kit-app", "format", "wide", "output", servicesOutput)
	return nil
}

func wrapError(message string, err error) error {
	if err == nil {
		return nil
	}
	return errors.New(message + ": " + err.Error())
}

func logRunCommands(workflowConf tasks.WorkflowConfig, taskName string) {
	workspaceDir := strings.TrimSpace(workflowConf.Global.WorkspaceDir)
	if workspaceDir == "" {
		workspaceDir = "/tmp/slim_kit_workspace"
	}
	hostKubeconfig := os.Getenv("KUBECONFIG")
	if strings.TrimSpace(hostKubeconfig) == "" {
		homeDir, err := os.UserHomeDir()
		if err == nil {
			hostKubeconfig = filepath.Join(homeDir, ".kube", "config")
		} else {
			hostKubeconfig = "$HOME/.kube/config"
		}
	}

	goRunCmd := "export DANTE_GLOBAL_BLOCKONEXIT=never\n" +
		"cd src/dante\n" +
		"go run . execute --workspace " + shellQuote(workspaceDir) + " --task " + taskName
	dockerRunCmd := "docker run -d --rm \\\n" +
		"  --name dante-local-run \\\n" +
		"  --network=host \\\n" +
		"  -v " + shellQuote(workspaceDir) + ":" + shellQuote(workspaceDir) + " \\\n" +
		"  -v " + shellQuote(hostKubeconfig) + ":/root/.kube/config:ro \\\n" +
		"  dante-local-run \\\n" +
		"  execute --workspace " + shellQuote(workspaceDir) + " --task " + taskName

	log.Notice("Run this slim kit task locally", "command", goRunCmd)
	log.Notice("Run this slim kit task in Docker", "command", dockerRunCmd)
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}
