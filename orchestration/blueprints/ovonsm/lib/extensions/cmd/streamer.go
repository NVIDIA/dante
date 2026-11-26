// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/core"
	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/spf13/cobra"
)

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
