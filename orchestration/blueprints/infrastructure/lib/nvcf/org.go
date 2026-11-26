// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"fmt"

	"github.com/creasty/defaults"
)

type GetOrgInfoRequest struct {
}

type GetOrgInfoResponse struct {
	Name  string
	ID    int
	NCAId string
}

type getOrgInfoResponse struct {
	Organizations orgInfoResponse `json:"organizations"`
}

type orgInfoResponse struct {
	Name             string `json:"name"`
	ID               int    `json:"id"`
	BillingAccountID string `json:"billingAccountId"`
}

func (c *Client) GetOrgInfo(req GetOrgInfoRequest) (*GetOrgInfoResponse, error) {
	err := defaults.Set(&req)
	if err != nil {
		return nil, err
	}

	response := getOrgInfoResponse{}
	err = c.get(fmt.Sprintf("/v2/orgs/%s", c.Org), &response)
	if err != nil {
		return nil, err
	}

	result := &GetOrgInfoResponse{
		NCAId: response.Organizations.BillingAccountID,
		Name:  response.Organizations.Name,
		ID:    response.Organizations.ID,
	}
	return result, nil
}
