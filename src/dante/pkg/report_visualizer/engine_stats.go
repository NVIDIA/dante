// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

type EngineStatus = string

const (
	EngineStatusStuck   = "stuck"
	EngineStatusRunning = "running"
	EngineStatusIdle    = "idle"
	EngineStatusUnknown = "unknown"
)

type EngineStats struct {
	ExecutedWorkflows []WorkflowExecution `json:"executedWorkflows"`

	TotalWorkflowsSubmitted int `json:"totalWorkflowsSubmitted"`
	TotalWorkflowsFinished  int `json:"totalWorkflowsFinished"`
	TotalWorkflowsErrored   int `json:"totalWorkflowsErrored"`

	LastAction time.Time    `json:"lastAction"`
	Status     EngineStatus `json:"status"`
}

type WorkflowExecution struct {
	Tasks    []string `json:"tasks"`
	Complete bool     `json:"complete"`
	Result   error    `json:"result"`
}

type engineStatusHandler struct {
}

var (
	currentStats    EngineStats
	engineStatsLock = new(sync.Mutex)
)

func UpdateEngineStats(s EngineStats) {
	engineStatsLock.Lock()
	defer engineStatsLock.Unlock()
	currentStats = s
}

func ReadEngineStats() EngineStats {
	engineStatsLock.Lock()
	defer engineStatsLock.Unlock()
	s := currentStats
	return s
}

func (t *engineStatusHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, err := json.Marshal(ReadEngineStats())
	if err != nil {
		if err != nil {
			log.Error(err.Error())
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
	}

	w.WriteHeader(http.StatusOK)
	_, err = io.Copy(w, bytes.NewBuffer([]byte(body)))
	if err != nil {
		log.Warn(fmt.Sprintf("failed to write es-file to user: %s", err))
		return
	}
}
