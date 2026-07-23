# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import asyncio
import os
import zipfile
import tempfile

import carb
import omni.kit.actions.core
import omni.kit.app
from omni.kit.command_macro.core import OmniKitPerfMacroCore
from omni.kit.command_macro.core.macro_manager import MacroStackManager
from omni.kit.command_macro.core.metrics.collector_utils import get_collector_by_name, dump_metrics_to_file
from omni.kit.command_macro.core.samples import macro_samples_by_name

from ..webrtc_api import OmniverseAPI

EXTENSION_NAME = "omni.dante"
app = OmniverseAPI()

def zip_folder(folder_path, output_path):
    with zipfile.ZipFile(output_path, "w", zipfile.ZIP_DEFLATED) as zipf:
        for root, _, files in os.walk(folder_path):
            for file in files:
                file_path = os.path.join(root, file)
                arcname = os.path.relpath(file_path, folder_path)
                try:
                    zipf.write(file_path, arcname)
                except Exception as e:
                    carb.log_error(f"Failed to zip file: {file_path} {e}")

class CommandMacroProxy:
    """Proxy class for interfacing with command macros and their execution."""

    def __init__(self):
        self._macro_manager = None
        self._action_registry = None

    def startup(self):
        """Initialize the macro manager and register actions."""
        # Setup macro manager
        self._macro_manager = OmniKitPerfMacroCore.startup_macro_manager or MacroStackManager(use_prev=True)

        # Register actions
        self._action_registry = omni.kit.actions.core.get_action_registry()
        self._action_registry.register_action(
            EXTENSION_NAME, "start_macro", lambda data: asyncio.ensure_future(self.start_macro(data))
        )
        self._action_registry.register_action(EXTENSION_NAME, "stop_macro", self._macro_manager.stop_macro)

    def shutdown(self):
        """Clean up resources and unregister actions."""
        if self._action_registry:
            self._action_registry.deregister_all_actions_for_extension(EXTENSION_NAME)
        self._macro_manager = None
        self._action_registry = None

    async def start_macro(self, data):
        """Start running a macro.

        Args:
            data: Dictionary containing either:
                - macro_name: The name of the macro to run (string)
                - macro_json: JSON string containing the macro definition
        """
        # Check if macro manager is initialized
        if self._macro_manager is None:
            carb.log_error("Macro manager is not initialized. Call startup() first.")
            return

        # Handle both old format (string) and new format (dict)
        if isinstance(data, str):
            # Backward compatibility: treat string as macro_name
            macro_name = data
            macro_json = None
        elif isinstance(data, dict):
            macro_name = data.get("macro_name")
            macro_json = data.get("macro_json")
        else:
            carb.log_error(f"Invalid data type for start_macro: {type(data)}")
            return

        # Load Macro from JSON or by name
        if macro_json:
            carb.log_info("[COMMAND_MACRO] Loading macro from JSON content")
            try:
                import json
                macro_list = json.loads(macro_json)
                carb.log_info(f"[COMMAND_MACRO] Parsed macro JSON: {type(macro_list)}")
                self._macro_manager.set_macro_list(macro_list)
            except json.JSONDecodeError as e:
                carb.log_error(f"Failed to parse macro JSON: {e}")
                OmniverseAPI.sendToWebClient("command_macro_result", {
                    "response": {
                        "macro_result": "ERROR",
                        "error": f"Invalid JSON: {str(e)}"
                    }
                })
                return
            except Exception as e:
                carb.log_error(f"Failed to load macro from JSON: {e}")
                OmniverseAPI.sendToWebClient("command_macro_result", {
                    "response": {
                        "macro_result": "ERROR",
                        "error": f"Failed to load macro: {str(e)}"
                    }
                })
                return
        elif macro_name:
            carb.log_info(f"[COMMAND_MACRO] Loading macro by name: {macro_name}")
            if macro_name not in macro_samples_by_name:
                carb.log_error(f"Macro {macro_name} not found")
                OmniverseAPI.sendToWebClient("command_macro_result", {
                    "response": {
                        "macro_result": "ERROR",
                        "error": f"Macro '{macro_name}' not found"
                    }
                })
                return
            self._macro_manager.set_macro_list(macro_samples_by_name[macro_name])
        else:
            carb.log_error("Neither macro_name nor macro_json provided")
            OmniverseAPI.sendToWebClient("command_macro_result", {
                "response": {
                    "macro_result": "ERROR",
                    "error": "Neither macro_name nor macro_json provided"
                }
            })
            return
        # Skip 10 frames before starting macro to ensure stable state
        for _ in range(10):
            await omni.kit.app.get_app().next_update_async()

        carb.log_info(f"[COMMAND_MACRO] Starting macro execution for: {macro_name or 'JSON macro'}")

        try:
            results = await self._macro_manager.run_macro(get_collector_by_name("rpm"))
        except Exception as e:
            error_msg = f"Macro execution failed (Stage loading failed in batch mode): {str(e)}"
            carb.log_error(f"[COMMAND_MACRO] {error_msg}")
            OmniverseAPI.sendToWebClient("command_macro_result", {
                "response": {
                    "macro_result": "ERROR",
                    "error": error_msg
                }
            })
            return

        if results is None:
            carb.log_warn("[COMMAND_MACRO] run_macro returned None - treating as empty results")
            results = []

        carb.log_info(f"[COMMAND_MACRO] Macro execution completed. Results count: {len(results)}")

        # Check if Stage loading failed (last_loaded_stage will be empty if LoadStage failed)
        # This is critical for detecting Stage loading failures in interactive mode
        if hasattr(self._macro_manager, 'last_loaded_stage'):
            if not self._macro_manager.last_loaded_stage:
                error_msg = "Stage loading failed - last_loaded_stage is empty (USD file may be invalid or inaccessible)"
                carb.log_error(f"[COMMAND_MACRO] {error_msg}")
                OmniverseAPI.sendToWebClient("command_macro_result", {
                    "response": {
                        "macro_result": "ERROR",
                        "error": error_msg
                    }
                })
                return
            else:
                carb.log_info(f"[COMMAND_MACRO] Stage loaded successfully: {self._macro_manager.last_loaded_stage}")

        carb.log_info(f"[COMMAND_MACRO] Starting to process macro results for: {macro_name or 'JSON macro'}")
        try:
            # Get benchmark results and send directly as JSON instead of S3 upload
            benchmark_results = self._macro_manager.get_all_benchmark_results()
            carb.log_info(f"[COMMAND_MACRO] Got benchmark results: {type(benchmark_results)}")
            output_folder = dump_metrics_to_file(benchmark_results)
            carb.log_info(f"[COMMAND_MACRO] Output folder: {output_folder}")

            # Find and read the default_benchmark_name_reggie_results_1.json file
            reggie_results_file = None
            for root, dirs, files in os.walk(output_folder):
                for file in files:
                    carb.log_info(f"[COMMAND_MACRO] Found file: {file}")
                    if file.startswith("default_benchmark_name_reggie_results") and file.endswith(".json"):
                        reggie_results_file = os.path.join(root, file)
                        carb.log_info(f"[COMMAND_MACRO] Found reggie results file: {reggie_results_file}")
                        break
                if reggie_results_file:
                    break

            if reggie_results_file and os.path.exists(reggie_results_file):
                # Read and parse JSON file content
                with open(reggie_results_file, 'r') as f:
                    import json
                    benchmark_data = json.load(f)

                # Extract samples section
                if "samples" not in benchmark_data:
                    carb.log_warn("No 'samples' section found in benchmark data")
                    OmniverseAPI.sendToWebClient("command_macro_result", {
                        "response": {
                            "macro_result": "NO_SAMPLES",
                            "error": "No samples section found"
                        }
                    })
                    return

                if "metadata" in benchmark_data:
                    metadata = benchmark_data["metadata"]
                    # Send metadata in the format Go expects
                    message_data = {
                        "response": {
                            "macro_result": "METADATA",
                            "metadata": metadata
                        }
                    }
                    OmniverseAPI.sendToWebClient("command_macro_result", message_data)

                samples = benchmark_data["samples"]
                carb.log_info(f"Found {len(samples)} sample categories in benchmark data")

                # Parse CSV events for timing information
                self._parse_csv_events(output_folder, samples.keys())

                # Send each sample category separately to avoid size limits
                for sample_name, sample_data in samples.items():
                    carb.log_info(f"Processing sample: {sample_name}")

                    # Extract relevant metrics based on content
                    metrics_to_send = {}

                    # Always include duration if available
                    if "duration" in sample_data:
                        metrics_to_send["duration"] = sample_data["duration"]
                        carb.log_info(f"Found duration metric for {sample_name}: {sample_data['duration']}")

                    # Send individual sample data in the format Go expects
                    message_data = {
                        "response": {
                            "macro_result": "SAMPLE_DATA",
                            "sample_name": sample_name,
                            "metrics": metrics_to_send
                        }
                    }

                    OmniverseAPI.sendToWebClient("command_macro_result", message_data)

                # Send completion signal in the format Go expects
                completion_message = {
                    "response": {
                        "macro_result": "SAMPLES_COMPLETE",
                        "total_samples": len(samples)
                    }
                }
                OmniverseAPI.sendToWebClient("command_macro_result", completion_message)
            else:
                carb.log_warn("Could not find reggie results JSON file")
                OmniverseAPI.sendToWebClient("command_macro_result", {
                    "response": {
                        "macro_result": "NO_DATA",
                        "error": "Reggie results file not found"
                    }
                })
        except Exception as e:
            carb.log_error(f"[COMMAND_MACRO] Failed to send benchmark data to web client: {e}")
            # Send error message
            try:
                OmniverseAPI.sendToWebClient("command_macro_result", {
                    "response": {
                        "macro_result": "ERROR",
                        "error": str(e)
                    }
                })
            except Exception as send_error:
                carb.log_error(f"[COMMAND_MACRO] Failed to send error message: {send_error}")

    def _parse_csv_events(self, output_folder, sample_keys):
        """Parse CSV files to extract event timestamps """
        try:
            # Find the CSV file in rpm/default_benchmark_name/
            # Priority: new format (rpm_phases.csv) -> old format (ovrt_perf_events.csv)
            csv_path = None
            file_format = None  # 'new' or 'old'

            for root, dirs, files in os.walk(output_folder):
                if "rpm" in dirs:
                    rpm_path = os.path.join(root, "rpm")
                    for rpm_root, rpm_dirs, rpm_files in os.walk(rpm_path):
                        # Check for new format first
                        if "rpm_phases.csv" in rpm_files:
                            csv_path = os.path.join(rpm_root, "rpm_phases.csv")
                            file_format = 'new'
                            break
                        # Fall back to old format
                        elif "ovrt_perf_events.csv" in rpm_files:
                            csv_path = os.path.join(rpm_root, "ovrt_perf_events.csv")
                            file_format = 'old'
                            break
                if csv_path:
                    break

            if not csv_path or not os.path.exists(csv_path):
                carb.log_warn("[CSV_EVENTS] Could not find events CSV file (rpm_phases.csv or ovrt_perf_events.csv)")
                return

            carb.log_warn(f"[CSV_EVENTS] Found CSV file: {csv_path} (format: {file_format})")

            # Parse info CSV file based on detected format
            if file_format == 'new':
                info_csv_path = os.path.join(os.path.dirname(csv_path), "rpm_info.csv")
            else:
                info_csv_path = os.path.join(os.path.dirname(csv_path), "ovrt_perf_info.csv")

            event_info_map = {}

            if os.path.exists(info_csv_path):
                with open(info_csv_path, 'r') as f:
                    info_lines = f.readlines()

                # Skip header lines and parse event info
                info_data_lines = [line.strip() for line in info_lines if not line.strip().startswith('<') and line.strip()]

                for line in info_data_lines:
                    try:
                        parts = line.split(',')
                        if file_format == 'new' and len(parts) >= 3:
                            # New format: uid,parent uid,name,units,description,group tag,type
                            event_index = int(parts[0])
                            event_name = parts[2].strip()  # name is in 3rd column
                            event_info_map[event_index] = event_name
                        elif file_format == 'old' and len(parts) >= 2:
                            # Old format: index,name,type,units,description
                            event_index = int(parts[0])
                            event_name = parts[1].strip()  # name is in 2nd column
                            event_info_map[event_index] = event_name
                    except (ValueError, IndexError) as e:
                        carb.log_warn(f"[CSV_EVENTS] Error parsing info line '{line}': {e}")
                        continue
            else:
                carb.log_warn(f"[CSV_EVENTS] Info CSV file not found: {info_csv_path}")

            # Debug: Log parsed event info map
            carb.log_warn(f"[CSV_EVENTS] Parsed event_info_map: {event_info_map}")

            # Read and parse events CSV file
            with open(csv_path, 'r') as f:
                lines = f.readlines()

            # Skip header lines (starting with '<')
            data_lines = [line.strip() for line in lines if not line.strip().startswith('<') and line.strip()]

            # Define list of events to collect
            events_to_collect = [
                "FPS",
                "Main Thread",
                "Render Thread",
                "GPU Frame",
                "Process CPU Utilization",
                "GPU Utilization",
                "Process Physical Memory",
                "GPU Memory",
                "CPU Clock Average"
            ]

            # Find event indices for events we want to collect
            target_event_indices = {}
            for event_index, event_name in event_info_map.items():
                if event_name in events_to_collect:
                    target_event_indices[event_index] = event_name

            carb.log_warn(f"[CSV_EVENTS] target_event_indices: {target_event_indices}")

            # Parse data CSV file based on detected format
            if file_format == 'new':
                data_csv_path = os.path.join(os.path.dirname(csv_path), "rpm_data.csv")
            else:
                data_csv_path = os.path.join(os.path.dirname(csv_path), "ovrt_perf_data.csv")

            event_data = {}  # Dictionary: {event_index: [(timestamp, value), ...]}

            # Initialize data collections for each target event
            for event_index in target_event_indices.keys():
                event_data[event_index] = []

            if os.path.exists(data_csv_path):
                with open(data_csv_path, 'r') as f:
                    data_file_lines = f.readlines()

                # Skip header lines and parse data for target events
                data_file_data_lines = [line.strip() for line in data_file_lines if not line.strip().startswith('<') and line.strip()]

                for line in data_file_data_lines:
                    try:
                        parts = line.split(',')
                        if len(parts) >= 3:
                            event_index = int(parts[0])
                            timestamp = int(parts[1])
                            value = float(parts[2])

                            # Collect data for target events only
                            if event_index in target_event_indices:
                                event_data[event_index].append((timestamp, value))
                    except (ValueError, IndexError) as e:
                        continue  # Skip invalid lines
            else:
                carb.log_warn(f"[CSV_EVENTS] Data CSV file not found: {data_csv_path}")

            # Debug: Log event_data collection results
            for event_index, data_points in event_data.items():
                event_name = target_event_indices.get(event_index, "Unknown")
                carb.log_warn(f"[CSV_EVENTS] Collected {len(data_points)} data points for event {event_index} ({event_name})")

            # Parse events for each sample key
            for sample_key in sample_keys:
                carb.log_warn(f"[CSV_EVENTS] Looking for sample_key: '{sample_key}'")
                all_events = []

                for line in data_lines:
                    try:
                        parts = line.split(',')
                        if len(parts) >= 4:
                            uuid = parts[0]
                            timestamp = int(parts[1])
                            event_type = int(parts[2])
                            event_name = ','.join(parts[3:]).strip().rstrip(',')  # Handle commas in event name and remove trailing comma

                            # Check if this event matches our sample key
                            if event_name == sample_key:
                                all_events.append((timestamp, uuid, event_type))
                                carb.log_warn(f"[CSV_EVENTS] Found event: '{event_name}', timestamp={timestamp}, uuid={uuid}")
                    except (ValueError, IndexError) as e:
                        carb.log_warn(f"[CSV_EVENTS] Error parsing line '{line}': {e}")
                        continue

                # Process events if found
                if all_events:
                    # Sort events by timestamp (earliest first)
                    all_events.sort(key=lambda x: x[0])
                    carb.log_warn(f"[CSV_EVENTS] Found {len(all_events)} total events for '{sample_key}'")

                    # Group events by UUID and process pairs
                    events_by_uuid = {}
                    for timestamp, uuid, event_type in all_events:
                        if uuid not in events_by_uuid:
                            events_by_uuid[uuid] = []
                        events_by_uuid[uuid].append((timestamp, event_type))

                    # Calculate durations for each UUID pair
                    for uuid, events in events_by_uuid.items():
                        if len(events) >= 2:
                            # Sort by timestamp and take first as start, second as end
                            events.sort()
                            start_time = events[0][0]
                            end_time = events[1][0]

                            duration_ns = end_time - start_time
                            duration_ms = duration_ns / 1_000_000  # Convert nanoseconds to milliseconds

                            carb.log_warn(f"[CSV_EVENTS] Duration calculated for '{sample_key}': {duration_ms}ms (start: {start_time}, end: {end_time})")

                            # Extract event data within this time range for all target events
                            for event_index, event_name in target_event_indices.items():
                                values_in_range = []
                                for event_timestamp, event_value in event_data[event_index]:
                                    if start_time <= event_timestamp <= end_time:
                                        values_in_range.append((event_timestamp, event_value))

                                if values_in_range:
                                    # Send histogram data to Go for each event
                                    values_only = [val for _, val in values_in_range]
                                    histogram_message = {
                                        "response": {
                                            "macro_result": "EVENT_HISTOGRAM_DATA",
                                            "sample_name": sample_key,
                                            "event_name": event_name,
                                            "event_values": values_only,
                                            "event_count": len(values_only),
                                            "duration_ms": duration_ms
                                        }
                                    }
                                    OmniverseAPI.sendToWebClient("command_macro_result", histogram_message)
                        else:
                            carb.log_warn(f"[CSV_EVENTS] Only found {len(events)} event(s) for UUID {uuid} in '{sample_key}' - need at least 2 for start/end pair")
                # Skip samples with no events (normal for some samples)

        except Exception as e:
            carb.log_error(f"[CSV_EVENTS] Failed to parse CSV events: {e}")

    async def get_results(self):
        """Get macro execution results.

        Returns:
            The results from the macro manager, or None if not available.
        """
        return await self._macro_manager.get_results()


