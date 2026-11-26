// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package log

import (
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
)

var (
	suggestions = make([]TaskSuggestion, 0)
	sugLock     = new(sync.Mutex)
)

type TaskSuggestion struct {
	Added   time.Time
	Field   interface{}
	Config  *tasks.WorkflowConfig
	Msg     string
	Example interface{}
}

func Suggestion(stmt string, w *tasks.WorkflowConfig, field, value interface{}) {
	suggestion(stmt, w, field, value, "")
}

func SuggestionWithLink(stmt string, w *tasks.WorkflowConfig, field, value interface{}, link string) {
	suggestion(stmt, w, field, value, link)
}

func suggestion(stmt string, w *tasks.WorkflowConfig, field, value interface{}, link string) {
	sugLock.Lock()
	defer sugLock.Unlock()
	suggestions = append(suggestions, TaskSuggestion{
		Added:   time.Now().UTC(),
		Field:   field,
		Config:  w,
		Msg:     stmt,
		Example: value,
	})
	if link != "" {
		LogLink(Link{
			URL:         link,
			Name:        "Suggestion",
			Description: stmt,
		})
	}
}

func LoadSuggestions() []TaskSuggestion {
	sugLock.Lock()
	defer sugLock.Unlock()

	out := make([]TaskSuggestion, len(suggestions))
	copy(out, suggestions)
	return out
}

// TestResetSuggestions resets the suggestions slice for testing purposes
func TestResetSuggestions() {
	sugLock.Lock()
	defer sugLock.Unlock()
	suggestions = make([]TaskSuggestion, 0)
}
