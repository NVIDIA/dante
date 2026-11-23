// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/nvidia/dante/src/dante/pkg/secrets"
	"github.com/nvidia/dante/src/dante/pkg/utils"
)

// References are kept outside the payload so task data cannot be mistaken for
// a credential marker, even when it uses the same keys as this envelope.
type privateCheckpointEnvelope struct {
	Format     string            `json:"$dante_checkpoint_format"`
	Payload    any               `json:"payload"`
	References map[string]string `json:"private_references"`
}

const privateCheckpointFormat = "dante-private-checkpoint-v1"

// Recovery credentials live outside the report directory. Share/export only
// the report, never its sibling .dante-private directory. Missing credentials
// fail resume explicitly rather than restoring masked execution state.
func checkpointSecretsPath(reportDir string) string {
	idName := filepath.Base(filepath.Clean(reportDir))
	id := sha256.Sum256([]byte(idName))
	return filepath.Join(filepath.Dir(reportDir), ".dante-private", hex.EncodeToString(id[:])+".json")
}

func transformCheckpoint(raw []byte, reportDir string, restore bool, taggedPaths ...map[string]bool) ([]byte, error) {
	var value any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	references := map[string]string{}
	if restore {
		root, ok := value.(map[string]any)
		if !ok || root["$dante_checkpoint_format"] != privateCheckpointFormat {
			return raw, nil // Existing checkpoints predate private credential references.
		}
		var envelope privateCheckpointEnvelope
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, err
		}
		references = envelope.References
		value = root["payload"]
	}
	path := checkpointSecretsPath(reportDir)
	store := map[string]json.RawMessage{}
	if b, err := os.ReadFile(path); err == nil {
		if err = json.Unmarshal(b, &store); err != nil {
			return nil, fmt.Errorf("invalid private checkpoint credential store: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	changed := false
	var walk func(any, bool, string) (any, error)
	walk = func(v any, sensitive bool, pointer string) (any, error) {
		if restore {
			if id, ok := references[pointer]; ok {
				b, found := store[id]
				if !found {
					return nil, fmt.Errorf("private checkpoint credential unavailable; restore the local .dante-private store before resuming")
				}
				var original any
				d := json.NewDecoder(bytes.NewReader(b))
				d.UseNumber()
				if err := d.Decode(&original); err != nil {
					return nil, err
				}
				delete(references, pointer)
				return original, nil
			}
		} else {
			if len(taggedPaths) > 0 && taggedPaths[0][pointer] {
				sensitive = true
			}
			if s, ok := v.(string); ok && secrets.Text(s) != s {
				sensitive = true
			}
			if sensitive && v != nil {
				b, err := json.Marshal(v)
				if err != nil {
					return nil, err
				}
				idBytes := make([]byte, 24)
				if _, err = rand.Read(idBytes); err != nil {
					return nil, err
				}
				id := hex.EncodeToString(idBytes)
				store[id] = b
				changed = true
				references[pointer] = id
				return nil, nil
			}
		}
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				o, err := walk(item, !restore && secrets.SensitiveName(k), secrets.JSONPath(pointer, k))
				if err != nil {
					return nil, err
				}
				x[k] = o
			}
		case []any:
			for i, item := range x {
				o, err := walk(item, false, secrets.JSONPath(pointer, strconv.Itoa(i)))
				if err != nil {
					return nil, err
				}
				x[i] = o
			}
		}
		return v, nil
	}
	value, err := walk(value, false, "")
	if err != nil {
		return nil, err
	}
	if changed {
		// Persist credentials first: a failed write must not publish an
		// unrecoverable checkpoint containing references to absent values.
		b, err := json.Marshal(store)
		if err != nil {
			return nil, err
		}
		if err = utils.WritePrivateFile(path, b); err != nil {
			return nil, err
		}
	}
	if restore {
		if len(references) != 0 {
			return nil, fmt.Errorf("private checkpoint contains unresolved credential references")
		}
		return json.MarshalIndent(value, "", "  ")
	}
	return json.MarshalIndent(privateCheckpointEnvelope{privateCheckpointFormat, value, references}, "", "  ")
}
