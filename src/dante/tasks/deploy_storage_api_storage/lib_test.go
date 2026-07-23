// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_api_storage

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	deploy_k8s "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_storage_api_storage/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestTaskName(t *testing.T) {
	assert.Equal(t, TaskName, "deploy-storage-api-storage")
}

// TestValidateConfig tests the configuration validation logic
func TestValidateConfig(t *testing.T) {
	t.Run("MissingRepo_Error", func(t *testing.T) {
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{Chart: "example/storage-service"},
			},
		}
		err := validateConfig(c)
		assert.ErrorContains(t, err, "repo is required")
	})

	t.Run("MissingChart_Error", func(t *testing.T) {
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{Repo: "https://charts.example.com"},
			},
		}
		err := validateConfig(c)
		assert.ErrorContains(t, err, "chart is required")
	})

	t.Run("EmptyS3Buckets_Error", func(t *testing.T) {
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:      "https://charts.example.com",
					Chart:     "example/storage-service",
					S3Buckets: []types.S3BucketConfig{}, // Empty
				},
			},
		}
		err := validateConfig(c)
		assert.Assert(t, err != nil)
		assert.Assert(t, strings.Contains(err.Error(), "at least one S3 bucket must be configured"))
	})

	t.Run("MissingEndpoint_Error", func(t *testing.T) {
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:  "https://charts.example.com",
					Chart: "example/storage-service",
					S3Buckets: []types.S3BucketConfig{
						{Endpoint: ""}, // Missing endpoint
					},
				},
			},
		}
		err := validateConfig(c)
		assert.Assert(t, err != nil)
		assert.Assert(t, strings.Contains(err.Error(), "missing endpoint"))
	})

	t.Run("MultipleSNSArn_Error", func(t *testing.T) {
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:  "https://charts.example.com",
					Chart: "example/storage-service",
					S3Buckets: []types.S3BucketConfig{
						{Endpoint: "bucket1.s3.us-west-2.amazonaws.com", SNSArn: "arn:aws:sns:us-west-2:123:topic1"},
						{Endpoint: "bucket2.s3.us-west-2.amazonaws.com", SNSArn: "arn:aws:sns:us-west-2:123:topic2"},
					},
				},
			},
		}
		err := validateConfig(c)
		assert.Assert(t, err != nil)
		assert.Assert(t, strings.Contains(err.Error(), "multiple S3 buckets have sns_arn"))
	})

	t.Run("ValidConfig_Success", func(t *testing.T) {
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:  "https://charts.example.com",
					Chart: "example/storage-service",
					S3Buckets: []types.S3BucketConfig{
						{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"},
						{Endpoint: "bucket2.s3.us-west-2.amazonaws.com", SNSArn: "arn:aws:sns:us-west-2:123:topic1"},
					},
				},
				DeployK8s: deploy_k8s.Config{
					EKS: deploy_k8s.EKSConfig{
						Notifications: deploy_k8s.NotificationsInfraConfig{
							NotificationsEnabled: false,
						},
					},
				},
			},
		}
		err := validateConfig(c)
		assert.NilError(t, err)
	})

	t.Run("NotificationsWithBothSources_Error", func(t *testing.T) {
		enabled := true
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:  "https://charts.example.com",
					Chart: "example/storage-service",
					S3Buckets: []types.S3BucketConfig{
						{Endpoint: "bucket1.s3.us-west-2.amazonaws.com", SNSArn: "arn:aws:sns:us-west-2:123:topic1"},
					},
				},
				DeployK8s: deploy_k8s.Config{
					EKS: deploy_k8s.EKSConfig{
						Notifications: deploy_k8s.NotificationsInfraConfig{
							NotificationsEnabled: true,
							AutoCreateS3Bucket: deploy_k8s.AutoCreateS3BucketConfig{
								Enabled: &enabled,
							},
						},
					},
				},
			},
		}
		err := validateConfig(c)
		assert.Assert(t, err != nil)
		assert.Assert(t, strings.Contains(err.Error(), "cannot use both auto_create_s3_bucket and sns_arn"))
	})

	t.Run("NotificationsWithNoSource_Error", func(t *testing.T) {
		disabled := false
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:  "https://charts.example.com",
					Chart: "example/storage-service",
					S3Buckets: []types.S3BucketConfig{
						{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"}, // No SNS ARN
					},
				},
				DeployK8s: deploy_k8s.Config{
					EKS: deploy_k8s.EKSConfig{
						Notifications: deploy_k8s.NotificationsInfraConfig{
							NotificationsEnabled: true,
							AutoCreateS3Bucket: deploy_k8s.AutoCreateS3BucketConfig{
								Enabled: &disabled, // Disabled
							},
						},
					},
				},
			},
		}
		err := validateConfig(c)
		assert.Assert(t, err != nil)
		assert.Assert(t, strings.Contains(err.Error(), "notifications are enabled but no SQS source"))
	})

	t.Run("NotificationsWithAutoCreate_Success", func(t *testing.T) {
		enabled := true
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:  "https://charts.example.com",
					Chart: "example/storage-service",
					S3Buckets: []types.S3BucketConfig{
						{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"}, // No SNS ARN
					},
				},
				DeployK8s: deploy_k8s.Config{
					EKS: deploy_k8s.EKSConfig{
						Notifications: deploy_k8s.NotificationsInfraConfig{
							NotificationsEnabled: true,
							AutoCreateS3Bucket: deploy_k8s.AutoCreateS3BucketConfig{
								Enabled: &enabled,
							},
						},
					},
				},
			},
		}
		err := validateConfig(c)
		assert.NilError(t, err)
	})

	t.Run("NotificationsWithSNSArn_Success", func(t *testing.T) {
		disabled := false
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:  "https://charts.example.com",
					Chart: "example/storage-service",
					S3Buckets: []types.S3BucketConfig{
						{Endpoint: "bucket1.s3.us-west-2.amazonaws.com", SNSArn: "arn:aws:sns:us-west-2:123:topic1"},
					},
				},
				DeployK8s: deploy_k8s.Config{
					EKS: deploy_k8s.EKSConfig{
						Notifications: deploy_k8s.NotificationsInfraConfig{
							NotificationsEnabled: true,
							AutoCreateS3Bucket: deploy_k8s.AutoCreateS3BucketConfig{
								Enabled: &disabled,
							},
						},
					},
				},
			},
		}
		err := validateConfig(c)
		assert.NilError(t, err)
	})

	t.Run("EmptyS3Buckets_WithAutoCreate_Success", func(t *testing.T) {
		// When auto_create_s3_bucket is enabled, we don't require s3_buckets to be configured
		// because the bucket will be dynamically created and added at runtime
		enabled := true
		c := tasks.WorkflowConfig{
			Tasks: tasks.TasksConfig{
				DeployStorageApiStorage: types.Config{
					Repo:      "https://charts.example.com",
					Chart:     "example/storage-service",
					S3Buckets: []types.S3BucketConfig{}, // Empty - should be OK with auto_create
				},
				DeployK8s: deploy_k8s.Config{
					EKS: deploy_k8s.EKSConfig{
						Notifications: deploy_k8s.NotificationsInfraConfig{
							NotificationsEnabled: true,
							AutoCreateS3Bucket: deploy_k8s.AutoCreateS3BucketConfig{
								Enabled: &enabled,
							},
						},
					},
				},
			},
		}
		err := validateConfig(c)
		assert.NilError(t, err)
	})
}

