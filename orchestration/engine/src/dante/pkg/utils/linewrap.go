// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"strings"
)

func WrapLine(input string) string {
	maxLen := 50
	words := strings.Fields(input)
	if len(words) == 0 {
		return ""
	}

	var wrappedLines []string
	var currentLine string

	for _, word := range words {
		if len(currentLine)+len(word)+1 > maxLen {
			wrappedLines = append(wrappedLines, currentLine)
			currentLine = word
		} else {
			if currentLine == "" {
				currentLine = word
			} else {
				currentLine += " " + word
			}
		}
	}

	if currentLine != "" {
		wrappedLines = append(wrappedLines, currentLine)
	}

	return strings.Join(wrappedLines, "\n")
}
