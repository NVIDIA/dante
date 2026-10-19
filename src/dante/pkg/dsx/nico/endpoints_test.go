// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestEndpointForwardShellOwnsProcessGroupAndBoundsReadinessProbe(t *testing.T) {
	script := endpointForwardShell("nico-rest", 18388, "nico-rest", "svc/nico-rest-api", 8388)

	assert.Assert(t, strings.Contains(script, "nohup setsid microk8s kubectl"))
	assert.Assert(t, strings.Contains(script, "curl --silent --show-error --max-time 2"))
	assert.Assert(t, !strings.Contains(script, "--fail --output"))
	assert.Assert(t, strings.Contains(script, "including a root-path 404"))
	assert.Assert(t, strings.Contains(script, `kill -- "-${forward_pid}"`))
	assert.Assert(t, strings.Contains(script, `rm -f "${stop_file}"`))
	assert.Assert(t, strings.Contains(script, `stop_matching_forwards`))
	assert.Assert(t, strings.Contains(script, `*"kubectl"*"port-forward"*"${resource}"*"${local_port}:${service_port}"*`))
	assert.Assert(t, strings.Contains(script, `pid_file="/tmp/dante-nico-endpoint-${name}-${local_port}.pid"`))
}

func TestEndpointForwardRestartHonorsStopMarker(t *testing.T) {
	spec := endpointForwardSpec{
		name:        "nico-rest",
		localPort:   18388,
		namespace:   "nico-rest",
		resource:    "svc/nico-rest-api",
		servicePort: 8388,
	}
	restartScript := endpointForwardStartShell(spec, false)
	waitScript := endpointForwardWaitShell(spec)

	assert.Assert(t, strings.Contains(restartScript, `DANTE_NICO_ENDPOINT_FORWARD_STOPPED=%s`))
	assert.Assert(t, strings.Contains(waitScript, `while kill -0 "${forward_pid}"`))
	assert.Assert(t, strings.Contains(waitScript, `DANTE_NICO_ENDPOINT_FORWARD_EXITED=%s`))
	assert.Assert(t, strings.Contains(waitScript, `clear_pid_file_if_owned`))
	assert.Assert(t, strings.Contains(waitScript, `[ "$(cat "${pid_file}" 2>/dev/null || true)" = "${forward_pid}" ]`))
	assert.Assert(t, strings.Contains(waitScript, `pid_file="/tmp/dante-nico-endpoint-${name}-${local_port}.pid"`))
}

func TestStartRESTEndpointForwardsDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })

	err := NewRemoteClient(nil, "/home/devtech1/.kube/config").StartRESTEndpointForwards(RESTEndpointForwardRequest{KeycloakEnabled: true})
	assert.NilError(t, err)
}

func TestStartRESTEndpointForwardsRejectsInvalidPort(t *testing.T) {
	err := NewRemoteClient(nil, "").StartRESTEndpointForwards(RESTEndpointForwardRequest{RESTPort: 70000})
	assert.ErrorContains(t, err, "REST endpoint forward port")
}

func TestNormalizeRESTEndpointForwardsMatchesNICoServices(t *testing.T) {
	req := normalizeRESTEndpointForwardRequest(RESTEndpointForwardRequest{})

	assert.Equal(t, req.RESTNamespace, "nico-rest")
	assert.Equal(t, req.RESTService, "nico-rest-api")
	assert.Equal(t, req.RESTServicePort, 8388)
	assert.Equal(t, req.TemporalNamespace, "temporal")
	assert.Equal(t, req.TemporalService, "temporal-web")
	assert.Equal(t, req.TemporalServicePort, 8080)
	assert.Equal(t, req.KeycloakNamespace, "nico-rest")
	assert.Equal(t, req.KeycloakService, "keycloak")
	assert.Equal(t, req.KeycloakServicePort, 8082)
}

func TestStopRESTEndpointForwardsDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })

	assert.NilError(t, NewRemoteClient(nil, "").StopRESTEndpointForwards())
}

func TestSuperviseEndpointForwardRestartsAndRetries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var waits atomic.Int32
	var restarts atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		superviseEndpointForward(
			ctx,
			endpointForwardSpec{name: "nico-rest", localPort: 18388, servicePort: 8388},
			func() error {
				if waits.Add(1) == 1 {
					return nil
				}
				<-ctx.Done()
				return ctx.Err()
			},
			func() error {
				if restarts.Add(1) == 1 {
					return errors.New("cluster temporarily unavailable")
				}
				return nil
			},
			endpointForwardSupervisorConfig{
				restartInitialDelay: time.Millisecond,
				restartMaxDelay:     2 * time.Millisecond,
				stableDuration:      time.Hour,
			},
		)
	}()

	deadline := time.Now().Add(time.Second)
	for restarts.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	assert.Equal(t, restarts.Load(), int32(2))

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("NICo endpoint supervisor did not stop after context cancellation")
	}
}

