// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type mockClient struct {
	live client
}

func (c mockClient) CountVCPUs(ctx context.Context, req CountVCPUsRequest) (CountVCPUsResponse, error) {
	_ = dante_exec.RecordActionEvent("aws ec2 CountVCPUs", req)
	resp := CountVCPUsResponse{}
	return resp, dante_exec.RandomizeStruct(&resp)
}

func (c mockClient) GetInstanceTypeCoreCount(ctx context.Context, req GetInstanceTypeCoreCountRequest) (GetInstanceTypeCoreCountResponse, error) {
	_ = dante_exec.RecordActionEvent("aws ec2 GetInstanceTypeCoreCount", req)
	resp := GetInstanceTypeCoreCountResponse{}
	return resp, dante_exec.RandomizeStruct(&resp)
}

// ListInstancesByTags records dry-run EC2 inventory lookups without contacting AWS.
func (c mockClient) ListInstancesByTags(ctx context.Context, req ListInstancesByTagsRequest) (ListInstancesByTagsResponse, error) {
	_ = dante_exec.RecordActionEvent("aws ec2 ListInstancesByTags", req)
	resp := ListInstancesByTagsResponse{}
	return resp, dante_exec.RandomizeStruct(&resp)
}

func (c mockClient) RegisterTargetsWithTargetGroup(_ context.Context, targetGroupArn string, instanceIDs []string) error {
	return dante_exec.RecordActionEvent("aws elbv2 RegisterTargets", map[string]interface{}{
		"target_group_arn": targetGroupArn,
		"instance_ids":     instanceIDs,
	})
}

func (c mockClient) CleanupSecurityGroupsByNames(_ context.Context, sgNames []string) error {
	for _, sgName := range sgNames {
		if err := dante_exec.RecordActionEvent("aws ec2 DeleteSecurityGroup", map[string]string{
			"group_id":   "",
			"group_name": sgName,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (c mockClient) FindSecurityGroupsByTag(ctx context.Context, tagKey, tagValue string) ([]SecurityGroupInfo, error) {
	_ = dante_exec.RecordActionEvent("aws ec2 DescribeSecurityGroupsByTag", map[string]string{
		"tag_key":   tagKey,
		"tag_value": tagValue,
	})
	resp := struct {
		Items []SecurityGroupInfo
	}{
		Items: []SecurityGroupInfo{{}},
	}
	if err := dante_exec.RandomizeStruct(&resp); err != nil {
		return nil, err
	}
	return resp.Items, nil
}

func (c mockClient) WaitForSecurityGroupByTag(ctx context.Context, tagKey, tagValue string, timeoutSeconds int) (*SecurityGroupInfo, error) {
	_ = dante_exec.RecordActionEvent("aws ec2 WaitForSecurityGroupByTag", map[string]interface{}{
		"tag_key":         tagKey,
		"tag_value":       tagValue,
		"timeout_seconds": timeoutSeconds,
	})
	resp := SecurityGroupInfo{}
	return &resp, dante_exec.RandomizeStruct(&resp)
}

func (c mockClient) EnsureSecurityGroupIngress(_ context.Context, sgID string, protocol string, port int32, cidr string) error {
	return dante_exec.RecordActionEvent("aws ec2 AuthorizeSecurityGroupIngress", map[string]interface{}{
		"group_id": sgID,
		"protocol": protocol,
		"port":     port,
		"cidr":     cidr,
	})
}

func (c mockClient) CleanupSecurityGroupsByTag(_ context.Context, tagKey, tagValue string) error {
	return dante_exec.RecordActionEvent("aws ec2 CleanupSecurityGroupsByTag", map[string]string{
		"tag_key":   tagKey,
		"tag_value": tagValue,
	})
}

func (c mockClient) CountVPCs(ctx context.Context, req CountVPCsRequest) (CountVPCsResponse, error) {
	_ = dante_exec.RecordActionEvent("aws ec2 CountVPCs", req)
	resp := CountVPCsResponse{}
	return resp, dante_exec.RandomizeStruct(&resp)
}

func (c mockClient) GetServiceQuotas(ctx context.Context, req GetServiceQuotasRequest) (GetServiceQuotasResponse, error) {
	_ = dante_exec.RecordActionEvent("aws servicequotas GetServiceQuotas", req)
	resp := GetServiceQuotasResponse{}
	return resp, dante_exec.RandomizeStruct(&resp)
}
