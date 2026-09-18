// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import _ "embed"

//go:embed assets/values/cnpg-operator.yaml
var cnpgOperatorValues string

//go:embed assets/values/cnpg-shared-cluster.yaml
var cnpgSharedClusterValues string

//go:embed assets/values/launch-layer-disable-all.yaml
var launchLayerDisableAllValues string

//go:embed assets/values/inventory.yaml
var inventoryValues string

//go:embed assets/values/baremetal-instance-controller.yaml
var baremetalInstanceControllerValues string

//go:embed assets/values/shard-allocation.yaml
var shardAllocationValues string

//go:embed assets/values/shard-allocation-pool.yaml
var shardAllocationPoolValues string

//go:embed assets/values/compute-provisioning.yaml
var computeProvisioningValues string

//go:embed assets/values/vpc-shard.yaml
var vpcShardValues string

//go:embed assets/values/vmaas-services.yaml
var vmaasServicesValues string

//go:embed assets/values/csc-global.yaml
var cscGlobalValues string

//go:embed assets/values/settings.yaml
var settingsValues string

//go:embed assets/values/tenant-mgmt.yaml
var tenantMgmtValues string

//go:embed assets/values/vpc.yaml
var vpcValues string

//go:embed assets/values/sg.yaml
var sgValues string

//go:embed assets/values/compute-api.yaml
var computeAPIValues string

//go:embed assets/values/events.yaml
var eventsValues string

//go:embed assets/values/events-monitor.yaml
var eventsMonitorValues string

//go:embed assets/values/nico-rest-externalBaseURL-fix.yaml
var nicoRestExternalBaseURLFixValues string

//go:embed assets/scripts/create-compute-api-nats-streams.sh
var createComputeAPINatsStreamsScript string

//go:embed assets/scripts/create-vpc-nats-streams.sh
var createVPCNatsStreamsScript string

//go:embed assets/scripts/create-sg-nats-streams.sh
var createSGNatsStreamsScript string

//go:embed assets/manifests/02-vault-auth.yaml
var vaultAuthManifest string

//go:embed assets/manifests/cnpg-namespaces.yaml
var cnpgNamespacesManifest string

//go:embed assets/manifests/cnpg-shared-db-credentials.yaml
var cnpgSharedDBCredentialsManifest string

//go:embed assets/manifests/launchlayer-dh-namespace.yaml
var launchlayerDHNamespaceManifest string

//go:embed assets/manifests/launchlayer-csc-namespace.yaml
var launchlayerCSCNamespaceManifest string

//go:embed assets/manifests/inventorysync-crd.yaml
var inventorySyncCRDManifest string

//go:embed assets/manifests/inventory-secrets.yaml
var inventorySecretsManifest string

//go:embed assets/manifests/csc-db-credentials.yaml
var cscDBCredentialsManifest string

//go:embed assets/manifests/csc-nats-streamcreate-credentials.yaml
var cscNatsStreamcreateCredentialsManifest string
