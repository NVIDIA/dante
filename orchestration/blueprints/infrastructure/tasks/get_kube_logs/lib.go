// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_kube_logs

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/get_kube_logs/types"
)

const (
	TaskName    = "get-kube-logs"
	Description = "Collects logs from Kubernetes pods/containers"
)

const (
	defaultParallelism = 8
	minParallelism     = 1
)

type Task struct {
	conf         types.Config
	kubectl      kubectl.Client
	workflowConf tasks.WorkflowConfig
}

// ContainerLogs is a type alias to make the nested maps more readable.
type ContainerLogs = string
type ContainerMap = map[string]ContainerLogs // container name -> logs
type PodMap = map[string]ContainerMap        // pod name -> containers
type NamespaceMap = map[string]PodMap        // namespace -> pods
type NamespaceEventsMap = map[string]string
type PodSpecMap = map[string]map[string]string
type Pod = kubectl.Pod
type Container = kubectl.Container

type kubeData struct {
	Logs     NamespaceMap       `json:"logs"`
	Events   NamespaceEventsMap `json:"events"`
	PodSpecs PodSpecMap         `json:"pod_specs"`

	mu sync.Mutex
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := &Task{
		workflowConf: conf,
		conf:         conf.Tasks.GetKubeLogs,
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentMicrok8s:
	case tasks.EnvironmentEKS:
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentGenericK8s:
	case tasks.EnvironmentNVCF:
	case tasks.EnvironmentNVCFBYOC:
	default:
		t.conf.Skip = true
		log.Notice(fmt.Sprintf("GetKubeLogs not implemented for environment %s", conf.Global.Environment))
		return t, nil
	}
	return t, nil
}

func (t *Task) GetName() string {
	return TaskName
}

func (t *Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	kubeClient, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}
	t.kubectl = kubeClient

	if t.conf.Skip {
		log.Notice("OK: GetKubeLogs skipped")
		return r, nil
	}

	data := newKubeData()
	r.GetKubeLogs = &types.Result{
		OutputDirectory:   t.conf.OutputDirectory,
		LogsDirectory:     t.logsDirectory(),
		EventsDirectory:   t.eventsDirectory(),
		PodSpecsDirectory: t.podSpecsDirectory(),
	}

	collections := t.getNamespaceCollections()

	for _, collection := range collections {
		log.Info("Processing namespace collection",
			"namespace", collection.Namespace,
			"podSelectors", collection.PodSelectors)
		if err := t.processNamespaceCollection(collection, data); err != nil {
			log.Error("Failed to process namespace",
				"namespace", collection.Namespace,
				"error", err)
			continue // Continue with other namespaces on error
		}
	}

	return r, nil
}

func (t *Task) getNamespaceCollections() []types.NamespaceCollection {
	collections := make([]types.NamespaceCollection, 0)

	if !t.conf.DisableDefaultSelections {
		collections = append(collections, getDefaultCollections()...)
	}

	collections = append(collections, t.conf.NamespaceCollections...)

	return collections
}

func (t *Task) processNamespaceCollection(
	collection types.NamespaceCollection,
	data *kubeData,
) error {
	if err := t.collectNamespaceEvents(collection.Namespace, data); err != nil {
		log.Warn("Failed to collect namespace events",
			"namespace", collection.Namespace,
			"error", err)
	}

	if len(collection.PodSelectors) == 0 {
		collection.PodSelectors = []types.PodSelector{{}}
	}

	for _, selector := range collection.PodSelectors {
		pods, err := t.getSelectedPods(collection.Namespace, selector)
		if err != nil {
			log.Warn("Failed to get pods for selector",
				"namespace", collection.Namespace,
				"selector", selector,
				"error", err)
			continue
		}
		if err := t.processPods(pods, &selector, data); err != nil {
			return err
		}
	}

	return nil
}

func (t *Task) getSelectedPods(namespace string, selector types.PodSelector) ([]Pod, error) {
	if selector.LabelSelector != "" {
		return t.kubectl.ListPodsByLabel(namespace, selector.LabelSelector)
	}
	if selector.NamePattern != "" {
		return t.kubectl.ListPodsByPattern(namespace, selector.NamePattern)
	}
	return t.kubectl.ListPods(namespace)
}

