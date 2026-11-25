#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Build vm-source.tar.gz, the VM source of the dsx-site catalog (dsx-site.sh build_vm_source): vmctl's main at
# VMCTL_REVISION, with the emulated devices the site runs (mlx5, power_reset_controller, rshim) taken from
# vmctl-library at LIBRARY_REVISION, where the device models now live. Nothing is patched here; bring-up applies the DSX site patches.
#
#   build-vm-source.sh <vmctl checkout> <vmctl-library checkout> <output.tar.gz>
#
# The archive is deterministic: sorted entries, root ownership, normalized modes and the vmctl commit time, so the
# same revisions always give the same SHA-256.
set -Eeuo pipefail

# vmctl-library #56: the device models on the NVIDIA module path, including the BlueField-3 RShim device and its
# reset-pending fix (#55). VMCTL_REVISION is that revision's own core pin (deps/vmctl), so the devices build against
# the core they were tested with.
readonly VMCTL_REVISION=4d651c3d6e66f8f596befdf6837bf22471283117
readonly LIBRARY_REVISION=37c96f48f6b4e17ce84c27d1e6f798f3f77f9533
# Core directories bring-up neither builds nor reads.
readonly EXCLUDED=(.codex .github docs examples integration)
readonly LIBRARY_DEVICES=(mlx5 power_reset_controller rshim)

fail() { echo "build-vm-source: $*" >&2; exit 1; }

(($# == 3)) || fail "usage: build-vm-source.sh <vmctl checkout> <vmctl-library checkout> <output.tar.gz>"
vmctl=$1 library=$2 output=$3
git -C "$vmctl" cat-file -e "$VMCTL_REVISION^{commit}" 2>/dev/null || fail "vmctl checkout lacks $VMCTL_REVISION"
git -C "$library" cat-file -e "$LIBRARY_REVISION^{commit}" 2>/dev/null || fail "vmctl-library checkout lacks $LIBRARY_REVISION"
[[ $(git -C "$vmctl" show "$VMCTL_REVISION:go.mod" | head -1) == 'module github.com/NVIDIA/vmctl' ]] ||
  fail "$VMCTL_REVISION is not vmctl"

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
tree="$work/tree"
mkdir "$tree"
git -C "$vmctl" archive "$VMCTL_REVISION" | tar -x -C "$tree"
for excluded in "${EXCLUDED[@]}"; do
  rm -rf -- "${tree:?}/$excluded"
done
for device in "${LIBRARY_DEVICES[@]}"; do
  rm -rf -- "${tree:?}/devices/$device"
  git -C "$library" archive "$LIBRARY_REVISION" "devices/$device" | tar -x -C "$tree"
  # vmctl-library builds its devices against the core in its deps/vmctl submodule; here the core is this tree.
  python3 - "$tree/devices/$device/go.mod" <<'EOF'
import sys
path = sys.argv[1]
text = open(path).read()
new = """// Checkout builds and tests use this repository; vm builds use its embedded SDK.
replace github.com/NVIDIA/vmctl => ../..
"""
for old in ("""// Use the Core revision pinned by the deps/vmctl submodule for checkout builds.
// Switch to a tagged vmctl dependency after the first Core release.
// Device package builds through vm use its embedded SDK.
replace github.com/NVIDIA/vmctl => ../../deps/vmctl
""", """// Use the Core revision pinned by the deps/vmctl submodule for checkout builds.
// Device package builds through vm use its embedded SDK.
replace github.com/NVIDIA/vmctl => ../../deps/vmctl
"""):
    if text.count(old) == 1:
        open(path, "w").write(text.replace(old, new))
        break
else:
    sys.exit(f"{path}: unexpected vmctl replace directive")
EOF
done

commit_time=$(git -C "$vmctl" log -1 --format=%ct "$VMCTL_REVISION")
cat >"$tree/VM-SOURCE.md" <<EOF
# DSX site VM source

- vmctl \`$VMCTL_REVISION\` (main), without ${EXCLUDED[*]}
- \`devices/\`: ${LIBRARY_DEVICES[*]} from vmctl-library \`$LIBRARY_REVISION\` (main), with
  their \`replace\` pointing at this tree instead of vmctl-library's \`deps/vmctl\` submodule

Built by DANTE's dsx-site \`build-vm-source.sh\`. Bring-up applies the DSX site patches.
\`source-manifest.sha256\` lists every other file.
EOF
(cd "$tree" && find . -type f ! -name source-manifest.sha256 ! -name VM-SOURCE.md -print0 | LC_ALL=C sort -z |
  xargs -0 shasum -a 256 | sed 's#  \./#  #' >source-manifest.sha256)

python3 - "$tree" "$output" "$commit_time" <<'EOF'
import gzip, io, os, stat, sys, tarfile
root, output, mtime = sys.argv[1], sys.argv[2], int(sys.argv[3])
entries = []
for directory, dirs, files in os.walk(root):
    dirs.sort()
    for name in sorted(dirs + files):
        path = os.path.join(directory, name)
        entries.append((os.path.relpath(path, root), path))
entries.sort()
buffer = io.BytesIO()
with tarfile.open(fileobj=buffer, mode="w", format=tarfile.PAX_FORMAT) as tar:
    for name, path in entries:
        info = tar.gettarinfo(path, arcname=name)
        info.uid = info.gid = 0
        info.uname = info.gname = ""
        info.mtime = mtime
        if info.isdir():
            info.mode = 0o755
        elif info.isfile():
            info.mode = 0o755 if os.stat(path).st_mode & stat.S_IXUSR else 0o644
        if info.isfile():
            with open(path, "rb") as handle:
                tar.addfile(info, handle)
        else:
            tar.addfile(info)
with open(output, "wb") as handle:
    with gzip.GzipFile(filename="", mode="wb", fileobj=handle, mtime=0, compresslevel=9) as compressed:
        compressed.write(buffer.getvalue())
EOF
echo "$(shasum -a 256 "$output" | awk '{print $1}')  $output"
