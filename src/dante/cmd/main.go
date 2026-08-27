// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package cmd implements the command-line interface for Dante.
// It provides commands for executing, deploying, and destroying workflows,
// as well as visualizing reports and streaming content.
package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/nvidia/dante/src/dante/core"
	"github.com/nvidia/dante/src/dante/pkg/config"
	mergecfg "github.com/nvidia/dante/src/dante/pkg/config/merge"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/pkg/skills"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/tasks"
)

func Main() {
	var workspacePath string
	var configFileName string
	rootCmd := &cobra.Command{
		Use:     "dante",
		Version: "PRERELEASE",
		Short:   "Dante is a tool for managing & executing workflows via simple state machine.",
	}

	rootCmd.PersistentFlags().StringVar(&workspacePath, "workspace", "/etc/dante", "Path to the workspace")
	rootCmd.PersistentFlags().StringVar(&configFileName, "config", "dante.yaml", "Workflow config file name inside the workspace")
	rootCmd.AddCommand(runDeployWorkflow(&workspacePath, &configFileName))
	rootCmd.AddCommand(runDestroyWorkflow(&workspacePath, &configFileName))
	rootCmd.AddCommand(runCustomWorkflow(&workspacePath, &configFileName))
	rootCmd.AddCommand(renderWorkflow(&workspacePath, &configFileName))

	rootCmd.AddCommand(runReportVisualizer(&workspacePath))
	rootCmd.AddCommand(runStreamer())
	rootCmd.AddCommand(runMCPServer(&workspacePath, &configFileName))
	rootCmd.AddCommand(runMergeCommand(&workspacePath, &configFileName))
	rootCmd.AddCommand(runSkillsCommand(&workspacePath))
	// add more commands here

	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func runSkillsCommand(workspacePath *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skills",
		Short: "Discover and export bundled Dante skills",
		Long:  "Discover and export bundled Dante skills from the canonical src/skills tree and named task-local skill collections.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(runSkillsListCommand())
	cmd.AddCommand(runSkillsPathCommand())
	cmd.AddCommand(runSkillsExportCommand(workspacePath))
	return cmd
}

func runSkillsListCommand() *cobra.Command {
	return &cobra.Command{
		Use:          "list",
		Short:        "List bundled Dante skills",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("unexpected arguments for skills list: %v", args)
			}
			root, err := skills.ResolveRoot()
			if err != nil {
				return err
			}
			items, err := skills.List(root)
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "PROVIDER\tNAME\tDESCRIPTION")
			for _, item := range items {
				fmt.Fprintf(w, "%s\t%s\t%s\n", item.Provider, item.Name, item.Description)
			}
			return w.Flush()
		},
	}
}

func runSkillsPathCommand() *cobra.Command {
	return &cobra.Command{
		Use:          "path",
		Short:        "Print the bundled Dante skills path",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("unexpected arguments for skills path: %v", args)
			}
			root, err := skills.ResolveRoot()
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), root)
			return nil
		},
	}
}

func runSkillsExportCommand(workspacePath *string) *cobra.Command {
	var dest string
	cmd := &cobra.Command{
		Use:          "export [collection]",
		Short:        "Export bundled Dante skills to a directory",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return fmt.Errorf("unexpected arguments for skills export: %v", args)
			}

			exportDest, err := skillsExportDestination(cmd, workspacePath, dest)
			if err != nil {
				return err
			}

			if len(args) == 0 {
				root, err := skills.ResolveRoot()
				if err != nil {
					return err
				}
				if err := skills.Export(root, exportDest); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Exported Dante skills from %s to %s\n", root, exportDest)
				return nil
			}

			collection := args[0]
			root, err := skills.ResolveCollectionRoot(collection)
			if err != nil {
				return err
			}
			if err := skills.ExportCollection(root, collection, exportDest); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Exported Dante skills collection %s from %s to %s\n", collection, root, filepath.Join(exportDest, collection))
			return nil
		},
	}
	cmd.Flags().StringVar(&dest, "dest", "", "Destination directory for exported skills")
	return cmd
}

