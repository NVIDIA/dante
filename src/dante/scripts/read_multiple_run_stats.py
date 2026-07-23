#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""
Dante Result Analysis Script
Analyzes execution times for validate-application across different concurrent instances
This script reads the stats.json file for each run (using read_stats.py) and aggregates the data.
"""

import json
import os
import subprocess
import argparse
import pandas as pd
from pathlib import Path
from datetime import datetime


def parse_timestamp(timestamp_str):
    """Parse ISO timestamp to datetime object"""
    return datetime.fromisoformat(timestamp_str.replace("Z", "+00:00"))


def extract_validate_application_time(log_file_path):
    """Extract start and end time for validate-application from a log file"""
    try:
        with open(log_file_path, "r") as f:
            data = json.load(f)

        # Get validate-application section
        if "validate-application" not in data:
            return None

        validate_app = data["validate-application"]

        # Get start time
        start_time_str = validate_app.get("started_at")
        if not start_time_str:
            return None

        start_time = parse_timestamp(start_time_str)

        # Find the completion timestamp from executeTasks
        execute_tasks = validate_app.get("action_log", {}).get("executeTasks", [])
        end_time = None

        for task in execute_tasks:
            if "completed successfully" in task.get("message", ""):
                end_time_str = task.get("timestamp")
                if end_time_str:
                    end_time = parse_timestamp(end_time_str)
                    break

        if not end_time:
            return None

        # Calculate duration
        duration = (end_time - start_time).total_seconds()

        return {
            "start_time": start_time,
            "end_time": end_time,
            "duration_seconds": duration,
            "duration_minutes": duration / 60,
        }

    except Exception as e:
        print(f"Error processing {log_file_path}: {e}")
        return None


def run_read_stats(folder_name):
    """Run read_stats.py for a specific folder and return aggregated stats"""
    try:
        result = subprocess.run(
            ["python", "read_stats.py", "--folder", folder_name],
            capture_output=True,
            text=True,
            cwd=".",
        )

        if result.returncode != 0:
            return None

        # Read the generated aggregated_stats.json
        if os.path.exists("aggregated_stats.json"):
            with open("aggregated_stats.json", "r") as f:
                stats_data = json.load(f)

            # Rename to avoid overwriting on next run
            clean_folder_name = folder_name.replace("/", "_").replace("\\", "_")
            stats_filename = f"aggregated_stats_{clean_folder_name}.json"

            # Remove existing file if it exists
            if os.path.exists(stats_filename):
                os.remove(stats_filename)

            os.rename("aggregated_stats.json", stats_filename)
            return stats_data
        else:
            return None

    except Exception:
        return None


def analyze_dante_results():
    """Analyze all dante result files and generate report"""
    # Set up argument parser
    parser = argparse.ArgumentParser(
        description="Analyze Dante results and generate report"
    )
    parser.add_argument(
        "--base-path",
        "-b",
        default="results",
        help="Base path to search for results (default: results)",
    )

    # Parse command line arguments
    args = parser.parse_args()

    base_path = Path(args.base_path)
    results = []
    streaming_stats = {}

    # Define the concurrent instance folders
    instance_folders = {
        "1cs": 1,
        "8cs": 8,
        "16cs": 16,
        "32cs": 32,
        "64cs": 64,
        "120cs": 120,
    }

    for folder_name, concurrent_instances in instance_folders.items():
        folder_path = base_path / folder_name
        if not folder_path.exists():
            print(f"Warning: Folder {folder_path} not found")
            continue

        # Get streaming performance stats using read_stats.py
        full_folder_path = f"{args.base_path}/{folder_name}"
        stats_data = run_read_stats(full_folder_path)
        if stats_data:
            streaming_stats[concurrent_instances] = stats_data

        # Find all log.json files in this folder
        log_files = list(folder_path.glob("**/log.json"))

        for log_file in log_files:
            # Extract instance ID from path
            parts = log_file.parts
            if len(parts) >= 3:
                instance_id = parts[-3] if parts[-2].startswith("2025-") else parts[-2]
            else:
                instance_id = "unknown"

            timing_data = extract_validate_application_time(log_file)

            if timing_data:
                results.append(
                    {
                        "concurrent_instances": concurrent_instances,
                        "instance_id": instance_id,
                        "log_file": str(log_file),
                        "start_time": timing_data["start_time"],
                        "end_time": timing_data["end_time"],
                        "duration_seconds": timing_data["duration_seconds"],
                        "duration_minutes": timing_data["duration_minutes"],
                    }
                )
            else:
                pass  # Skip failed extractions silently

    return results, streaming_stats, instance_folders


def generate_streaming_report(streaming_stats):
    """Generate streaming performance report - removed for concise output"""
    # Detailed streaming metrics section removed for concise output
    pass


def generate_streaming_summary_and_comparison(streaming_stats, instance_folders):
    """Generate streaming performance summary and comparison table"""
    if not streaming_stats:
        return

    print("\n" + "=" * 80)
    print("STREAMING METRICS SUMMARY")
    print("=" * 80)

    # Define metrics for summary
    metrics = {
        "stream_scene_ready_duration": "Scene Ready Duration (min)",
        "stream_round_trip_time": "Round Trip Time (ms)",
        "stream_kit_reported_fps": "Kit Reported FPS",
        "stream_browser_reported_fps": "Browser Reported FPS",
    }

    # Get sorted instance counts
    sorted_instances = sorted(instance_folders.values())

    # Create dynamic header
    header = f"{'Metric':<25}"
    for instances in sorted_instances:
        header += f" {f'{instances} Inst':<12}"
    print(header)

    # Calculate dynamic separator length
    separator_length = 25 + (len(sorted_instances) * 13)  # 13 = 12 + 1
    print("-" * separator_length)

    for metric_key, display_name in metrics.items():
        values = []
        for concurrent_instances in sorted_instances:
            if (
                concurrent_instances in streaming_stats
                and metric_key in streaming_stats[concurrent_instances]
            ):
                avg = streaming_stats[concurrent_instances][metric_key].get("avg", 0)

                # Convert milliseconds to minutes for scene ready duration
                if metric_key == "stream_scene_ready_duration":
                    avg = avg / 60000  # Convert ms to minutes

                values.append(f"{avg:.2f}")
            else:
                values.append("N/A")

        # Truncate display name if too long
        short_name = display_name[:24]

        # Build dynamic row
        row = f"{short_name:<25}"
        for value in values:
            row += f" {value:<12}"
        print(row)


def generate_report(results, streaming_stats, instance_folders):
    """Generate comprehensive report"""
    if not results:
        print("No results to analyze!")
        return

    # Convert to DataFrame for easier analysis
    df = pd.DataFrame(results)

    print("\n" + "=" * 80)
    print("DANTE VALIDATE-APPLICATION EXECUTION TIME ANALYSIS")
    print("=" * 80)

    # Summary statistics by concurrent instances
    summary = (
        df.groupby("concurrent_instances")
        .agg(
            {
                "duration_seconds": ["count", "mean", "median", "std", "min", "max"],
                "duration_minutes": ["mean", "median", "min", "max"],
            }
        )
        .round(2)
    )

    print("\nSUMMARY STATISTICS:")
    print("-" * 50)
    print(
        f"{'Concurrent Instances':<20} {'Count':<8} {'Avg (sec)':<12} {'Median (sec)':<14} {'Min (sec)':<12} {'Max (sec)':<12} {'Std Dev':<12}"
    )
    print("-" * 90)

    for concurrent_instances in sorted(df["concurrent_instances"].unique()):
        subset = df[df["concurrent_instances"] == concurrent_instances]
        count = len(subset)
        avg_sec = subset["duration_seconds"].mean()
        median_sec = subset["duration_seconds"].median()
        min_sec = subset["duration_seconds"].min()
        max_sec = subset["duration_seconds"].max()
        std_sec = subset["duration_seconds"].std()

        print(
            f"{concurrent_instances:<20} {count:<8} {avg_sec:<12.2f} {median_sec:<14.2f} {min_sec:<12.2f} {max_sec:<12.2f} {std_sec:<12.2f}"
        )

    # Detailed results section removed for concise output

    # Save detailed results to CSV - overall and individual files
    df_export = df.copy()
    df_export["start_time_str"] = df_export["start_time"].dt.strftime(
        "%Y-%m-%d %H:%M:%S UTC"
    )
    df_export["end_time_str"] = df_export["end_time"].dt.strftime(
        "%Y-%m-%d %H:%M:%S UTC"
    )

    # Save overall CSV
    csv_file = "dante_execution_times_all.csv"
    df_export[
        [
            "concurrent_instances",
            "instance_id",
            "duration_seconds",
            "duration_minutes",
            "start_time_str",
            "end_time_str",
            "log_file",
        ]
    ].to_csv(csv_file, index=False)

    # CSV files saved silently for data export

    # Performance insights
    print("\n\nPERFORMANCE INSIGHTS:")
    print("-" * 50)

    avg_by_instances = (
        df.groupby("concurrent_instances")["duration_minutes"].mean().sort_index()
    )

    print("Average execution time by concurrent instances:")
    for instances, avg_time in avg_by_instances.items():
        print(f"  {instances:2d} instances: {avg_time:6.2f} minutes")

    # Calculate scaling efficiency
    baseline = avg_by_instances.iloc[0]  # First (lowest) concurrent instance count
    print(
        f"\nScaling efficiency (compared to {avg_by_instances.index[0]} instances baseline):"
    )
    for instances, avg_time in avg_by_instances.items():
        efficiency = baseline / avg_time * 100
        print(f"  {instances:2d} instances: {efficiency:6.1f}% efficiency")

    # Generate streaming performance summary
    generate_streaming_summary_and_comparison(streaming_stats, instance_folders)


if __name__ == "__main__":
    results, streaming_stats, instance_folders = analyze_dante_results()

    if results:
        generate_report(results, streaming_stats, instance_folders)
    else:
        print("No valid results found to analyze.")
