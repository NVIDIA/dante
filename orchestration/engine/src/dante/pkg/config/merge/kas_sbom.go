// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package merge

import "io"

const kasSBOMMergeTag = "merge_kas_sbom"

type kasSBOMInput struct {
	Version     string `yaml:"version" merge_kas_sbom:"metadata.kas-sbom/version"`
	GeneratedAt string `yaml:"generated_at" merge_kas_sbom:"metadata.kas-sbom/generated_at"`

	NVCFSelfManagedStack kasSBOMNVCFSelfManagedStack `yaml:"nvcf-self-managed-stack"`
	Caches               kasSBOMCaches               `yaml:"caches"`
	LLS                  kasSBOMLLS                  `yaml:"lls"`
	StorageAPI           kasSBOMStorageAPI           `yaml:"storage-api"`
	UCC                  kasSBOMUCC                  `yaml:"ucc"`
	DDCS                 kasSBOMDDCS                 `yaml:"ddcs"`
}

type kasSBOMNVCFSelfManagedStack struct {
	AdminTokenIssuerProxy string `yaml:"admin-token-issuer-proxy" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/admin-token-issuer-proxy"`
	AlpineK8s             string `yaml:"alpine-k8s" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/alpine-k8s"`
	BitnamiCassandra      string `yaml:"bitnami-cassandra" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/bitnami-cassandra"`
	ByooOtelCollector     string `yaml:"byoo-otel-collector" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/byoo-otel-collector"`
	EssAgent              string `yaml:"ess-agent" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/ess-agent"`
	EssAPI                string `yaml:"ess-api" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/ess-api"`

	HelmAdminTokenIssuerProxy string `yaml:"helm-admin-token-issuer-proxy" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.admin_token_issuer_proxy.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-admin-token-issuer-proxy"`
	HelmNvcfAPI               string `yaml:"helm-nvcf-api" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.api.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-api"`
	HelmNvcfAPIKeys           string `yaml:"helm-nvcf-api-keys" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.apikeys.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-api-keys"`
	HelmNvcfCassandra         string `yaml:"helm-nvcf-cassandra" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.cassandra.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-cassandra"`
	HelmNvcfEssAPI            string `yaml:"helm-nvcf-ess-api" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.ess.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-ess-api"`
	HelmNvcfGrpcProxy         string `yaml:"helm-nvcf-grpc-proxy" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.grpcproxy.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-grpc-proxy"`
	HelmNvcfInvocation        string `yaml:"helm-nvcf-invocation-service" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.invocation.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-invocation-service"`
	HelmNvcfNats              string `yaml:"helm-nvcf-nats" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.nats.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-nats"`
	HelmNvcfNotary            string `yaml:"helm-nvcf-notary-service" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.notary.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-notary-service"`
	HelmNvcfOpenbao           string `yaml:"helm-nvcf-openbao-server" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.openbao.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-openbao-server"`
	HelmNvcfSIS               string `yaml:"helm-nvcf-sis" merge_kas_sbom:"tasks.deploy-nvcf-control-plane.charts.sis.chart_config.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-sis"`
	HelmNvcfStateMetrics      string `yaml:"helm-nvcf-state-metrics" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/helm-nvcf-state-metrics"`
	HelmReval                 string `yaml:"helm-reval" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/helm-reval"`

	LoadTesterSupreme        string `yaml:"load_tester_supreme" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/load_tester_supreme"`
	NatsBox                  string `yaml:"nats-box" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nats-box"`
	NatsServer               string `yaml:"nats-server" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nats-server"`
	NatsServerConfigReloader string `yaml:"nats-server-config-reloader" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nats-server-config-reloader"`
	NotaryService            string `yaml:"notary-service" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/notary-service"`
	NVAPIKeys                string `yaml:"nv-api-keys" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nv-api-keys"`

	NVCA             string `yaml:"nvca" merge_kas_sbom:"tasks.deploy-nvca-operator.values.nvcaImage.tag;metadata.kas-sbom/nvcf-self-managed-stack/nvca"`
	HelmNvcaOperator string `yaml:"helm-nvca-operator" merge_kas_sbom:"tasks.deploy-nvca-operator.version;metadata.kas-sbom/nvcf-self-managed-stack/helm-nvca-operator"`
	NvcaOperator     string `yaml:"nvca-operator" merge_kas_sbom:"tasks.deploy-nvca-operator.values.image.tag;metadata.kas-sbom/nvcf-self-managed-stack/nvca-operator"`

	NvcfCassandraMigrations string `yaml:"nvcf-cassandra-migrations" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf-cassandra-migrations"`
	NvcfGatewayRoutes       string `yaml:"nvcf-gateway-routes" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf-gateway-routes"`
	NvcfGrpcProxy           string `yaml:"nvcf-grpc-proxy" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf-grpc-proxy"`
	NvcfImageCredHelper     string `yaml:"nvcf-image-credential-helper" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf-image-credential-helper"`
	NvcfInvocationService   string `yaml:"nvcf-invocation-service" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf-invocation-service"`
	NvcfOpenbao             string `yaml:"nvcf-openbao" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf-openbao"`
	NvcfOpenbaoMigrations   string `yaml:"nvcf-openbao-migrations" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf-openbao-migrations"`
	NvcfWorkerInit          string `yaml:"nvcf_worker_init" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf_worker_init"`
	NvcfWorkerNiclls        string `yaml:"nvcf_worker_niclls" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf_worker_niclls"`
	NvcfWorkerUtils         string `yaml:"nvcf_worker_utils" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/nvcf_worker_utils"`
	OssVaultK8s             string `yaml:"oss-vault-k8s" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/oss-vault-k8s"`
	RevalServer             string `yaml:"reval-server" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/reval-server"`
	Spot                    string `yaml:"spot" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/spot"`
	Strap                   string `yaml:"strap" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/strap"`
	TritonServer            string `yaml:"tritonserver" merge_kas_sbom:"metadata.kas-sbom/nvcf-self-managed-stack/tritonserver"`
}

