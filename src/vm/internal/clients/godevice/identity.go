// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package godevice

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/nvidia/dante/src/vm/internal/invocation"
	"github.com/nvidia/dante/src/vm/internal/subprocess"
)

// Version labels alone do not identify distro-patched compilers or libc. Hash
// the actual tools and target libc as well, so two native hosts cannot share a
// cached package solely because their go env strings happen to match.
func identifyToolchain(ctx context.Context, command goCommand, source string, settings map[string]string) error {
	env, scoped := invocation.Environ(ctx)
	if !scoped {
		env = os.Environ()
	}
	settings["vmctl:host"] = runtime.GOOS + "/" + runtime.GOARCH
	toolDir := settings["GOTOOLDIR"]
	if toolDir == "" {
		return fmt.Errorf("go env did not identify its compiler directory")
	}
	for _, tool := range []string{"compile", "link"} {
		digest, err := fingerprint(filepath.Join(toolDir, tool))
		if err != nil {
			return fmt.Errorf("identify Go %s: %w", tool, err)
		}
		settings["vmctl:go-"+tool] = digest
	}
	// Installation paths do not alter compiler bytes and may differ between
	// otherwise equivalent hosts or managed Go installations.
	delete(settings, "GOTOOLDIR")
	// GOTOOLCHAIN selects a compiler; its policy (auto, local, or a release)
	// does not affect output once the effective compiler has been fingerprinted.
	delete(settings, "GOTOOLCHAIN")
	for _, key := range []string{"CC", "CXX"} {
		argv, err := compilerCommand(settings[key])
		if err != nil {
			return fmt.Errorf("identify %s: %w", key, err)
		}
		path, err := compilerPath(argv[0], source, env)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", key, err)
		}
		digest, err := fingerprint(path)
		if err != nil {
			return fmt.Errorf("identify %s: %w", key, err)
		}
		settings["vmctl:"+key+":executable"] = digest
		output, err := subprocess.Output(ctx, subprocess.Spec{Operation: "identify native device compiler", Executable: path,
			Arguments: append(append([]string(nil), argv[1:]...), "--version"), Directory: source, Environment: command.environment, CaptureOutput: true})
		if err != nil {
			return err
		}
		settings["vmctl:"+key+":version"] = strings.TrimSpace(string(output))
		if key == "CC" && runtime.GOOS == "linux" {
			output, err := subprocess.Output(ctx, subprocess.Spec{Operation: "locate native device libc", Executable: path,
				Arguments: append(append([]string(nil), argv[1:]...), "-print-file-name=libc.so.6"), Directory: source, Environment: command.environment, CaptureOutput: true})
			if err != nil {
				return err
			}
			libc := strings.TrimSpace(string(output))
			if !filepath.IsAbs(libc) {
				return fmt.Errorf("C compiler did not resolve target glibc")
			}
			digest, err := fingerprint(libc)
			if err != nil {
				return fmt.Errorf("identify target glibc: %w", err)
			}
			settings["vmctl:glibc"] = digest
		}
	}
	for _, key := range []string{"CPATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "LIBRARY_PATH", "LD_LIBRARY_PATH", "PKG_CONFIG", "PKG_CONFIG_PATH", "PKG_CONFIG_LIBDIR", "SDKROOT", "MACOSX_DEPLOYMENT_TARGET"} {
		settings["vmctl:env:"+key] = ""
		for _, variable := range env {
			if value, ok := strings.CutPrefix(variable, key+"="); ok {
				settings["vmctl:env:"+key] = value
			}
		}
	}
	return nil
}

// Go's cgo subprocess resolves CC in the request's environment, which may
// differ from a long-lived daemon's PATH. Probe and fingerprint that same tool.
func compilerPath(executable, source string, env []string) (string, error) {
	if strings.ContainsRune(executable, filepath.Separator) {
		if !filepath.IsAbs(executable) {
			executable = filepath.Join(source, executable)
		}
		return executable, nil
	}
	search := ""
	for _, variable := range env {
		if value, ok := strings.CutPrefix(variable, "PATH="); ok {
			search = value
		}
	}
	for _, directory := range filepath.SplitList(search) {
		if !filepath.IsAbs(directory) {
			continue
		}
		path := filepath.Join(directory, executable)
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("compiler %q is not executable in the build PATH", executable)
}

func fingerprint(path string) (_ string, returnErr error) {
	f, err := os.Open(path) // #nosec G304 -- resolved compiler or target libc selected by the build toolchain
	if err != nil {
		return "", err
	}
	defer func() {
		if err := f.Close(); err != nil && returnErr == nil {
			returnErr = err
		}
	}()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil)), nil
}

// compilerCommand accepts quoted argv (for example, a compiler path containing
// spaces) without invoking a shell or interpreting substitutions/operators.
func compilerCommand(value string) ([]string, error) {
	var args []string
	var token strings.Builder
	var quote rune
	started := false
	for _, r := range value {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				token.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			started = true
		case unicode.IsSpace(r):
			if started {
				args = append(args, token.String())
				token.Reset()
				started = false
			}
		default:
			token.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated compiler command quote")
	}
	if started {
		args = append(args, token.String())
	}
	if len(args) == 0 || args[0] == "" {
		return nil, fmt.Errorf("compiler command is empty")
	}
	return args, nil
}