func skillsExportDestination(cmd *cobra.Command, workspacePath *string, dest string) (string, error) {
	dest = strings.TrimSpace(dest)
	workspaceSet := cmd.Root().PersistentFlags().Changed("workspace")
	if dest != "" && workspaceSet {
		return "", errors.New("use either --dest or --workspace for skills export, not both")
	}
	if workspaceSet {
		if workspacePath == nil || strings.TrimSpace(*workspacePath) == "" {
			return "", errors.New("workspace is required")
		}
		return filepath.Join(*workspacePath, "skills"), nil
	}
	if dest == "" {
		return "", errors.New("destination is required; pass --dest <dir> or --workspace <workspace>")
	}
	return dest, nil
}

func runCustomWorkflow(workspacePath *string, configFileName *string) *cobra.Command {
	var task string
	var workflow string
	var resume resumeOptions
	cmd := &cobra.Command{
		Use:          "execute [task ...]",
		Short:        "Run a custom workflow",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if task != "" && workflow != "" {
				return fmt.Errorf("--task cannot be combined with --workflow")
			}
			if task != "" && len(args) > 0 {
				return fmt.Errorf("--task cannot be combined with positional task names")
			}
			if workflow != "" && len(args) > 0 {
				return fmt.Errorf("--workflow cannot be combined with positional task names")
			}
			err := validateWorkspace(workspacePath)
			if err != nil {
				return fmt.Errorf("validateConfigFlag returned with error %w", err)
			}
			return danteExecute(workflow, *workspacePath, *configFileName, task, args, resume)
		},
	}
	cmd.Flags().StringVarP(&task, "task", "t", "", "(Optional) a task to execute. If passed, overrides tasks in the workflow config file.")
	cmd.Flags().StringVarP(&workflow, "workflow", "w", "", "(Optional) a workflow to execute. If passed, checks from the 'workflows' key in the workflow file. If not passed, uses the 'workflow' key.")
	addResumeFlags(cmd, &resume)
	return cmd
}

type resumeOptions struct {
	Enabled  bool
	From     string
	ReportID string
}

func addResumeFlags(cmd *cobra.Command, resume *resumeOptions) {
	cmd.Flags().BoolVar(&resume.Enabled, "resume", false, "Resume the selected workflow from its recorded failed or incomplete task.")
	cmd.Flags().StringVar(&resume.From, "resume-from", "", "Resume from a task selector such as deploy-nico-vms or deploy-nico-vms#2.")
	cmd.Flags().StringVar(&resume.ReportID, "resume-report", "", "Resume an exact report ID instead of selecting the latest compatible incomplete run.")
}

func applyResumeOptions(workflowConfig *tasks.WorkflowConfig, resume resumeOptions) {
	workflowConfig.ResumeFrom = strings.TrimSpace(resume.From)
	workflowConfig.ResumeReport = strings.TrimSpace(resume.ReportID)
	workflowConfig.Resume = resume.Enabled || workflowConfig.ResumeFrom != "" || workflowConfig.ResumeReport != ""
}

func danteExecute(workflow string, workspacePath, configFileName, optionaltask string, taskNames []string, resume resumeOptions) error {
	if optionaltask != "" && workflow != "" {
		return fmt.Errorf("--task cannot be combined with --workflow")
	}
	if len(taskNames) > 0 && workflow != "" {
		return fmt.Errorf("--workflow cannot be combined with positional task names")
	}
	workflowConfig, err := loadWorkspaceWorkflowConfig(workspacePath, configFileName)
	if err != nil {
		return err
	}
	if optionaltask != "" {
		workflowConfig.Workflow = []string{optionaltask}
	}
	if len(taskNames) > 0 {
		workflowConfig.Workflow = taskNames
	}
	applyResumeOptions(&workflowConfig, resume)

	err = core.Execute(workflow, workflowConfig)
	if err != nil {
		return fmt.Errorf("failed to execute dante workflow: %w", err)
	}

	return nil
}

func runDeployWorkflow(workspacePath *string, configFileName *string) *cobra.Command {
	var resume resumeOptions
	cmd := &cobra.Command{
		Use:          "deploy",
		Short:        "Run a deploy workflow based on a config file",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("unexpected arguments for run-workflow: %v", args)
			}
			err := validateWorkspace(workspacePath)
			if err != nil {
				return fmt.Errorf("validateConfigFlag returned with error %w", err)
			}
			return danteDeploy(*workspacePath, *configFileName, resume)
		},
	}
	addResumeFlags(cmd, &resume)
	return cmd
}