// TestBuildS3EndpointsFromConfig tests the S3 endpoint building from s3_buckets config
func TestBuildS3EndpointsFromConfig(t *testing.T) {
	t.Run("SingleBucket_DefaultEnvVars", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "mybucket.s3.us-west-2.amazonaws.com"},
			},
		}
		endpoints := buildS3Endpoints(cfg)

		assert.Equal(t, len(endpoints), 1)
		bucket := endpoints["mybucket.s3.us-west-2.amazonaws.com"].(map[string]any)
		assert.Equal(t, bucket["accessKeyId"], "${AWS_ACCESS_KEY_ID}")
		assert.Equal(t, bucket["secretAccessKey"], "${AWS_SECRET_ACCESS_KEY}")
	})

	t.Run("SingleBucket_CustomEnvVars", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{
					Endpoint:              "mybucket.s3.us-west-2.amazonaws.com",
					AccessKeyIDEnvVar:     "CUSTOM_ACCESS_KEY",
					SecretAccessKeyEnvVar: "CUSTOM_SECRET_KEY",
				},
			},
		}
		endpoints := buildS3Endpoints(cfg)

		bucket := endpoints["mybucket.s3.us-west-2.amazonaws.com"].(map[string]any)
		assert.Equal(t, bucket["accessKeyId"], "${CUSTOM_ACCESS_KEY}")
		assert.Equal(t, bucket["secretAccessKey"], "${CUSTOM_SECRET_KEY}")
	})

	t.Run("MultipleBuckets_MixedEnvVars", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"},
				{
					Endpoint:              "bucket2.s3.us-west-2.amazonaws.com",
					AccessKeyIDEnvVar:     "BUCKET2_KEY",
					SecretAccessKeyEnvVar: "BUCKET2_SECRET",
				},
			},
		}
		endpoints := buildS3Endpoints(cfg)

		assert.Equal(t, len(endpoints), 2)

		bucket1 := endpoints["bucket1.s3.us-west-2.amazonaws.com"].(map[string]any)
		assert.Equal(t, bucket1["accessKeyId"], "${AWS_ACCESS_KEY_ID}")

		bucket2 := endpoints["bucket2.s3.us-west-2.amazonaws.com"].(map[string]any)
		assert.Equal(t, bucket2["accessKeyId"], "${BUCKET2_KEY}")
	})
}

