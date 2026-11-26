// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_kube_logs

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	types "github.com/nvidia/dante/src/dante/tasks/get_kube_logs/types"

	"gotest.tools/v3/assert"
)

type blockingKubeClient struct {
	kubectl.Client

	containers []kubectl.Container
	release    <-chan struct{}

	started     int32
	inFlight    int32
	maxInFlight int32
	twoStarted  chan struct{}
	closeOnce   sync.Once
}

func (c *blockingKubeClient) GetPodContainers(_, _ string) ([]kubectl.Container, error) {
	return c.containers, nil
}

func (c *blockingKubeClient) GetContainerLogs(namespace, podName, containerName string) ([]byte, error) {
	current := atomic.AddInt32(&c.inFlight, 1)
	updateMaxInFlight(&c.maxInFlight, current)
	if atomic.AddInt32(&c.started, 1) == 2 {
		c.closeOnce.Do(func() { close(c.twoStarted) })
	}

	<-c.release
	atomic.AddInt32(&c.inFlight, -1)
	return []byte(fmt.Sprintf("%s/%s/%s", namespace, podName, containerName)), nil
}

func updateMaxInFlight(maxInFlight *int32, current int32) {
	for {
		previous := atomic.LoadInt32(maxInFlight)
		if current <= previous {
			return
		}
		if atomic.CompareAndSwapInt32(maxInFlight, previous, current) {
			return
		}
	}
}

func TestProcessPodsUsesConfiguredParallelism(t *testing.T) {
	release := make(chan struct{})
	client := &blockingKubeClient{
		containers: []kubectl.Container{{Name: "main"}},
		release:    release,
		twoStarted: make(chan struct{}),
	}
	task := &Task{
		conf:    types.Config{Parallelism: 2},
		kubectl: client,
	}
	pods := []Pod{
		{Metadata: kubectl.PodMetadata{Name: "pod-0", Namespace: "ns"}},
		{Metadata: kubectl.PodMetadata{Name: "pod-1", Namespace: "ns"}},
		{Metadata: kubectl.PodMetadata{Name: "pod-2", Namespace: "ns"}},
		{Metadata: kubectl.PodMetadata{Name: "pod-3", Namespace: "ns"}},
	}

	done := make(chan error, 1)
	go func() {
		done <- task.processPods(pods, &types.PodSelector{}, newKubeData())
	}()

	select {
	case <-client.twoStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for concurrent log collection")
	}

	time.Sleep(50 * time.Millisecond)
	if max := atomic.LoadInt32(&client.maxInFlight); max > 2 {
		t.Fatalf("expected at most 2 concurrent log requests, got %d", max)
	}

	select {
	case <-done:
		t.Fatal("log collection completed before blocked requests were released")
	default:
	}

	close(release)
	select {
	case err := <-done:
		assert.NilError(t, err)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for log collection to finish")
	}
	assert.Equal(t, atomic.LoadInt32(&client.maxInFlight), int32(2))
}
