// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nvidia/dante/src/vm/internal/artifactbundle"
	"github.com/nvidia/dante/src/vm/internal/artifactcache"
	"github.com/nvidia/dante/src/vm/internal/buildinput"
	"github.com/nvidia/dante/src/vm/internal/ociregistry"
	urfavecli "github.com/urfave/cli/v3"
)

func (c *CLI) artifactsCommand() *urfavecli.Command {
	flags := func() []urfavecli.Flag {
		return []urfavecli.Flag{stringOption("kind", "helpers", "artifact family"), stringOption("key", "", "SHA-256 build input digest"), fileOption("directory", "", "artifact directory")}
	}
	command := &urfavecli.Command{Name: "artifacts", Usage: "reuse immutable tool and runtime directories", OnUsageError: frameworkUsageError, Commands: []*urfavecli.Command{
		commandLeaf("key", "hash portable build inputs", "", func(ctx context.Context, cmd *urfavecli.Command) int {
			if cmd.Args().Present() {
				return c.fail(fmt.Errorf("artifacts key accepts --input and --arg options"))
			}
			arguments := map[string]string{"artifact:schema": "vm.directory/build/v1", "artifact:os": runtime.GOOS, "artifact:architecture": runtime.GOARCH}
			for _, arg := range cmd.StringSlice("arg") {
				n, v, ok := strings.Cut(arg, "=")
				if !ok || n == "" || strings.HasPrefix(n, "artifact:") {
					return c.fail(fmt.Errorf("artifact build arguments require nonreserved NAME=VALUE"))
				}
				if _, exists := arguments[n]; exists {
					return c.fail(fmt.Errorf("duplicate artifact build argument %s", n))
				}
				arguments[n] = v
			}
			var sources []buildinput.Source
			for i, input := range cmd.StringSlice("input") {
				p, err := filepath.Abs(input)
				if err != nil {
					return c.fail(err)
				}
				// Explicit tool paths commonly select symlinks such as /usr/bin/gcc.
				// Hash their resolved contents; tree traversal still rejects links.
				p, err = filepath.EvalSymlinks(p)
				if err != nil {
					return c.fail(err)
				}
				sources = append(sources, buildinput.Source{Kind: fmt.Sprintf("input-%06d", i), Root: filepath.Dir(p), Path: p, ExcludeDirectories: []string{".git"}})
			}
			if len(sources) == 0 {
				return c.fail(fmt.Errorf("artifact key requires at least one --input"))
			}
			metadata, err := buildinput.Calculate(ctx, buildinput.Request{Sources: sources, Arguments: arguments})
			if err != nil {
				return c.fail(err)
			}
			c.printStdout(metadata.Hash)
			return 0
		}, stringSliceOption("input", "repeatable source file or directory"), stringSliceOption("arg", "repeatable build input NAME=VALUE")),
		commandLeaf("restore", "restore a directory; exit 3 means a confirmed miss", "", func(ctx context.Context, cmd *urfavecli.Command) int { return c.artifactDirectory(ctx, cmd, false) }, flags()...),
		commandLeaf("push", "publish a directory when artifact-publish is enabled", "", func(ctx context.Context, cmd *urfavecli.Command) int { return c.artifactDirectory(ctx, cmd, true) }, flags()...),
	}}
	// Each leaf owns its flag parsing; root settings are not inherited. Build
	// arguments such as JSON toolchain metadata must retain literal commas.
	for _, child := range command.Commands {
		child.DisableSliceFlagSeparator = true
	}
	return command
}

func (c *CLI) artifactDirectory(ctx context.Context, cmd *urfavecli.Command, push bool) int {
	if cmd.Args().Present() || cmd.String("key") == "" || cmd.String("directory") == "" {
		return c.fail(fmt.Errorf("artifact operation requires --kind, --key and --directory"))
	}
	if _, err := c.selectedStateDirectory(); err != nil {
		return c.fail(err)
	}
	config := artifactcache.Config{Repository: c.VMDConfig.ArtifactRegistry, Publish: c.VMDConfig.ArtifactPublish, Tag: c.VMDConfig.ArtifactTag}
	if err := config.Validate(); err != nil {
		return c.fail(err)
	}
	if !config.Enabled() {
		if push {
			return 0
		}
		return 3
	}
	if push && !config.Publish {
		return 0
	}
	client := artifactbundle.Client{Config: config, Keychain: ociregistry.RequestKeychain{}}
	directory, err := filepath.Abs(cmd.String("directory"))
	if err != nil {
		return c.fail(err)
	}
	if push {
		if err := client.Push(ctx, cmd.String("kind"), cmd.String("key"), directory); err != nil {
			return c.fail(err)
		}
		return 0
	}
	found, err := client.Restore(ctx, cmd.String("kind"), cmd.String("key"), directory)
	if err != nil {
		return c.fail(err)
	}
	if !found {
		return 3
	}
	return 0
}