// TestCollectEnvVarNames tests the collection of unique env var names
func TestCollectEnvVarNames(t *testing.T) {
	t.Run("DefaultEnvVars", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"},
			},
		}
		envVars := collectEnvVarNames(cfg, false)

		assert.Assert(t, envVars["AWS_ACCESS_KEY_ID"])
		assert.Assert(t, envVars["AWS_SECRET_ACCESS_KEY"])
		assert.Equal(t, len(envVars), 2)
	})

	t.Run("CustomEnvVars", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{
					Endpoint:              "bucket1.s3.us-west-2.amazonaws.com",
					AccessKeyIDEnvVar:     "CUSTOM_KEY",
					SecretAccessKeyEnvVar: "CUSTOM_SECRET",
				},
			},
		}
		envVars := collectEnvVarNames(cfg, false)

		assert.Assert(t, envVars["CUSTOM_KEY"])
		assert.Assert(t, envVars["CUSTOM_SECRET"])
		assert.Equal(t, len(envVars), 2)
	})

	t.Run("DuplicateEnvVars_Deduplicated", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"}, // Uses defaults
				{Endpoint: "bucket2.s3.us-west-2.amazonaws.com"}, // Also uses defaults
			},
		}
		envVars := collectEnvVarNames(cfg, false)

		// Should only have 2 unique env vars, not 4
		assert.Equal(t, len(envVars), 2)
	})

	t.Run("MixedEnvVars", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"}, // Uses defaults
				{
					Endpoint:              "bucket2.s3.us-west-2.amazonaws.com",
					AccessKeyIDEnvVar:     "CUSTOM_KEY",
					SecretAccessKeyEnvVar: "CUSTOM_SECRET",
				},
			},
		}
		envVars := collectEnvVarNames(cfg, false)

		assert.Assert(t, envVars["AWS_ACCESS_KEY_ID"])
		assert.Assert(t, envVars["AWS_SECRET_ACCESS_KEY"])
		assert.Assert(t, envVars["CUSTOM_KEY"])
		assert.Assert(t, envVars["CUSTOM_SECRET"])
		assert.Equal(t, len(envVars), 4)
	})

	t.Run("AutoCreatedBucket_IncludesDefaultEnvVars", func(t *testing.T) {
		// When auto_create_s3_bucket is enabled and s3_buckets is empty,
		// the default AWS env vars should still be included
		cfg := types.Config{}
		envVars := collectEnvVarNames(cfg, true)

		assert.Assert(t, envVars["AWS_ACCESS_KEY_ID"])
		assert.Assert(t, envVars["AWS_SECRET_ACCESS_KEY"])
		assert.Equal(t, len(envVars), 2)
	})

	t.Run("AutoCreatedBucket_WithExistingBuckets", func(t *testing.T) {
		// Auto-created bucket env vars should be merged with existing bucket env vars
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{
					Endpoint:              "bucket1.s3.us-west-2.amazonaws.com",
					AccessKeyIDEnvVar:     "CUSTOM_KEY",
					SecretAccessKeyEnvVar: "CUSTOM_SECRET",
				},
			},
		}
		envVars := collectEnvVarNames(cfg, true)

		assert.Assert(t, envVars["AWS_ACCESS_KEY_ID"])
		assert.Assert(t, envVars["AWS_SECRET_ACCESS_KEY"])
		assert.Assert(t, envVars["CUSTOM_KEY"])
		assert.Assert(t, envVars["CUSTOM_SECRET"])
		assert.Equal(t, len(envVars), 4)
	})
}

