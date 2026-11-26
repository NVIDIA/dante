#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""
Python program to read stats.json file and store it as a Python dictionary.
"""

import json
import os
import argparse
from functools import reduce


def find_files_by_name(root_path, target_file_name):
    """
    Recursively traverse the root_path and find all files with the name target_file_name.

    Args:
        root_path (str): The root directory path to start searching from
        target_file_name (str): The name of the file to search for

    Returns:
        list: A list of full file paths to all found files
    """
    found_files = []

    # Check if root_path exists and is a directory
    if not os.path.exists(root_path):
        print(f"Warning: Root path '{root_path}' does not exist")
        return found_files

    if not os.path.isdir(root_path):
        print(f"Warning: Root path '{root_path}' is not a directory")
        return found_files

    # Walk through all directories and subdirectories
    for dirpath, dirnames, filenames in os.walk(root_path):

        # Check if target_file_name exists in current directory
        if target_file_name in filenames:
            # Construct full path to the found file
            full_file_path = os.path.join(dirpath, target_file_name)
            found_files.append(full_file_path)

    return found_files

def parse_log_json(log_json_path: str):
        """
        Parse log.json and extract StageEventType timestamps.

        Args:
            log_json_path: Path to log.json file

        Returns:
            dict: Dictionary with event types as keys and timestamps as values
        """
        with open(log_json_path, "r", encoding="utf-8") as f:
            log_data = json.load(f)

        result = {}
        opening_timestamp = None
        opened_timestamp = None
        assets_loaded_timestamp = None
        other_needed_event_count = 2

        # Traverse the log data structure
        for task_name, task_data in log_data.items():
            if not isinstance(task_data, dict) or "action_log" not in task_data:
                continue

            action_log = task_data["action_log"]
            if not isinstance(action_log, dict):
                continue

            # Check each action in the action_log
            for action_name, action_entries in action_log.items():
                if not isinstance(action_entries, list):
                    continue

                for entry in action_entries:
                    if not isinstance(entry, dict) or "message" not in entry:
                        continue

                    message = entry.get("message", "")
                    timestamp = entry.get("timestamp", "")

                    # Parse Console log messages containing event_type
                    if "Load event received payload=" in message  and "StageEventType" in message:
                        if "event_type:omni.usd.StageEventType.OPENING" in message and opening_timestamp is None:
                            opening_timestamp = timestamp
                            result["omni.usd.StageEventType.OPENING"] = {"timestamp": timestamp}
                        elif "event_type:omni.usd.StageEventType.OPENED" in message and opening_timestamp is not None and opened_timestamp is None:
                            opened_timestamp = timestamp
                            result["omni.usd.StageEventType.OPENED"] = {"timestamp": timestamp}
                        elif "event_type:omni.usd.StageEventType.ASSETS_LOADED" in message and opened_timestamp is not None and assets_loaded_timestamp is None:
                            assets_loaded_timestamp = timestamp
                            result["omni.usd.StageEventType.ASSETS_LOADED"] = {"timestamp": timestamp}
                    elif ("Console log:" in message or "Load event line:" in message) and "StageEventType" in message:
                        try:
                            # Extract JSON from message
                            json_start = message.index("{")
                            json_str = message[json_start:]
                            event_data = json.loads(json_str)

                            event_type = event_data.get("payload", {}).get("event_type", "")

                            # Find OPENING first
                            if "OPENING" in event_type and opening_timestamp is None:
                                opening_timestamp = timestamp
                                result["omni.usd.StageEventType.OPENING"] = {"timestamp": timestamp}
                            # Find OPENED after OPENING
                            elif "OPENED" in event_type and opening_timestamp is not None and opened_timestamp is None:
                                opened_timestamp = timestamp
                                result["omni.usd.StageEventType.OPENED"] = {"timestamp": timestamp}
                            # Find ASSETS_LOADED after OPENED
                            elif "ASSETS_LOADED" in event_type and opened_timestamp is not None and assets_loaded_timestamp is None:
                                assets_loaded_timestamp = timestamp
                                result["omni.usd.StageEventType.ASSETS_LOADED"] = {"timestamp": timestamp}
                        except (ValueError, json.JSONDecodeError) as e:
                            print(f"Failed to parse event from message: {e}")
                            continue
                    elif "Performance test completed" in message:
                        result["performance_test_completed"] = {"timestamp": timestamp}
                        other_needed_event_count -= 1
                    elif "Starting performance test" in message:
                        result["performance_test_started"] = {"timestamp": timestamp}
                        other_needed_event_count -= 1

                    # Exit early if all events are found
                    if opening_timestamp and opened_timestamp and assets_loaded_timestamp and other_needed_event_count == 0:
                        print(f"Found all three stage events in log.json")
                        return result
        print(f"Warning: Not all stage events found in log.json")
        # print the missing events
        if opening_timestamp is None:
            print(f"  - omni.usd.StageEventType.OPENING")
        if opened_timestamp is None:
            print(f"  - omni.usd.StageEventType.OPENED")
        if assets_loaded_timestamp is None:
            print(f"  - omni.usd.StageEventType.ASSETS_LOADED")
        if other_needed_event_count > 0:
            print(f"  - performance_test_completed")
            print(f"  - performance_test_started")
        print("Above are the missing events. Please check the log.json file for the missing events.")
        return {}

def main():
    # Set up argument parser
    parser = argparse.ArgumentParser(
        description="Process stats.json files from a specified folder"
    )
    parser.add_argument(
        "--folder",
        "-f",
        default="az25_8",
        help="Folder to search for stats.json files (default: az25_8)",
    )
    parser.add_argument(
        "--task",
        "-t",
        default="validation-application",
        help="Type of stats to search for (default: validation-application)",
        choices=["validation-application", "performance-test"],
    )
    parser.add_argument(
        "--fail-fast",
        action="store_true",
        help="Exit immediately with error code if any required metrics are missing",
    )
    parser.add_argument(
        "--required-metrics",
        nargs="+",
        help="Specify custom required metrics (space-separated list). Overrides task defaults.",
    )

    # Parse command line arguments
    args = parser.parse_args()

    interesting_files = find_files_by_name(args.folder, "stats.json")
    log_files = find_files_by_name(args.folder, "log.json")
    print(f"Found {len(interesting_files)} files in folder '{args.folder}'")

    # Process all files in a single loop to avoid redundant work
    successful_stats = []
    failed_files = []

    for file_path in interesting_files:
        stat_dict, succeeded = load_stats_json_file(
            file_path, args.task, args.required_metrics, args.fail_fast
        )
        if succeeded and len(stat_dict.keys()) > 0:
            successful_stats.append(stat_dict)
        else:
            failed_files.append(file_path)
            if args.fail_fast:
                print(f"Error: Required metrics missing in {file_path}")
                exit(1)
    successful_logs = []
    failed_logs = []
    for file_path in log_files:
        log_dict = parse_log_json(file_path)
        if len(log_dict.keys()) > 0:
            successful_logs.append(log_dict)
        else:
            failed_logs.append(file_path)

    total_succeeded = len(successful_stats)
    print(f"Found {total_succeeded} successful runs out of {len(interesting_files)}")
    if total_succeeded != len(interesting_files):
        print(
            "Warning: not all runs were successful - aggregation will only include successful runs"
        )

    if failed_files:
        print(f"Warning: Excluding {len(failed_files)} failed files from aggregation:")
        for failed_file in failed_files:
            print(f"  - {failed_file}")

    if len(successful_stats) == 0:
        print("Error: No successful stats found to aggregate")
        if args.fail_fast:
            exit(1)
        return

    print(f"Aggregating {len(successful_stats)} successful stats...")

    # Aggregate only the successful stats
    aggregated_stats = reduce(reduce_stat_bundle, successful_stats)

    # Write stats to JSON file
    with open("aggregated_stats.json", "w") as json_file:
        json.dump(aggregated_stats, json_file, indent=2)
    print(
        f"Stats written to aggregated_stats.json (based on {len(successful_stats)} successful runs)"
    )


def read_stats_json(file_path="stats.json"):
    try:
        # Check if file exists
        if not os.path.exists(file_path):
            raise FileNotFoundError(f"File '{file_path}' not found.")

        # Read and parse the JSON file
        with open(file_path, "r", encoding="utf-8") as file:
            data = json.load(file)

        return data

    except FileNotFoundError as e:
        print(f"Error: {e}")
        return None
    except json.JSONDecodeError as e:
        print(f"Error: Invalid JSON format in '{file_path}': {e}")
        return None
    except Exception as e:
        print(f"Unexpected error: {e}")
        return None


def reduce_stat_bundle(lhs, rhs):
    """
    Merge two stat bundles, combining stats with the same name and adding new ones.

    Args:
        lhs (dict): Left-hand side stat bundle
        rhs (dict): Right-hand side stat bundle

    Returns:
        dict: Merged stat bundle
    """
    if not isinstance(lhs, dict) or not isinstance(rhs, dict):
        raise ValueError("Both lhs and rhs must be dictionaries")

    # Create a copy to avoid modifying the original
    result = lhs.copy()

    for stat_name in result:
        if stat_name in rhs:
            try:
                result[stat_name] = reduce_stat(result[stat_name], rhs[stat_name])
            except ValueError as e:
                print(f"Warning: Failed to merge stat '{stat_name}': {e}")
                # Keep the lhs version in case of merge failure
                continue

    for stat_name in rhs:
        if stat_name not in result:
            result[stat_name] = (
                rhs[stat_name].copy()
                if isinstance(rhs[stat_name], dict)
                else rhs[stat_name]
            )

    return result


def reduce_stat(lhs, rhs):
    # Validate input data integrity
    if not isinstance(lhs, dict) or not isinstance(rhs, dict):
        raise ValueError("Both lhs and rhs must be dictionaries")

    required_fields = ["avg", "count", "sum", "counts"]
    for field in required_fields:
        if field not in lhs or field not in rhs:
            raise ValueError(f"Missing required field '{field}' in stat data")

    # Ensure counts arrays have the same length
    if len(lhs["counts"]) != len(rhs["counts"]):
        raise ValueError("Mismatched counts array lengths in stat data")

    # Handle edge case where one or both counts are zero
    total_count = lhs["count"] + rhs["count"]
    if total_count == 0:
        # Both have zero count, keep lhs as is
        return lhs
    elif lhs["count"] == 0:
        # lhs has no data, return rhs
        return rhs.copy()
    elif rhs["count"] == 0:
        # rhs has no data, return lhs
        return lhs.copy()

    # Calculate weighted average
    lhs["avg"] = (lhs["avg"] * lhs["count"] + rhs["avg"] * rhs["count"]) / total_count

    lhs["count"] = total_count
    lhs["sum"] += rhs["sum"]
    for i in range(len(lhs["counts"])):
        lhs["counts"][i] += rhs["counts"][i]

    return lhs


def load_stats_json_file(
    file_path="stats.json",
    task="validation-application",
    required_metrics=None,
    fail_fast=False,
):
    """
    Load and validate stats from a JSON file.
    
    Args:
        file_path (str): Path to the stats.json file
        task (str): Task type (validation-application or performance-test)
        required_metrics (list): Optional list of required metric names
        fail_fast (bool): If True, exit immediately on missing metrics
        
    Returns:
        tuple: (stat_dict, success) where stat_dict contains the stats and
               success indicates if all required metrics were found
    """
    stats_data = read_stats_json(file_path)

    if stats_data is None:
        print(f"Failed to load JSON data for {file_path}")
        if fail_fast:
            print(f"Error: Cannot read stats file {file_path}")
            exit(1)
        return ({}, False)

    stat_dict = {}

    # Use custom required metrics if provided, otherwise use task defaults
    if required_metrics:
        interesting_metrics = set(required_metrics)
    elif task == "validation-application":
        interesting_metrics = set(
            [
                "stream_scene_ready_duration",
                "stream_round_trip_time",
                "stream_kit_reported_fps",
                "stream_browser_reported_fps",
            ]
        )
    elif task == "performance-test":
        interesting_metrics = set(
            [
                "performance-test_idle_fps_fps_histogram",
                "stream_round_trip_time",
                "stream_kit_reported_fps",
                "stream_browser_reported_fps",
                "first_frame_render_duration",
            ]
        )
    else:
        print(f"Invalid task: {task}")
        if fail_fast:
            print(f"Error: Invalid task type '{task}'")
            exit(1)
        return ({}, False)

    for stat in stats_data:
        stat_name = stat.get("name", "MISSING")
        if stat_name in interesting_metrics:
            # only keep some fields
            interesting_stats = {}
            interesting_stats["name"] = stat["name"]
            interesting_stats["count"] = stat["count"]
            interesting_stats["buckets"] = stat["buckets"]
            interesting_stats["counts"] = stat.get("counts", 0)
            interesting_stats["sum"] = stat.get("sum", 0)
            interesting_stats["avg"] = stat.get("avg", 0)
            # consider 0 as missing data
            if interesting_stats["avg"] == 0:
                continue
            stat_dict[stat_name] = interesting_stats

    missing_metrics = sorted(interesting_metrics.difference(stat_dict))
    if missing_metrics:
        print(
            f"Warning: Missing {len(missing_metrics)} required metrics in {file_path}"
        )
        for metric in missing_metrics:
            print(f"  - {metric}")

        if fail_fast:
            print(f"Error: Required metrics missing in {file_path}. Exiting immediately.")
            exit(1)

    return stat_dict, not missing_metrics


if __name__ == "__main__":
    main()
