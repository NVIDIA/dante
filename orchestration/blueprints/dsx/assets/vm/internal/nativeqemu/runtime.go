// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nativeqemu owns installation and discovery of the managed native runtime.
package nativeqemu

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/nvidia/dante/src/vm/internal/diagnostic"
)

const Root = "/usr/local/lib/vm/qemu"

// Resolve preserves an explicit absolute emulator path. Bare executable names
// use the managed installation when present, falling back to the daemon PATH.
func Resolve(executable string) (string, error) { return resolve(Root, executable) }

func resolve(root, executable string) (string, error) {
	if filepath.IsAbs(executable) {
		return executable, nil
	}
	current := filepath.Join(root, "current")
	if _, err := os.Lstat(current); errors.Is(err, os.ErrNotExist) {
		return executable, nil
	} else if err != nil {
		return "", installError("native QEMU installation could not be inspected", current, err)
	}
	path := filepath.Join(current, "bin", filepath.Base(executable))
	info, err := os.Stat(path)
	if err != nil {
		return "", installError("native QEMU executable is unavailable", path, err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", installError("native QEMU executable is not runnable", path, nil)
	}
	return path, nil
}

func installError(summary, path string, cause error) error {
	code := diagnostic.CodeUnavailable
	if errors.Is(cause, os.ErrPermission) {
		code = diagnostic.CodePermission
	}
	return &diagnostic.Error{Code: code, Summary: summary, Fields: []diagnostic.Field{{Label: "expected path", Value: path}}, Hint: "rerun 'sudo vm host setup --apply --native-devices'", Cause: cause}
}