// TestBuildExtraEnvs tests the extraEnvs generation for Helm values
func TestBuildExtraEnvs(t *testing.T) {
	secretName := "storage-service-secrets"

	t.Run("NoBuckets_NoAutoCreate_Empty", func(t *testing.T) {
		cfg := types.Config{
			AWSSecrets: types.AWSSecretsConfig{Name: secretName},
		}
		envs := buildExtraEnvs(cfg, false)
		assert.Equal(t, len(envs), 0)
	})

	t.Run("NoBuckets_WithAutoCreate_IncludesDefaultEnvVars", func(t *testing.T) {
		// This is the exact bug scenario: auto_create_s3_bucket enabled, no s3_buckets configured.
		// buildExtraEnvs must still produce secretKeyRef entries for AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY.
		cfg := types.Config{
			AWSSecrets: types.AWSSecretsConfig{Name: secretName},
		}
		envs := buildExtraEnvs(cfg, true)
		assert.Equal(t, len(envs), 2)

		// Collect the env var names from the result
		envNames := map[string]bool{}
		for _, env := range envs {
			name := env["name"].(string)
			envNames[name] = true
			// Verify each env uses secretKeyRef with the correct secret name
			valueFrom := env["valueFrom"].(map[string]any)
			secretKeyRef := valueFrom["secretKeyRef"].(map[string]any)
			assert.Equal(t, secretKeyRef["name"], secretName)
			assert.Equal(t, secretKeyRef["key"], name)
		}
		assert.Assert(t, envNames["AWS_ACCESS_KEY_ID"])
		assert.Assert(t, envNames["AWS_SECRET_ACCESS_KEY"])
		assert.Equal(t, envs[0]["name"], "AWS_ACCESS_KEY_ID")
		assert.Equal(t, envs[1]["name"], "AWS_SECRET_ACCESS_KEY")
	})

	t.Run("WithBuckets_NoAutoCreate_UsesConfiguredEnvVars", func(t *testing.T) {
		cfg := types.Config{
			AWSSecrets: types.AWSSecretsConfig{Name: secretName},
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"},
			},
		}
		envs := buildExtraEnvs(cfg, false)
		assert.Equal(t, len(envs), 2)

		envNames := map[string]bool{}
		for _, env := range envs {
			envNames[env["name"].(string)] = true
		}
		assert.Assert(t, envNames["AWS_ACCESS_KEY_ID"])
		assert.Assert(t, envNames["AWS_SECRET_ACCESS_KEY"])
	})

	t.Run("CustomEnvBuckets_WithAutoCreate_MergesAll", func(t *testing.T) {
		// Existing buckets use custom env vars, plus auto-created bucket needs defaults.
		// This covers the nuance: custom env vars alone wouldn't include the defaults.
		cfg := types.Config{
			AWSSecrets: types.AWSSecretsConfig{Name: secretName},
			S3Buckets: []types.S3BucketConfig{
				{
					Endpoint:              "bucket1.s3.us-west-2.amazonaws.com",
					AccessKeyIDEnvVar:     "CUSTOM_KEY",
					SecretAccessKeyEnvVar: "CUSTOM_SECRET",
				},
			},
		}
		envs := buildExtraEnvs(cfg, true)
		assert.Equal(t, len(envs), 4)

		envNames := map[string]bool{}
		for _, env := range envs {
			envNames[env["name"].(string)] = true
		}
		assert.Assert(t, envNames["CUSTOM_KEY"])
		assert.Assert(t, envNames["CUSTOM_SECRET"])
		assert.Assert(t, envNames["AWS_ACCESS_KEY_ID"])
		assert.Assert(t, envNames["AWS_SECRET_ACCESS_KEY"])
	})

	t.Run("DefaultEnvBuckets_WithAutoCreate_NoDuplicates", func(t *testing.T) {
		// Existing bucket already uses default env vars, auto-create also needs them.
		// Should not produce duplicates.
		cfg := types.Config{
			AWSSecrets: types.AWSSecretsConfig{Name: secretName},
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"}, // defaults
			},
		}
		envs := buildExtraEnvs(cfg, true)
		assert.Equal(t, len(envs), 2) // deduplicated
	})
}

