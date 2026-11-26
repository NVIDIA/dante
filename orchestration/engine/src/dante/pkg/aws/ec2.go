// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

var (
	defaultInstanceFamilies = []string{
		"g",
		"vt",
	}
)

type CountVCPUsRequest struct {
	ExcludeDefaultFamilies bool
	Families               []string
}

type CountVCPUsResponse struct {
	FamilyCounts map[string]int32
}

func (c client) CountVCPUs(ctx context.Context, req CountVCPUsRequest) (resp CountVCPUsResponse, err error) {
	cfg, err := c.newConfig(ctx)
	if err != nil {
		return resp, fmt.Errorf("failed to get config: %w", err)
	}
	families := req.Families
	if !req.ExcludeDefaultFamilies {
		families = append(families, defaultInstanceFamilies...)
	}

	client := ec2.NewFromConfig(cfg)
	resp.FamilyCounts = make(map[string]int32)
	var nextToken *string
	for _, fam := range families {
		var total int32 = 0
		for {
			ints, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
				NextToken: nextToken,
				Filters: []types.Filter{
					{
						Name: aws.String("instance-type"),
						Values: []string{
							fam + "*",
						},
					},
				},
			})
			if err != nil {
				return resp, fmt.Errorf("failed to call describe ec2 instances: %w", err)
			}
			for _, r := range ints.Reservations {
				for _, i := range r.Instances {
					total += *i.CpuOptions.CoreCount * *i.CpuOptions.ThreadsPerCore
				}
			}
			nextToken = ints.NextToken
			if nextToken == nil {
				break
			}
		}
		resp.FamilyCounts[fam] = total
	}
	return resp, nil
}

var (
	defaultInstanceTypes = []string{
		string(types.InstanceTypeG54xlarge),
	}

	// For devs
	// Add instance counts we know ahead of time to this list
	hardCodedInstanceCounts = map[string]int32{
		string(types.InstanceTypeG54xlarge): 16,
	}
)

type GetInstanceTypeCoreCountRequest struct {
	ExcludeDefaultInstanceTypes bool
	DisableCacheUsage           bool
	InstanceTypes               []string
}

type GetInstanceTypeCoreCountResponse struct {
	InstanceTypeCoreCounts map[string]int32
}

type ListInstancesByTagsRequest struct {
	Tags   map[string]string
	States []string
}

type InstanceSummary struct {
	InstanceID    string
	Name          string
	State         string
	InstanceType  string
	PublicIP      string
	PublicDNSName string
	PrivateIP     string
}

type ListInstancesByTagsResponse struct {
	Instances []InstanceSummary
}

func (c client) GetInstanceTypeCoreCount(ctx context.Context, req GetInstanceTypeCoreCountRequest) (resp GetInstanceTypeCoreCountResponse, err error) {
	cfg, err := c.newConfig(ctx)
	if err != nil {
		return resp, fmt.Errorf("failed to get config: %w", err)
	}
	resp.InstanceTypeCoreCounts = make(map[string]int32)

	iTypes := req.InstanceTypes
	if !req.ExcludeDefaultInstanceTypes {
		iTypes = append(iTypes, defaultInstanceTypes...)
	}

	toSend := make([]types.InstanceType, 0, len(iTypes))
	for _, i := range iTypes {
		if !req.DisableCacheUsage {
			cached, ok := hardCodedInstanceCounts[i]
			if ok {
				resp.InstanceTypeCoreCounts[i] = cached
				continue
			}
		}
		toSend = append(toSend, types.InstanceType(i))
	}
	if len(toSend) == 0 {
		return resp, nil
	}

	client := ec2.NewFromConfig(cfg)
	var nextToken *string
	for {
		ints, err := client.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{
			NextToken:     nextToken,
			InstanceTypes: toSend,
		})
		if err != nil {
			return resp, fmt.Errorf("failed to call describe ec2 instances: %w", err)
		}
		for _, t := range ints.InstanceTypes {
			resp.InstanceTypeCoreCounts[string(t.InstanceType)] = *t.VCpuInfo.DefaultVCpus
		}
		nextToken = ints.NextToken
		if nextToken == nil {
			break
		}
	}
	return resp, nil
}

// ListInstancesByTags returns lightweight EC2 instance summaries that match the requested tags and states.
func (c client) ListInstancesByTags(ctx context.Context, req ListInstancesByTagsRequest) (resp ListInstancesByTagsResponse, err error) {
	cfg, err := c.newConfig(ctx)
	if err != nil {
		return resp, fmt.Errorf("failed to get config: %w", err)
	}

	filters := make([]types.Filter, 0, len(req.Tags)+1)
	states := req.States
	if len(states) == 0 {
		states = []string{"running"}
	}
	filters = append(filters, types.Filter{
		Name:   aws.String("instance-state-name"),
		Values: states,
	})
	for key, value := range req.Tags {
		filters = append(filters, types.Filter{
			Name:   aws.String("tag:" + key),
			Values: []string{value},
		})
	}

	client := ec2.NewFromConfig(cfg)
	var nextToken *string
	for {
		out, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
			Filters:   filters,
			NextToken: nextToken,
		})
		if err != nil {
			return resp, fmt.Errorf("failed to call describe ec2 instances: %w", err)
		}
		for _, reservation := range out.Reservations {
			for _, instance := range reservation.Instances {
				state := ""
				if instance.State != nil {
					state = string(instance.State.Name)
				}
				summary := InstanceSummary{
					InstanceID:    aws.ToString(instance.InstanceId),
					State:         state,
					InstanceType:  string(instance.InstanceType),
					PublicIP:      aws.ToString(instance.PublicIpAddress),
					PublicDNSName: aws.ToString(instance.PublicDnsName),
					PrivateIP:     aws.ToString(instance.PrivateIpAddress),
				}
				for _, tag := range instance.Tags {
					if aws.ToString(tag.Key) == "Name" {
						summary.Name = aws.ToString(tag.Value)
						break
					}
				}
				resp.Instances = append(resp.Instances, summary)
			}
		}
		nextToken = out.NextToken
		if nextToken == nil {
			break
		}
	}
	return resp, nil
}

// RegisterTargetsWithTargetGroup registers EC2 instances with an ELBv2 target group
func (c client) RegisterTargetsWithTargetGroup(ctx context.Context, targetGroupArn string, instanceIDs []string) error {
	if targetGroupArn == "" {
		return fmt.Errorf("target group ARN is empty")
	}
	if len(instanceIDs) == 0 {
		return fmt.Errorf("no instance IDs provided")
	}

	cfg, err := c.newConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to get AWS config: %w", err)
	}

	client := elasticloadbalancingv2.NewFromConfig(cfg)

	// Build list of target descriptions
	targets := make([]elbv2types.TargetDescription, len(instanceIDs))
	for i, instanceID := range instanceIDs {
		targets[i] = elbv2types.TargetDescription{
			Id: aws.String(instanceID),
		}
	}

	// Register targets
	_, err = client.RegisterTargets(ctx, &elasticloadbalancingv2.RegisterTargetsInput{
		TargetGroupArn: aws.String(targetGroupArn),
		Targets:        targets,
	})
	if err != nil {
		return fmt.Errorf("failed to register targets with target group: %w", err)
	}

	return nil
}
