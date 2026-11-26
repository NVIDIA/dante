// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package log

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/secrets"
)

func TestLogArgumentsRedactCredentialKeysAndFormattedErrors(t *testing.T) {
	secret := "synthetic-log-argument-sentinel"
	args := sanitizeArgs([]any{"password", secret, "error", errors.New("failed with " + secret), slog.String("access_token", "synthetic-slog-token-sentinel")})
	output := fmt.Sprint(args)
	if strings.Contains(output, secret) || strings.Contains(output, "synthetic-slog-token-sentinel") {
		t.Fatal("secret in log arguments")
	}
	if secrets.Text("failed with "+secret) == "failed with "+secret {
		t.Fatal("runtime credential not registered before message formatting")
	}
}
