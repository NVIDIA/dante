// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

// SecurityGroupInfo contains information about a security group
type SecurityGroupInfo struct {
	ID   string
	Name string
}

// CleanupSecurityGroupsByNames finds and deletes security groups by their names.
func (c client) CleanupSecurityGroupsByNames(ctx context.Context, sgNames []string) error {
	if len(sgNames) == 0 {
		log.Debug("No security groups to cleanup")
		return nil
	}

	cfg, err := c.newConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to get config: %w", err)
	}

	client := ec2.NewFromConfig(cfg)

	log.Notice(fmt.Sprintf("Looking for security groups: %v", sgNames))

	for _, sgName := range sgNames {
		// Describe to get ID
		descResp, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
			Filters: []ec2types.Filter{
				{
					Name:   aws.String("group-name"),
					Values: []string{sgName},
				},
			},
		})

		if err != nil {
			log.Warn(fmt.Sprintf("Failed to describe security group %s: %v", sgName, err))
			continue
		}

		if len(descResp.SecurityGroups) == 0 {
			log.Debug(fmt.Sprintf("Security group %s not found", sgName))
			continue
		}

		sgID := *descResp.SecurityGroups[0].GroupId
		log.Notice(fmt.Sprintf("Found security group: %s (%s)", sgName, sgID))

		// Wait a bit for ENIs to detach
		time.Sleep(30 * time.Second)

		// Attempt deletion
		_, err = client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{
			GroupId: aws.String(sgID),
		})

		if err != nil {
			if strings.Contains(err.Error(), "InvalidGroup.NotFound") {
				log.Notice(fmt.Sprintf("Security group %s already deleted", sgID))
			} else {
				log.Warn(fmt.Sprintf("Failed to delete security group %s: %v", sgID, err))
			}
		} else {
			log.Notice(fmt.Sprintf("Successfully deleted security group: %s (%s)", sgName, sgID))
		}
	}

	return nil
}

// FindSecurityGroupsByTag finds security groups by a specific tag key-value pair
func (c client) FindSecurityGroupsByTag(ctx context.Context, tagKey, tagValue string) ([]SecurityGroupInfo, error) {
	cfg, err := c.newConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get config: %w", err)
	}

	client := ec2.NewFromConfig(cfg)

	descResp, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{
			{
				Name:   aws.String(fmt.Sprintf("tag:%s", tagKey)),
				Values: []string{tagValue},
			},
		},
	})

	if err != nil {
		return nil, fmt.Errorf("failed to describe security groups with tag %s=%s: %w", tagKey, tagValue, err)
	}

	result := make([]SecurityGroupInfo, 0, len(descResp.SecurityGroups))
	for _, sg := range descResp.SecurityGroups {
		result = append(result, SecurityGroupInfo{
			ID:   *sg.GroupId,
			Name: *sg.GroupName,
		})
	}

	return result, nil
}

// WaitForSecurityGroupByTag waits for a security group with the specified tag to exist
func (c client) WaitForSecurityGroupByTag(ctx context.Context, tagKey, tagValue string, timeoutSeconds int) (*SecurityGroupInfo, error) {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	pollInterval := 10 * time.Second

	log.Info("Waiting for security group with tag", "tag", fmt.Sprintf("%s=%s", tagKey, tagValue), "timeout", timeoutSeconds)

	for {
		sgs, err := c.FindSecurityGroupsByTag(ctx, tagKey, tagValue)
		if err != nil {
			log.Warn("Failed to find security group", "error", err)
		} else if len(sgs) > 0 {
			log.Notice("Found security group", "name", sgs[0].Name, "id", sgs[0].ID)
			return &sgs[0], nil
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("security group with tag %s=%s not found within timeout", tagKey, tagValue)
		}

		log.Debug("Security group not found yet, waiting...", "remaining", time.Until(deadline).Round(time.Second))
		time.Sleep(pollInterval)
	}
}

// EnsureSecurityGroupIngress ensures that a security group has a specific ingress rule
// If the rule doesn't exist, it will be added
func (c client) EnsureSecurityGroupIngress(ctx context.Context, sgID string, protocol string, port int32, cidr string) error {
	cfg, err := c.newConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to get config: %w", err)
	}

	client := ec2.NewFromConfig(cfg)

	// Check if rule already exists
	descResp, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		GroupIds: []string{sgID},
	})
	if err != nil {
		return fmt.Errorf("failed to describe security group %s: %w", sgID, err)
	}

	if len(descResp.SecurityGroups) == 0 {
		return fmt.Errorf("security group %s not found", sgID)
	}

	sg := descResp.SecurityGroups[0]

	// Check if rule already exists
	for _, perm := range sg.IpPermissions {
		if perm.IpProtocol != nil && strings.EqualFold(*perm.IpProtocol, protocol) {
			if perm.FromPort != nil && *perm.FromPort == port && perm.ToPort != nil && *perm.ToPort == port {
				for _, ipRange := range perm.IpRanges {
					if ipRange.CidrIp != nil && *ipRange.CidrIp == cidr {
						log.Debug("Ingress rule already exists", "sg", sgID, "protocol", protocol, "port", port, "cidr", cidr)
						return nil
					}
				}
			}
		}
	}

	// Add the rule
	log.Notice("Adding ingress rule to security group", "sg", sgID, "protocol", protocol, "port", port, "cidr", cidr)
	_, err = client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(sgID),
		IpPermissions: []ec2types.IpPermission{
			{
				IpProtocol: aws.String(strings.ToLower(protocol)),
				FromPort:   aws.Int32(port),
				ToPort:     aws.Int32(port),
				IpRanges: []ec2types.IpRange{
					{
						CidrIp: aws.String(cidr),
					},
				},
			},
		},
	})

	if err != nil {
		// If the rule already exists (race condition), that's okay
		if strings.Contains(err.Error(), "InvalidPermission.Duplicate") {
			log.Debug("Ingress rule already exists (added by another process)", "sg", sgID)
			return nil
		}
		return fmt.Errorf("failed to add ingress rule to security group %s: %w", sgID, err)
	}

	log.Notice("Successfully added ingress rule", "sg", sgID, "protocol", protocol, "port", port)
	return nil
}

// CleanupSecurityGroupsByTag finds and deletes security groups by a tag key-value pair
func (c client) CleanupSecurityGroupsByTag(ctx context.Context, tagKey, tagValue string) error {
	sgs, err := c.FindSecurityGroupsByTag(ctx, tagKey, tagValue)
	if err != nil {
		return err
	}

	if len(sgs) == 0 {
		log.Debug("No security groups found with tag", "tag", fmt.Sprintf("%s=%s", tagKey, tagValue))
		return nil
	}

	log.Notice("Found security groups to clean up", "count", len(sgs), "tag", fmt.Sprintf("%s=%s", tagKey, tagValue))

	cfg, err := c.newConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to get config: %w", err)
	}

	client := ec2.NewFromConfig(cfg)

	for _, sg := range sgs {
		log.Notice("Deleting security group", "name", sg.Name, "id", sg.ID)

		// Wait a bit for ENIs to detach
		time.Sleep(30 * time.Second)

		_, err = client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{
			GroupId: aws.String(sg.ID),
		})

		if err != nil {
			if strings.Contains(err.Error(), "InvalidGroup.NotFound") {
				log.Notice("Security group already deleted", "id", sg.ID)
			} else {
				log.Warn("Failed to delete security group", "id", sg.ID, "error", err)
			}
		} else {
			log.Notice("Successfully deleted security group", "name", sg.Name, "id", sg.ID)
		}
	}

	return nil
}
