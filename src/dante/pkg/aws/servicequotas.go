// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/servicequotas"
)

type GetServiceQuotasRequest struct {
	SkipDefaultServices bool
	AdditionalServices  []string
}

type GetServiceQuotasResponse struct {
	ServiceQuotas map[string]map[string]float64
}

var (
	standardServices = []string{
		"vpc",
		"ec2",
		"eks",
	}
)

func (c client) GetServiceQuotas(ctx context.Context, req GetServiceQuotasRequest) (resp GetServiceQuotasResponse, err error) {
	servicesToGrab := make([]string, 0)
	if !req.SkipDefaultServices {
		servicesToGrab = append(servicesToGrab, standardServices...)
	}
	servicesToGrab = append(servicesToGrab, req.AdditionalServices...)

	cfg, err := c.newConfig(ctx)
	if err != nil {
		return resp, fmt.Errorf("failed to get config: %w", err)
	}

	client := servicequotas.NewFromConfig(cfg)

	quotas := make(map[string]map[string]float64)
	for _, s := range servicesToGrab {
		var nextToken *string
		out := make(map[string]float64)
		for {
			input := &servicequotas.ListServiceQuotasInput{
				ServiceCode: aws.String(s),
				NextToken:   nextToken,
			}
			output, err := client.ListServiceQuotas(ctx, input)
			if err != nil {
				return resp, fmt.Errorf("failed to list service quotas: %w", err)
			}

			for _, quota := range output.Quotas {
				out[*quota.QuotaName] = *quota.Value
			}
			nextToken = output.NextToken
			if nextToken == nil {
				break
			}
		}
		quotas[s] = out
	}
	return GetServiceQuotasResponse{
		ServiceQuotas: quotas,
	}, nil
}