func TestSuperviseEndpointForwardDoesNotRestartAfterStop(t *testing.T) {
	var restarts atomic.Int32
	superviseEndpointForward(
		context.Background(),
		endpointForwardSpec{name: "nico-rest", localPort: 18388, servicePort: 8388},
		func() error { return errEndpointForwardStopped },
		func() error {
			restarts.Add(1)
			return nil
		},
		endpointForwardSupervisorConfig{restartInitialDelay: time.Millisecond},
	)

	assert.Equal(t, restarts.Load(), int32(0))
}

func TestTerminalEndpointForwardErrorRecognizesClosedSSHClient(t *testing.T) {
	assert.Assert(t, isTerminalEndpointForwardError(errors.New("failed to create SSH session: SSH client is closed")))
	assert.Assert(t, isTerminalEndpointForwardError(errors.New("read tcp: use of closed network connection")))
	assert.Assert(t, !isTerminalEndpointForwardError(errors.New("cluster temporarily unavailable")))
}

func TestEndpointForwardRestartDelayBacksOffAndCaps(t *testing.T) {
	conf := endpointForwardSupervisorConfig{
		restartInitialDelay: time.Second,
		restartMaxDelay:     5 * time.Second,
		stableDuration:      time.Minute,
	}

	assert.Equal(t, endpointForwardRestartDelay(0, conf), time.Second)
	assert.Equal(t, endpointForwardRestartDelay(2, conf), 2*time.Second)
	assert.Equal(t, endpointForwardRestartDelay(3, conf), 4*time.Second)
	assert.Equal(t, endpointForwardRestartDelay(4, conf), 5*time.Second)
	assert.Equal(t, endpointForwardRestartDelay(20, conf), 5*time.Second)
}

func TestEndpointForwardFailureStreakBacksOffAcrossRapidExitsAndResetsAfterStableRun(t *testing.T) {
	conf := endpointForwardSupervisorConfig{stableDuration: 30 * time.Second}

	failureStreak := endpointForwardFailureStreak(0, time.Second, conf)
	assert.Equal(t, failureStreak, 1)
	failureStreak = endpointForwardFailureStreak(failureStreak, time.Second, conf)
	assert.Equal(t, failureStreak, 2)
	failureStreak = endpointForwardFailureStreak(failureStreak, 30*time.Second, conf)
	assert.Equal(t, failureStreak, 1)
}

func TestRESTEndpointForwardSelection(t *testing.T) {
	enabled, disabled := true, false
	for _, test := range []struct {
		name    string
		request RESTEndpointForwardRequest
		want    []string
	}{
		{"legacy", RESTEndpointForwardRequest{}, []string{"nico-rest", "temporal"}},
		{"visualizer", RESTEndpointForwardRequest{KeycloakEnabled: true}, []string{"nico-rest", "temporal", "keycloak"}},
		{"cleanup", RESTEndpointForwardRequest{TemporalEnabled: &disabled, KeycloakEnabled: true}, []string{"nico-rest", "keycloak"}},
		{"explicit token URL", RESTEndpointForwardRequest{TemporalEnabled: &disabled}, []string{"nico-rest"}},
		{"explicit REST URL", RESTEndpointForwardRequest{RESTEnabled: &disabled, TemporalEnabled: &disabled, KeycloakEnabled: true}, []string{"keycloak"}},
		{"explicit URLs", RESTEndpointForwardRequest{RESTEnabled: &disabled, TemporalEnabled: &disabled}, []string{}},
		{"explicit Temporal", RESTEndpointForwardRequest{RESTEnabled: &disabled, TemporalEnabled: &enabled}, []string{"temporal"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			specs := restEndpointForwardSpecs(normalizeRESTEndpointForwardRequest(test.request))
			names := make([]string, 0, len(specs))
			for _, spec := range specs {
				names = append(names, spec.name)
			}
			assert.DeepEqual(t, names, test.want)
		})
	}
}

func TestCleanupEndpointForwardsIgnoreDisabledServices(t *testing.T) {
	previous := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previous })
	disabled := false
	client := NewRemoteClient(nil, "")
	req := RESTEndpointForwardRequest{
		TemporalEnabled: &disabled, TemporalPort: -1, TemporalServicePort: -1,
		KeycloakEnabled: true,
	}
	assert.NilError(t, client.StartRESTEndpointForwards(req))
	req.RESTPort = -1
	assert.ErrorContains(t, client.StartRESTEndpointForwards(req), "REST endpoint forward port")
	req.RESTPort = 0
	req.KeycloakPort = -1
	assert.ErrorContains(t, client.StartRESTEndpointForwards(req), "Keycloak endpoint forward port")
}
