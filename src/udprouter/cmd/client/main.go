// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// client is a standalone UDP client for testing the router.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/nvidia/dante/src/udprouter/pkg/testclient"
)

func main() {
	routerAddr := flag.String("router", "127.0.0.1:3478", "UDP router address")
	username := flag.String("username", "", "STUN username (ufrag)")
	password := flag.String("password", "", "STUN password")
	pingCount := flag.Int("pings", 5, "Number of ping messages to send")
	flag.Parse()

	result := testclient.Run(testclient.Config{
		RouterAddr: *routerAddr,
		Username:   *username,
		Password:   *password,
		PingCount:  *pingCount,
		Verbose:    true,
	})

	if result.Error != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", result.Error)
		os.Exit(1)
	}
}
