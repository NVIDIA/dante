// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/simproxy"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/simscout"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/supervisor"
)

func main() {
	if label := os.Getenv("MIRAGE_COMPONENT"); label != "" {
		log.SetPrefix("[" + label + "] ")
	}
	if len(os.Args) > 1 && os.Args[1] == "read-hardware" {
		if err := readHardware(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "prepare-simulator" || os.Args[1] == "start-simulator") {
		if err := simulatorStartup(os.Args[1], os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "mirage" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
		defer stop()
		if err := supervisor.Run(ctx, os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "proxy" {
		f := flag.NewFlagSet("proxy", flag.ExitOnError)
		config := f.String("config", "/fleet/routes.json", "Fixed simulation route and identity JSON")
		podIP := f.String("publish-on", "", "Also serve mapped device ports on this pod IP")
		dpfState := f.String("dpf-state", "", "Private directory for per-DPU Redfish enrollment keys")
		dry := f.Bool("dry-run", false, "Validate configuration without opening listeners")
		_ = f.Parse(os.Args[2:])
		b, e := os.ReadFile(*config)
		if e != nil {
			log.Fatal(e)
		}
		var c simproxy.Config
		if e = json.Unmarshal(b, &c); e != nil {
			log.Fatal(e)
		}
		c.PublishOn = *podIP
		c.DPFStateDir = *dpfState
		if e = c.Validate(); e != nil {
			log.Fatal(e)
		}
		if *dry {
			return
		}
		ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
		defer cancel()
		if e = simproxy.Run(ctx, c); e != nil {
			log.Fatal(e)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "probe" {
		if e := simscout.RunProbe(os.Args[2:], os.Stdin, os.Stdout); e != nil {
			log.Fatal(e)
		}
		return
	}

	image := flag.String("probe-image", "", "Immutable image identity for the simulation probe")
	state := flag.String("state", "/state/go-scout", "Private durable state directory")
	listen := flag.String("listen", "0.0.0.0:8092", "Private Pod API address")
	workers := flag.Int("workers", 32, "Maximum concurrent Scout operations")
	endpoint := flag.String("core-endpoint", "", "Owned Core HTTPS origin")
	hardware := flag.String("hardware-url", "", "Owned StratumSIM API origin")
	dry := flag.Bool("dry-run", false, "Validate --config without opening connections or state")
	config := flag.String("config", "", "Optional initial JSON configuration")
	flag.Parse()
	if *dry {
		var c simscout.Config
		b, e := os.ReadFile(*config)
		if e != nil {
			log.Fatal(e)
		}
		if e = json.Unmarshal(b, &c); e != nil {
			log.Fatal(e)
		}
		if e = c.Validate(); e != nil {
			log.Fatal(e)
		}
		log.Print("Scout fleet config valid; dry-run performed no operations")
		return
	}
	if *endpoint == "" || *hardware == "" || *image == "" {
		log.Fatal("Core and hardware origins are required")
	}
	store, e := simscout.OpenStore(*state)
	if e != nil {
		log.Fatal(e)
	}
	defer store.Close()
	runtime, e := simscout.New(store, *workers)
	if e != nil {
		log.Fatal(e)
	}
	if dir := os.Getenv("DSX_SIMULATED_NODE_ACCESS"); dir != "" {
		if e = runtime.ConfigureVirtualNodes(dir); e != nil {
			log.Fatal(e)
		}
	}
	// Saved configuration is restored only through the same target-bound handler.
	data, e := os.ReadFile(*state + "/config.json")
	if e == nil {
		var c simscout.Config
		if e = json.Unmarshal(data, &c); e != nil {
			log.Fatal(e)
		}
		if c.DPUFleet() {
			c.ProbeImage = *image
		}
		if c.Endpoint != *endpoint || c.HardwareURL != *hardware || c.ProbeImage != *image {
			log.Fatal("saved targets differ")
		}
		if e = runtime.Admit(c); e != nil {
			log.Fatal(e)
		}
	} else if !os.IsNotExist(e) {
		log.Fatal(e)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	done := make(chan struct{})
	go func() { runtime.Run(ctx); close(done) }()
	server := &http.Server{Addr: *listen, Handler: runtime.Handler(*endpoint, *hardware, *image), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		bounded, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = server.Shutdown(bounded)
	}()
	if e = server.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		log.Print(e)
		cancel()
	}
	<-done
}