func danteDeploy(workspacePath, configFileName string, resume resumeOptions) error {
	workflowConfig, err := loadWorkspaceWorkflowConfig(workspacePath, configFileName)
	if err != nil {
		return err
	}
	applyResumeOptions(&workflowConfig, resume)

	err = core.Execute("deploy", workflowConfig)
	if err != nil {
		return fmt.Errorf("failed to execute dante deploy workflow: %w", err)
	}

	return nil
}

func runDestroyWorkflow(workspacePath *string, configFileName *string) *cobra.Command {
	var resume resumeOptions
	cmd := &cobra.Command{
		Use:          "destroy",
		Short:        "Run a destroy workflow based on a config file",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("unexpected arguments for run-workflow: %v", args)
			}
			err := validateWorkspace(workspacePath)
			if err != nil {
				return fmt.Errorf("validateConfigFlag returned with error %w", err)
			}
			return danteDestroy(*workspacePath, *configFileName, resume)
		},
	}
	addResumeFlags(cmd, &resume)
	return cmd
}

func danteDestroy(workspacePath, configFileName string, resume resumeOptions) error {
	workflowConfig, err := loadWorkspaceWorkflowConfig(workspacePath, configFileName)
	if err != nil {
		return err
	}
	applyResumeOptions(&workflowConfig, resume)

	err = core.Execute("destroy", workflowConfig)
	if err != nil {
		return fmt.Errorf("failed to execute dante destroy workflow: %w", err)
	}

	return nil
}

func validateWorkspace(workspacePath *string) error {
	if workspacePath == nil || *workspacePath == "" {
		return fmt.Errorf("a workspace is required")
	}
	return nil
}

func loadWorkspaceWorkflowConfig(workspacePath, configFileName string) (tasks.WorkflowConfig, error) {
	configPath, err := workspaceWorkflowConfigPath(workspacePath, configFileName)
	if err != nil {
		return tasks.WorkflowConfig{}, err
	}
	return config.LoadWorkflowConfig(configPath)
}

func workspaceWorkflowConfigPath(workspacePath, configFileName string) (string, error) {
	configFileName = strings.TrimSpace(configFileName)
	if configFileName == "" {
		return "", fmt.Errorf("workflow config file name is required")
	}
	if filepath.IsAbs(configFileName) || strings.ContainsAny(configFileName, `/\`) {
		return "", fmt.Errorf("workflow config file name %q must be a file name inside the workspace", configFileName)
	}
	if configFileName == "." || configFileName == ".." {
		return "", fmt.Errorf("workflow config file name %q is invalid", configFileName)
	}
	return filepath.Join(workspacePath, configFileName), nil
}

func runReportVisualizer(workspacePath *string) *cobra.Command {
	var port int
	var host string
	var reportFile string
	var statsFile string
	cmd := &cobra.Command{
		Use:          "visualize",
		Short:        "Run the dante visualization tool",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			workspaceDir := ""
			if workspacePath != nil {
				workspaceDir = *workspacePath
			}
			server, err := report_visualizer.NewServer(report_visualizer.Config{
				Host:         host,
				Port:         port,
				WorkspaceDir: workspaceDir,
				ReportFile:   reportFile,
				StatsFile:    statsFile,
			})
			if err != nil {
				return fmt.Errorf("failed to initialize report visualizer: %w", err)
			}
			return server.Listen()
		},
	}
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "The host address to bind to")
	cmd.Flags().IntVarP(&port, "port", "p", 8888, "The port to serve the report-visualizer on")
	cmd.Flags().StringVarP(&reportFile, "report", "r", "", "The path to the report file to visualize")
	cmd.Flags().StringVar(&statsFile, "stats", "", "The path to the stats file to visualize")
	return cmd
}

func runStreamer() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:          "stream",
		Short:        "Run the dante web stream tool",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			config, err := config.LoadWorkflowConfigFromLiteral("{}")
			if err != nil {
				return fmt.Errorf("could not load config: %w", err)
			}
			config.Global.Streamer.Enabled = boolPtr(true)
			config.Global.Streamer.Port = port

			// No tasks
			config.Workflow = []string{}
			err = core.Execute("", config)
			if err != nil {
				return fmt.Errorf("failed to execute dante workflow: %w", err)
			}

			return nil
		},
	}
	cmd.Flags().IntVarP(&port, "port", "p", 8080, "The port to serve the stream client on")
	return cmd
}

func runMCPServer(workspacePath *string, configFileName *string) *cobra.Command {
	var port int
	var host string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run DANTE as an MCP (Model Context Protocol) server for AI agents",
		Long: `Exposes an MCP server in DANTE to be integrated with e.g. Claude Code or Cursor.

For information on how to configure Claude Desktop with an MCP tool, see:
https://modelcontextprotocol.io/quickstart/user

Example:
  dante mcp --port 8888

Configure your MCP client to connect to: http://localhost:8888/api/mcp`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMCPHTTPMode(workspacePath, configFileName, port, host)
		},
	}
	cmd.Flags().IntVarP(&port, "port", "p", 8888, "The port to serve the MCP API on")
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "The host address to bind to")
	return cmd
}

