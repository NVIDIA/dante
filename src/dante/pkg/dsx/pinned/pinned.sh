# shellcheck shell=bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Pinned downloads: a file fetched once by URL, checked against its SHA-256 and
# kept in a cache, and a member taken from a tar archive. Prepended to the
# scripts that use it; it defines functions only.

# pinned_fetch CACHE NAME URL SHA256: prints the path of the checked download in
# CACHE (CACHE/NAME-<first 16 hex of SHA256>). A cached file is checked again on
# every call; a file that does not match is fetched again. URL is https://,
# http:// or file://.
pinned_fetch() {
  local cache=$1 name=$2 url=$3 sum=$4 file
  file=$cache/$name-${sum:0:16}
  mkdir -p -- "$cache"
  if [[ -f $file ]] && printf '%s  %s\n' "$sum" "$file" | sha256sum -c --quiet - >/dev/null 2>&1; then
    printf '%s\n' "$file"
    return 0
  fi
  rm -f -- "$file" "$file.partial"
  case $url in
    file://*) cp -- "${url#file://}" "$file.partial" ;;
    *) curl -fsSL --retry 3 -o "$file.partial" "$url" ;;
  esac || { echo "pinned: cannot download $name" >&2; return 1; }
  if ! printf '%s  %s\n' "$sum" "$file.partial" | sha256sum -c --quiet - >/dev/null 2>&1; then
    rm -f -- "$file.partial"
    echo "pinned: $name: the download does not match its sha256" >&2
    return 1
  fi
  mv -f -- "$file.partial" "$file" || { echo "pinned: cannot keep the download of $name" >&2; return 1; }
  printf '%s\n' "$file"
}

# pinned_member ARCHIVE MEMBER DEST: writes MEMBER of the tar ARCHIVE (with or
# without a leading ./) to DEST with mode 0755.
pinned_member() {
  local archive=$1 member=${2#./} dest=$3 tmp
  tmp=$(mktemp -d)
  if ! tar -xf "$archive" -C "$tmp" -- "$member" 2>/dev/null && ! tar -xf "$archive" -C "$tmp" -- "./$member" 2>/dev/null; then
    rm -rf -- "$tmp"
    echo "pinned: $member is not in $(basename -- "$archive")" >&2
    return 1
  fi
  if [[ ! -f $tmp/$member || -L $tmp/$member ]]; then
    rm -rf -- "$tmp"
    echo "pinned: $member is not a regular file" >&2
    return 1
  fi
  if ! install -m 0755 -- "$tmp/$member" "$dest"; then
    rm -rf -- "$tmp"
    echo "pinned: cannot write $dest" >&2
    return 1
  fi
  rm -rf -- "$tmp"
}
