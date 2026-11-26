// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package assets

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path"
	"strings"

	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

type sshStager struct{ client dantessh.Client }

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

// Staging uses one fixed POSIX command with an opaque archive on stdin. All
// validation and reconciliation decisions are made by Go before this operation.
func stageCommand(destination string) string {
	return "set -eu; umask 077; destination=" + quote(destination) + "; mkdir -p -- " + quote(path.Dir(destination)) + "; " +
		"test ! -L \"$destination\"; test ! -e \"$destination\" || test -f \"$destination\"; " +
		"temporary=$(mktemp \"${destination}.XXXXXX\"); trap 'rm -f -- \"$temporary\"' EXIT HUP INT TERM; " +
		"cat >\"$temporary\"; if test -f \"$destination\" && cmp -s -- \"$temporary\" \"$destination\"; then chmod 0600 \"$destination\"; else mv -f -- \"$temporary\" \"$destination\"; fi"
}

func (s sshStager) Stage(ctx context.Context, destination string, input []byte) error {
	if s.client == nil {
		return errors.New("SSH client is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ready := make(chan error, 1)
	go func() {
		session, err := s.client.NewSession()
		if err != nil {
			ready <- errors.New("cannot open SSH asset session")
			return
		}
		defer session.Close()
		if err := ctx.Err(); err != nil {
			ready <- err
			return
		}
		session.Stdin = bytes.NewReader(input)
		// A remote server or command may echo stdin. Never copy output into
		// logs, returned errors or unbounded buffers.
		session.Stdout, session.Stderr = io.Discard, io.Discard
		if err := session.Run(stageCommand(destination)); err != nil {
			ready <- errors.New("remote chart staging failed; output withheld")
			return
		}
		ready <- nil
	}()
	select {
	case err := <-ready:
		return err
	case <-ctx.Done():
		dantessh.InvalidateTransport(s.client)
		return ctx.Err()
	}
}
