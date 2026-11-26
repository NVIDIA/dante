// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf_sample

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

var repositoryName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)
var stagedArchiveName = regexp.MustCompile(`^/tmp/dante-nvcf-source\.[A-Za-z0-9]+\.tar\.gz$`)

type sourceArchive struct {
	file   *os.File
	commit string
	sha256 string
}

func (a *sourceArchive) Close() error { return errors.Join(a.file.Close(), os.Remove(a.file.Name())) }

// downloadSource uses the controller's existing GitHub authentication. Only
// source bytes cross SSH; no GitHub credentials are forwarded to the host.
func downloadSource(req Request) (archive *sourceArchive, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSeconds)*time.Second)
	defer cancel()
	commit, err := danteexec.CommandContext(ctx, "gh", "api", "--hostname", "github.com", "repos/"+req.SourceRepository+"/commits/"+url.PathEscape(req.SourceRevision), "--jq", ".sha").Output()
	if err != nil {
		return nil, fmt.Errorf("resolve NVCF source with controller GitHub authentication: %w", err)
	}
	revision := strings.TrimSpace(string(commit))
	if !commitID.MatchString(revision) {
		return nil, fmt.Errorf("GitHub returned an invalid NVCF commit ID")
	}
	file, err := os.CreateTemp("", "dante-nvcf-source-*.tar.gz")
	if err != nil {
		return nil, fmt.Errorf("create NVCF archive: %w", err)
	}
	archive = &sourceArchive{file: file, commit: revision}
	defer func() {
		if err != nil {
			err = errors.Join(err, archive.Close())
			archive = nil
		}
	}()
	digest := sha256.New()
	cmd := danteexec.CommandContext(ctx, "gh", "api", "--hostname", "github.com", "repos/"+req.SourceRepository+"/tarball/"+revision)
	cmd.Stdout = io.MultiWriter(file, digest)
	if err = cmd.Run(); err != nil {
		return archive, fmt.Errorf("download NVCF source archive: %w", err)
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return archive, err
	}
	archive.sha256 = hex.EncodeToString(digest.Sum(nil))
	return archive, nil
}

func (r sshRemote) Stage(input io.Reader) (string, error) {
	output, err := dantessh.RunCommandStreamingReader(r.client, `bash -c 'set -euo pipefail; umask 077; archive=$(mktemp /tmp/dante-nvcf-source.XXXXXXXXXX.tar.gz); if cat > "$archive"; then printf "%s\n" "$archive"; else rm -f "$archive"; exit 1; fi'`, input)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
func (r sshRemote) RemoveArchive(archive string) error {
	if !stagedArchiveName.MatchString(archive) {
		return fmt.Errorf("refusing to remove invalid source archive path")
	}
	_, err := dantessh.RunScriptStreamingWithEnv(r.client, "set -euo pipefail\nrm -f -- \"$DANTE_NVCF_ARCHIVE\"\n", map[string]string{"DANTE_NVCF_ARCHIVE": archive})
	return err
}