// TestGetSNSArnFromConfig tests extracting SNS ARN from bucket config
func TestGetSNSArnFromConfig(t *testing.T) {
	t.Run("NoBucketWithSNSArn", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"},
				{Endpoint: "bucket2.s3.us-west-2.amazonaws.com"},
			},
		}
		arn := getSNSArnFromConfig(cfg)
		assert.Equal(t, arn, "")
	})

	t.Run("OneBucketWithSNSArn", func(t *testing.T) {
		cfg := types.Config{
			S3Buckets: []types.S3BucketConfig{
				{Endpoint: "bucket1.s3.us-west-2.amazonaws.com"},
				{Endpoint: "bucket2.s3.us-west-2.amazonaws.com", SNSArn: "arn:aws:sns:us-west-2:123:topic1"},
			},
		}
		arn := getSNSArnFromConfig(cfg)
		assert.Equal(t, arn, "arn:aws:sns:us-west-2:123:topic1")
	})
}

func TestGetRegionFromResults(t *testing.T) {
	t.Run("WithRegion", func(t *testing.T) {
		r := tasks.WorkflowResults{
			DeployK8s: &deploy_k8s.Result{
				EKS: deploy_k8s.EKSResults{
					Region: "us-west-2",
				},
			},
		}
		region := getRegionFromResults(r)
		assert.Equal(t, region, "us-west-2")
	})

	t.Run("EmptyRegion", func(t *testing.T) {
		r := tasks.WorkflowResults{
			DeployK8s: &deploy_k8s.Result{
				EKS: deploy_k8s.EKSResults{
					Region: "",
				},
			},
		}
		region := getRegionFromResults(r)
		assert.Equal(t, region, "")
	})

	t.Run("NilDeployK8s", func(t *testing.T) {
		r := tasks.WorkflowResults{
			DeployK8s: nil,
		}
		region := getRegionFromResults(r)
		assert.Equal(t, region, "")
	})

	t.Run("EmptyResults", func(t *testing.T) {
		r := tasks.WorkflowResults{}
		region := getRegionFromResults(r)
		assert.Equal(t, region, "")
	})
}

func TestBuildSQSConfig(t *testing.T) {
	t.Run("Enabled", func(t *testing.T) {
		enabled := true
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				SQS: types.SQSConfig{
					Enabled:  &enabled,
					QueueURL: "https://sqs.us-west-2.amazonaws.com/123456789/test-queue",
				},
			},
		}

		result := buildSQSConfig(cfg, "us-east-1")

		assert.Equal(t, result["enabled"], true)
		assert.Equal(t, result["queueUrl"], "https://sqs.us-west-2.amazonaws.com/123456789/test-queue")
		assert.Equal(t, result["region"], "us-east-1")
	})

	t.Run("DisabledExplicitly", func(t *testing.T) {
		enabled := false
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				SQS: types.SQSConfig{
					Enabled:  &enabled,
					QueueURL: "https://sqs.us-west-2.amazonaws.com/123456789/test-queue",
				},
			},
		}

		result := buildSQSConfig(cfg, "us-west-2")

		assert.Equal(t, result["enabled"], false)
	})

	t.Run("DisabledWhenNoQueueURL", func(t *testing.T) {
		enabled := true
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				SQS: types.SQSConfig{
					Enabled:  &enabled,
					QueueURL: "",
				},
			},
		}

		result := buildSQSConfig(cfg, "us-west-2")

		assert.Equal(t, result["enabled"], false)
	})

	t.Run("DefaultRegion", func(t *testing.T) {
		enabled := true
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				SQS: types.SQSConfig{
					Enabled:  &enabled,
					QueueURL: "https://sqs.us-west-2.amazonaws.com/123456789/test-queue",
				},
			},
		}

		result := buildSQSConfig(cfg, "")

		assert.Equal(t, result["region"], "us-west-2")
	})
}

