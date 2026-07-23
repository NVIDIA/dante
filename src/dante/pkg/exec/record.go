// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"

	dante_log "github.com/nvidia/dante/src/dante/pkg/log"
)

var (
	recordLock           = new(sync.Mutex)
	stringsToMask        []string
	stringsToTrimFromLog []string
)

type RecordEvent struct {
	Kind    string      `json:"kind"`
	Action  string      `json:"action"`
	Payload interface{} `json:"payload,omitempty"`
	Task    string      `json:"task,omitempty"`
	Attempt int         `json:"attempt,omitempty"`
}

func writeRecordEvent(kind, action string, payload interface{}) error {
	if DefaultRecordFile == "" {
		return nil
	}
	evt := RecordEvent{
		Kind:    kind,
		Action:  sanitizeRecordString(action),
		Payload: sanitizePayload(payload),
	}
	task, attempt := dante_log.GetTaskContext()
	evt.Task = sanitizeRecordString(task)
	evt.Attempt = attempt
	b, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	return appendToRecordFile(DefaultRecordFile, string(b)+"\n")
}

func sanitizePayload(payload interface{}) interface{} {
	if payload == nil {
		return nil
	}
	switch v := payload.(type) {
	case string:
		return sanitizeRecordString(v)
	case []string:
		out := make([]string, 0, len(v))
		for _, s := range v {
			out = append(out, sanitizeRecordString(s))
		}
		return out
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return v
		}
		return sanitizeRecordString(string(b))
	}
}

func sanitizeRecordString(in string) string {
	out := in
	for _, s := range stringsToTrimFromLog {
		if s == "" {
			continue
		}
		out = strings.ReplaceAll(out, s, "")
	}
	for _, s := range stringsToMask {
		if s == "" {
			continue
		}
		out = strings.ReplaceAll(out, s, "********")
	}
	return out
}

func appendToRecordFile(filePath string, content string) error {
	recordLock.Lock()
	defer recordLock.Unlock()

	f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	defer f.Sync()

	_, err = io.Copy(f, bytes.NewBuffer([]byte(content)))
	if err != nil {
		return err
	}

	return nil
}

// RecordActionEvent writes a dry-run action event if exec mode is dry-run.
func RecordActionEvent(action string, payload interface{}) error {
	if DefaultExecMode != "dry-run" {
		return nil
	}
	return writeRecordEvent("action", action, payload)
}
