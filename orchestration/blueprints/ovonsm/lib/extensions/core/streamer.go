// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/streamer"
	"github.com/nvidia/dante/src/dante/tasks"
)

func startKitStreamer(c tasks.WorkflowConfig) error {
	if *c.Global.Streamer.Enabled {
		svr, err := streamer.NewServer(streamer.Config{
			Port: c.Global.Streamer.Port,
			Host: c.Global.Streamer.Host,
		})
		if err != nil {
			return err
		}
		go svr.Listen()
		log.Info(fmt.Sprintf("Listening on %s", getStreamerLink(c)))
	}
	return nil
}

func registerKitStreamerLink(conf tasks.WorkflowConfig) error {
	if *conf.Global.Streamer.Enabled {
		link := getStreamerLink(conf)
		log.Info(fmt.Sprintf("Serving the debug kit streaming web client at %s", link))
		log.LogGlobalLink(log.Link{
			Name:        "Streamer",
			URL:         link,
			Description: "The dante kit web client. Useful for validating a stream with your eyeballs.",
		})
	}
	return nil
}

func getStreamerLink(conf tasks.WorkflowConfig) string {
	return streamer.GetLink(conf, streamer.GetLinkRequest{
		MaxReconnects: 60,
	})
}

func kitStreamerEnabled(conf tasks.WorkflowConfig) bool { return *conf.Global.Streamer.Enabled }
