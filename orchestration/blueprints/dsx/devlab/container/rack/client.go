// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package rackbuild

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/deployscript"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	dssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

//go:embed tenant-os/Dockerfile.incus prepare.py build.py import_image.py endpoint/eth0.network dpu-os/Dockerfile dpu-os/*.py dpu-os/bluefield.conf dpu-os/*.service bmc-mock/Dockerfile bmc-mock/bmc-mock.service bmc-mock/*.patch bmc-mock/*.rs nvlink-switch-tray/Dockerfile nvlink-switch-tray/configure-ssh nvlink-switch-tray/control/*.go nvlink-switch-tray/*.patch nvlink-switch-tray/*.rs nvlink-switch-tray/*.service host-os/Dockerfile.* host-os/build-scout-rootfs host-os/build_rootfs.py host-os/prefetch-scout-packages.py host-os/package-incus host-os/scout-hardware.py host-os/scout-media.py host-os/package-block-tools host-os/devlab-scout-hardware.service host-os/30-devlab-hardware.conf
var recipes embed.FS

type Client struct {
	SSH              dssh.Client
	DryRun           bool
	WorkerImage      string
	BuildRuntime     bool
	BuildPowerShelf  bool
	BuildSwitchTray  bool
	DeviceImagesOnly bool
}