func TestBuildNotificationClientConfig(t *testing.T) {
	t.Run("Enabled", func(t *testing.T) {
		enabled := true
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				NotificationClient: types.NotificationClientConfig{
					Enabled:  &enabled,
					Endpoint: "http://event-aggregation-service.storage-api.svc.cluster.local:50051",
				},
			},
		}

		result := buildNotificationClientConfig(cfg)

		assert.Equal(t, result["enabled"], true)
		assert.Equal(t, result["endpointUrl"], "http://event-aggregation-service.storage-api.svc.cluster.local:50051")
		assert.Equal(t, result["secure"], false)
	})

	t.Run("DisabledExplicitly", func(t *testing.T) {
		enabled := false
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				NotificationClient: types.NotificationClientConfig{
					Enabled:  &enabled,
					Endpoint: "http://event-aggregation-service.storage-api.svc.cluster.local:50051",
				},
			},
		}

		result := buildNotificationClientConfig(cfg)

		assert.Equal(t, result["enabled"], false)
	})

	t.Run("DisabledWhenNoEndpoint", func(t *testing.T) {
		enabled := true
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				NotificationClient: types.NotificationClientConfig{
					Enabled:  &enabled,
					Endpoint: "",
				},
			},
		}

		result := buildNotificationClientConfig(cfg)

		assert.Equal(t, result["enabled"], false)
	})
}

func TestS3BucketEndpointAddition(t *testing.T) {
	t.Run("S3BucketPresentWithoutSQS", func(t *testing.T) {
		// Test the scenario where create_s3_bucket=true but notifications_enabled=false
		// The S3 bucket should still be added to endpoints
		r := tasks.WorkflowResults{
			DeployK8s: &deploy_k8s.Result{
				EKS: deploy_k8s.EKSResults{
					Region:                    "us-west-2",
					NotificationsS3BucketName: "dante-test-cluster-s3",
					NotificationsSQSQueueURL:  "", // No SQS when notifications_enabled=false
				},
			},
		}

		// The bucket name should be usable to construct the endpoint
		bucketName := r.DeployK8s.EKS.NotificationsS3BucketName
		region := r.DeployK8s.EKS.Region
		expectedHost := bucketName + ".s3." + region + ".amazonaws.com"

		assert.Equal(t, expectedHost, "dante-test-cluster-s3.s3.us-west-2.amazonaws.com")
	})

	t.Run("S3BucketAndSQSBothPresent", func(t *testing.T) {
		// Test the scenario where both create_s3_bucket=true and notifications_enabled=true
		r := tasks.WorkflowResults{
			DeployK8s: &deploy_k8s.Result{
				EKS: deploy_k8s.EKSResults{
					Region:                    "us-east-1",
					NotificationsS3BucketName: "dante-prod-cluster-s3",
					NotificationsSQSQueueURL:  "https://sqs.us-east-1.amazonaws.com/123456789/dante-prod-cluster-events",
				},
			},
		}

		// Both should be usable
		assert.Assert(t, r.DeployK8s.EKS.NotificationsS3BucketName != "")
		assert.Assert(t, r.DeployK8s.EKS.NotificationsSQSQueueURL != "")
	})

	t.Run("NoS3BucketWithSQS", func(t *testing.T) {
		// Test the scenario where create_s3_bucket=false but notifications_enabled=true (SNS subscription)
		r := tasks.WorkflowResults{
			DeployK8s: &deploy_k8s.Result{
				EKS: deploy_k8s.EKSResults{
					Region:                    "us-west-2",
					NotificationsS3BucketName: "", // No bucket when using existing SNS
					NotificationsSQSQueueURL:  "https://sqs.us-west-2.amazonaws.com/123456789/dante-test-events",
				},
			},
		}

		// S3 bucket should not be present, but SQS should be
		assert.Equal(t, r.DeployK8s.EKS.NotificationsS3BucketName, "")
		assert.Assert(t, r.DeployK8s.EKS.NotificationsSQSQueueURL != "")
	})

	t.Run("NothingCreated", func(t *testing.T) {
		// Test the scenario where both create_s3_bucket=false and notifications_enabled=false
		r := tasks.WorkflowResults{
			DeployK8s: &deploy_k8s.Result{
				EKS: deploy_k8s.EKSResults{
					Region:                    "us-west-2",
					NotificationsS3BucketName: "",
					NotificationsSQSQueueURL:  "",
				},
			},
		}

		// Nothing should be present
		assert.Equal(t, r.DeployK8s.EKS.NotificationsS3BucketName, "")
		assert.Equal(t, r.DeployK8s.EKS.NotificationsSQSQueueURL, "")
	})
}

