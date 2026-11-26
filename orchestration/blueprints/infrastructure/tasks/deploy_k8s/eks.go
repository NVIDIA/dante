// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/nvidia/dante/src/dante/pkg/aws"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
)

const (
	EKSIACModule = "k8s_deployment/aws/ovonsm/envs/byoc"
)

// convertRPVMEIPDetails converts Terraform output map to typed RPVMEIPDetail structs
func convertRPVMEIPDetails(input []map[string]any) []types.RPVMEIPDetail {
	result := make([]types.RPVMEIPDetail, 0, len(input))
	for _, item := range input {
		detail := types.RPVMEIPDetail{}
		if v, ok := item["allocation_id"].(string); ok {
			detail.AllocationID = v
		}
		if v, ok := item["public_ip"].(string); ok {
			detail.PublicIP = v
		}
		if v, ok := item["index"].(float64); ok {
			detail.Index = int(v)
		}
		if tags, ok := item["tags"].(map[string]any); ok {
			detail.Tags = make(map[string]string)
			for k, v := range tags {
				if str, ok := v.(string); ok {
					detail.Tags[k] = str
				}
			}
		}
		result = append(result, detail)
	}
	return result
}

// convertSubnetsWithAZ converts Terraform output map to typed SubnetWithAZ structs
func convertSubnetsWithAZ(input []map[string]any) []types.SubnetWithAZ {
	result := make([]types.SubnetWithAZ, 0, len(input))
	for _, item := range input {
		subnet := types.SubnetWithAZ{}
		if v, ok := item["subnet_id"].(string); ok {
			subnet.SubnetID = v
		}
		if v, ok := item["availability_zone"].(string); ok {
			subnet.AvailabilityZone = v
		}
		if v, ok := item["cidr_block"].(string); ok {
			subnet.CIDRBlock = v
		}
		result = append(result, subnet)
	}
	return result
}

func (t Task) validateEKSOptions(conf tasks.WorkflowConfig) {
	if conf.Tasks.DeployK8s.ClusterName == "" {
		log.Suggestion("ClusterName required when deploying EKS cluster", &conf, &conf.Tasks.DeployK8s.ClusterName, "<cluster-name>")
	}
	if !*conf.AWS.AllowEnvCredentials {
		if conf.AWS.Region == "" {
			log.Suggestion("A region is required when deploying to EKS", &conf, &conf.AWS.Region, "<us-west-2, us-east-1>")
		}
		if conf.AWS.AccessKeyID == "" {
			log.Suggestion("AWS Access Key is required for this workflow", &conf, &conf.AWS.AccessKeyID, "<AAAAAAA>")
		}
		if conf.AWS.SecretAccessKey == "" {
			log.Suggestion("AWS Secret Key is required for this workflow", &conf, &conf.AWS.SecretAccessKey, "<BBBBBBB>")
		}
	}
}

type stringOutput struct {
	Sensitive bool   `json:"sensitive"`
	Type      string `json:"type"`
	Value     string `json:"value"`
}

type listOutput struct {
	Sensitive bool     `json:"sensitive"`
	Type      any      `json:"type"` // Can be string or array
	Value     []string `json:"value"`
}

type mapListOutput struct {
	Sensitive bool             `json:"sensitive"`
	Type      any              `json:"type"` // Can be string or array
	Value     []map[string]any `json:"value"`
}

type numberOutput struct {
	Sensitive bool `json:"sensitive"`
	Type      any  `json:"type"`
	Value     any  `json:"value"` // Can be int, float64, or nil
}

type mapStringOutput struct {
	Sensitive bool              `json:"sensitive"`
	Type      any               `json:"type"`
	Value     map[string]string `json:"value"`
}

