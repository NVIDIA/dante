// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package quota_check

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/aws"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

type testRequest struct {
	ctx    context.Context
	t      Task
	quotas map[string]map[string]float64
	aws    aws.Client
}

type testFunc func(req testRequest) error

func (t Task) checkEKSQuotas(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	var wg sync.WaitGroup
	ctx, cls := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cls()

	ac := aws.NewClient(t.w.AWS)

	quotas, err := ac.GetServiceQuotas(ctx, aws.GetServiceQuotasRequest{})
	if err != nil {
		return r, fmt.Errorf("quota_check: failed to get AWS service quotas: %w", err)
	}

	tests := []testFunc{
		checkVPCQuota,
		checkVCPUQuota,
	}

	results := make(chan error, len(tests))

	wg.Add(len(tests))
	req := testRequest{
		ctx:    ctx,
		t:      t,
		quotas: quotas.ServiceQuotas,
		aws:    ac,
	}
	for _, test := range tests {
		f := test
		go func() {
			defer wg.Done()
			select {
			case results <- f(req):
			case <-ctx.Done():
			}
		}()
	}
	log.Debug("waiting for checks to complete...")
	wg.Wait()
	close(results)
	log.Debug("all checks complete, harvesting errors...")

	failed := false
	for err := range results {
		if err != nil {
			log.Error(fmt.Sprintf("quota check failed: %s", err))
			failed = true
		}
	}
	if failed {
		log.Notice("Failed: Quota check")
		return r, errors.New("quota checks failed")
	}
	log.Notice("OK: All Quota check")
	return r, nil
}

func checkVPCQuota(req testRequest) error {
	vpcs, err := req.aws.CountVPCs(req.ctx, aws.CountVPCsRequest{})
	if err != nil {
		return err
	}
	service := "vpc"
	key := "VPCs per Region"
	quota, err := getQuota(req.quotas, service, key)
	if err != nil {
		return err
	}

	if quota < float64(vpcs.Count)+1 {
		log.Notice("Failed: VPC quota check")
		return fmt.Errorf("quota not sufficient to deploy new cluster - %s/%s", service, key)
	}

	log.Notice("OK: VPC quota check")

	return nil
}

func checkVCPUQuota(req testRequest) error {
	service := "ec2"
	key := "Running On-Demand G and VT instances"
	quota, err := getQuota(req.quotas, service, key)
	if err != nil {
		return err
	}

	// TODO acwrenn
	// This should be pulled from the DeployK8s task config
	// That doen't have this option right now
	instanceType := "g5.4xlarge"

	vcpus, err := req.aws.CountVCPUs(req.ctx, aws.CountVCPUsRequest{})
	if err != nil {
		return err
	}
	// TODO acwrenn
	// Extract g from the instance type in case that changes
	currentUsage := int(vcpus.FamilyCounts["g"])

	nodeCounts := req.t.w.Tasks.DeployK8s.GPUNodes

	vcpuCount, err := req.aws.GetInstanceTypeCoreCount(req.ctx, aws.GetInstanceTypeCoreCountRequest{
		ExcludeDefaultInstanceTypes: true,
		InstanceTypes:               []string{instanceType},
	})
	if err != nil {
		return err
	}
	addRequired := nodeCounts * int(vcpuCount.InstanceTypeCoreCounts[instanceType])

	if quota < float64(currentUsage+addRequired) {
		log.Notice("Failed: vCPU quota check")
		return fmt.Errorf("quota not sufficient to deploy new cluster - %d < %d (%d + %d). %s/%s", int(quota), int(currentUsage+addRequired), int(currentUsage), int(addRequired), service, key)
	}

	log.Notice("OK: vCPU quota check")

	return nil
}

func getQuota(quotas map[string]map[string]float64, service, key string) (float64, error) {
	sq, ok := quotas[service]
	if !ok {
		return 0.0, fmt.Errorf("service missing from quotas: %s", service)
	}
	v, ok := sq[key]
	if !ok {
		return 0.0, fmt.Errorf("quota missing from service quotas: %s/%s", service, key)
	}
	return v, nil
}
