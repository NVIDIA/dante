// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"bytes"
	"context"
	"image/png"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestPageScrape(t *testing.T) {
	testStreamer := os.Getenv("DANTE_RUN_STREAMER_TEST")
	if testStreamer == "" {
		t.SkipNow()
		return
	}
	s, err := NewServer(Config{})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()
	parts := strings.Split(testHost, ":")
	assert.Assert(t, len(parts) == 2)
	host := parts[0]
	port, err := strconv.Atoi(parts[1])
	assert.NilError(t, err)

	page := GetLink(tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			Environment: tasks.EnvironmentNVCF,
			Streamer: tasks.StreamerConfig{
				Port: port,
				Host: host,
			},
		},
	}, GetLinkRequest{})

	c, err := CreateStreamConnection(context.Background(), StreamConnectionRequest{
		URL:         page,
		Browser:     BrowserChromium,
		PageWaitDur: time.Duration(60 * time.Second),
	})
	assert.NilError(t, err)

	out, err := c.ScrapeWebView(context.Background(), ScrapeViewRequest{
		SkipDomSelect: true,
	})
	assert.NilError(t, err)

	goldenPath := "./test_content/basic_scrape.png"
	writeContent := os.Getenv("DANTE_STREAMER_UPDATE_TEST_IMAGE")
	if writeContent != "" {
		b := bytes.NewBuffer(make([]byte, 0))
		err := png.Encode(b, out)
		assert.NilError(t, err)

		err = os.WriteFile(goldenPath, b.Bytes(), 0600)
		assert.NilError(t, err)
		return
	}

	golden, err := os.ReadFile(goldenPath)
	assert.NilError(t, err)

	comp, err := png.Decode(bytes.NewBuffer(golden))
	assert.NilError(t, err)

	assert.DeepEqual(t, out, comp)
}