type eksModuleOutput struct {
	ClusterName                           stringOutput    `json:"cluster_name"`
	Region                                stringOutput    `json:"region"`
	LLSVMOperatorRoleARN                  stringOutput    `json:"lls_vm_operator_role_arn"`
	LLSNLBArn                             stringOutput    `json:"lls_nlb_arn"`
	LLSTargetGroupArn                     stringOutput    `json:"lls_target_group_arn"`
	LoadBalancerControllerRoleARN         stringOutput    `json:"load_balancer_controller_role_arn"`
	RPVMEIPDetails                        mapListOutput   `json:"rpvm_eip_details"`
	RPVMEIPAllocationIDs                  listOutput      `json:"rpvm_eip_allocation_ids"`
	RPVMEIPPublicIPs                      listOutput      `json:"rpvm_eip_public_ips"`
	VpcID                                 stringOutput    `json:"vpc_id"`
	PublicSubnetIDs                       listOutput      `json:"public_subnet_ids"`
	PrivateSubnetIDs                      listOutput      `json:"private_subnet_ids"`
	PublicSubnetsWithAZs                  mapListOutput   `json:"public_subnets_with_azs"`
	PrivateSubnetsWithAZs                 mapListOutput   `json:"private_subnets_with_azs"`
	NodeGroupCapacityReservationGroupARNs mapStringOutput `json:"node_group_capacity_reservation_group_arns"`

	// Storage service IAM roles
	StorageBaseRoleARN                  stringOutput `json:"storage_base_role_arn"`
	StorageAccessRoleARN                stringOutput `json:"storage_access_role_arn"`
	StorageAccessRoleMaxSessionDuration numberOutput `json:"storage_access_role_max_session_duration"`
	StorageExternalID                   stringOutput `json:"storage_external_id"`

	// Notification infrastructure
	NotificationsSQSQueueURL  stringOutput `json:"notifications_sqs_queue_url"`
	NotificationsSQSQueueARN  stringOutput `json:"notifications_sqs_queue_arn"`
	NotificationsSQSQueueName stringOutput `json:"notifications_sqs_queue_name"`
	NotificationsS3BucketName stringOutput `json:"notifications_s3_bucket_name"`
	NotificationsS3BucketARN  stringOutput `json:"notifications_s3_bucket_arn"`
}

type nodeGroup struct {
	InstanceType                string            `json:"instance_type"`
	DesiredCapacity             int               `json:"desired_capacity"`
	MaxCapacity                 int               `json:"max_capacity"`
	MinCapacity                 int               `json:"min_capacity"`
	CapacityReservationGroupARN string            `json:"capacity_reservation_group_arn,omitempty"`
	Labels                      map[string]string `json:"labels"`
	Taints                      []nodeGroupTaint  `json:"taints"`
}

type nodeGroupTaint struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Effect string `json:"effect"`
}

func migNodePoolsEnabled(nodeGroups map[string]types.NodeGroup) bool {
	for _, g := range nodeGroups {
		if g.MIGEnabledValue() {
			return true
		}
	}
	return false
}

