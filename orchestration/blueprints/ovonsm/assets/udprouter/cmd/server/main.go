// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// server is a standalone UDP backend server for testing the router.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/nvidia/dante/src/udprouter/pkg/testserver"
)

func main() {
	routerAddr := flag.String("router", "127.0.0.1:3478", "UDP router address")
	listenPort := flag.Int("port", 0, "Local port to listen on (0 = random)")
	username := flag.String("username", "", "STUN username (ufrag)")
	password := flag.String("password", "", "STUN password")
	messageCount := flag.Int("messages", 5, "Number of messages to handle before exiting")
	flag.Parse()

	result := testserver.Run(testserver.Config{
		RouterAddr:   *routerAddr,
		ListenPort:   *listenPort,
		Username:     *username,
		Password:     *password,
		MessageCount: *messageCount,
		Verbose:      true,
	})

	if result.Error != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", result.Error)
		os.Exit(1)
	}
}
