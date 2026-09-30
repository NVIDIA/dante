// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"gopkg.in/yaml.v3"
)

type nicoNamedResource struct {
	ID                        string                     `json:"id"`
	Name                      string                     `json:"name"`
	Org                       string                     `json:"org"`
	InfrastructureProviderOrg string                     `json:"infrastructureProviderOrg"`
	TenantID                  string                     `json:"tenantId"`
	TenantOrg                 string                     `json:"tenantOrg"`
	SiteID                    string                     `json:"siteId"`
	MachineID                 string                     `json:"machineId"`
	InstanceTypeID            string                     `json:"instanceTypeId"`
	Status                    string                     `json:"status"`
	AllocationConstraints     []nicoAllocationConstraint `json:"allocationConstraints"`
	SiteCapabilities          []nicoSiteCapability       `json:"siteCapabilities"`
}

type nicoSiteCapability struct {
	SiteIDs                  []string `json:"siteIds"`
	TargetedInstanceCreation bool     `json:"targetedInstanceCreation"`
}

type nicoAllocationConstraint struct {
	ResourceType      string `json:"resourceType"`
	ResourceTypeID    string `json:"resourceTypeId"`
	ConstraintType    string `json:"constraintType"`
	ConstraintValue   int    `json:"constraintValue"`
	DerivedResourceID string `json:"derivedResourceId"`
}

