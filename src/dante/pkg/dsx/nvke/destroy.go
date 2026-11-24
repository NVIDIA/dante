// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvke

import (
	"context"
	"fmt"
	"path"
	"strconv"
)

// DestroyRequest names the cluster that provision-nvke-csc created and what
// to remove. The identifying fields match ProvisionRequest's.
type DestroyRequest struct {
	HostContainer string
	Operator      string
	Guest         string
	GuestDir      string
	Dir           string
	ClusterName   string
	// ResetNode runs `kubeadm reset -f` in the guest when this task's record
	// says it bootstrapped the node. Without it only the reset is skipped; the
	// rest of the teardown runs.
	ResetNode bool
	// ConfirmCluster must equal ClusterName.
	ConfirmCluster string
}

func (r DestroyRequest) provision() ProvisionRequest {
	return ProvisionRequest{HostContainer: r.HostContainer, Operator: r.Operator, Guest: r.Guest, GuestDir: r.GuestDir, Dir: r.Dir, ClusterName: r.ClusterName}
}

// ValidateDestroy checks a request without connecting to the host.
func ValidateDestroy(req DestroyRequest) error {
	if req.HostContainer != "" && !containerRef.MatchString(req.HostContainer) {
		return fmt.Errorf("host container %q is not a container name", req.HostContainer)
	}
	if req.Operator == "root" || !userName.MatchString(req.Operator) {
		return fmt.Errorf("operator %q is not a non-root user name", req.Operator)
	}
	if !dnsLabel.MatchString(req.Guest) {
		return fmt.Errorf("guest %q is not a VM name", req.Guest)
	}
	if err := validDir("guest_dir", req.GuestDir); err != nil {
		return err
	}
	if err := validDir("dir", req.Dir); err != nil {
		return err
	}
	if !dnsLabel.MatchString(req.ClusterName) || len(req.ClusterName) > 63 {
		return fmt.Errorf("cluster name %q is not a DNS label", req.ClusterName)
	}
	if req.ConfirmCluster != req.ClusterName {
		return fmt.Errorf("destroy needs confirm_cluster set to the cluster name %q", req.ClusterName)
	}
	return nil
}

// StatePath is the target file in which provision-nvke-csc records what it
// created for the cluster: the bootstrap and the host routes it added. destroy-nvke-csc acts only on it.
func StatePath(dir, cluster string) string { return path.Join(dir, cluster+".dante-state.json") }

// PlannedDestroy lists the target files a request removes when the record
// names them. The record itself decides the rest.
func PlannedDestroy(req DestroyRequest) DestroyResult {
	p := req.provision()
	return DestroyResult{
		ClusterName: req.ClusterName, NodeReset: req.ResetNode,
		RemovedFiles: []string{p.KubeconfigPath(), p.CAPath(), p.EncryptionKeyPath(), StatePath(req.Dir, req.ClusterName)},
	}
}

// Destroy reads the record that provision-nvke-csc keeps on the target and
// removes only what it lists: it stops a running bootstrap, deletes the seed
// kind cluster, resets the node, removes the staged clients and bootstrap
// state in the guest, then the
// kubeconfig, CA, etcd encryption key and the host routes the task added.
// Each removal is checked; on the first failure it returns an error and keeps
// the record for a retry. Without a record it changes nothing. The guest's
// data volume and its images are kept.
func (c Client) Destroy(ctx context.Context, req DestroyRequest) (DestroyResult, error) {
	if err := ValidateDestroy(req); err != nil {
		return DestroyResult{}, err
	}
	planned := PlannedDestroy(req)
	if c.DryRun {
		planned.Validation = "dry-run"
		return planned, nil
	}
	if c.remote == nil {
		return planned, fmt.Errorf("NVKE client is not connected")
	}
	p := req.provision()
	env := c.baseEnv(p, "destroy")
	for k, v := range map[string]string{
		"RESET_NODE": strconv.FormatBool(req.ResetNode), "KUBECONFIG_PATH": p.KubeconfigPath(), "CA_PATH": p.CAPath(),
		"ENCRYPTION_KEY_PATH": p.EncryptionKeyPath(),
	} {
		env[k] = v
	}
	output, err := c.remote.Run(ctx, provisionScript, env)
	if err != nil {
		return planned, fmt.Errorf("nvke destroy: %w", err)
	}
	var result DestroyResult
	if err := decodeMarker(output, "NVKE_DESTROY_RESULT ", &result); err != nil {
		return planned, err
	}
	result.ClusterName = req.ClusterName
	result.Validation = "destroyed"
	return result, nil
}
