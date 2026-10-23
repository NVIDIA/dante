// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package buildhost

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"
)

// Config controls dependency caches independently of published artifact caches.
type Config struct {
	Root    string `yaml:"root" helptext:"Absolute build-host Cargo cache directory; empty shares /var/tmp/dante-cargo-cache-UID/v1 across builds"`
	Cold    *bool  `yaml:"cold" default:"false" helptext:"Disable Docker layer reuse; requires an explicit fresh root to isolate Cargo cache mounts; use fresh source, Bazel and VM directories too"`
	Rebuild *bool  `yaml:"rebuild" default:"false" helptext:"Invalidate local Docker RUN layers while retaining Cargo mounts, for warm dependency benchmarks"`
}

//go:embed assets/cargo-cache.py
var cargoRecipes string

//go:embed assets/docker-cargo-cache.py
var cargoDocker string

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

// CargoSetup runs inside each build's existing execution/dry-run boundary.
// It does not touch source recipes, Docker contexts, or daemon-wide settings.
func CargoSetup(config Config) string {
	root := ""
	if config.Root != "" {
		root = "export DANTE_CARGO_CACHE_ROOT=" + quote(config.Root) + "\n"
	}
	cold := config.Cold != nil && *config.Cold
	if cold && config.Root == "" {
		return "echo 'build_cache.cold requires an explicit fresh build_cache.root' >&2\nexit 1\n"
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(cargoRecipes+cargoDocker)))[:16]
	return root + fmt.Sprintf(`command -v python3 >/dev/null
command -v flock >/dev/null
export DANTE_CARGO_CACHE_ROOT="${DANTE_CARGO_CACHE_ROOT:-/var/tmp/dante-cargo-cache-$(id -u)/v1}"
case "$DANTE_CARGO_CACHE_ROOT" in /*) ;; *) echo 'build_cache.root must be an absolute host path' >&2; exit 1 ;; esac
export DANTE_BUILD_NO_CACHE=%s
export DANTE_BUILD_REBUILD=%s
export DANTE_BUILD_CACHE_SCOPE="$(python3 -c 'import hashlib,os; print(hashlib.sha256(os.path.realpath(os.environ["DANTE_CARGO_CACHE_ROOT"]).encode()).hexdigest()[:16])')"
cargo_tools="$DANTE_CARGO_CACHE_ROOT/tools/%s"
(umask 077; mkdir -p "$cargo_tools" "$DANTE_CARGO_CACHE_ROOT/registry" "$DANTE_CARGO_CACHE_ROOT/git")
# Preserve an outer publication adapter rather than recursively wrapping it.
if [ -z "${DANTE_CARGO_DOCKER:-}" ]; then
 export DANTE_CARGO_DOCKER="$(command -v docker)"
fi
python3 - "$cargo_tools" %s %s <<'DANTE_CARGO_TOOLS'
import base64, os, pathlib, sys, tempfile
root = pathlib.Path(sys.argv[1])
for name, content in zip(("cargo-cache.py", "docker"), sys.argv[2:]):
    data = base64.b64decode(content)
    target = root / name
    if target.is_file() and target.read_bytes() == data:
        continue
    fd, temporary = tempfile.mkstemp(dir=root)
    try:
        with os.fdopen(fd, "wb") as stream:
            stream.write(data)
        os.chmod(temporary, 0o700)
        os.replace(temporary, target)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)
DANTE_CARGO_TOOLS
export PATH="$cargo_tools:$PATH"
echo "Cargo dependency cache: $DANTE_CARGO_CACHE_ROOT (Docker cold build: $DANTE_BUILD_NO_CACHE)"
`, quote(fmt.Sprint(cold)), quote(fmt.Sprint(config.Rebuild != nil && *config.Rebuild)), digest, quote(base64.StdEncoding.EncodeToString([]byte(cargoRecipes))), quote(base64.StdEncoding.EncodeToString([]byte(cargoDocker))))
}
