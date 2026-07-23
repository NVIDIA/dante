// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

type CountVPCsRequest struct {
}

type CountVPCsResponse struct {
	Count int
}

func (c client) CountVPCs(ctx context.Context, req CountVPCsRequest) (resp CountVPCsResponse, err error) {
	cfg, err := c.newConfig(ctx)
	if err != nil {
		return resp, fmt.Errorf("failed to get config: %w", err)
	}

	client := ec2.NewFromConfig(cfg)
	total := 0
	var nextToken *string
	for {
		vpcs, err := client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{
			NextToken: nextToken,
		})
		if err != nil {
			return resp, fmt.Errorf("failed to call describe vpcs: %w", err)
		}
		total += len(vpcs.Vpcs)
		nextToken = vpcs.NextToken
		if nextToken == nil {
			break
		}
	}
	return CountVPCsResponse{
		Count: total,
	}, nil
}
