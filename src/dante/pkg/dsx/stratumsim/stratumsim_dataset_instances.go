// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// REST has a 50-second synchronous site-workflow deadline. These transactional
// writes need a smaller pool than inventory reads and must drain on failure.
const stratumSIMDatasetInstanceWorkers = 4

func forEachStratumSIMDatasetInstance(ctx context.Context, count int, operation func(context.Context, int) error) error {
	var group errgroup.Group
	var stopped atomic.Bool
	group.SetLimit(datasetWorkers(ctx, stratumSIMDatasetInstanceWorkers, 8))
	for index := 0; index < count && !stopped.Load() && ctx.Err() == nil; index++ {
		group.Go(func() error {
			if stopped.Load() || ctx.Err() != nil {
				return ctx.Err()
			}
			err := operation(ctx, index)
			if err != nil {
				stopped.Store(true)
			}
			return err
		})
	}
	return errors.Join(group.Wait(), ctx.Err())
}

type stratumSIMCoreInstance struct {
	ID struct {
		Value string `json:"value"`
	} `json:"id"`
	Machine struct {
		ID string `json:"id"`
	} `json:"machine_id"`
	Metadata struct {
		Name   string `json:"name"`
		Labels []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"labels"`
	} `json:"metadata"`
	Config struct {
		Tenant struct {
			Org string `json:"tenant_organization_id"`
		} `json:"tenant"`
		OS struct {
			IPXE struct {
				Script string `json:"ipxe_script"`
			} `json:"ipxe"`
		} `json:"os"`
		Network struct {
			Auto struct {
				VPC struct {
					Value string `json:"value"`
				} `json:"vpc_id"`
			} `json:"auto_config"`
		} `json:"network"`
	} `json:"config"`
}

type stratumSIMDatasetInstanceRecovery struct {
	find                 func(context.Context, string) ([]stratumSIMCoreInstance, error)
	release              func(context.Context, string) error
	verifyHost           func(context.Context, string) error
	scout                func(context.Context, string) (string, error)
	settle, poll, budget time.Duration
}

// EnableStratumSIMDatasetInstanceRecovery binds compensation to the exact
// simulated hosts already enrolled by this task. No database access is used.
func (s *MachineFlowSession) EnableStratumSIMDatasetInstanceRecovery(c Client, cert *ClientCertificate, hosts map[string]StratumSIMHostRequest) error {
	if cert == nil || len(hosts) == 0 {
		return fmt.Errorf("dataset instance recovery requires enrolled simulated hosts and a certificate")
	}
	for machine, req := range hosts {
		sha, err := hex.DecodeString(req.DatasetSHA256)
		if machine == "" || !req.Enabled || req.ExpectedMachineID == "" || !validKubernetesName(req.SimulatorLabel) || !validKubernetesName(req.DatasetNamespace) || err != nil || len(sha) != 32 || !strings.HasPrefix(req.Identity.ChassisSerialNumber, "STRATUMSIM-") {
			return fmt.Errorf("dataset instance recovery requires an exact enabled dataset identity")
		}
	}
	if s.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico plan dataset instance recovery", map[string]any{"hosts": len(hosts)})
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return err
	}
	call := func(ctx context.Context, method string, values any) (map[string]json.RawMessage, error) {
		var response map[string]json.RawMessage
		err := c.withForgeAdmin(ctx, cert, target, func(ctx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
			var err error
			response, err = invokeStratumSIMHostJSON(ctx, conn, service, method, values)
			return err
		})
		return response, err
	}
	s.datasetInstances = &stratumSIMDatasetInstanceRecovery{
		settle: 2 * time.Minute, poll: 5 * time.Second, budget: 15 * time.Minute,
		find: func(ctx context.Context, machine string) ([]stratumSIMCoreInstance, error) {
			if _, ok := hosts[machine]; !ok {
				return nil, fmt.Errorf("machine is outside the selected dataset")
			}
			response, err := call(ctx, "FindInstanceByMachineID", map[string]string{"id": machine})
			if err != nil {
				return nil, err
			}
			var rows []stratumSIMCoreInstance
			if data := response["instances"]; len(data) > 0 {
				err = json.Unmarshal(data, &rows)
			}
			return rows, err
		},
		release: func(ctx context.Context, id string) error {
			_, err := call(ctx, "ReleaseInstance", map[string]any{"id": map[string]string{"value": id}})
			return err
		},
		verifyHost: func(ctx context.Context, machine string) error {
			req, ok := hosts[machine]
			if !ok {
				return fmt.Errorf("machine is outside the selected dataset")
			}
			links, err := c.GetExpectedMachineLinks(ctx, cert, nico.ExpectedMachineLinksRequest{ExpectedMachines: []nico.ExpectedMachineLinkIdentity{{ExpectedMachineID: req.ExpectedMachineID}}})
			if err != nil {
				return err
			}
			if len(links) != 1 || links[0].MachineID != machine || links[0].ChassisSerialNumber != req.Identity.ExpectedSerialNumber || !strings.EqualFold(links[0].BMCMACAddress, req.Identity.BMCMACAddress) || links[0].ExploredEndpointAddress != req.BMCIPAddress {
				return fmt.Errorf("refusing orphan recovery for mismatched simulated host")
			}
			return nil
		},
		scout: func(ctx context.Context, machine string) (string, error) {
			result, err := c.ReconcileStratumSIMHost(ctx, cert, hosts[machine])
			return result.State, err
		},
	}
	return nil
}

func validateStratumSIMOrphan(row stratumSIMCoreInstance, name, machine, org, vpc string) error {
	id, err := uuid.Parse(row.ID.Value)
	owned := false
	for _, label := range row.Metadata.Labels {
		if label.Key == "dante.nvidia.com/source" && label.Value == "stratumsim" {
			owned = true
		}
	}
	if err != nil || id == uuid.Nil || !owned || row.Metadata.Name != name || row.Machine.ID != machine || row.Config.Tenant.Org != org || row.Config.Network.Auto.VPC.Value != vpc || row.Config.OS.IPXE.Script != "#!ipxe\necho DANTE StratumSIM integration\nexit" {
		return fmt.Errorf("refusing recovery of instance without exact DANTE diagnostic-instance ownership: machine %s", machine)
	}
	return nil
}

func (s *MachineFlowSession) ensureStratumSIMDatasetInstance(ctx context.Context, name string, payload map[string]any, match func(nicoNamedResource) bool, inventory []nicoNamedResource) (nicoNamedResource, bool, []nico.LifecycleOperationResult, error) {
	const evidence = "/v2/org/{org}/nico/instance"
	machine, _ := payload["machineId"].(string)
	for _, row := range inventory {
		if (row.Name == name || row.MachineID == machine) && (row.Name != name || !match(row)) {
			return nicoNamedResource{}, false, nil, fmt.Errorf("dataset instance name or machine conflicts with existing REST inventory")
		}
		if row.Name == name && match(row) {
			return s.ensureNamedResourceFromInventory(ctx, "instance", "/instance", evidence, name, payload, match, inventory, nil)
		}
	}
	vpc, _ := payload["vpcId"].(string)
	r := s.datasetInstances
	ctx, cancel := context.WithTimeout(ctx, r.budget)
	defer cancel()
	var ops []nico.LifecycleOperationResult
	readREST := func() (nicoNamedResource, error) {
		rows, more, err := s.listNICoUIResources(ctx, "reconcile-dataset-instance", "/instance?machineId="+url.QueryEscape(machine), evidence)
		ops = append(ops, more...)
		if err != nil {
			return nicoNamedResource{}, err
		}
		if len(rows) == 0 {
			return nicoNamedResource{}, nil
		}
		if len(rows) != 1 || rows[0].Name != name || !match(rows[0]) {
			return nicoNamedResource{}, fmt.Errorf("dataset machine %s has a conflicting REST instance", machine)
		}
		return rows[0], nil
	}
	wait := func() error {
		timer := time.NewTimer(r.poll)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}
	reconcile := func(waitForAppearance bool) (nicoNamedResource, bool, error) {
		var row nicoNamedResource
		var core []stratumSIMCoreInstance
		var err error
		until := time.Now().Add(r.settle)
		for {
			if err = ctx.Err(); err != nil {
				return row, false, err
			}
			row, err = readREST()
			if err == nil && row.ID != "" {
				return row, false, nil
			}
			if err == nil {
				core, err = r.find(ctx, machine)
				if err == nil && len(core) > 0 {
					break
				}
			}
			// A timed-out write may still be queued: neither API has to show
			// it on the first read. Keep this worker in the current phase while
			// observing; never turn temporary absence into another POST.
			if !waitForAppearance || (err != nil && !stratumSIMInstanceObservationRetryable(err)) || !time.Now().Before(until) {
				return row, false, err
			}
			if err = wait(); err != nil {
				return row, false, err
			}
		}
		if len(core) != 1 {
			return row, false, fmt.Errorf("dataset machine %s has ambiguous Core instances", machine)
		}
		orphan := core[0]
		if err = validateStratumSIMOrphan(orphan, name, machine, s.req.Organization, vpc); err != nil {
			return row, false, err
		}
		log.Warn("Dataset instance absent from REST but present in Core; waiting before compensation", "machine_id", machine, "instance_id", orphan.ID.Value)
		// Allow the server's synchronous workflow and in-flight RPC to settle.
		until = time.Now().Add(r.settle)
		for time.Now().Before(until) {
			if err = wait(); err != nil {
				return row, false, err
			}
			row, err = readREST()
			if row.ID != "" || (err != nil && !stratumSIMInstanceObservationRetryable(err)) {
				return row, false, err
			}
		}
		if err != nil {
			return row, false, err // Failed reads cannot establish absence.
		}
		if err = r.verifyHost(ctx, machine); err != nil {
			return row, false, err
		}
		core, err = r.find(ctx, machine)
		if err != nil {
			return row, false, err
		}
		if len(core) != 1 || core[0].ID.Value != orphan.ID.Value {
			return row, false, fmt.Errorf("the Core instance changed while reconciling %s; no release attempted", machine)
		}
		if err = validateStratumSIMOrphan(core[0], name, machine, s.req.Organization, vpc); err != nil {
			return row, false, err
		}
		row, err = readREST()
		if err != nil || row.ID != "" {
			return row, false, err
		}
		// Check the exact Core UUID as well as the machine-filtered collection.
		op, getErr := s.doJSON(ctx, "verify-orphan-absent", http.MethodGet, "/instance/"+url.PathEscape(orphan.ID.Value), evidence+"/{id}", nil, []int{http.StatusNotFound}, nil)
		ops = append(ops, op)
		if getErr != nil {
			return row, false, fmt.Errorf("cannot prove orphan %s absent from REST: %w", orphan.ID.Value, getErr)
		}
		if err = r.release(ctx, orphan.ID.Value); err != nil {
			return row, false, fmt.Errorf("orphan release outcome uncertain; not replaying release or create: %w", err)
		}
		if err = dante_exec.RecordActionEvent("nico release verified StratumSIM orphan instance", map[string]any{"machine_id": machine, "instance_id": orphan.ID.Value}); err != nil {
			return row, false, err
		}
		log.Warn("Released verified StratumSIM orphan through Core API", "machine_id", machine, "instance_id", orphan.ID.Value)
		for {
			state, scoutErr := r.scout(ctx, machine)
			if scoutErr != nil {
				return row, false, scoutErr
			}
			core, err = r.find(ctx, machine)
			if err != nil {
				return row, false, err
			}
			m, more, e := s.GetMachine(ctx, machine)
			ops = append(ops, more)
			if e != nil {
				return row, false, e
			}
			if len(core) == 0 && state == "Ready" && m.ID == machine && m.Status == "Ready" {
				return row, true, nil
			}
			if err = wait(); err != nil {
				return row, false, err
			}
		}
	}
	row, _, err := reconcile(false)
	if err != nil || row.ID != "" {
		return row, false, ops, err
	}
	for attempt := 0; ; attempt++ {
		created, wasCreated, more, createErr := s.ensureNamedResourceFromInventory(ctx, "instance", "/instance", evidence, name, payload, match, nil, nil)
		ops = append(ops, more...)
		if createErr == nil {
			return created, wasCreated, ops, nil
		}
		var apiErr *nico.MachineFlowAPIError
		if ctx.Err() != nil || (errors.As(createErr, &apiErr) && apiErr.StatusCode > 0 && apiErr.StatusCode < 500) {
			return nicoNamedResource{}, false, ops, createErr
		}
		// Never replay an uncertain POST. Only a verified compensating release
		// followed by Core and REST readiness permits one new allocation.
		log.Warn("Dataset instance create outcome uncertain; reconciling without replay", "machine_id", machine, "settle_timeout", r.settle)
		row, released, recoveryErr := reconcile(true)
		if recoveryErr == nil && row.ID != "" {
			log.Info("Dataset instance create reconciled through REST", "machine_id", machine, "instance_id", row.ID)
			return row, false, ops, nil
		}
		if recoveryErr != nil || !released || attempt > 0 {
			return nicoNamedResource{}, false, ops, errors.Join(createErr, recoveryErr)
		}
	}
}

func stratumSIMInstanceObservationRetryable(err error) bool {
	return nico.IsRetryableMachineFlowReadError(err) || status.Code(err) == codes.Unavailable || status.Code(err) == codes.DeadlineExceeded
}
