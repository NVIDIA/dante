// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nemoclawmetrics

import (
	"fmt"
	"strings"
)

// RemoteReadCommand returns a shell command that reads a NemoClaw metrics file
// from the remote host. Several NemoClaw tasks write metrics under an expanded
// state dir such as /home/devtech1/.dante/nemoclaw while the Go task result
// often stores the configured path as ~/.dante/nemoclaw. Keep the fallback
// search here so every SSH-based NemoClaw task publishes complete stats.json
// data instead of only lifecycle state.
func RemoteReadCommand(path string) string {
	return fmt.Sprintf(`metrics_path=%s
relative_suffix=%s
expand_remote_path() {
  raw="$1"
  case "$raw" in
    "~") printf '%%s\n' "$HOME"; return ;;
    "~/"*) printf '%%s/%%s\n' "$HOME" "$(printf '%%s\n' "$raw" | sed 's#^~/##')"; return ;;
    *) printf '%%s\n' "$raw"; return ;;
  esac
}
read_candidate() {
  candidate="$1"
  if [ -z "$candidate" ] || [ ! -f "$candidate" ]; then
    return 1
  fi
  if cat "$candidate" 2>/dev/null; then
    return 0
  fi
  if command -v sudo >/dev/null 2>&1 && sudo -n cat "$candidate" 2>/dev/null; then
    return 0
  fi
  return 1
}
expanded_metrics_path="$(expand_remote_path "$metrics_path")"
remote_user="$(id -un 2>/dev/null || true)"
for candidate in \
  "$expanded_metrics_path" \
  "$HOME/.dante/nemoclaw/$relative_suffix" \
  "/home/$remote_user/.dante/nemoclaw/$relative_suffix" \
  "/root/.dante/nemoclaw/$relative_suffix"; do
  if read_candidate "$candidate"; then
    exit 0
  fi
done
printf 'metrics file not found or not readable: %%s\n' "$metrics_path" >&2
exit 1`, shellQuote(path), shellQuote(remoteMetricsSuffix(path)))
}

func remoteMetricsSuffix(path string) string {
	path = strings.TrimSpace(path)
	path = strings.TrimPrefix(path, "~/")
	for _, marker := range []string{".dante/nemoclaw/", "/.dante/nemoclaw/"} {
		if index := strings.Index(path, marker); index >= 0 {
			return strings.TrimPrefix(path[index+len(marker):], "/")
		}
	}
	return ""
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