func (c *Client) Prepare(ctx context.Context, config types.RackImages) (map[string]types.RackImage, error) {
	registry := regexp.MustCompile(`^[a-z0-9][a-z0-9.:-]*/[a-z0-9][a-z0-9._/-]*$`)
	sha := regexp.MustCompile(`^[0-9a-f]{64}$`)
	if !registry.MatchString(config.Registry) || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(config.Revision) || !path.IsAbs(config.SourcePath) || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`).MatchString(config.Builder) || (config.ScoutInput != "" && !path.IsAbs(config.ScoutInput)) {
		return nil, fmt.Errorf("rack_images requires a site registry, source revision, absolute source path and Buildx builder")
	}
	for name, ref := range map[string]string{"bmc_image": config.BMCImage, "bmc_os_image": config.BMCOSImage} {
		if ref != "" && (!strings.HasPrefix(ref, config.Registry+"/") || !regexp.MustCompile(`^[a-z0-9.:-]+/[a-z0-9._/-]+@sha256:[0-9a-f]{64}$`).MatchString(ref)) {
			return nil, fmt.Errorf("%s requires a digest in the site registry", name)
		}
	}
	if c.BuildSwitchTray {
		if config.NVOSArchive != "" {
			if !path.IsAbs(config.NVOSArchive) || !sha.MatchString(config.NVOSArchiveSHA) {
				return nil, fmt.Errorf("the NVOS archive requires an absolute path and its SHA-256")
			}
		} else if config.NVOSBuilderImage != "" && !regexp.MustCompile(`^[a-z0-9.:-]+/[a-z0-9._/-]+@sha256:[0-9a-f]{64}$`).MatchString(config.NVOSBuilderImage) {
			return nil, fmt.Errorf("nvos_builder_image must be digest-pinned")
		}
	}
	if c.DryRun {
		if c.BuildRuntime {
			c.WorkerImage = config.Registry + "/devlab@sha256:" + strings.Repeat("0", 64)
		}
		return nil, nil
	}
	if c.BuildSwitchTray && config.NVOSArchive != "" {
		if _, err := c.stageArchive(config.NVOSArchive, "nvos", config.NVOSArchiveSHA, config.Builder); err != nil {
			return nil, err
		}
	}
	var runtimeSource string
	if c.BuildRuntime {
		var err error
		runtimeSource, err = c.stageArchive("/dante/devlab-source.tar.gz", "runtime", "", config.Builder)
		if err != nil {
			return nil, fmt.Errorf("stage Devlab runtime source from the DANTE runner: %w", err)
		}
	}
	files := map[string]string{}
	err := fs.WalkDir(recipes, ".", func(p string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		b, e := recipes.ReadFile(p)
		files[p] = string(b)
		return e
	})
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(map[string]any{"files": files, "config": config, "worker_image": c.WorkerImage, "runtime_source_sha256": runtimeSource,
		"build_power_shelf": c.BuildPowerShelf, "build_switch_tray": c.BuildSwitchTray,
		"device_images_only": c.DeviceImagesOnly})
	if err != nil {
		return nil, err
	}
	script := fmt.Sprintf(`python3 - <<'DEVLAB_RACK_BUILD'
import base64
import json
import os
from pathlib import Path
import subprocess
import tempfile

os.umask(0o077)
request = json.loads(base64.b64decode('%s'))
request['config']['worker_image'] = request['worker_image']
request['config']['runtime_source_sha256'] = request['runtime_source_sha256']
request['config']['build_power_shelf'] = request['build_power_shelf']
request['config']['build_switch_tray'] = request['build_switch_tray']
request['config']['device_images_only'] = request['device_images_only']
with tempfile.TemporaryDirectory(prefix='devlab-build-') as tmp:
    root = Path(tmp)
    for name, data in request['files'].items():
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(data)
    subprocess.run(['python3', str(root / 'prepare.py')], input=json.dumps(request['config']),
                   text=True, check=True)
DEVLAB_RACK_BUILD
`, base64.StdEncoding.EncodeToString(payload))
	out, err := deployscript.Run(ctx, c.SSH, "rack image preparation", script, nil)
	if err != nil {
		return nil, fmt.Errorf("prepare Spark rack images: %w", err)
	}
	for _, line := range bytes.Split(out, []byte("\n")) {
		if value, ok := bytes.CutPrefix(line, []byte("DEVLAB_RUNTIME_IMAGE ")); ok && c.BuildRuntime {
			ref := strings.TrimSpace(string(value))
			digest, ok := strings.CutPrefix(ref, config.Registry+"/devlab@sha256:")
			if !ok || !sha.MatchString(digest) {
				return nil, fmt.Errorf("invalid published Devlab runtime reference")
			}
			c.WorkerImage = ref
			continue
		}
		data, ok := bytes.CutPrefix(line, []byte("DEVLAB_RACK_IMAGES "))
		if !ok {
			continue
		}
		var result map[string]types.RackImage
		if err = json.Unmarshal(data, &result); err != nil {
			return nil, err
		}
		var roles []string
		if !c.DeviceImagesOnly {
			roles = []string{"host-bmc", "dpu-bmc", "host-os", "dpu-os", "tenant-os"}
		}
		if c.BuildPowerShelf {
			roles = append(roles, "power-shelf")
		}
		if c.BuildSwitchTray {
			roles = append(roles, "nvlink-switch-tray")
		}
		if len(result) != len(roles) {
			return nil, fmt.Errorf("expected %d rack image receipts, got %d", len(roles), len(result))
		}
		for _, role := range roles {
			v := result[role]
			digest, ok := strings.CutPrefix(v.Image, config.Registry+"/devlab-"+role+"@sha256:")
			if !ok || !sha.MatchString(digest) || !sha.MatchString(v.Fingerprint) {
				return nil, fmt.Errorf("invalid published %s image receipt", role)
			}
		}
		if c.BuildRuntime && c.WorkerImage == "" {
			return nil, fmt.Errorf("missing published Devlab runtime reference")
		}
		return result, nil
	}
	return nil, fmt.Errorf("missing Spark rack image receipts")
}

func (c Client) stageArchive(filename, kind, expected, builder string) (string, error) {
	archive, err := os.Open(filename)
	if err != nil {
		return "", err
	}
	defer archive.Close()
	info, err := archive.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return "", fmt.Errorf("expected a nonempty regular %s archive", kind)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, archive); err != nil {
		return "", err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if expected != "" && digest != expected {
		return "", fmt.Errorf("%s archive SHA-256 mismatch", kind)
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	command := fmt.Sprintf(`set -eu
umask 077
cache="$HOME/.cache/dsx/devlab-builders/%s"
mkdir -p "$cache"
temp=$(mktemp "$cache/archive.XXXXXX")
trap 'rm -f "$temp"' EXIT
cat > "$temp"
printf '%%s  %%s\n' '%s' "$temp" | sha256sum --check --status
mv -f "$temp" "$cache/%s-%s.tar"
`, builder, digest, kind, digest)
	if _, err := dssh.RunCommandStreamingReader(c.SSH, command, archive); err != nil {
		return "", fmt.Errorf("stage the verified %s archive: %w", kind, err)
	}
	return digest, nil
}
