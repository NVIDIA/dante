// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_notifications

// Result contains the outputs from deploying the notification services stack
type Result struct {
	RabbitMQHost                    string `json:"rabbitmq_host"`
	RabbitMQPort                    int    `json:"rabbitmq_port"`
	EventAggregationServiceGRPCHost string `json:"event_aggregation_service_grpc_host"`
	EventAggregationServiceGRPCPort int    `json:"event_aggregation_service_grpc_port"`
	EventAggregationServiceRESTHost string `json:"event_aggregation_service_rest_host"`
	EventAggregationServiceRESTPort int    `json:"event_aggregation_service_rest_port"`
	EventConsumerServiceGRPCHost    string `json:"event_consumer_service_grpc_host"`
	EventConsumerServiceGRPCPort    int    `json:"event_consumer_service_grpc_port"`
	EventConsumerServiceRESTHost    string `json:"event_consumer_service_rest_host"`
	EventConsumerServiceRESTPort    int    `json:"event_consumer_service_rest_port"`
}

// Config defines configuration for deploying the notification services stack
// (RabbitMQ, event-aggregation-service, event-consumer-service)
type Config struct {
	Enabled   *bool  `yaml:"enabled" default:"false" helptext:"Enable notification services deployment (opt-in, default false if not specified)"`
	Namespace string `yaml:"namespace" default:"storage-api" helptext:"Namespace to deploy into"`
	WorkDir   string `yaml:"work_dir" default:"notifications-workspace" path:"true" helptext:"Scratch directory for helm charts and values"`

	Repo         string `yaml:"repo" default:"" helptext:"Helm repository URL for notification service charts"`
	NGCRepoToken string `yaml:"ngc_repo_token" helptext:"NGC API token for authenticating with Helm repository. If empty, uses global NGC.APIKey"`

	RegistrySecret RegistrySecretConfig `yaml:"registry_secret" helptext:"Docker registry secret configuration for pulling container images"`

	RabbitMQ         RabbitMQConfig         `yaml:"rabbitmq" helptext:"RabbitMQ configuration"`
	EventAggregation EventAggregationConfig `yaml:"event_aggregation" helptext:"Event Aggregation Service configuration"`
	EventConsumer    EventConsumerConfig    `yaml:"event_consumer" helptext:"Event Consumer Service configuration"`
}

// RegistrySecretConfig configures the docker-registry secret for pulling images from nvcr.io
type RegistrySecretConfig struct {
	Enabled  bool   `yaml:"enabled" default:"true" helptext:"Enable registry secret creation"`
	Name     string `yaml:"name" default:"regcred" helptext:"Name of the registry secret"`
	Server   string `yaml:"server" default:"nvcr.io" helptext:"Docker registry server"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Registry username"`
}

// RabbitMQConfig configures the RabbitMQ deployment
type RabbitMQConfig struct {
	Chart                 string         `yaml:"chart" default:"" helptext:"User-supplied Helm chart reference"`
	ChartVersion          string         `yaml:"chart_version" default:"99.3.0" helptext:"RabbitMQ Helm chart version"`
	ImageTag              string         `yaml:"image_tag" default:"4.1.3-debian-12-r1" helptext:"RabbitMQ container image tag"`
	ImageRepositoryPrefix string         `yaml:"image_repository_prefix" default:"" helptext:"Repository prefix for the RabbitMQ image"`
	ReleaseName           string         `yaml:"release_name" default:"rabbitmq" helptext:"Helm release name"`
	Username              string         `yaml:"username" default:"admin" helptext:"RabbitMQ admin username"`
	Password              string         `yaml:"password" default:"" helptext:"RabbitMQ admin password"`
	ErlangCookie          string         `yaml:"erlang_cookie" default:"" helptext:"RabbitMQ Erlang cookie for cluster authentication"`
	Values                map[string]any `yaml:"values" helptext:"Additional Helm values to merge"`
}

// EventAggregationConfig configures the event-aggregation-service deployment
type EventAggregationConfig struct {
	Chart        string         `yaml:"chart" default:"" helptext:"User-supplied Helm chart reference"`
	ChartVersion string         `yaml:"chart_version" helptext:"Chart version to pin (empty = latest)"`
	ReleaseName  string         `yaml:"release_name" default:"storage-api-event-aggregation-service" helptext:"Helm release name"`
	GRPCPort     int            `yaml:"grpc_port" default:"50051" helptext:"gRPC service port"`
	RESTPort     int            `yaml:"rest_port" default:"8000" helptext:"REST API service port"`
	Values       map[string]any `yaml:"values" helptext:"Additional Helm values to merge"`
}

// EventConsumerConfig configures the event-consumer-service deployment
type EventConsumerConfig struct {
	Chart        string         `yaml:"chart" default:"" helptext:"User-supplied Helm chart reference"`
	ChartVersion string         `yaml:"chart_version" helptext:"Chart version to pin (empty = latest)"`
	ReleaseName  string         `yaml:"release_name" default:"storage-api-event-consumer-service" helptext:"Helm release name"`
	GRPCPort     int            `yaml:"grpc_port" default:"50051" helptext:"gRPC service port"`
	RESTPort     int            `yaml:"rest_port" default:"8000" helptext:"REST API service port"`
	Values       map[string]any `yaml:"values" helptext:"Additional Helm values to merge"`
}