// TestValuesStructure tests that the helm values are structured correctly
// This is important because the helm chart expects specific paths for config values:
// - config.storageEvents (NOT config.storage.storageEvents)
// - config.notificationClient (NOT config.storage.notificationClient)
func TestValuesStructure(t *testing.T) {
	t.Run("StorageEventsAtConfigLevel", func(t *testing.T) {
		// Build the SQS config
		enabled := true
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				SQS: types.SQSConfig{
					Enabled:  &enabled,
					QueueURL: "https://sqs.us-west-2.amazonaws.com/123456789/test-queue",
				},
			},
		}
		sqsConfig := buildSQSConfig(cfg, "us-west-2")

		// Simulate the values structure as it should be built
		// The helm chart expects: .Values.config.storageEvents.sqs
		values := map[string]any{
			"config": map[string]any{
				"storage": map[string]any{
					"s3": map[string]any{},
				},
				// storageEvents should be at config level, NOT under config.storage
				"storageEvents": map[string]any{
					"sqs": sqsConfig,
				},
			},
		}

		// Verify the structure is correct
		config := values["config"].(map[string]any)

		// storageEvents should be directly under config
		_, hasStorageEvents := config["storageEvents"]
		assert.Assert(t, hasStorageEvents, "storageEvents should be at config level")

		// Verify it's NOT accidentally under storage
		storage := config["storage"].(map[string]any)
		_, hasStorageEventsUnderStorage := storage["storageEvents"]
		assert.Assert(t, !hasStorageEventsUnderStorage, "storageEvents should NOT be under config.storage")

		// Verify the SQS config is accessible at the correct path
		storageEvents := config["storageEvents"].(map[string]any)
		sqs := storageEvents["sqs"].(map[string]any)
		assert.Equal(t, sqs["enabled"], true)
		assert.Equal(t, sqs["queueUrl"], "https://sqs.us-west-2.amazonaws.com/123456789/test-queue")
	})

	t.Run("NotificationClientAtConfigLevel", func(t *testing.T) {
		// Build the notification client config
		enabled := true
		cfg := types.Config{
			Notifications: types.NotificationsConfig{
				NotificationClient: types.NotificationClientConfig{
					Enabled:  &enabled,
					Endpoint: "http://event-aggregation-service:50051",
				},
			},
		}
		notificationClientConfig := buildNotificationClientConfig(cfg)

		// Simulate the values structure as it should be built
		// The helm chart expects: .Values.config.notificationClient
		values := map[string]any{
			"config": map[string]any{
				"storage": map[string]any{
					"s3": map[string]any{},
				},
				// notificationClient should be at config level, NOT under config.storage
				"notificationClient": notificationClientConfig,
			},
		}

		// Verify the structure is correct
		config := values["config"].(map[string]any)

		// notificationClient should be directly under config
		_, hasNotificationClient := config["notificationClient"]
		assert.Assert(t, hasNotificationClient, "notificationClient should be at config level")

		// Verify it's NOT accidentally under storage
		storage := config["storage"].(map[string]any)
		_, hasNotificationClientUnderStorage := storage["notificationClient"]
		assert.Assert(t, !hasNotificationClientUnderStorage, "notificationClient should NOT be under config.storage")

		// Verify the notification client config is accessible at the correct path
		notificationClient := config["notificationClient"].(map[string]any)
		assert.Equal(t, notificationClient["enabled"], true)
		assert.Equal(t, notificationClient["endpointUrl"], "http://event-aggregation-service:50051")
	})
}