// EnsureNICoUIData creates a small, cohesive set of logical resources through
// NICo REST. Every create is preceded by an exact-name lookup so resume is
// idempotent. StratumSIM remains the authority for the physical Machine.
func (s *MachineFlowSession) EnsureNICoUIData(ctx context.Context, spec NICoUIDataSpec) (NICoUIDataResult, error) {
	if err := normalizeNICoUIDataSpec(&spec); err != nil {
		return NICoUIDataResult{}, err
	}
	result := NICoUIDataResult{Created: map[string]bool{}}
	contractOp, err := validateNICoUIDataOpenAPIContract(s.req)
	result.Operations = append(result.Operations, contractOp)
	if err != nil {
		return result, err
	}
	tenant, op, err := s.currentTenant(ctx)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return result, fmt.Errorf("resolve current NICo Tenant: %w", err)
	}
	result.TenantID = tenant.ID

	account, created, ops, err := s.ensureNamedResource(ctx, "tenant-account", "/tenant/account?pageSize=100", "/tenant/account", "/v2/org/{org}/nico/tenant/account", spec.ResourcePrefix+"-tenant-account", map[string]any{"tenantOrg": tenant.Org}, func(candidate nicoNamedResource) bool {
		return (candidate.TenantOrg == tenant.Org || candidate.TenantID == tenant.ID) &&
			(candidate.InfrastructureProviderOrg == "" || candidate.InfrastructureProviderOrg == s.req.Organization)
	})
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.TenantAccountID, result.Created["tenant-account"] = account.ID, created
	capabilityOps, err := s.ensureTargetedInstanceCreation(ctx, account, spec.SiteID)
	result.Operations = append(result.Operations, capabilityOps...)
	if err != nil {
		return result, err
	}

	instanceType, created, ops, err := s.ensureNamedResource(ctx, "instance-type", "/instance/type?pageSize=100", "/instance/type", "/v2/org/{org}/nico/instance/type", spec.ResourcePrefix+"-"+spec.HardwareName, map[string]any{
		"name": spec.ResourcePrefix + "-" + spec.HardwareName, "description": spec.HardwareDescription, "siteId": spec.SiteID,
		"labels": map[string]string{"dante.nvidia.com/source": "stratumsim"},
	}, func(candidate nicoNamedResource) bool { return candidate.SiteID == spec.SiteID })
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.InstanceTypeID, result.Created["instance-type"] = instanceType.ID, created
	machines := nicoUIDataMachines(spec)
	names := make([]string, 0, len(machines))
	for name := range machines {
		names = append(names, name)
	}
	slices.Sort(names)
	if len(names) > 1 {
		ids := make([]string, 0, len(names))
		for _, name := range names {
			ids = append(ids, machines[name])
		}
		ops, err = s.ensureDatasetInstanceTypeAssociations(ctx, instanceType.ID, ids)
		result.Operations = append(result.Operations, ops...)
		if err != nil {
			return result, err
		}
	} else {
		for _, name := range names {
			ops, err = s.ensureMachineInstanceTypeAssociation(ctx, instanceType.ID, machines[name])
			result.Operations = append(result.Operations, ops...)
			if err != nil {
				return result, err
			}
		}
	}

	computeAllocation, created, ops, err := s.ensureNamedResource(ctx, "compute-allocation", "/allocation?pageSize=100", "/allocation", "/v2/org/{org}/nico/allocation", spec.ResourcePrefix+"-compute", map[string]any{
		"name": spec.ResourcePrefix + "-compute", "description": "Compute allocation for the StratumSIM machine", "tenantId": tenant.ID, "siteId": spec.SiteID,
		"allocationConstraints": []map[string]any{{"resourceType": "InstanceType", "resourceTypeId": instanceType.ID, "constraintType": "Reserved", "constraintValue": len(machines)}},
	}, func(candidate nicoNamedResource) bool {
		return candidate.TenantID == tenant.ID && candidate.SiteID == spec.SiteID
	})
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.ComputeAllocationID, result.Created["compute-allocation"] = computeAllocation.ID, created
	if len(spec.Machines) > 0 && !s.dryRun {
		matched := false
		for _, constraint := range computeAllocation.AllocationConstraints {
			if constraint.ResourceType == "InstanceType" && constraint.ResourceTypeID == instanceType.ID && constraint.ConstraintType == "Reserved" && constraint.ConstraintValue == len(machines) {
				matched = true
			}
		}
		if !matched {
			return result, fmt.Errorf("dataset compute allocation does not reserve exactly %d selected machines; reconcile the allocation before expanding instances", len(machines))
		}
	}

	ipBlock, created, ops, err := s.ensureNamedResource(ctx, "ip-block", "/ipblock?pageSize=100", "/ipblock", "/v2/org/{org}/nico/ipblock", spec.ResourcePrefix+"-site-ipv4", map[string]any{
		"name": spec.ResourcePrefix + "-site-ipv4", "description": "Site IPv4 pool for the StratumSIM integration", "siteId": spec.SiteID,
		"routingType": "DatacenterOnly", "prefix": spec.IPBlockPrefix, "prefixLength": spec.IPBlockPrefixLength, "protocolVersion": "IPv4",
	}, func(candidate nicoNamedResource) bool { return candidate.SiteID == spec.SiteID })
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.IPBlockID, result.Created["ip-block"] = ipBlock.ID, created

	ipAllocation, created, ops, err := s.ensureNamedResource(ctx, "ip-allocation", "/allocation?pageSize=100", "/allocation", "/v2/org/{org}/nico/allocation", spec.ResourcePrefix+"-network", map[string]any{
		"name": spec.ResourcePrefix + "-network", "description": "Network allocation for the StratumSIM integration", "tenantId": tenant.ID, "siteId": spec.SiteID,
		"allocationConstraints": []map[string]any{{"resourceType": "IPBlock", "resourceTypeId": ipBlock.ID, "constraintType": "Reserved", "constraintValue": spec.SubnetPrefixLength}},
	}, func(candidate nicoNamedResource) bool {
		return candidate.TenantID == tenant.ID && candidate.SiteID == spec.SiteID
	})
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.IPAllocationID, result.Created["ip-allocation"] = ipAllocation.ID, created
	result.TenantIPBlockID = derivedIPBlockID(ipAllocation)
	if result.TenantIPBlockID == "" {
		return result, fmt.Errorf("NICo IP allocation %s did not return a derived Tenant IP Block", ipAllocation.ID)
	}

	vpc, created, ops, err := s.ensureNamedResource(ctx, "vpc", "/vpc?pageSize=100", "/vpc", "/v2/org/{org}/nico/vpc", spec.ResourcePrefix+"-vpc", map[string]any{
		"name": spec.ResourcePrefix + "-vpc", "description": "Ethernet VPC for StratumSIM UI inventory", "siteId": spec.SiteID,
		"networkVirtualizationType": "ETHERNET_VIRTUALIZER", "labels": map[string]string{"dante.nvidia.com/source": "stratumsim"},
	}, func(candidate nicoNamedResource) bool { return candidate.SiteID == spec.SiteID })
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.VPCID, result.Created["vpc"] = vpc.ID, created
	op, err = s.waitNICoUIResourceStatus(ctx, "/vpc", "vpc", vpc.ID, "Ready", 5*time.Second)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return result, err
	}

	subnet, created, ops, err := s.ensureNamedResource(ctx, "subnet", "/subnet?pageSize=100", "/subnet", "/v2/org/{org}/nico/subnet", spec.ResourcePrefix+"-subnet", map[string]any{
		"name": spec.ResourcePrefix + "-subnet", "description": "Tenant subnet for StratumSIM UI inventory", "vpcId": vpc.ID,
		"ipv4BlockId": result.TenantIPBlockID, "prefixLength": spec.SubnetPrefixLength,
	}, func(candidate nicoNamedResource) bool { return candidate.SiteID == spec.SiteID })
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.SubnetID, result.Created["subnet"] = subnet.ID, created

	flatVPC, created, ops, err := s.ensureNamedResource(ctx, "flat-vpc", "/vpc?pageSize=100", "/vpc", "/v2/org/{org}/nico/vpc", spec.ResourcePrefix+"-flat-vpc", map[string]any{
		"name": spec.ResourcePrefix + "-flat-vpc", "description": "Underlay VPC for the zero-DPU StratumSIM machine", "siteId": spec.SiteID,
		"networkVirtualizationType": "FLAT", "labels": map[string]string{"dante.nvidia.com/source": "stratumsim"},
	}, func(candidate nicoNamedResource) bool { return candidate.SiteID == spec.SiteID })
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.FlatVPCID, result.Created["flat-vpc"] = flatVPC.ID, created
	op, err = s.waitNICoUIResourceStatus(ctx, "/vpc", "vpc", flatVPC.ID, "Ready", 5*time.Second)
	result.Operations = append(result.Operations, op)
	if err != nil {
		return result, err
	}

	os, created, ops, err := s.ensureNamedResource(ctx, "operating-system", "/operating-system?pageSize=100", "/operating-system", "/v2/org/{org}/nico/operating-system", spec.ResourcePrefix+"-diagnostic-os", map[string]any{
		"name": spec.ResourcePrefix + "-diagnostic-os", "description": "Non-destructive lab iPXE definition for StratumSIM", "tenantId": tenant.ID,
		"ipxeScript": "#!ipxe\necho DANTE StratumSIM integration\nexit", "phoneHomeEnabled": false, "allowOverride": false,
	}, func(candidate nicoNamedResource) bool {
		return candidate.TenantID == "" || candidate.TenantID == tenant.ID
	})
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.OperatingSystemID, result.Created["operating-system"] = os.ID, created

	sshGroup, created, ops, err := s.ensureNamedResource(ctx, "ssh-key-group", "/sshkeygroup?pageSize=100", "/sshkeygroup", "/v2/org/{org}/nico/sshkeygroup", spec.ResourcePrefix+"-operators", map[string]any{
		"name": spec.ResourcePrefix + "-operators", "description": "Empty operator group created through NICo API", "siteIds": []string{spec.SiteID}, "sshKeyIds": []string{},
	}, func(candidate nicoNamedResource) bool {
		return candidate.TenantID == "" || candidate.TenantID == tenant.ID
	})
	result.Operations = append(result.Operations, ops...)
	if err != nil {
		return result, err
	}
	result.SSHKeyGroupID, result.Created["ssh-key-group"] = sshGroup.ID, created

	if spec.CreateInstance {
		result.InstanceIDs = map[string]string{}
		var inventory []nicoNamedResource
		if len(names) > 1 && !s.dryRun {
			inventory, ops, err = s.listNICoUIResources(ctx, "list-dataset-instances", "/instance?pageSize=100", "/v2/org/{org}/nico/instance")
			result.Operations = append(result.Operations, ops...)
			if err != nil {
				return result, err
			}
		}
		type instanceOutcome struct {
			instance nicoNamedResource
			created  bool
			ops      []nico.LifecycleOperationResult
		}
		outcomes := make([]instanceOutcome, len(names))
		started := time.Now()
		var completed atomic.Int64
		create := func(ctx context.Context, index int) error {
			name := names[index]
			machineID := machines[name]
			ensure := s.ensureNamedResource
			if len(names) > 1 && !s.dryRun {
				ensure = func(ctx context.Context, kind, listPath, createPath, evidence, name string, payload map[string]any, match func(nicoNamedResource) bool) (nicoNamedResource, bool, []nico.LifecycleOperationResult, error) {
					if s.datasetInstances != nil {
						return s.ensureStratumSIMDatasetInstance(ctx, name, payload, match, inventory)
					}
					return s.ensureNamedResourceFromInventory(ctx, kind, createPath, evidence, name, payload, match, inventory, nil)
				}
			}
			instance, wasCreated, instanceOps, instanceErr := ensure(ctx, "instance", "/instance?pageSize=100", "/instance", "/v2/org/{org}/nico/instance", name, map[string]any{
				"name": name, "description": "Instance targeted to the StratumSIM-discovered machine", "tenantId": tenant.ID,
				"machineId": machineID, "vpcId": flatVPC.ID, "operatingSystemId": os.ID,
				"autoNetwork": true, "interfaces": []any{}, "sshKeyGroupIds": []string{sshGroup.ID}, "labels": map[string]string{"dante.nvidia.com/source": "stratumsim"},
			}, func(candidate nicoNamedResource) bool {
				return candidate.TenantID == tenant.ID && candidate.MachineID == machineID
			})
			outcomes[index] = instanceOutcome{instance: instance, created: wasCreated, ops: instanceOps}
			if instanceErr == nil && len(names) > 1 && !s.dryRun {
				count := completed.Add(1)
				if count%64 == 0 || count == int64(len(names)) {
					log.Notice("Dataset instance reconciliation progress", "reconciled_instances", count, "selected_instances", len(names), "workers", datasetWorkers(ctx, stratumSIMDatasetInstanceWorkers, 8), "elapsed_seconds", time.Since(started).Seconds())
				}
			}
			return instanceErr
		}
		if len(names) > 1 && !s.dryRun {
			// A sibling failure must not cancel a POST already accepted by NICo.
			err = forEachStratumSIMDatasetInstance(ctx, len(names), create)
		} else {
			for index := range names {
				if err = create(ctx, index); err != nil {
					break
				}
			}
		}
		// Join workers before collecting partial evidence in deterministic order.
		for index, name := range names {
			outcome := outcomes[index]
			result.Operations = append(result.Operations, outcome.ops...)
			if outcome.instance.ID == "" {
				continue
			}
			machineID := machines[name]
			if machineID == spec.MachineID {
				result.InstanceID, result.Created["instance"] = outcome.instance.ID, outcome.created
			}
			result.InstanceIDs[name] = outcome.instance.ID
		}
		if err != nil {
			return result, err
		}
	}
	return result, nil
}

