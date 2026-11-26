// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ucc

import (
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_ucc/types"
)

const (
	TaskName    = "destroy-ucc"
	Description = "Uninstalls UCC Helm release and cleans resources"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing destroy-ucc")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DestroyUcc,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Skip {
		log.Notice("skipping ucc destroy step")
		return r, nil
	}

	// Check if cluster exists - if GetKubeConfig was run and cluster doesn't exist, return early
	if r.GetKubeConfig != nil && !r.GetKubeConfig.ClusterExists {
		log.Notice("Cluster does not exist, skipping destroy-ucc")
		return r, nil
	}

	// Defaults align with deploy-ucc
	if cfg.Name == "" {
		cfg.Name = "ucc"
	}
	if cfg.Namespace == "" {
		cfg.Namespace = "ucc"
	}

	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	log.Notice("Uninstalling Helm release", "name", cfg.Name, "namespace", cfg.Namespace)
	if err := h.Uninstall(helm.UninstallRequest{
		Name:      cfg.Name,
		Namespace: cfg.Namespace,
	}); err != nil {
		// Ignore "not found" errors for idempotency
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Helm release not found; skipping uninstall", "name", cfg.Name, "namespace", cfg.Namespace)
		} else {
			log.Warn("Helm uninstall failed; proceeding with manual cleanup", "error", err)
		}
	}

	// Attempt aggressive cleanup of any leftover resources from the release to free PVCs
	selectors := releaseLabelSelectors(cfg.Name)
	for _, sel := range selectors {
		// Scale down common controllers first to stop reconciliation and release PVC mounts
		scaleDownByLabel(k, cfg.Namespace, "deployment", sel)
		scaleDownByLabel(k, cfg.Namespace, "statefulset", sel)
		scaleDownByLabel(k, cfg.Namespace, "daemonset", sel)

		// Delete controllers and dependent resources
		deleteByLabelIgnoreNotFound(k, cfg.Namespace, "job", sel)
		deleteByLabelIgnoreNotFound(k, cfg.Namespace, "deployment", sel)
		deleteByLabelIgnoreNotFound(k, cfg.Namespace, "statefulset", sel)
		deleteByLabelIgnoreNotFound(k, cfg.Namespace, "daemonset", sel)
		deleteByLabelIgnoreNotFound(k, cfg.Namespace, "replicaset", sel)
		deleteByLabelIgnoreNotFound(k, cfg.Namespace, "service", sel)

		// Best-effort: delete pods; if stuck terminating, force delete
		deletePodsByLabel(k, cfg.Namespace, sel, false)
		if err := waitForNoPodsByLabel(k, cfg.Namespace, sel, 120, 5); err != nil {
			log.Warn("Pods did not terminate cleanly; force-deleting", "selector", sel)
			deletePodsByLabel(k, cfg.Namespace, sel, true)
			_ = waitForNoPodsByLabel(k, cfg.Namespace, sel, 60, 5)
		}
	}

	// First pass: delete PVCs normally
	if err := k.DeletePVCsInNamespace(kubectl.DeletePVCsInNamespaceRequest{Namespace: cfg.Namespace}); err != nil {
		// Ignore namespace not found or zero resources for idempotency
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Namespace or PVCs not found; skipping PVC deletion", "namespace", cfg.Namespace)
		} else {
			log.Warn("PVC deletion failed; will try to remove finalizers and retry", "namespace", cfg.Namespace, "error", err)
		}
	}

	// Ensure PVCs are gone; if not, attempt finalizer removal (PVC then PV) and retry
	if err := ensurePVCsDeleted(k, cfg.Namespace, 300, 5); err != nil {
		return r, err
	}

	return r, nil
}

// waitForPVCRemoval waits until there are no PVCs remaining in the given namespace.
func waitForPVCRemoval(k kubectl.Client, namespace string, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	poll := time.Duration(pollIntervalSeconds) * time.Second

	for {
		resp, err := k.GetResources(kubectl.GetResourcesRequest{Name: "pvc", Namespace: namespace})
		if err != nil {
			// If namespace is gone or not found, treat as success for idempotency
			if strings.Contains(strings.ToLower(err.Error()), "not found") {
				log.Notice("Namespace not found; assuming no PVCs remain", "namespace", namespace)
				return nil
			}
			return fmt.Errorf("failed to list pvc in namespace %s: %w", namespace, err)
		}
		if len(resp.Items) == 0 {
			log.Notice("No PVCs remain", "namespace", namespace)
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("PVCs not removed from namespace %s within timeout", namespace)
		}

		log.Debug("Waiting for PVCs to be removed", "namespace", namespace, "remaining", len(resp.Items))
		time.Sleep(poll)
	}
}

// releaseLabelSelectors returns common label selectors used by Helm charts to tag resources by release name.
func releaseLabelSelectors(release string) []string {
	return []string{
		fmt.Sprintf("app.kubernetes.io/instance=%s", release),
		fmt.Sprintf("release=%s", release), // legacy selector used by some charts
	}
}

// scaleDownByLabel scales a controller kind to 0 replicas using a label selector.
func scaleDownByLabel(k kubectl.Client, namespace, kind, selector string) {
	flags := []string{"scale", kind, "-l", selector, "--replicas=0"}
	if namespace != "" {
		flags = append(flags, "-n", namespace)
	}
	if _, se, err := k.Exec(flags...); err != nil {
		log.Debug("kubectl scale failed", "kind", kind, "selector", selector, "stderr", string(se))
	}
}

