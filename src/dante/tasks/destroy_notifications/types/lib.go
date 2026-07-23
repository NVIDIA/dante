// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_notifications

// Result contains the outputs from destroying the notification services stack
type Result struct{}

// Config defines configuration for destroying the notification services stack
type Config struct {
	Skip      bool   `yaml:"skip" default:"false" helptext:"Skip notification services destruction"`
	Namespace string `yaml:"namespace" default:"storage-api" helptext:"Namespace where notification services are deployed"`

	// Helm release names for each component
	RabbitMQReleaseName         string `yaml:"rabbitmq_release_name" default:"rabbitmq" helptext:"Helm release name for RabbitMQ"`
	EventAggregationReleaseName string `yaml:"event_aggregation_release_name" default:"storage-api-event-aggregation-service" helptext:"Helm release name for event-aggregation-service"`
	EventConsumerReleaseName    string `yaml:"event_consumer_release_name" default:"storage-api-event-consumer-service" helptext:"Helm release name for event-consumer-service"`

	// Whether to delete secrets
	DeleteSecrets bool `yaml:"delete_secrets" default:"true" helptext:"Delete notification-related secrets (event-aggregation-env, event-consumer-env)"`
}