func (t *Task) processPods(
	pods []Pod,
	selector *types.PodSelector,
	data *kubeData,
) error {
	workers := t.workerCount(len(pods))
	if workers <= minParallelism {
		for _, pod := range pods {
			t.processPod(pod, selector, data)
		}
		return nil
	}

	var wg sync.WaitGroup
	jobs := make(chan Pod)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pod := range jobs {
				t.processPod(pod, selector, data)
			}
		}()
	}
	for _, pod := range pods {
		jobs <- pod
	}
	close(jobs)
	wg.Wait()
	return nil
}

func (t *Task) processPod(
	pod Pod,
	selector *types.PodSelector,
	data *kubeData,
) {
	if err := t.collectPodLogs(pod.Metadata.Namespace, pod, selector.ContainerNames, data); err != nil {
		log.Warn("Failed to collect logs for pod",
			"namespace", pod.Metadata.Namespace,
			"pod", pod.Metadata.Name,
			"error", err)
	}
}

func (t *Task) collectPodLogs(
	namespace string,
	pod Pod,
	containerNames []string,
	data *kubeData,
) error {
	containers, err := t.kubectl.GetPodContainers(namespace, pod.Metadata.Name)
	if err != nil {
		return fmt.Errorf("failed to get containers: %w", err)
	}

	if len(containerNames) > 0 {
		containers = filterContainers(containers, containerNames)
	}

	for _, container := range containers {
		if err := t.collectContainerLogs(namespace, pod, container, data); err != nil {
			log.Warn("Failed to collect container logs",
				"namespace", namespace,
				"pod", pod.Metadata.Name,
				"container", container,
				"error", err)
			continue
		}
	}
	if err := t.collectPodSpec(namespace, pod.Metadata.Name, data); err != nil {
		log.Warn("Failed to collect pod spec",
			"namespace", namespace,
			"pod", pod.Metadata.Name,
			"error", err)
	}

	return nil
}

func (t *Task) collectContainerLogs(namespace string, pod Pod, container Container, data *kubeData) error {
	log.Notice("Collecting logs from container", "namespace", namespace, "pod", pod.Metadata.Name, "container", container.Name)
	logs, err := t.kubectl.GetContainerLogs(namespace, pod.Metadata.Name, container.Name)
	if err != nil {
		return fmt.Errorf("container log pulling failed - %s %s %s - %w", namespace, pod.Metadata.Name, container.Name, err)
	}

	data.setContainerLogs(namespace, pod.Metadata.Name, container.Name, string(logs))

	if t.conf.OutputDirectory != "" {
		if err := t.writeLogsToFile(namespace, pod.Metadata.Name, container.Name, logs); err != nil {
			return fmt.Errorf("failed to write logs to file: %w", err)
		}
	}

	return nil
}

func (t *Task) writeLogsToFile(namespace, pod, container string, logs []byte) error {
	dirPath := filepath.Join(t.logsDirectory(), namespace, pod)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return err
	}

	filePath := filepath.Join(dirPath, fmt.Sprintf("%s.log", container))
	return os.WriteFile(filePath, logs, 0644)
}

func (t *Task) collectNamespaceEvents(namespace string, data *kubeData) error {
	if t.conf.OutputDirectory == "" {
		return nil
	}

	targetNamespaces, err := t.getEventNamespaces(namespace)
	if err != nil {
		return fmt.Errorf("failed to determine event namespaces: %w", err)
	}

	workers := t.workerCount(len(targetNamespaces))
	if workers <= minParallelism {
		for _, targetNamespace := range targetNamespaces {
			t.collectSingleNamespaceEvents(targetNamespace, data)
		}
		return nil
	}

	var wg sync.WaitGroup
	jobs := make(chan string)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for targetNamespace := range jobs {
				t.collectSingleNamespaceEvents(targetNamespace, data)
			}
		}()
	}
	for _, targetNamespace := range targetNamespaces {
		jobs <- targetNamespace
	}
	close(jobs)
	wg.Wait()

	return nil
}

func (t *Task) collectSingleNamespaceEvents(namespace string, data *kubeData) {
	events, err := t.kubectl.GetNamespaceEvents(namespace)
	if err != nil {
		log.Warn("Failed to fetch namespace events", "namespace", namespace, "error", err)
		return
	}
	data.setNamespaceEvents(namespace, string(events))

	if err := t.writeNamespaceEventsToFile(namespace, events); err != nil {
		log.Warn("Failed to write namespace events to file", "namespace", namespace, "error", err)
	}
}

