// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"gotest.tools/v3/assert"
)

// TestCleanupSecurityGroupsByNames_EmptyList tests that empty list is handled gracefully
func TestCleanupSecurityGroupsByNames_EmptyList(t *testing.T) {
	c := newClient(t)
	err := c.CleanupSecurityGroupsByNames(context.Background(), []string{})
	assert.NilError(t, err, "empty list should not error")
}

// TestCleanupSecurityGroupsByNames_NonExistent tests that non-existent SGs are handled gracefully
func TestCleanupSecurityGroupsByNames_NonExistent(t *testing.T) {
	checkSkip(t)
	c := newClient(t)

	// Use a name that's unlikely to exist
	nonExistentName := fmt.Sprintf("dante-test-nonexistent-%d", time.Now().Unix())

	err := c.CleanupSecurityGroupsByNames(context.Background(), []string{nonExistentName})
	// Should not error - just log that it wasn't found
	assert.NilError(t, err, "non-existent SG should not cause error")
}

// TestCleanupSecurityGroupsByNames_Integration tests the full lifecycle
// This test creates a temporary security group and then deletes it
// Only runs with DANTE_RUN_LONG_AWS_TESTS=1
func TestCleanupSecurityGroupsByNames_Integration(t *testing.T) {
	checkSkip(t)
	c := newClient(t)
	live, ok := c.(client)
	assert.Assert(t, ok, "expected live client")

	ctx := context.Background()
	cfg, err := live.newConfig(ctx)
	assert.NilError(t, err)

	client := ec2.NewFromConfig(cfg)

	// Create a test security group
	testSGName := fmt.Sprintf("dante-test-sg-%d", time.Now().Unix())

	// Get default VPC
	vpcs, err := client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{
		Filters: []ec2types.Filter{
			{
				Name:   aws.String("isDefault"),
				Values: []string{"true"},
			},
		},
	})
	assert.NilError(t, err)
	assert.Assert(t, len(vpcs.Vpcs) > 0, "no default VPC found")

	vpcID := vpcs.Vpcs[0].VpcId

	// Create test security group
	createResp, err := client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String(testSGName),
		Description: aws.String("Dante test security group - safe to delete"),
		VpcId:       vpcID,
		TagSpecifications: []ec2types.TagSpecification{
			{
				ResourceType: ec2types.ResourceTypeSecurityGroup,
				Tags: []ec2types.Tag{
					{
						Key:   aws.String("Name"),
						Value: aws.String(testSGName),
					},
					{
						Key:   aws.String("ManagedBy"),
						Value: aws.String("dante-test"),
					},
					{
						Key:   aws.String("Purpose"),
						Value: aws.String("integration-test"),
					},
				},
			},
		},
	})
	assert.NilError(t, err)

	sgID := *createResp.GroupId
	t.Logf("Created test security group: %s (%s)", testSGName, sgID)

	// Ensure cleanup even if test fails
	defer func() {
		// Best effort cleanup
		_, _ = client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{
			GroupId: aws.String(sgID),
		})
	}()

	// Verify it was created
	descResp, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		GroupIds: []string{sgID},
	})
	assert.NilError(t, err)
	assert.Equal(t, len(descResp.SecurityGroups), 1)
	assert.Equal(t, *descResp.SecurityGroups[0].GroupName, testSGName)

	// Test cleanup function
	err = c.CleanupSecurityGroupsByNames(ctx, []string{testSGName})
	assert.NilError(t, err)

	// Verify it was deleted (should not exist after a short delay)
	time.Sleep(5 * time.Second)
	descResp2, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		GroupIds: []string{sgID},
	})

	// Should either error with InvalidGroup.NotFound or return empty list
	if err == nil {
		assert.Equal(t, len(descResp2.SecurityGroups), 0, "security group should be deleted")
	}
	// If error, it should be "not found" error

	t.Logf("Successfully cleaned up test security group: %s", testSGName)
}
