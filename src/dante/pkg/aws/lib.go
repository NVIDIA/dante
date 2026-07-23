// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package aws provides AWS client functionality and utilities for Dante.
// It manages AWS credentials and provides methods for interacting with AWS services.
package aws

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	ec2 "github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"

	types "github.com/nvidia/dante/src/dante/pkg/aws/types"
)

type Client interface {
	CountVCPUs(ctx context.Context, req CountVCPUsRequest) (CountVCPUsResponse, error)
	GetInstanceTypeCoreCount(ctx context.Context, req GetInstanceTypeCoreCountRequest) (GetInstanceTypeCoreCountResponse, error)
	ListInstancesByTags(ctx context.Context, req ListInstancesByTagsRequest) (ListInstancesByTagsResponse, error)
	RegisterTargetsWithTargetGroup(ctx context.Context, targetGroupArn string, instanceIDs []string) error
	CleanupSecurityGroupsByNames(ctx context.Context, sgNames []string) error
	FindSecurityGroupsByTag(ctx context.Context, tagKey, tagValue string) ([]SecurityGroupInfo, error)
	WaitForSecurityGroupByTag(ctx context.Context, tagKey, tagValue string, timeoutSeconds int) (*SecurityGroupInfo, error)
	EnsureSecurityGroupIngress(ctx context.Context, sgID string, protocol string, port int32, cidr string) error
	CleanupSecurityGroupsByTag(ctx context.Context, tagKey, tagValue string) error
	CountVPCs(ctx context.Context, req CountVPCsRequest) (CountVPCsResponse, error)
	GetServiceQuotas(ctx context.Context, req GetServiceQuotasRequest) (GetServiceQuotasResponse, error)
}

type client struct {
	conf types.Config
}

func NewClient(conf types.Config) Client {
	// TODO acwrenn
	// We don't use this client for anything really
	// Calling this function just makes sure all the env vars
	// and credential files are all setup properly
	for key, value := range Environment(conf) {
		_ = os.Setenv(key, value)
	}
	base := client{
		conf: conf,
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return mockClient{live: base}
	}
	return base
}

// Environment returns the AWS-related environment that should be inherited by
// AWS-aware subprocesses launched by Dante.
func Environment(conf types.Config) map[string]string {
	env := make(map[string]string)
	if conf.AccessKeyID != "" {
		env["AWS_ACCESS_KEY_ID"] = conf.AccessKeyID
	}
	if conf.SecretAccessKey != "" {
		env["AWS_SECRET_ACCESS_KEY"] = conf.SecretAccessKey
	}
	if conf.SessionToken != "" {
		env["AWS_SESSION_TOKEN"] = conf.SessionToken
	}
	if conf.Region != "" {
		env["AWS_REGION"] = conf.Region
		env["AWS_DEFAULT_REGION"] = conf.Region
	}
	if conf.Profile != "" {
		env["AWS_PROFILE"] = conf.Profile
	}
	if path := expandPath(conf.SharedConfigFile); path != "" {
		env["AWS_CONFIG_FILE"] = path
	}
	if path := expandPath(conf.SharedCredentialsFile); path != "" {
		env["AWS_SHARED_CREDENTIALS_FILE"] = path
	}
	if conf.SDKLoadConfig != nil && *conf.SDKLoadConfig {
		env["AWS_SDK_LOAD_CONFIG"] = "1"
	}
	return env
}

func expandPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = os.ExpandEnv(path)
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

func (c client) newConfig(ctx context.Context) (cfg aws.Config, err error) {
	opts := []func(*config.LoadOptions) error{}
	if c.conf.Region != "" {
		opts = append(opts, config.WithRegion(c.conf.Region))
	}
	if c.conf.Profile != "" {
		opts = append(opts, config.WithSharedConfigProfile(c.conf.Profile))
	}
	if path := expandPath(c.conf.SharedConfigFile); path != "" {
		opts = append(opts, config.WithSharedConfigFiles([]string{path}))
	}
	if path := expandPath(c.conf.SharedCredentialsFile); path != "" {
		opts = append(opts, config.WithSharedCredentialsFiles([]string{path}))
	}
	cfg, err = config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return cfg, err
	}
	return cfg, nil
}

// AMIExistsInRegion checks if the given AMI ID exists and is available in the specified AWS region.
// Returns true if the AMI is present and available in region; returns false if not found in region.
// On API errors unrelated to not-found, returns false and the error for callers to decide.
func AMIExistsInRegion(ctx context.Context, region string, amiID string) (bool, error) {
	if amiID == "" {
		return false, nil
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return true, nil
	}
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return false, err
	}
	cli := ec2.NewFromConfig(cfg)
	out, err := cli.DescribeImages(ctx, &ec2.DescribeImagesInput{ImageIds: []string{amiID}})
	if err != nil {
		// Treat InvalidAMIID.NotFound as not present in region without failing hard
		if strings.Contains(err.Error(), "InvalidAMIID.NotFound") {
			return false, nil
		}
		return false, err
	}
	if len(out.Images) == 0 {
		return false, nil
	}
	// Ensure image is available
	return out.Images[0].State == ec2types.ImageStateAvailable, nil
}