func firstMIGNodePoolName(nodeGroups map[string]types.NodeGroup) string {
	names := make([]string, 0, len(nodeGroups))
	for name, g := range nodeGroups {
		if g.MIGEnabledValue() {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return names[0]
}

func castNodeGroupTaints(input []types.NodeGroupTaint) []nodeGroupTaint {
	out := make([]nodeGroupTaint, len(input))
	for i, taint := range input {
		out[i] = nodeGroupTaint{
			Key:    taint.Key,
			Value:  taint.Value,
			Effect: taint.Effect,
		}
	}
	return out
}

func castNodeGroups(input map[string]types.NodeGroup) map[string]nodeGroup {
	out := make(map[string]nodeGroup, len(input))
	for name, group := range input {
		out[name] = nodeGroup{
			InstanceType:                group.InstanceType,
			DesiredCapacity:             group.DesiredCapacity,
			MaxCapacity:                 group.MaxCapacity,
			MinCapacity:                 group.MinCapacity,
			CapacityReservationGroupARN: group.CapacityReservationGroupARN,
			Labels:                      group.Labels,
			Taints:                      castNodeGroupTaints(group.Taints),
		}
	}
	return out
}

func (t Task) applyMIGLabelsToNodeGroups(nodeGroups map[string]types.NodeGroup) {
	for name, g := range nodeGroups {
		if !g.MIGEnabledValue() {
			continue
		}
		if g.Labels == nil {
			g.Labels = map[string]string{}
		}
		g.Labels["workload-type"] = "mig"
		g.Labels["nvidia.com/gpu"] = "true"
		if _, ok := g.Labels["node-type"]; !ok {
			g.Labels["node-type"] = "gpu"
		}
		if _, ok := g.Labels["node-group"]; !ok {
			g.Labels["node-group"] = name
		}
		// Selects device-plugin ConfigMap entry; must match deploy-gpu-operator.mig.<pool> key (see configureEKSMIGValues).
		g.Labels["nvidia.com/device-plugin.config"] = name
		nodeGroups[name] = g
		log.Notice("MIG node pool labels applied",
			"pool", name,
			"workload-type", "mig",
			"node-group", g.Labels["node-group"],
			"device-plugin.config", name)
	}
}

func (t Task) resolveNodeGroups() map[string]types.NodeGroup {
	if len(t.conf.EKS.NodeGroups) > 0 {
		return t.conf.EKS.NodeGroups
	}

	return map[string]types.NodeGroup{
		"compute": {
			InstanceType:    "m5.8xlarge",
			DesiredCapacity: t.conf.ComputeNodes,
			MaxCapacity:     t.conf.ComputeNodes,
			MinCapacity:     t.conf.ComputeNodes,
			Labels: map[string]string{
				"node-type": "compute",
			},
		},
		"gpu": {
			InstanceType:    "g6e.4xlarge",
			DesiredCapacity: t.conf.GPUNodes,
			MaxCapacity:     t.conf.GPUNodes,
			MinCapacity:     t.conf.GPUNodes,
			Labels: map[string]string{
				"node-type":      "gpu",
				"nvidia.com/gpu": "true",
			},
		},
	}
}

func (t Task) deployEKS(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	r.DeployK8s = &types.Result{}
	configNodeGroups := t.resolveNodeGroups()
	t.applyMIGLabelsToNodeGroups(configNodeGroups)
	tfNodeGroups := castNodeGroups(configNodeGroups)
	r.DeployK8s.EKS.NodeGroups = configNodeGroups

	aws.NewClient(t.clients.AWS)
	tc, err := tofu.NewClient(t.clients.Tofu)
	if err != nil {
		return r, fmt.Errorf("failed to init tofu for deploy eks: %w", err)
	}
	err = tc.Init(tofu.InitRequest{
		Module: EKSIACModule,
	})
	if err != nil {
		log.Notice("Failed: Init tofu for EKS")
		return r, fmt.Errorf("failed to init tofu for EKS: %w", err)
	}
	log.Notice("OK: Init tofu for EKS")

	// Perform the deployment!
	if !t.conf.SkipApply {
		log.Info("deploying stack with node pool options", "node_pool", tfNodeGroups)

		args := map[string]any{
			"cluster_name":   t.conf.ClusterName,
			"s3_bucket_name": fmt.Sprintf("%s-avsim-results", t.conf.ClusterName),
			"region":         t.clients.AWS.Region,
			"node_pools":     tfNodeGroups,
		}

		// Allow configuring CloudWatch Observability via dante.yaml (defaults to true if unset)
		enableCW := true
		if t.conf.EKS.EnableCloudWatchObservability != nil {
			enableCW = *t.conf.EKS.EnableCloudWatchObservability
		}
		args["enable_cloudwatch_observability"] = enableCW

		// LLS VM Operator Policy
		enableLLS := false
		if t.conf.EKS.EnableLLSVMOperatorPolicy != nil {
			log.Info("enabling lls vm operator policy")
			enableLLS = *t.conf.EKS.EnableLLSVMOperatorPolicy
		}
		args["enable_lls_vm_operator_policy"] = enableLLS
		// Automatically allow PassRole on node role when LLS VM operator is enabled
		args["lls_allow_passrole_on_node_role"] = enableLLS

		// Enable LLS Network Load Balancer if requested
		enableLLSNLB := false
		if t.conf.EKS.EnableLLSLoadBalancer != nil {
			enableLLSNLB = *t.conf.EKS.EnableLLSLoadBalancer
			log.Info("enabling lls network load balancer", "enabled", enableLLSNLB)
		}
		args["deploy_lls_nlb"] = enableLLSNLB

		// Allow configuring EBS CSI driver via dante.yaml (defaults to true if unset)
		enableEBS := true
		if t.conf.EKS.EnableEBSCsiDriver != nil {
			enableEBS = *t.conf.EKS.EnableEBSCsiDriver
		}
		args["enable_ebs_csi_driver"] = enableEBS

		// Enable VPC Flow Logs if requested
		if t.conf.EKS.EnableFlowLogs != nil {
			args["enable_flow_logs"] = *t.conf.EKS.EnableFlowLogs
		}

		// Add availability zones if specified
		if len(t.conf.EKS.AvailabilityZones) > 0 {
			args["availability_zones"] = t.conf.EKS.AvailabilityZones
		}

		// Add cluster version if specified
		if t.conf.EKS.ClusterVersion != "" {
			args["cluster_version"] = t.conf.EKS.ClusterVersion
		}

		// Add node AMI ID if specified, but only if valid in this region; otherwise let Terraform discover
		if t.conf.EKS.NodeAMIId != "" {
			ok, err := aws.AMIExistsInRegion(context.Background(), t.clients.AWS.Region, t.conf.EKS.NodeAMIId)
			if err != nil {
				return r, fmt.Errorf("failed to validate AMI in region %s: %w", t.clients.AWS.Region, err)
			}
			if ok {
				args["node_ami_id"] = t.conf.EKS.NodeAMIId
			} else {
				log.Warn(fmt.Sprintf("Provided node_ami_id %s is not available in region %s; falling back to Terraform's EKS-optimized AMI lookup", t.conf.EKS.NodeAMIId, t.clients.AWS.Region))
			}
		}

		// Add instance type overrides if specified
		if t.conf.EKS.ComputeInstanceType != "" {
			args["compute_instance_type_override"] = t.conf.EKS.ComputeInstanceType
		}
		if t.conf.EKS.GPUInstanceType != "" {
			args["gpu_instance_type_override"] = t.conf.EKS.GPUInstanceType
		}
		// Allow configuring S3 bucket creation for AVSIM via dante.yaml (defaults to true if not set)
		if t.conf.EKS.EnableAvsimS3Bucket != nil {
			args["create_s3_buckets"] = *t.conf.EKS.EnableAvsimS3Bucket
		}

		// RPVM node group configuration (defaults to true if not specified)
		enableRPVM := t.conf.EKS.EnableRPVMNodes == nil || *t.conf.EKS.EnableRPVMNodes
		if enableRPVM {
			args["enable_rpvm_nodes"] = true
			// Always set desired, min, and max to the same value to ensure EIP count matches node count
			rpvmCount := t.conf.EKS.RPVMNodeCount
			args["rpvm_node_group_desired_capacity"] = rpvmCount
			args["rpvm_node_group_min_capacity"] = rpvmCount
			args["rpvm_node_group_max_capacity"] = rpvmCount

			if t.conf.EKS.RPVMInstanceType != "" {
				args["rpvm_node_group_instance_type"] = t.conf.EKS.RPVMInstanceType
			}
			log.Info("RPVM node group enabled", "count", rpvmCount, "instance_type", t.conf.EKS.RPVMInstanceType)
		} else {
			args["enable_rpvm_nodes"] = false
		}

		// Autoscaling: pass options to Terraform when eks.autoscaling is set.
		if t.conf.EKS.Autoscaling.Enabled != nil {
			a := t.conf.EKS.Autoscaling
			enableAS := true
			if a.Enabled != nil {
				enableAS = *a.Enabled
			}
			args["enable_autoscaling"] = enableAS
			args["autoscaling_cooldown_period"] = a.CooldownSec
			args["autoscaling_scale_up_threshold"] = a.ScaleUpThreshold
			args["autoscaling_scale_down_threshold"] = a.ScaleDownThreshold
			args["enable_spot_instances"] = a.EnableSpotInstances
			args["spot_instance_percentage"] = a.SpotInstancePct
			args["autoscaling_polling_interval"] = a.PollingIntervalSec
			args["gpu_autoscaling_enabled"] = a.GPUEnabled
			args["gpu_autoscaling_min_nodes"] = a.GPUMinNodes
			args["gpu_autoscaling_max_nodes"] = a.GPUMaxNodes
			args["compute_autoscaling_enabled"] = a.ComputeEnabled
			args["compute_autoscaling_min_nodes"] = a.ComputeMinNodes
			args["compute_autoscaling_max_nodes"] = a.ComputeMaxNodes
			args["autoscaling_metrics"] = a.Metrics
			args["enable_predictive_scaling"] = a.EnablePredictiveScaling
			args["predictive_scaling_forecast_days"] = a.PredictiveScalingDays
			if a.NotificationTopicARN != "" {
				args["autoscaling_notification_topic"] = a.NotificationTopicARN
			}
			args["enable_autoscaling_alerts"] = a.EnableAlerts
			log.Info("EKS autoscaling configured", "enabled", enableAS)
		}

		// Storage service IAM roles configuration
		if t.conf.EKS.StorageEnabled != nil && *t.conf.EKS.StorageEnabled {
			storageConfig := map[string]any{
				"enabled":                          true,
				"namespace":                        "storage-api",
				"service_account_name":             "storage-service",
				"access_role_max_session_duration": 7200,
				"external_id":                      "",
				"s3_bucket_arns":                   []string{},
			}
			if t.conf.EKS.StorageNamespace != "" {
				storageConfig["namespace"] = t.conf.EKS.StorageNamespace
			}
			if t.conf.EKS.StorageServiceAccountName != "" {
				storageConfig["service_account_name"] = t.conf.EKS.StorageServiceAccountName
			}
			if t.conf.EKS.StorageAccessRoleMaxSessionDuration > 0 {
				storageConfig["access_role_max_session_duration"] = t.conf.EKS.StorageAccessRoleMaxSessionDuration
			}
			if t.conf.EKS.StorageExternalID != "" {
				storageConfig["external_id"] = t.conf.EKS.StorageExternalID
			}
			if len(t.conf.EKS.StorageS3BucketARNs) > 0 {
				storageConfig["s3_bucket_arns"] = t.conf.EKS.StorageS3BucketARNs
			}
			args["storage"] = storageConfig
			log.Info("Storage service IAM roles enabled",
				"namespace", storageConfig["namespace"],
				"service_account", storageConfig["service_account_name"],
				"max_session_duration", storageConfig["access_role_max_session_duration"])
		}

		// Notification infrastructure configuration
		// Check if auto_create_s3_bucket is enabled
		autoCreateEnabled := t.conf.EKS.Notifications.AutoCreateS3Bucket.Enabled != nil &&
			*t.conf.EKS.Notifications.AutoCreateS3Bucket.Enabled

		// Pass config if either S3 bucket creation or notifications are enabled
		if autoCreateEnabled || t.conf.EKS.Notifications.NotificationsEnabled {
			// Determine bucket name prefix (use default if empty)
			namePrefix := t.conf.EKS.Notifications.AutoCreateS3Bucket.NamePrefix
			if namePrefix == "" {
				namePrefix = "dante-"
			}

			// Get SNS ARN from storage-api-storage s3_buckets configuration
			existingSNSArn := ""
			if t.conf.EKS.Notifications.NotificationsEnabled && !autoCreateEnabled {
				// Read SNS ARN from storage-api-storage config
				for _, bucket := range t.workflowConf.Tasks.DeployStorageApiStorage.S3Buckets {
					if bucket.SNSArn != "" {
						existingSNSArn = bucket.SNSArn
						break
					}
				}
				if existingSNSArn != "" {
					log.Info("Using SNS ARN from storage-api-storage s3_buckets configuration", "arn", existingSNSArn)
				}
			}

			notificationsConfig := map[string]any{
				"create_s3_bucket":       autoCreateEnabled,
				"notifications_enabled":  t.conf.EKS.Notifications.NotificationsEnabled,
				"existing_sns_topic_arn": existingSNSArn,
				"bucket_name_prefix":     namePrefix,
			}
			args["notifications"] = notificationsConfig
			log.Info("Notification infrastructure configuration",
				"auto_create_s3_bucket", autoCreateEnabled,
				"bucket_name_prefix", namePrefix,
				"notifications_enabled", t.conf.EKS.Notifications.NotificationsEnabled,
				"existing_sns_arn", existingSNSArn)
		}

		req := tofu.ApplyRequest{
			Module: EKSIACModule,
			Args:   args,
		}
		err = tc.Apply(req)
		if err != nil {
			log.Notice("Failed: Apply tofu for EKS")
			return r, fmt.Errorf("failed to apply tofu for EKS: %w", err)
		}
		log.Notice("OK: Apply tofu for EKS")
	} else {
		log.Warn("Skipping terraform apply - no promises cluster is healthy!")
	}

	out, err := tc.Output(tofu.OutputRequest{
		Module: EKSIACModule,
	})
	if err != nil {
		return r, err
	}

	os := eksModuleOutput{}
	err = json.Unmarshal(out, &os)
	if err != nil {
		return r, fmt.Errorf("failed to unmarshal output from eks module: %w", err)
	}
	log.Debug(fmt.Sprintf("Loaded output from eks module: %+v", os))

	r.DeployK8s.ClusterName = os.ClusterName.Value
	r.DeployK8s.EKS.Region = os.Region.Value
	r.DeployK8s.EKS.LoadBalancerControllerRoleARN = os.LoadBalancerControllerRoleARN.Value
	r.DeployK8s.EKS.RPVMEIPDetails = convertRPVMEIPDetails(os.RPVMEIPDetails.Value)
	r.DeployK8s.EKS.RPVMEIPAllocationIDs = os.RPVMEIPAllocationIDs.Value
	r.DeployK8s.EKS.RPVMEIPPublicIPs = os.RPVMEIPPublicIPs.Value
	r.DeployK8s.EKS.VpcID = os.VpcID.Value
	r.DeployK8s.EKS.PublicSubnetIDs = os.PublicSubnetIDs.Value
	r.DeployK8s.EKS.PrivateSubnetIDs = os.PrivateSubnetIDs.Value
	r.DeployK8s.EKS.PublicSubnetsWithAZs = convertSubnetsWithAZ(os.PublicSubnetsWithAZs.Value)
	r.DeployK8s.EKS.PrivateSubnetsWithAZs = convertSubnetsWithAZ(os.PrivateSubnetsWithAZs.Value)
	if len(os.NodeGroupCapacityReservationGroupARNs.Value) > 0 {
		for name, groupARN := range os.NodeGroupCapacityReservationGroupARNs.Value {
			group := r.DeployK8s.EKS.NodeGroups[name]
			group.CapacityReservationGroupARN = groupARN
			r.DeployK8s.EKS.NodeGroups[name] = group
		}
	}

	log.Debug("Loaded AWS Load Balancer Controller role ARN from Terraform",
		"role_arn", r.DeployK8s.EKS.LoadBalancerControllerRoleARN,
		"is_empty", r.DeployK8s.EKS.LoadBalancerControllerRoleARN == "")

	log.Info("Loaded VPC and subnet information",
		"vpc_id", r.DeployK8s.EKS.VpcID,
		"public_subnets", len(r.DeployK8s.EKS.PublicSubnetIDs),
		"private_subnets", len(r.DeployK8s.EKS.PrivateSubnetIDs))

	// Log subnet details with availability zones
	for _, subnet := range r.DeployK8s.EKS.PublicSubnetsWithAZs {
		log.Debug("Public subnet", "subnet_id", subnet.SubnetID, "az", subnet.AvailabilityZone, "cidr", subnet.CIDRBlock)
	}
	for _, subnet := range r.DeployK8s.EKS.PrivateSubnetsWithAZs {
		log.Debug("Private subnet", "subnet_id", subnet.SubnetID, "az", subnet.AvailabilityZone, "cidr", subnet.CIDRBlock)
	}

	// LLS specific options, if enabled
	r.DeployK8s.EKS.GVORoleARN = os.LLSVMOperatorRoleARN.Value
	r.DeployK8s.EKS.LLSNLBArn = os.LLSNLBArn.Value
	r.DeployK8s.EKS.LLSTargetGroupArn = os.LLSTargetGroupArn.Value

	// Storage service IAM roles (if enabled)
	r.DeployK8s.EKS.StorageBaseRoleARN = os.StorageBaseRoleARN.Value
	r.DeployK8s.EKS.StorageAccessRoleARN = os.StorageAccessRoleARN.Value
	r.DeployK8s.EKS.StorageExternalID = os.StorageExternalID.Value
	// Parse max session duration (can be nil, int, or float64)
	if os.StorageAccessRoleMaxSessionDuration.Value != nil {
		switch v := os.StorageAccessRoleMaxSessionDuration.Value.(type) {
		case float64:
			r.DeployK8s.EKS.StorageAccessRoleMaxSessionDuration = int(v)
		case int:
			r.DeployK8s.EKS.StorageAccessRoleMaxSessionDuration = v
		}
	}
	if r.DeployK8s.EKS.StorageBaseRoleARN != "" {
		log.Info("Loaded storage service IAM roles",
			"base_role_arn", r.DeployK8s.EKS.StorageBaseRoleARN,
			"access_role_arn", r.DeployK8s.EKS.StorageAccessRoleARN,
			"max_session_duration", r.DeployK8s.EKS.StorageAccessRoleMaxSessionDuration)
	}

	mig := migNodePoolsEnabled(configNodeGroups)
	r.DeployK8s.EKS.MIGEnabled = &mig
	r.DeployK8s.EKS.MIGPoolName = firstMIGNodePoolName(configNodeGroups)
	r.DeployK8s.EKS.MIGInstanceType = ""
	r.DeployK8s.EKS.MIGGPUInstanceProfile = ""
	r.DeployK8s.EKS.MIGStrategy = ""
	r.DeployK8s.EKS.MIGDriverVersion = ""
	if r.DeployK8s.EKS.MIGEnabledValue() {
		log.Notice("EKS MIG node pools present (configure profiles in tasks.deploy-gpu-operator.mig)",
			"first_pool", r.DeployK8s.EKS.MIGPoolName)
	}

	// Notification infrastructure (if enabled)
	r.DeployK8s.EKS.NotificationsSQSQueueURL = os.NotificationsSQSQueueURL.Value
	r.DeployK8s.EKS.NotificationsSQSQueueARN = os.NotificationsSQSQueueARN.Value
	r.DeployK8s.EKS.NotificationsSQSQueueName = os.NotificationsSQSQueueName.Value
	r.DeployK8s.EKS.NotificationsS3BucketName = os.NotificationsS3BucketName.Value
	r.DeployK8s.EKS.NotificationsS3BucketARN = os.NotificationsS3BucketARN.Value
	if r.DeployK8s.EKS.NotificationsSQSQueueURL != "" || r.DeployK8s.EKS.NotificationsS3BucketName != "" {
		log.Info("Loaded notification infrastructure",
			"sqs_queue_url", r.DeployK8s.EKS.NotificationsSQSQueueURL,
			"sqs_queue_arn", r.DeployK8s.EKS.NotificationsSQSQueueARN,
			"s3_bucket_name", r.DeployK8s.EKS.NotificationsS3BucketName)
	}

	// Log RPVM EIP details if enabled
	if len(r.DeployK8s.EKS.RPVMEIPPublicIPs) > 0 {
		log.Info("RPVM EIPs allocated", "count", len(r.DeployK8s.EKS.RPVMEIPPublicIPs))
		for i, ip := range r.DeployK8s.EKS.RPVMEIPPublicIPs {
			log.Info("RPVM EIP", "index", i+1, "public_ip", ip)
		}
	}

	// Note: AWS Load Balancer Controller installation moved to lib.go
	// after get-kube-config task runs, because it needs r.GetKubeConfig

	return r, nil
}