func runMergeCommand(workspacePath *string, configFileName *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "merge",
		Short: "Merge external config formats into the workspace workflow config",
		Long:  "Help-only parent command. Use a merge subcommand such as 'dante merge kas-sbom'.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(runMergeKasSBOMCommand(workspacePath, configFileName))
	return cmd
}

func runMergeKasSBOMCommand(workspacePath *string, configFileName *string) *cobra.Command {
	var inputPath string
	var dryRun bool

	cmd := &cobra.Command{
		Use:          "kas-sbom",
		Short:        "Merge kas-sbom YAML into the workspace workflow config",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("unexpected arguments for merge kas-sbom: %v", args)
			}
			if err := validateWorkspace(workspacePath); err != nil {
				return fmt.Errorf("validateConfigFlag returned with error %w", err)
			}
			if inputPath == "" {
				return fmt.Errorf("an input file is required, use --input")
			}

			configPath, err := workspaceWorkflowConfigPath(*workspacePath, *configFileName)
			if err != nil {
				return err
			}
			return mergecfg.MergeKasSBOM(configPath, inputPath, dryRun, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVarP(&inputPath, "input", "i", "", "Path to kas-sbom YAML input file")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print merged YAML to stdout without modifying the workspace workflow config")
	return cmd
}

// runMCPHTTPMode runs the MCP server with HTTP transport
func runMCPHTTPMode(workspacePath *string, configFileName *string, port int, host string) error {
	// Load workspace config if provided, otherwise use empty config
	var cfg tasks.WorkflowConfig
	var err error

	if *workspacePath != "" {
		configPath, pathErr := workspaceWorkflowConfigPath(*workspacePath, *configFileName)
		if pathErr != nil {
			return pathErr
		}
		cfg, err = config.LoadWorkflowConfig(configPath)
		if err != nil {
			if os.IsNotExist(err) {
				cfg, err = config.LoadWorkflowConfigFromLiteral("{}")
				if err != nil {
					return fmt.Errorf("could not load config: %w", err)
				}
			} else {
				return fmt.Errorf("could not load workflow config %q: %w", configPath, err)
			}
		}
	} else {
		cfg, err = config.LoadWorkflowConfigFromLiteral("{}")
		if err != nil {
			return fmt.Errorf("could not load config: %w", err)
		}
	}

	// Enable visualizer with DantAI discovery API
	cfg.Global.Visualizer.Enabled = boolPtr(true)
	cfg.Global.Visualizer.Port = port
	cfg.Global.Visualizer.Host = host
	cfg.Global.Visualizer.ReportFile = "" // Use live report mode

	// Block indefinitely to keep server running
	cfg.Global.BlockOnExit = "always"

	// No tasks to execute - just run the server
	cfg.Workflow = []string{}

	err = core.Execute("", cfg)
	if err != nil {
		return fmt.Errorf("failed to start HTTP server: %w", err)
	}

	return nil
}

func renderWorkflow(workspacePath *string, configFileName *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:          "render",
		Short:        "Render the final absolute version of a workflow file",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			workflowConfig, err := loadWorkspaceWorkflowConfig(*workspacePath, *configFileName)
			if err != nil {
				return err
			}
			raw, err := utils.RenderWorkflowConfig(workflowConfig)
			if err != nil {
				return err
			}
			println(string(raw))
			return nil
		},
	}
	return cmd
}

func boolPtr(v bool) *bool {
	return &v
}
