#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Sourced by dsx-site.sh and the site scripts that do the same work for each guest, BMC or address.
#
#   dsx_parallel FUNCTION ITEM...
#
# Runs FUNCTION ITEM for each ITEM, at most DSX_SITE_PARALLEL (default 8) at a time, each in its own subshell with
# errexit and pipefail. Each line that a run writes, to stdout or stderr, goes to stdout with the prefix "[ITEM] ".
# The runs share nothing: a run that must give a result to the caller writes it to a file of its own. dsx_parallel
# waits for every run. It returns 0 when all of them passed; otherwise it names each ITEM that failed, with its exit
# status, on stderr and returns 1.
#
# Call dsx_parallel as a plain command, never as the condition of if, while or until, nor before || or && or after !.
# In those places bash ignores errexit in everything the call runs, the runs' subshells included, so a run would go
# on after a failed command. dsx_parallel refuses to start there and returns 2.
#
# dsx_parallel uses wait -n to hold the cap, so the caller must not have background jobs of its own running.
#
# The cap stays small: every run calls the operator's vm, and each vm command waits for the VM daemon's state lock
# (dsx-site.sh sets that wait to 120 s).

# _dsx_parallel_prefix ITEM: copy stdin to stdout, each line prefixed with "[ITEM] ".
_dsx_parallel_prefix() {
  local line
  while IFS= read -r line || [[ -n $line ]]; do
    printf '[%s] %s\n' "$1" "$line"
  done
}

dsx_parallel() {
  local function=$1 limit=${DSX_SITE_PARALLEL:-8} item probe results index status saved_traps
  shift
  local -a items=("$@") pids=() failures=()
  local -A seen=()
  [[ $limit =~ ^[1-9][0-9]*$ ]] || { echo "dsx_parallel: DSX_SITE_PARALLEL must be a positive integer, not '$limit'" >&2; return 2; }
  declare -F "$function" >/dev/null || { echo "dsx_parallel: $function is not a function" >&2; return 2; }
  # A subshell with errexit stops at false, unless bash ignores errexit where dsx_parallel was called.
  probe=$( (set -e; false; echo ignored); : )
  [[ $probe != ignored ]] ||
    { echo "dsx_parallel: called where bash ignores errexit (if, while, until, ||, && or !); $function not run" >&2; return 2; }
  for item in "${items[@]}"; do
    [[ -z ${seen[$item]+set} ]] || { echo "dsx_parallel: $item is given twice" >&2; return 2; }
    seen[$item]=1
  done
  ((${#items[@]} > 0)) || return 0
  # Each run writes its exit status to results/INDEX as it ends.
  results=$(mktemp -d)
  # A signal to the caller stops the runs and their processes too, then reaches the caller's own trap.
  saved_traps=$(trap -p HUP INT TERM)
  trap '_dsx_parallel_stop HUP 1' HUP
  trap '_dsx_parallel_stop INT 2' INT
  trap '_dsx_parallel_stop TERM 15' TERM
  for index in "${!items[@]}"; do
    # At the cap, wait for any child to end. 127: the shell has no child left to wait for.
    while (($(_dsx_parallel_running "$results" "$index") >= limit)); do
      status=0
      wait -n || status=$?
      ((status != 127)) || break
    done
    (
      set +e
      (
        set -eo pipefail
        "$function" "${items[index]}" 2>&1 | _dsx_parallel_prefix "${items[index]}"
      )
      printf '%s\n' "$?" >"$results/$index.part" && mv -f -- "$results/$index.part" "$results/$index"
    ) &
    pids+=("$!")
  done
  # Only these runs are waited for, not other background jobs of the caller.
  wait "${pids[@]}" || true
  for index in "${!items[@]}"; do
    if [[ -f $results/$index ]]; then
      status=$(<"$results/$index")
    else
      # The run was killed before it could record its status.
      status=killed
    fi
    [[ $status == 0 ]] || failures+=("${items[index]} (exit $status)")
  done
  rm -rf -- "$results"
  _dsx_parallel_restore_traps
  if ((${#failures[@]} > 0)); then
    printf 'dsx_parallel: %s failed for %d of %d: %s\n' "$function" "${#failures[@]}" "${#items[@]}" "${failures[*]}" >&2
    return 1
  fi
}

# _dsx_parallel_running RESULTS STARTED: how many of the first STARTED runs have not recorded their exit status yet.
_dsx_parallel_running() {
  local index running=0
  for ((index = 0; index < $2; index++)); do
    [[ -f $1/$index ]] || running=$((running + 1))
  done
  printf '%s\n' "$running"
}

_dsx_parallel_restore_traps() {
  trap - HUP INT TERM
  eval "$saved_traps"
}

# _dsx_parallel_children PID: the PIDs of the children of PID, from /proc (pgrep where the kernel does not list them).
_dsx_parallel_children() {
  if [[ -r /proc/$1/task/$1/children ]]; then
    cat /proc/"$1"/task/*/children 2>/dev/null || true
  else
    pgrep -P "$1" 2>/dev/null || true
  fi
}

# _dsx_parallel_state PID: the process state letter of PID (Z for a zombie), or nothing when there is no such process.
_dsx_parallel_state() {
  local stat
  { stat=$(<"/proc/$1/stat"); } 2>/dev/null || return 0
  stat=${stat##*) }
  printf '%s\n' "${stat%% *}"
}

# _dsx_parallel_tree PID: print PID and every process under it, each held (SIGSTOP) before its children are listed,
# so that none starts a new child meanwhile.
_dsx_parallel_tree() {
  local child
  kill -s STOP "$1" 2>/dev/null || return 0
  printf '%s\n' "$1"
  for child in $(_dsx_parallel_children "$1"); do
    _dsx_parallel_tree "$child"
  done
}

# _dsx_parallel_alive PID...: true while one of the processes still runs. An exited run that is not waited for yet
# (a zombie) does not count.
_dsx_parallel_alive() {
  local pid
  for pid in "$@"; do
    [[ $(_dsx_parallel_state "$pid") != @(|Z) ]] && return 0
  done
  return 1
}

# _dsx_parallel_stop SIGNAL NUMBER: the trap of dsx_parallel (it reads dsx_parallel's pids, results and saved_traps).
# It ends every run and every process under it: SIGTERM, then SIGKILL for what is left after 5 s. Then it removes the
# results, restores the caller's traps and sends the signal again, which runs the caller's trap. The shell exits with
# 128 + NUMBER when that trap returns.
_dsx_parallel_stop() {
  local pid tries
  local -a tree=()
  for pid in "${pids[@]}"; do
    mapfile -t -O "${#tree[@]}" tree < <(_dsx_parallel_tree "$pid")
  done
  for pid in ${tree[@]+"${tree[@]}"}; do
    kill -s TERM "$pid" 2>/dev/null || true
    kill -s CONT "$pid" 2>/dev/null || true
  done
  for ((tries = 50; tries > 0 && ${#tree[@]} > 0; tries--)); do
    _dsx_parallel_alive "${tree[@]}" || break
    sleep 0.1
  done
  for pid in ${tree[@]+"${tree[@]}"}; do
    kill -s KILL "$pid" 2>/dev/null || true
  done
  ((${#pids[@]} == 0)) || wait "${pids[@]}" 2>/dev/null || true
  rm -rf -- "$results"
  echo "dsx_parallel: $function stopped by SIG$1" >&2
  _dsx_parallel_restore_traps
  kill -s "$1" "$BASHPID"
  exit $((128 + $2))
}
