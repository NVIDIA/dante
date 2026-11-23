// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package log

import "github.com/nvidia/dante/src/dante/pkg/secrets"

type Link struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description"`
}

const globalLinksTask = "global"

func LogLink(link Link) {
	actionMu.Lock()
	defer actionMu.Unlock()

	task := currentTask
	if task == "" {
		task = globalLinksTask
	}

	logLinkForTaskLocked(task, link)
	if task != globalLinksTask {
		// Task links are also workflow-level navigation targets for operators.
		// Mirroring them into the global bucket lets the visualizer list every
		// published URL without requiring users to select the task that emitted it.
		logLinkForTaskLocked(globalLinksTask, link)
	}
}

func LogGlobalLink(link Link) {
	actionMu.Lock()
	defer actionMu.Unlock()

	// Some links are workflow-level entry points even when they are discovered
	// inside a task. Store those under the stable global bucket so visualizer
	// clients do not need to know which task happened to publish the URL.
	logLinkForTaskLocked(globalLinksTask, link)
}

func logLinkForTaskLocked(taskName string, link Link) {
	link = secrets.Copy(link).(Link)
	if taskName == "" {
		taskName = globalLinksTask
	}
	t := taskMap[taskName]
	for _, existing := range t.Links {
		if existing == link {
			return
		}
	}
	t.Links = append(
		t.Links,
		link,
	)
	taskMap[taskName] = t
}