func (t *Task) getEventNamespaces(namespace string) ([]string, error) {
	if namespace != "" {
		return []string{namespace}, nil
	}

	resources, err := t.kubectl.GetResources(kubectl.GetResourcesRequest{Name: "namespaces"})
	if err != nil {
		return nil, err
	}

	namespaces := make([]string, 0, len(resources.Items))
	for _, item := range resources.Items {
		if item.Metadata.Name == "" {
			continue
		}
		namespaces = append(namespaces, item.Metadata.Name)
	}
	sort.Strings(namespaces)
	return namespaces, nil
}

func (t *Task) collectPodSpec(namespace, pod string, data *kubeData) error {
	if t.conf.OutputDirectory == "" {
		return nil
	}

	podSpec, err := t.kubectl.GetPodSpec(namespace, pod)
	if err != nil {
		return fmt.Errorf("failed to get pod spec: %w", err)
	}
	data.setPodSpec(namespace, pod, string(podSpec))
	if err := t.writePodSpecToFile(namespace, pod, podSpec); err != nil {
		return fmt.Errorf("failed to write pod spec to file: %w", err)
	}
	return nil
}

func (t *Task) writeNamespaceEventsToFile(namespace string, events []byte) error {
	dirPath := filepath.Join(t.eventsDirectory(), namespace)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return err
	}
	filePath := filepath.Join(dirPath, "events.yaml")
	if err := os.WriteFile(filePath, events, 0644); err != nil {
		return err
	}
	return nil
}

func (t *Task) writePodSpecToFile(namespace, pod string, podSpec []byte) error {
	dirPath := filepath.Join(t.podSpecsDirectory(), namespace)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return err
	}
	filePath := filepath.Join(dirPath, fmt.Sprintf("%s.yaml", pod))
	if err := os.WriteFile(filePath, podSpec, 0644); err != nil {
		return err
	}
	return nil
}

func (t *Task) logsDirectory() string {
	return filepath.Join(t.conf.OutputDirectory, "logs")
}

func (t *Task) eventsDirectory() string {
	return filepath.Join(t.conf.OutputDirectory, "events")
}

func (t *Task) podSpecsDirectory() string {
	return filepath.Join(t.conf.OutputDirectory, "pod_specs")
}

func (t *Task) parallelism() int {
	if t.conf.Parallelism == 0 {
		return defaultParallelism
	}
	if t.conf.Parallelism < minParallelism {
		return minParallelism
	}
	return t.conf.Parallelism
}

func (t *Task) workerCount(itemCount int) int {
	parallelism := t.parallelism()
	if itemCount < parallelism {
		return itemCount
	}
	return parallelism
}

func newKubeData() *kubeData {
	return &kubeData{
		Logs:     make(NamespaceMap),
		Events:   make(NamespaceEventsMap),
		PodSpecs: make(PodSpecMap),
	}
}

func (d *kubeData) setContainerLogs(namespace, pod, container, logs string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.Logs[namespace] == nil {
		d.Logs[namespace] = make(PodMap)
	}
	if d.Logs[namespace][pod] == nil {
		d.Logs[namespace][pod] = make(ContainerMap)
	}
	d.Logs[namespace][pod][container] = logs
}

func (d *kubeData) setNamespaceEvents(namespace, events string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.Events[namespace] = events
}

func (d *kubeData) setPodSpec(namespace, pod, podSpec string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.PodSpecs[namespace] == nil {
		d.PodSpecs[namespace] = make(map[string]string)
	}
	d.PodSpecs[namespace][pod] = podSpec
}

// Helper functions

func getDefaultCollections() []types.NamespaceCollection {
	return []types.NamespaceCollection{
		{
			Namespace: "",
			PodSelectors: []types.PodSelector{
				{NamePattern: "*"},
			},
		},
	}
}

func filterContainers(containers []Container, patterns []string) []Container {
	if len(patterns) == 0 {
		return containers
	}

	filtered := make([]Container, 0)
	for _, container := range containers {
		for _, pattern := range patterns {
			if matchPattern(container.Name, pattern) {
				filtered = append(filtered, container)
				break
			}
		}
	}
	return filtered
}

func matchPattern(name, pattern string) bool {
	matched, err := filepath.Match(pattern, name)
	if err != nil {
		// If pattern is invalid, fall back to exact match
		log.Warn("Invalid pattern for container matching",
			"pattern", pattern,
			"error", err)
		return name == pattern
	}
	return matched
}
