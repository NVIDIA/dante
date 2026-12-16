// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package devlab

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	dexec "github.com/nvidia/dante/src/dante/pkg/exec"
	dssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

//go:embed assets/full_destroy.py
var fullDestroy string

func FinalizeFullDestroy(client dssh.Client, root, builder, fleet string, workers []string, legacy map[string]types.RackImage, retireImages []string) error {
	if dexec.DefaultExecMode == "dry-run" {
		return nil
	}
	payload, err := json.Marshal(map[string]any{"root": root, "builder": builder, "fleet": fleet, "workers": workers, "legacy": legacy, "retire_image_fingerprints": retireImages, "host_tpm": fmt.Sprintf("%x", sha256.Sum256([]byte(hostTPMScript))), "host_boot": fmt.Sprintf("%x", sha256.Sum256([]byte(hostBootScript)))})
	if err != nil {
		return err
	}
	_, err = dssh.RunScriptCaptureWithEnv(client, "python3 - "+base64.StdEncoding.EncodeToString(payload)+" <<'DSX_FULL_DESTROY'\n"+fullDestroy+"\nDSX_FULL_DESTROY", nil)
	if err != nil {
		return fmt.Errorf("finalize DevLab host cleanup: %w", err)
	}
	return nil
}
