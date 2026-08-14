// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package exec provides wrappers for command and HTTP execution with action logging.
package exec

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"

	"github.com/nvidia/dante/src/dante/pkg/clock"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/uuid"
	"github.com/nvidia/dante/src/dante/tasks"
)

var (
	DefaultExecMode   string
	DefaultRecordFile string
)

func ConfigureExec(c tasks.WorkflowConfig) {
	DefaultExecMode = normalizeExecMode(c.Global.ExecutionMode)
	clock.SetExecutionMode(DefaultExecMode)
	uuid.SetExecutionMode(DefaultExecMode)
	log.Info(fmt.Sprintf("Using exec mode '%s'", DefaultExecMode))
	DefaultRecordFile = c.Global.ExecutionFile
	if c.Global.DryRunActionLogEnabled != nil && !*c.Global.DryRunActionLogEnabled {
		DefaultRecordFile = ""
	}
	// String masking sources are added in a later feature branch.
	stringsToMask = nil
	stringsToTrimFromLog = make([]string, 0, 2)
	if c.Global.WorkspaceDir != "" {
		stringsToTrimFromLog = append(stringsToTrimFromLog, c.Global.WorkspaceDir)
		if absWorkspaceDir, err := filepath.Abs(c.Global.WorkspaceDir); err == nil {
			stringsToTrimFromLog = append(stringsToTrimFromLog, absWorkspaceDir)
		}
	}
}

func normalizeExecMode(mode string) string {
	switch mode {
	case "dry-run":
		return "dry-run"
	case "record":
		// Deprecated alias kept for backwards compatibility.
		return "dry-run"
	default:
		return "standard"
	}
}

type Cmd struct {
	execMode   string
	recordFile string
	ctx        context.Context
	cmd        *exec.Cmd // underlying os/exec.Cmd for Start/Wait operations
	startNoop  bool

	// TODO acwrenn
	// We can add more fields to match the interface exported by os/exec if we need them
	// But we should keep the interface as simple as possible until then
	Path string
	Args []string
	Env  []string
	Dir  string

	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

func Command(path string, args ...string) *Cmd {
	return &Cmd{
		execMode:   normalizeExecMode(DefaultExecMode),
		recordFile: DefaultRecordFile,

		Path: path,
		Args: args,
	}
}

// CommandContext creates a new Cmd with the given context.
// The command will be killed if the context is cancelled.
func CommandContext(ctx context.Context, path string, args ...string) *Cmd {
	return &Cmd{
		execMode:   normalizeExecMode(DefaultExecMode),
		recordFile: DefaultRecordFile,
		ctx:        ctx,

		Path: path,
		Args: args,
	}
}

func (c *Cmd) Output() ([]byte, error) {
	b := bytes.NewBuffer(make([]byte, 0))
	c.Stdout = b
	err := c.Run()
	return b.Bytes(), err
}

func (c *Cmd) CombinedOutput() ([]byte, error) {
	b := bytes.NewBuffer(make([]byte, 0))
	c.Stdout = b
	c.Stderr = b
	err := c.Run()
	return b.Bytes(), err
}

func (c *Cmd) Run() error {
	switch c.execMode {
	case "dry-run":
		return c.dryRun()
	default:
		return c.run()
	}
}

func (c *Cmd) run() error {
	var cmd *exec.Cmd
	if c.ctx == nil {
		c.ctx = context.Background()
	}
	cmd = exec.CommandContext(c.ctx, c.Path, c.Args...)

	cmd.Env = c.Env
	cmd.Dir = c.Dir

	cmd.Stdin = c.Stdin
	cmd.Stdout = c.Stdout
	cmd.Stderr = c.Stderr
	return cmd.Run()
}

// Start starts the command but does not wait for it to complete.
// The Wait method will return the exit code and release associated resources.
func (c *Cmd) Start() error {
	switch c.execMode {
	case "dry-run":
		log.Info("dry-run: would start command", "path", c.Path, "args", c.Args)
		if err := writeRecordEvent("exec", c.Path, c.Args); err != nil {
			return err
		}
		c.startNoop = true
		return nil
	default:
		return c.start()
	}
}

func (c *Cmd) start() error {
	var cmd *exec.Cmd
	if c.ctx == nil {
		c.ctx = context.Background()
	}
	cmd = exec.CommandContext(c.ctx, c.Path, c.Args...)

	cmd.Env = c.Env
	cmd.Dir = c.Dir

	cmd.Stdin = c.Stdin
	cmd.Stdout = c.Stdout
	cmd.Stderr = c.Stderr

	c.cmd = cmd
	return cmd.Start()
}

// Wait waits for the command to exit and returns its error status.
// This should only be called after Start() has been called.
func (c *Cmd) Wait() error {
	if c.startNoop {
		return nil
	}
	if c.cmd == nil {
		return fmt.Errorf("Wait called before Start")
	}
	return c.cmd.Wait()
}

func ExecShellCommand(c string) error {
	cmd := Command("/bin/bash", "-c", c)
	return cmd.Run()
}