type kasSBOMCaches struct {
	NvcfContainerCache     string `yaml:"nvcf-container-cache" merge_kas_sbom:"metadata.kas-sbom/caches/nvcf-container-cache"`
	HelmNvcfContainerCache string `yaml:"helm-nvcf-container-cache" merge_kas_sbom:"tasks.deploy-containercache.version;metadata.kas-sbom/caches/helm-nvcf-container-cache"`
	NvcfProxyTLSCerts      string `yaml:"nvcf-proxy-tls-certs" merge_kas_sbom:"metadata.kas-sbom/caches/nvcf-proxy-tls-certs"`
}

type kasSBOMLLS struct {
	GVO            string `yaml:"gvo" merge_kas_sbom:"tasks.deploy-lls.helm.version;tasks.deploy-lls.streaming_proxy.image_tag;metadata.kas-sbom/lls/gvo"`
	RPCont         string `yaml:"rp-container" merge_kas_sbom:"tasks.deploy-lls.rp_container.tag;metadata.kas-sbom/lls/rp-container"`
	AWSSideCar     string `yaml:"aws-sidecar" merge_kas_sbom:"metadata.kas-sbom/lls/aws-sidecar"`
	AWSGVO         string `yaml:"aws-gvo" merge_kas_sbom:"metadata.kas-sbom/lls/aws-gvo"`
	StreamingProxy string `yaml:"streaming-proxy" merge_kas_sbom:"tasks.deploy-lls.streaming_proxy.image_tag;metadata.kas-sbom/lls/streaming-proxy"`
	GdnStreaming   string `yaml:"gdn-streaming" merge_kas_sbom:"tasks.deploy-lls.helm.version;metadata.kas-sbom/lls/gdn-streaming"`
}

type kasSBOMStorageAPI struct {
	StorageService            string `yaml:"storage-service" merge_kas_sbom:"metadata.kas-sbom/storage-api/storage-service"`
	HelmStorageService        string `yaml:"helm-storage-service" merge_kas_sbom:"tasks.deploy-storage-api-storage.version;metadata.kas-sbom/storage-api/helm-storage-service"`
	SimpleNginx               string `yaml:"simple-nginx" merge_kas_sbom:"metadata.kas-sbom/storage-api/simple-nginx"`
	HelmDiscoveryService      string `yaml:"helm-discovery-service" merge_kas_sbom:"tasks.deploy-storage-api-discovery.version;metadata.kas-sbom/storage-api/helm-discovery-service"`
	EventConsumerService      string `yaml:"event-consumer-service" merge_kas_sbom:"metadata.kas-sbom/storage-api/event-consumer-service"`
	HelmEventConsumerService  string `yaml:"helm-event-consumer-service" merge_kas_sbom:"tasks.deploy-notifications.event_consumer.chart_version;metadata.kas-sbom/storage-api/helm-event-consumer-service"`
	EventAggregationService   string `yaml:"event-aggregation-service" merge_kas_sbom:"metadata.kas-sbom/storage-api/event-aggregation-service"`
	HelmEventAggregationChart string `yaml:"helm-event-aggregation-service" merge_kas_sbom:"tasks.deploy-notifications.event_aggregation.chart_version;metadata.kas-sbom/storage-api/helm-event-aggregation-service"`
}

type kasSBOMUCC struct {
	HelmUSDContentCache string `yaml:"helm-usd-content-cache" merge_kas_sbom:"tasks.deploy-ucc.version;metadata.kas-sbom/ucc/helm-usd-content-cache"`
	USDContentCache     string `yaml:"usd-content-cache" merge_kas_sbom:"metadata.kas-sbom/ucc/usd-content-cache"`
}

type kasSBOMDDCS struct {
	DDCS       string `yaml:"ddcs" merge_kas_sbom:"tasks.deploy-ddcs.version;metadata.kas-sbom/ddcs/ddcs"`
	DDCSDistKV string `yaml:"ddcs-dist-kv" merge_kas_sbom:"metadata.kas-sbom/ddcs/ddcs-dist-kv"`
}

// MergeKasSBOM merges kas-sbom YAML data into a dante.yaml file.
func MergeKasSBOM(danteYAMLPath, kasSBOMPath string, dryRun bool, output io.Writer) error {
	in := &kasSBOMInput{}
	return runMerge(danteYAMLPath, kasSBOMPath, in, kasSBOMMergeTag, dryRun, output)
}