// deleteByLabelIgnoreNotFound deletes resources of a given kind by label selector, ignoring not found errors.
func deleteByLabelIgnoreNotFound(k kubectl.Client, namespace, kind, selector string) {
	flags := []string{"delete", kind, "-l", selector, "--ignore-not-found=true"}
	if namespace != "" {
		flags = append(flags, "-n", namespace)
	}
	if _, se, err := k.Exec(flags...); err != nil {
		log.Debug("kubectl delete by label failed", "kind", kind, "selector", selector, "stderr", string(se))
	}
}

// deletePodsByLabel deletes pods by label selector. If force is true, it force-deletes with grace-period=0.
func deletePodsByLabel(k kubectl.Client, namespace, selector string, force bool) {
	flags := []string{"delete", "pod", "-l", selector}
	if namespace != "" {
		flags = append(flags, "-n", namespace)
	}
	if force {
		flags = append(flags, "--grace-period=0", "--force")
	}
	flags = append(flags, "--ignore-not-found=true")
	if _, se, err := k.Exec(flags...); err != nil {
		log.Debug("kubectl delete pods failed", "selector", selector, "stderr", string(se))
	}
}

// waitForNoPodsByLabel waits until there are no pods matching the label selector.
func waitForNoPodsByLabel(k kubectl.Client, namespace, selector string, timeoutSeconds, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	poll := time.Duration(pollIntervalSeconds) * time.Second
	for {
		pods, err := k.ListPodsByLabel(namespace, selector)
		if err != nil {
			return fmt.Errorf("failed to list pods by label %s in namespace %s: %w", selector, namespace, err)
		}
		if len(pods) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("pods with selector %s not terminated within timeout", selector)
		}
		time.Sleep(poll)
	}
}

// ensurePVCsDeleted attempts to delete PVCs, and if they remain, removes PVC/PV finalizers and retries.
func ensurePVCsDeleted(k kubectl.Client, namespace string, timeoutSeconds int, pollIntervalSeconds int) error {
	if err := waitForPVCRemoval(k, namespace, timeoutSeconds, pollIntervalSeconds); err == nil {
		return nil
	}

	log.Warn("PVCs still present; attempting to remove PVC finalizers", "namespace", namespace)
	if err := removePVCFinalizers(k, namespace); err != nil {
		log.Debug("PVC finalizer removal failed", "error", err)
	}
	_ = k.DeletePVCsInNamespace(kubectl.DeletePVCsInNamespaceRequest{Namespace: namespace})
	if err := waitForPVCRemoval(k, namespace, 120, pollIntervalSeconds); err == nil {
		return nil
	}

	log.Warn("PVCs still present after PVC finalizer removal; attempting PV finalizer removal")
	if err := removePVFinalizersForNamespacePVCs(k, namespace); err != nil {
		log.Debug("PV finalizer removal failed", "error", err)
	}
	_ = k.DeletePVCsInNamespace(kubectl.DeletePVCsInNamespaceRequest{Namespace: namespace})
	if err := waitForPVCRemoval(k, namespace, 120, pollIntervalSeconds); err != nil {
		return err
	}
	return nil
}

// removePVCFinalizers clears finalizers on all PVCs in the namespace to unblock deletion.
func removePVCFinalizers(k kubectl.Client, namespace string) error {
	resp, err := k.GetResources(kubectl.GetResourcesRequest{Name: "pvc", Namespace: namespace})
	if err != nil {
		return fmt.Errorf("failed to list pvc: %w", err)
	}
	for _, item := range resp.Items {
		name := item.Metadata.Name
		// Patch merge to set finalizers to null
		_, se, err := k.Exec("patch", "pvc", name, "-n", namespace, "-p", "{\"metadata\":{\"finalizers\":null}}", "--type=merge")
		if err != nil && !strings.Contains(strings.ToLower(string(se)), "not found") {
			log.Debug("patch pvc finalizers failed", "pvc", name, "stderr", string(se))
		}
	}
	return nil
}

// removePVFinalizersForNamespacePVCs clears finalizers on PVs bound to PVCs in the namespace.
func removePVFinalizersForNamespacePVCs(k kubectl.Client, namespace string) error {
	resp, err := k.GetResources(kubectl.GetResourcesRequest{Name: "pvc", Namespace: namespace})
	if err != nil {
		return fmt.Errorf("failed to list pvc: %w", err)
	}
	for _, item := range resp.Items {
		pvc := item.Metadata.Name
		// Lookup PV name for this PVC via jsonpath
		so, se, err := k.Exec("get", "pvc", pvc, "-n", namespace, "-o", "jsonpath={.spec.volumeName}")
		if err != nil {
			log.Debug("get pvc volumeName failed", "pvc", pvc, "stderr", string(se))
			continue
		}
		pv := strings.TrimSpace(string(so))
		if pv == "" {
			continue
		}
		_, se2, err := k.Exec("patch", "pv", pv, "-p", "{\"metadata\":{\"finalizers\":null}}", "--type=merge")
		if err != nil && !strings.Contains(strings.ToLower(string(se2)), "not found") {
			log.Debug("patch pv finalizers failed", "pv", pv, "stderr", string(se2))
		}
	}
	return nil
}