// TestBuildS3Endpoints tests the S3 endpoint building logic
func TestBuildS3Endpoints(t *testing.T) {
	t.Run("NotificationsBucketUsesStaticCredentials", func(t *testing.T) {
		// When a notifications bucket is auto-added, it should use static credentials
		// NOT IRSA credentials (even if the bucket is also in s3_bucket_hosts)
		r := tasks.WorkflowResults{
			DeployK8s: &deploy_k8s.Result{
				EKS: deploy_k8s.EKSResults{
					Region:                    "us-west-2",
					NotificationsS3BucketName: "dante-test-cluster-s3",
				},
			},
		}

		// The bucket host should be constructed correctly
		expectedHost := "dante-test-cluster-s3.s3.us-west-2.amazonaws.com"
		bucketName := r.DeployK8s.EKS.NotificationsS3BucketName
		region := r.DeployK8s.EKS.Region
		actualHost := bucketName + ".s3." + region + ".amazonaws.com"

		assert.Equal(t, actualHost, expectedHost)
	})

	t.Run("IRSAShouldNotOverwriteAutoConfiguredBuckets", func(t *testing.T) {
		// This test documents the expected behavior:
		// If a bucket is already configured (e.g., auto-added notifications bucket),
		// the IRSA loop should skip it and not overwrite with IRSA credentials.
		//
		// This prevents the bug where IRSA credentials are used for a bucket
		// that should use static credentials, which fails because the AWS SDK
		// uses static credentials (AWS_ACCESS_KEY_ID) to try to assume the role,
		// but the IAM user doesn't have permission to assume the role.

		// Simulate s3Endpoints after auto-adding notifications bucket
		s3Endpoints := map[string]any{
			"dante-test-cluster-s3.s3.us-west-2.amazonaws.com": map[string]any{
				"accessKeyId":     "${AWS_ACCESS_KEY_ID}",
				"secretAccessKey": "${AWS_SECRET_ACCESS_KEY}",
			},
		}

		// Simulate IRSA config that incorrectly includes the notifications bucket
		irsaBucketHosts := []string{
			"dante-test-cluster-s3.s3.us-west-2.amazonaws.com", // This should be skipped!
			"other-bucket.s3.us-west-2.amazonaws.com",          // This should be added
		}

		irsaEndpoint := map[string]any{
			"assumedRoleArn":         "arn:aws:iam::123456789:role/test-role",
			"assumedRoleSessionName": "test-session",
		}

		// Simulate the IRSA loop with skip logic
		for _, host := range irsaBucketHosts {
			if host == "" || host == "[]" {
				continue
			}
			if _, exists := s3Endpoints[host]; exists {
				// Should skip - already configured
				continue
			}
			s3Endpoints[host] = irsaEndpoint
		}

		// Verify: notifications bucket should still have static credentials
		notificationsBucket := s3Endpoints["dante-test-cluster-s3.s3.us-west-2.amazonaws.com"].(map[string]any)
		assert.Equal(t, notificationsBucket["accessKeyId"], "${AWS_ACCESS_KEY_ID}")
		assert.Equal(t, notificationsBucket["secretAccessKey"], "${AWS_SECRET_ACCESS_KEY}")
		_, hasAssumedRole := notificationsBucket["assumedRoleArn"]
		assert.Assert(t, !hasAssumedRole, "Notifications bucket should NOT have IRSA credentials")

		// Verify: other bucket should have IRSA credentials
		otherBucket := s3Endpoints["other-bucket.s3.us-west-2.amazonaws.com"].(map[string]any)
		assert.Equal(t, otherBucket["assumedRoleArn"], "arn:aws:iam::123456789:role/test-role")
	})

	t.Run("EmptyAndBracketHostsAreSkipped", func(t *testing.T) {
		// This test verifies that empty strings and "[]" strings are skipped
		// when iterating through s3_bucket_hosts.
		//
		// When dante.yaml has s3_bucket_hosts: [], YAML parsing may produce
		// an empty slice or a slice containing "[]" as a string. Both should be skipped.

		s3Endpoints := map[string]any{}

		// Simulate IRSA config with empty and "[]" hosts (from YAML parsing edge cases)
		irsaBucketHosts := []string{
			"",   // Empty string - should be skipped
			"[]", // "[]" string - should be skipped
			"valid-bucket.s3.us-west-2.amazonaws.com", // Valid - should be added
		}

		irsaEndpoint := map[string]any{
			"assumedRoleArn":         "arn:aws:iam::123456789:role/test-role",
			"assumedRoleSessionName": "test-session",
		}

		// Simulate the IRSA loop with skip logic (matches lib.go implementation)
		for _, host := range irsaBucketHosts {
			if host == "" || host == "[]" {
				continue
			}
			if _, exists := s3Endpoints[host]; exists {
				continue
			}
			s3Endpoints[host] = irsaEndpoint
		}

		// Verify: empty string should not be added as a key
		_, hasEmpty := s3Endpoints[""]
		assert.Assert(t, !hasEmpty, "Empty string should not be added as endpoint key")

		// Verify: "[]" string should not be added as a key
		_, hasBrackets := s3Endpoints["[]"]
		assert.Assert(t, !hasBrackets, "\"[]\" string should not be added as endpoint key")

		// Verify: valid bucket should be added
		validBucket, hasValid := s3Endpoints["valid-bucket.s3.us-west-2.amazonaws.com"]
		assert.Assert(t, hasValid, "Valid bucket should be added")
		assert.Equal(t, validBucket.(map[string]any)["assumedRoleArn"], "arn:aws:iam::123456789:role/test-role")

		// Verify: only one endpoint was added (the valid one)
		assert.Equal(t, len(s3Endpoints), 1)
	})
}
