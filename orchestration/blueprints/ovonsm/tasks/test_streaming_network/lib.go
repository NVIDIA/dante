// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package test_streaming_network

import (
	"fmt"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/webrtc_connectivity_test"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/test_streaming_network/types"
)

const (
	TaskName    = "test-streaming-network"
	Description = "Test WebRTC streaming network connectivity"
)

type Task struct {
	conf types.Config

	maxWebsocketAttempts int
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	t := &Task{
		conf: c.Tasks.TestStreamingNetwork,
	}
	defaultMaxWebsocketAttempts := 10
	switch c.Global.Environment {
	case tasks.EnvironmentNVCF, tasks.EnvironmentNVCFBYOC:
		t.maxWebsocketAttempts = 1
	case tasks.EnvironmentEKS:
		t.maxWebsocketAttempts = defaultMaxWebsocketAttempts
	case tasks.EnvironmentAKS:
		t.maxWebsocketAttempts = defaultMaxWebsocketAttempts
	case tasks.EnvironmentMicrok8s:
		t.maxWebsocketAttempts = defaultMaxWebsocketAttempts
	case tasks.EnvironmentGenericK8s:
		t.maxWebsocketAttempts = defaultMaxWebsocketAttempts
	default:
		t.conf.Skip = true
		log.Notice(fmt.Sprintf("TestStreamingNetwork not implemented for environment %s", c.Global.Environment))
		return t, nil
	}
	return t, nil
}

func (t *Task) GetName() string {
	return TaskName
}

func (t *Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: TestStreamingNetwork skipped")
		return r, nil
	}

	wg := new(sync.WaitGroup)
	ec := make(chan error, t.conf.ConcurrentClients)
	rc := make(chan types.Result, t.conf.ConcurrentClients)
	result := types.Result{}

	wg.Add(t.conf.ConcurrentClients)
	for i := 0; i < t.conf.ConcurrentClients; i++ {
		log.Info(fmt.Sprintf("Launching client with id %d", i))
		go func(id int) {
			defer wg.Done()
			defer log.Debug("Network test client exiting")
			log.Debug("Starting network test client...")
			res, err := t.run(r, id, t.conf.TestDuration)
			log.Debug("Network test client completed")
			rc <- res
			ec <- err
		}(i)
		// Stagger the concurrent clients with a fixed delay
		time.Sleep(10 * time.Second) // sleeping for 10 seconds to avoid overwhelming the servers
	}

	log.Debug("Waiting for test runners to finish...")
	wg.Wait()
	log.Debug("Waiting complete")
	close(ec)
	close(rc)

	var err error
	for e := range ec {
		if e != nil {
			err = e
		}
	}

	for r := range rc {
		result.SignalingTests = append(result.SignalingTests, r.SignalingTests...)
	}
	r.TestStreamingNetwork = &result
	return r, err
}

func (t *Task) run(r tasks.WorkflowResults, id int, duration time.Duration) (types.Result, error) {
	result := types.Result{}
	var signalingServers []webrtc_connectivity_test.SignalingServerInfo
	var mediaServers []webrtc_connectivity_test.MediaServerInfo

	// First try to use configured values
	log.Debug("Selecting signaling servers to test...")
	if len(t.conf.SignalingServers) > 0 {
		for _, server := range t.conf.SignalingServers {
			signalingServers = append(signalingServers, webrtc_connectivity_test.SignalingServerInfo{
				Address: server.Address,
				Port:    server.Port,
				Secure:  server.Secure,
			})
		}
	} else if r.DeployInfra != nil && r.DeployInfra.ProxyAddress != "" {
		// Use proxy from setup-infra results
		log.Debug("Using proxy from setup-infra results",
			"address", r.DeployInfra.ProxyAddress,
			"port", r.DeployInfra.ProxyPort,
			"run", id,
		)
		signalingServers = append(signalingServers, webrtc_connectivity_test.SignalingServerInfo{
			Address: r.DeployInfra.ProxyAddress,
			Port:    r.DeployInfra.ProxyPort,
			Secure:  false,
		})
	}

	log.Debug("Selecting media servers to test...")
	if len(t.conf.MediaServers) > 0 {
		for _, server := range t.conf.MediaServers {
			mediaServers = append(mediaServers, webrtc_connectivity_test.MediaServerInfo{
				Address: server.Address,
				Port:    server.Port,
			})
		}
	}

	log.Debug("Performing WebRTC test...")
	testResults := webrtc_connectivity_test.PerformWebrtcConnectivityTest(webrtc_connectivity_test.ConnectivityTestConfig{
		SignalingServers:   signalingServers,
		MediaServers:       mediaServers,
		ConnectionDuration: duration,
		MaxAttempts:        t.maxWebsocketAttempts,
	})

	successes := 0
	for _, testResult := range testResults {
		signalingTest := types.SignalingTest{
			Host:       testResult.Host,
			ResolvedIP: testResult.ResolvedIP,
			Port:       testResult.Port,
			Success:    testResult.Success,
			Error:      testResult.Error,
		}

		resultStatus := "FAILED"
		if signalingTest.Success {
			resultStatus = "SUCCESS"
		}

		log.Debug("Signaling test result",
			"host", signalingTest.Host,
			"ip", signalingTest.ResolvedIP,
			"port", signalingTest.Port,
			"status", resultStatus,
			"run", id,
		)

		if signalingTest.Error != "" {
			log.Warn("Failed: Signaling test failed", "host", signalingTest.Host,
				"ip", signalingTest.ResolvedIP, "port", signalingTest.Port, "run", id)
			continue
		} else {
			log.Notice("OK: Signaling test succeeded", "host", signalingTest.Host,
				"ip", signalingTest.ResolvedIP, "port", signalingTest.Port, "run", id)
		}

		for _, mediaTest := range testResult.MediaTests {
			mediaTestResult := types.MediaTest{
				Host:       mediaTest.Host,
				ResolvedIP: mediaTest.ResolvedIP,
				Port:       mediaTest.Port,
				Success:    mediaTest.Success,
				Error:      mediaTest.Error,
			}

			if mediaTestResult.Error != "" {
				log.Notice("Failed: Media test failed (could be expected)", "host", mediaTestResult.Host,
					"ip", mediaTestResult.ResolvedIP, "port", mediaTestResult.Port, "run", id)
				log.Warn("Media test failed", "host", mediaTestResult.Host,
					"ip", mediaTestResult.ResolvedIP, "port", mediaTestResult.Port, "error", mediaTestResult.Error, "run", id)
			} else {
				log.Notice("OK: Media test succeeded", "host", mediaTestResult.Host,
					"ip", mediaTestResult.ResolvedIP, "port", mediaTestResult.Port, "run", id)
				successes += 1
			}

			signalingTest.MediaTests = append(signalingTest.MediaTests, mediaTestResult)
		}

		result.SignalingTests = append(result.SignalingTests, signalingTest)
	}

	if successes == 0 {
		return result, fmt.Errorf("0 candidates were viable - streaming impossible")
	}
	return result, nil
}