// NICo rejects subnet and instance creation before the parent VPC is Ready.
// Poll only reads; never retry a create to paper over asynchronous provisioning.
func (s *MachineFlowSession) waitNICoUIResourceStatus(ctx context.Context, path, resourceType, id, status string, interval time.Duration) (nico.LifecycleOperationResult, error) {
	evidence := "/v2/org/{org}/nico" + path
	if s.dryRun {
		return nico.DryRunMachineFlowOperation("wait-"+resourceType+"-"+status, http.MethodGet, evidence, resourceType, id), nil
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var op nico.LifecycleOperationResult
	lastStatus := "not observed"
	for {
		resources, operations, err := s.listNICoUIResources(ctx, "wait-"+resourceType+"-"+status, path, evidence)
		if len(operations) > 0 {
			op = operations[len(operations)-1]
		}
		op.ResourceType, op.ResourceID, op.ExpectedTerminal = resourceType, id, []string{status}
		if err != nil && !nico.IsRetryableMachineFlowReadError(err) {
			return op, err
		}
		if err == nil {
			for _, resource := range resources {
				if resource.ID != id {
					continue
				}
				lastStatus = resource.Status
				op.ActualTerminal = lastStatus
				if lastStatus == status {
					return op, nil
				}
				if lastStatus == "Error" || lastStatus == "Deleting" || lastStatus == "Terminated" {
					op.Passed = false
					return op, fmt.Errorf("NICo %s %s entered %s while waiting for %s", resourceType, id, lastStatus, status)
				}
			}
		}
		select {
		case <-ctx.Done():
			op.Passed = false
			return op, fmt.Errorf("wait for NICo %s %s status %s (last=%s): %w", resourceType, id, status, lastStatus, ctx.Err())
		case <-ticker.C:
		}
	}
}

// ObserveNICoUIData verifies only the exact resources owned by this integration,
// using the same REST collections that back the UI. Creation is not readiness.
func (s *MachineFlowSession) ObserveNICoUIData(ctx context.Context, result NICoUIDataResult) (map[string]string, bool, error) {
	checks := []struct{ name, path, id, status string }{
		{"tenant-account", "/tenant/account", result.TenantAccountID, "Ready"},
		{"instance-type", "/instance/type", result.InstanceTypeID, "Ready"},
		{"compute-allocation", "/allocation", result.ComputeAllocationID, "Registered"},
		{"ip-allocation", "/allocation", result.IPAllocationID, "Registered"},
		{"ip-block", "/ipblock", result.IPBlockID, "Ready"},
		{"tenant-ip-block", "/ipblock", result.TenantIPBlockID, "Ready"},
		{"vpc", "/vpc", result.VPCID, "Ready"},
		{"flat-vpc", "/vpc", result.FlatVPCID, "Ready"},
		{"subnet", "/subnet", result.SubnetID, "Ready"},
		{"operating-system", "/operating-system", result.OperatingSystemID, "Ready"},
		{"ssh-key-group", "/sshkeygroup", result.SSHKeyGroupID, "Synced"},
	}
	if result.InstanceID != "" {
		checks = append(checks, struct{ name, path, id, status string }{"instance", "/instance", result.InstanceID, "Ready"})
	}
	for name, id := range result.InstanceIDs {
		if id != result.InstanceID {
			checks = append(checks, struct{ name, path, id, status string }{"instance:" + name, "/instance", id, "Ready"})
		}
	}
	statuses := map[string]string{}
	collections := map[string][]nicoNamedResource{}
	ready := true
	for _, check := range checks {
		if check.id == "" {
			return statuses, false, fmt.Errorf("NICo UI verification requires %s identity", check.name)
		}
		if s.dryRun {
			statuses[check.name] = check.status
			continue
		}
		resources, loaded := collections[check.path]
		if !loaded {
			var err error
			resources, _, err = s.listNICoUIResources(ctx, "verify-ui-"+check.name, check.path, "/v2/org/{org}/nico"+check.path)
			if err != nil {
				return statuses, false, err
			}
			collections[check.path] = resources
		}
		statuses[check.name] = "NotObserved"
		for _, resource := range resources {
			if resource.ID == check.id {
				statuses[check.name] = resource.Status
				break
			}
		}
		if statuses[check.name] != check.status {
			ready = false
		}
	}
	return statuses, ready, nil
}

func validateNICoUIDataOpenAPIContract(req nico.LifecycleRequest) (nico.LifecycleOperationResult, error) {
	op := nico.LifecycleOperationResult{Name: "validate-nico-ui-data-openapi-contract", Method: "SPEC", Path: req.OpenAPISource, ExpectedTerminal: []string{"Required UI data operations present"}}
	var document struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(req.OpenAPISpec, &document); err != nil {
		op.Message = err.Error()
		return op, fmt.Errorf("decode deployed NICo OpenAPI specification for UI data: %w", err)
	}
	required := map[string][]string{
		"/v2/org/{org}/nico/tenant/current":                         {http.MethodGet},
		"/v2/org/{org}/nico/tenant/account":                         {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/tenant/account/{accountId}":             {http.MethodPatch},
		"/v2/org/{org}/nico/allocation":                             {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/ipblock":                                {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/vpc":                                    {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/subnet":                                 {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/instance/type":                          {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/instance/type/{instanceTypeId}/machine": {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/operating-system":                       {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/sshkeygroup":                            {http.MethodGet, http.MethodPost},
		"/v2/org/{org}/nico/instance":                               {http.MethodGet, http.MethodPost},
	}
	available := make(map[string]map[string]any, len(document.Paths))
	for route, methods := range document.Paths {
		available[nico.CanonicalOpenAPIPath(route)] = methods
	}
	missing := make([]string, 0)
	for route, methods := range required {
		routeMethods := available[nico.CanonicalOpenAPIPath(route)]
		for _, method := range methods {
			if _, ok := routeMethods[strings.ToLower(method)]; !ok {
				missing = append(missing, method+" "+route)
			}
		}
	}
	if len(missing) > 0 {
		err := fmt.Errorf("deployed NICo OpenAPI specification is missing required UI data operations: %s", strings.Join(missing, ", "))
		op.Message = err.Error()
		return op, err
	}
	op.Passed, op.ActualTerminal = true, "Required UI data operations present"
	return op, nil
}

func (s *MachineFlowSession) ensureTargetedInstanceCreation(ctx context.Context, account nicoNamedResource, siteID string) ([]nico.LifecycleOperationResult, error) {
	for _, capability := range account.SiteCapabilities {
		if capability.TargetedInstanceCreation && (len(capability.SiteIDs) == 0 || slices.Contains(capability.SiteIDs, siteID)) {
			return []nico.LifecycleOperationResult{{
				Name: "enable-targeted-instance-creation", Method: http.MethodPatch,
				Path: "/v2/org/{org}/nico/tenant/account/{accountId}", ResourceType: "tenant-account",
				ResourceID: account.ID, ExpectedTerminal: []string{"Enabled"}, ActualTerminal: "Existing capability reused", Passed: true,
			}}, nil
		}
	}
	path := "/tenant/account/" + url.PathEscape(account.ID)
	evidence := "/v2/org/{org}/nico/tenant/account/{accountId}"
	if s.dryRun {
		return []nico.LifecycleOperationResult{nico.DryRunMachineFlowOperation("enable-targeted-instance-creation", http.MethodPatch, evidence, "tenant-account", account.ID)}, nil
	}
	var updated nicoNamedResource
	op, err := s.doJSON(ctx, "enable-targeted-instance-creation", http.MethodPatch, path, evidence, map[string]any{
		"siteCapabilities": []map[string]any{{"siteIds": []string{}, "targetedInstanceCreation": true}},
	}, []int{http.StatusOK}, &updated)
	op.ResourceType, op.ResourceID = "tenant-account", account.ID
	if err != nil {
		return []nico.LifecycleOperationResult{op}, fmt.Errorf("enable NICo targeted Instance creation: %w", err)
	}
	return []nico.LifecycleOperationResult{op}, nil
}

func normalizeNICoUIDataSpec(spec *NICoUIDataSpec) error {
	if spec.HardwareName == "" {
		spec.HardwareName = "dgx-h100"
	}
	if spec.HardwareDescription == "" {
		spec.HardwareDescription = "StratumSIM-discovered DGX H100"
	}
	if !validKubernetesName(spec.HardwareName) {
		return fmt.Errorf("invalid StratumSIM hardware name")
	}
	seen := map[string]bool{}
	for label, id := range spec.Machines {
		if !validKubernetesName(label) || strings.TrimSpace(id) == "" || seen[id] {
			return fmt.Errorf("dataset logical resources require unique labeled machine identities")
		}
		seen[id] = true
	}
	if len(spec.Machines) > 0 && !seen[spec.MachineID] {
		return fmt.Errorf("primary machine is not in the dataset selection")
	}
	spec.SiteID, spec.MachineID, spec.ResourcePrefix, spec.IPBlockPrefix = strings.TrimSpace(spec.SiteID), strings.TrimSpace(spec.MachineID), strings.TrimSpace(spec.ResourcePrefix), strings.TrimSpace(spec.IPBlockPrefix)
	missing := make([]string, 0, 4)
	for name, value := range map[string]string{"site_id": spec.SiteID, "machine_id": spec.MachineID, "resource_prefix": spec.ResourcePrefix, "ip_block_prefix": spec.IPBlockPrefix} {
		if value == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("NICo UI data population is missing %s", strings.Join(missing, ", "))
	}
	if spec.IPBlockPrefixLength < 8 || spec.IPBlockPrefixLength > 30 || spec.SubnetPrefixLength < spec.IPBlockPrefixLength || spec.SubnetPrefixLength > 30 {
		return fmt.Errorf("NICo UI data population requires valid IPv4 block and subnet prefix lengths")
	}
	parsed := net.ParseIP(spec.IPBlockPrefix)
	if parsed == nil || parsed.To4() == nil {
		return fmt.Errorf("NICo UI data population requires an IPv4 block prefix")
	}
	if !parsed.To4().Equal(parsed.Mask(net.CIDRMask(spec.IPBlockPrefixLength, 32))) {
		return fmt.Errorf("NICo UI data population IPv4 block prefix must be network-aligned")
	}
	return nil
}

func nicoUIDataMachines(spec NICoUIDataSpec) map[string]string {
	if len(spec.Machines) == 0 {
		return map[string]string{spec.ResourcePrefix + "-instance": spec.MachineID}
	}
	machines := map[string]string{}
	for label, id := range spec.Machines {
		machines[spec.ResourcePrefix+"-"+label+"-instance"] = id
	}
	return machines
}

func (s *MachineFlowSession) currentTenant(ctx context.Context) (nicoNamedResource, nico.LifecycleOperationResult, error) {
	if s.dryRun {
		resource := nicoNamedResource{ID: "dry-run-tenant", Org: s.req.Organization}
		return resource, nico.DryRunMachineFlowOperation("resolve-current-tenant", http.MethodGet, "/v2/org/{org}/nico/tenant/current", "tenant", resource.ID), nil
	}
	var tenant nicoNamedResource
	op, err := s.doJSON(ctx, "resolve-current-tenant", http.MethodGet, "/tenant/current", "/v2/org/{org}/nico/tenant/current", nil, []int{http.StatusOK}, &tenant)
	op.ResourceType, op.ResourceID = "tenant", tenant.ID
	if err == nil && (tenant.ID == "" || tenant.Org == "") {
		err = fmt.Errorf("NICo current Tenant returned an incomplete identity")
		op.Passed, op.Message = false, err.Error()
	}
	return tenant, op, err
}

func (s *MachineFlowSession) ensureNamedResource(ctx context.Context, resourceType, listPath, createPath, evidencePath, name string, payload map[string]any, additionalMatch func(nicoNamedResource) bool) (nicoNamedResource, bool, []nico.LifecycleOperationResult, error) {
	if s.dryRun {
		id := "dry-run-" + resourceType
		return nicoNamedResource{ID: id, Name: name, Status: "Ready", AllocationConstraints: dryRunAllocationConstraints(payload)}, true, []nico.LifecycleOperationResult{
			nico.DryRunMachineFlowOperation("list-"+resourceType, http.MethodGet, evidencePath, resourceType, ""),
			nico.DryRunMachineFlowOperation("create-"+resourceType, http.MethodPost, evidencePath, resourceType, id),
		}, nil
	}
	existing, operations, err := s.listNICoUIResources(ctx, "list-"+resourceType, listPath, evidencePath)
	if err != nil {
		return nicoNamedResource{}, false, operations, fmt.Errorf("list NICo %s: %w", resourceType, err)
	}
	return s.ensureNamedResourceFromInventory(ctx, resourceType, createPath, evidencePath, name, payload, additionalMatch, existing, operations)
}

func (s *MachineFlowSession) ensureNamedResourceFromInventory(ctx context.Context, resourceType, createPath, evidencePath, name string, payload map[string]any, additionalMatch func(nicoNamedResource) bool, existing []nicoNamedResource, operations []nico.LifecycleOperationResult) (nicoNamedResource, bool, []nico.LifecycleOperationResult, error) {
	matches := make([]nicoNamedResource, 0, 1)
	for _, candidate := range existing {
		nameMatches := candidate.Name == name
		if resourceType == "tenant-account" {
			nameMatches = true
		}
		if nameMatches && (additionalMatch == nil || additionalMatch(candidate)) {
			matches = append(matches, candidate)
		}
	}
	if len(matches) > 1 {
		return nicoNamedResource{}, false, operations, fmt.Errorf("NICo %s %q matched %d records", resourceType, name, len(matches))
	}
	if len(matches) == 1 {
		if len(operations) > 0 {
			operations[0].ResourceType, operations[0].ResourceID, operations[0].ActualTerminal = resourceType, matches[0].ID, "Exact existing resource reused"
		}
		return matches[0], false, operations, nil
	}
	var created nicoNamedResource
	createOp, err := s.doJSON(ctx, "create-"+resourceType, http.MethodPost, createPath, evidencePath, payload, []int{http.StatusCreated}, &created)
	createOp.ResourceType, createOp.ResourceID = resourceType, created.ID
	operations = append(operations, createOp)
	if err != nil {
		return nicoNamedResource{}, false, operations, fmt.Errorf("create NICo %s: %w", resourceType, err)
	}
	if created.ID == "" {
		return nicoNamedResource{}, false, operations, fmt.Errorf("create NICo %s returned an empty id", resourceType)
	}
	return created, true, operations, nil
}

// listNICoUIResources follows every page before deciding a named resource is
// absent. Repeated identities fail closed rather than causing duplicate creates.
func (s *MachineFlowSession) listNICoUIResources(ctx context.Context, action, path, evidence string) ([]nicoNamedResource, []nico.LifecycleOperationResult, error) {
	return s.listNICoUIResourcesByIdentity(ctx, action, path, evidence, func(item nicoNamedResource) string { return item.ID })
}

// Instance-type associations are keyed by machineId, not the deprecated id.
// Keep this contract specific to the association endpoint: ordinary resources
// still require id, and duplicate machineIds must fail even if legacy ids differ.
func (s *MachineFlowSession) listNICoInstanceTypeAssociations(ctx context.Context, action, instanceTypeID string) ([]nicoNamedResource, []nico.LifecycleOperationResult, error) {
	path := "/instance/type/" + url.PathEscape(instanceTypeID) + "/machine"
	evidence := "/v2/org/{org}/nico/instance/type/{instanceTypeId}/machine"
	return s.listNICoUIResourcesByIdentity(ctx, action, path, evidence, func(item nicoNamedResource) string { return item.MachineID })
}

func (s *MachineFlowSession) listNICoUIResourcesByIdentity(ctx context.Context, action, path, evidence string, identity func(nicoNamedResource) string) ([]nicoNamedResource, []nico.LifecycleOperationResult, error) {
	parsed, err := url.Parse(path)
	if err != nil {
		return nil, nil, err
	}
	query := parsed.Query()
	query.Set("pageSize", "100")
	var all []nicoNamedResource
	var operations []nico.LifecycleOperationResult
	seen := map[string]bool{}
	for page := 1; page <= 1000; page++ {
		query.Set("pageNumber", strconv.Itoa(page))
		parsed.RawQuery = query.Encode()
		var items []nicoNamedResource
		op, err := s.doJSON(ctx, action, http.MethodGet, parsed.String(), evidence, nil, []int{http.StatusOK}, &items)
		operations = append(operations, op)
		if err != nil {
			return nil, operations, err
		}
		for _, item := range items {
			id := identity(item)
			if id == "" || seen[id] {
				return nil, operations, fmt.Errorf("NICo UI collection %s returned missing or repeated identity on page %d", path, page)
			}
			seen[id] = true
		}
		all = append(all, items...)
		if len(items) < 100 {
			return all, operations, nil
		}
	}
	return nil, operations, fmt.Errorf("NICo UI collection %s exceeded the pagination bound", path)
}

func (s *MachineFlowSession) ensureMachineInstanceTypeAssociation(ctx context.Context, instanceTypeID, machineID string) ([]nico.LifecycleOperationResult, error) {
	path := "/instance/type/" + url.PathEscape(instanceTypeID) + "/machine"
	evidence := "/v2/org/{org}/nico/instance/type/{instanceTypeId}/machine"
	if s.dryRun {
		return []nico.LifecycleOperationResult{nico.DryRunMachineFlowOperation("associate-machine-instance-type", http.MethodPost, evidence, "machine-instance-type", machineID)}, nil
	}
	associations, operations, err := s.listNICoInstanceTypeAssociations(ctx, "list-machine-instance-type", instanceTypeID)
	if err != nil {
		return operations, err
	}
	for _, association := range associations {
		if association.MachineID == machineID {
			operations[0].ResourceType, operations[0].ResourceID, operations[0].ActualTerminal = "machine-instance-type", machineID, "Exact existing association reused"
			return operations, nil
		}
	}
	var created []nicoNamedResource
	createOp, err := s.doJSON(ctx, "associate-machine-instance-type", http.MethodPost, path, evidence, map[string]any{"machineIds": []string{machineID}}, []int{http.StatusCreated}, &created)
	createOp.ResourceType, createOp.ResourceID = "machine-instance-type", machineID
	operations = append(operations, createOp)
	if err != nil {
		return operations, fmt.Errorf("associate StratumSIM Machine with NICo Instance Type: %w", err)
	}
	return operations, nil
}

func derivedIPBlockID(allocation nicoNamedResource) string {
	for _, constraint := range allocation.AllocationConstraints {
		if constraint.ResourceType == "IPBlock" {
			return strings.TrimSpace(constraint.DerivedResourceID)
		}
	}
	return ""
}

func dryRunAllocationConstraints(payload map[string]any) []nicoAllocationConstraint {
	constraints, ok := payload["allocationConstraints"].([]map[string]any)
	if !ok {
		return nil
	}
	result := make([]nicoAllocationConstraint, 0, len(constraints))
	for _, constraint := range constraints {
		resourceType, _ := constraint["resourceType"].(string)
		entry := nicoAllocationConstraint{ResourceType: resourceType}
		if resourceType == "IPBlock" {
			entry.DerivedResourceID = "dry-run-tenant-ip-block"
		}
		result = append(result, entry)
	}
	return result
}