# Global instance for the command macro proxy
_command_macro_proxy_instance = None


def get_command_macro_proxy():
    """Get the global CommandMacroProxy instance.

    Returns:
        The global CommandMacroProxy instance, or None if not initialized.
    """
    return _command_macro_proxy_instance


def set_command_macro_proxy(instance):
    """Set the global CommandMacroProxy instance.

    Args:
        instance: The CommandMacroProxy instance to set, or None to clear.
    """
    global _command_macro_proxy_instance
    _command_macro_proxy_instance = instance


# API endpoint for starting macro via WebRTC
@app.request
def start_macro(macro_name: str = "", macro_json: str = "") -> bool:
    """WebRTC API endpoint to start a macro.

    Args:
        macro_name: The name of the macro to start (optional if macro_json is provided).
        macro_json: JSON string containing the macro definition (optional if macro_name is provided).

    Returns:
        True if the macro was successfully started, False otherwise.
    """
    proxy = get_command_macro_proxy()
    if proxy:
        # Ensure proxy is properly initialized
        if proxy._macro_manager is None:
            carb.log_warn("Proxy found but not initialized, calling startup()")
            proxy.startup()

        # Build data dict to pass to start_macro
        data = {}
        if macro_name:
            data["macro_name"] = macro_name
        if macro_json:
            data["macro_json"] = macro_json

        # Handle backward compatibility: if only macro_name, pass as string
        if macro_name and not macro_json:
            asyncio.ensure_future(proxy.start_macro(macro_name))
        else:
            asyncio.ensure_future(proxy.start_macro(data))
        return True
    return False


# API endpoint for getting macro results via WebRTC
@app.request
async def get_macro_results() -> dict:
    """WebRTC API endpoint to get macro execution results.

    Returns:
        A dictionary containing the macro results, or an empty dict if not available.
    """
    proxy = get_command_macro_proxy()
    if proxy:
        results = await proxy.get_results()
        return results if results else {}
    return {}

