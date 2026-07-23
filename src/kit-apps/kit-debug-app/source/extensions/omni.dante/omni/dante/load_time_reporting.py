# SPDX-FileCopyrightText: Copyright (c) 2024 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import omni.usd
import omni.activity.core as act
import json
import os
from datetime import datetime
import carb
from .webrtc_api import OmniverseAPI
import time

ENABLE_LOADTIME_REPORTING_SETTING = "/exts/omni.dante/enable_load_time_reporting"
ENABLE_DETAILED_LOADTIME_REPORTING_SETTING = "/exts/omni.dante/enable_detailed_load_time_reporting"

class LoadTimeReportingExtension:
    def __init__(self):
        super().__init__()
        self._is_detailed_tracking = False
        self._stage_event_sub = []
        self._activity_subscription_id = None
        self.activity_data = {}
        self.event_whitelist = {"USD"}
        self._first_frame_after_load = False
        self._open_start_time = 0

    def on_startup(self):

        # Try to use the modern event dispatcher system first, fall back to legacy system
        event_mappings = [
            (omni.usd.StageEventType.OPENING,   lambda _: self._on_stage_opening(), False),
            (omni.usd.StageEventType.OPEN_FAILED, lambda _: self._on_open_failed(), False,),
            (omni.usd.StageEventType.ASSETS_LOADED, lambda _: self._on_assets_loaded(), False,),
            (omni.usd.StageEventType.OPENED, lambda _: self._on_stage_opened(), False,),
            (omni.usd.StageRenderingEventType.NEW_FRAME, lambda _: self._on_new_frame(), True,),
        ]
        # Listen to USD stage activity with backward compatibility
        usd_context = omni.usd.get_context()

        # TODO: Remove branching when we no longer need to support Kit 106.5
        if hasattr(usd_context, "stage_event_name"):
            # Modern event dispatcher system (Kit 107.0+)
            event_dispatcher = carb.eventdispatcher.get_eventdispatcher()
            for event, func, render_event in event_mappings:
                event_name = usd_context.stage_rendering_event_name(event) if render_event else usd_context.stage_event_name(event)
                self._stage_event_sub.append(
                    event_dispatcher.observe_event(
                        observer_name=f"devtech.sample.activity_report:activity_report:{event_name}",
                        event_name=event_name,
                        on_event=func,
                    )
                )
        else:
            # Legacy event system for backward compatibility (Kit 106.5 and earlier)
            carb.log_warn(
                "Extension startup - Falling back to legacy event system for backward compatibility"
            )
            for event, func, render_event in event_mappings:
                if render_event:
                    self._stage_event_sub.append(
                        usd_context.get_rendering_event_stream().create_subscription_to_pop_by_type(
                            event_type=event,
                            fn=func,
                            name="devtech.sample.activity_report:activity_report",
                        )
                    )
                else:
                    self._stage_event_sub.append(
                        usd_context.get_stage_event_stream().create_subscription_to_pop_by_type(
                            event_type=event,
                            fn=func,
                            name="devtech.sample.activity_report:activity_report",
                        )
                    )
                    
        carb.log_info(
            "Extension startup - Activity events will be written to JSON and printed to console"
        )

    def on_shutdown(self):

        if self._is_detailed_tracking:
            self._on_stop_detailed_tracking(failed=True)
        if self._stage_event_sub:
            self._stage_event_sub.clear()
        carb.log_info(
            "Extension shutdown - Activity report written to JSON and printed to console"
        )

    def _on_start_detailed_tracking(self):
        if not carb.settings.get_settings().get(ENABLE_DETAILED_LOADTIME_REPORTING_SETTING):
            return
        self._is_detailed_tracking = True
        # Initialize activity data collection
        self.activity_data = {}
        # create callback when activity event dispatching on the stream
        self._activity_subscription_id = act.get_instance().create_callback_to_pop(
            self._activity_callback
        )
        carb.log_info("Start detailed load activity tracking")

    def _on_stop_detailed_tracking(self, failed: bool = False):
        if not self._is_detailed_tracking:
            return
        self._is_detailed_tracking = False
        identifier = "failed"
        if not failed:
            identifier = (
                omni.usd.get_context().get_stage().GetRootLayer().GetDisplayName()
            )

        # Unsubscribe from activity events
        act.get_instance().remove_callback(self._activity_subscription_id)
        carb.log_info("Stop detailed load activity tracking")
        #carb.log_info(f"USD Load Report: {self.activity_data}") # Don't print the log just save to file and send through webrtc messaging
        self._write_activity_report(identifier, failed)

    def _on_stage_opening(self):
        self._open_start_time = time.time()
        carb.log_info(f"{0.0}: Opening stage (omni.usd.StageEventType.OPENING)")
        OmniverseAPI.sendToWebClient(
            "load_event", {
                "event_type": "omni.usd.StageEventType.OPENING", 
                "time": 0.0, 
                "description": "Open Stage Started"
            }
        )
        self._on_start_detailed_tracking()

    def _on_stage_opened(self):
        elapsed_time = time.time() - self._open_start_time
        carb.log_info(f"{elapsed_time}: Stage Opened (omni.usd.StageEventType.OPENED)")
        OmniverseAPI.sendToWebClient(
            "load_event", {
                "event_type": "omni.usd.StageEventType.OPENED", 
                "time": elapsed_time, 
                "description": "Stage Opened (USD Only)"
            }
        )

    def _on_open_failed(self):
        self._on_stop_detailed_tracking(failed=True)
        
    def _on_assets_loaded(self):
        elapsed_time = time.time() - self._open_start_time
        carb.log_info(f"{elapsed_time}: Assets Loaded (omni.usd.StageEventType.ASSETS_LOADED)")
        OmniverseAPI.sendToWebClient(
            "load_event", {
                "event_type": "omni.usd.StageEventType.ASSETS_LOADED", 
                "time": elapsed_time, 
                "description": "Assets Loaded (USDs, Materials, Textures, Shaders)"
            }
        )
        self._first_frame_after_load = True
        self._on_stop_detailed_tracking(failed=False)

    def _on_new_frame(self):
        if self._first_frame_after_load:
            elapsed_time = time.time() - self._open_start_time
            carb.log_info(f"{elapsed_time}: First Frame after Load (omni.usd.StageRenderingEventType.NEW_FRAME)")
            OmniverseAPI.sendToWebClient(
                "load_event", {
                    "event_type": "omni.usd.StageEventType.NEW_FRAME", 
                    "time": elapsed_time, 
                    "description": "First Frame after Load (User can interact again)"
                }
            )
            self._first_frame_after_load = False

    def _activity_callback(self, node: act.INode):
        if node.name in self.event_whitelist:
            self._process_node(node, self.activity_data)

    def _process_event(self, event: act.IEvent, node_data: dict):
        if event.event_type == act.EventType.BEGAN:
            event_data = {
                "start_time_us": event.event_timestamp,
            }
            node_data.setdefault("events", []).append(event_data)
        elif event.event_type == act.EventType.ENDED:
            if len(node_data.get("events", [])) == 0:
                carb.log_error(f"No started event for {node_data.keys()}")
                return
            event_index = node_data.get("finished_event_count", 0)
            event_data = node_data["events"][event_index]
            node_data["finished_event_count"] = event_index + 1
            if "start_time_us" not in event_data:
                carb.log_error(
                    f"Ended event before started event for {node_data.keys()}"
                )
                return
            if "end_time_us" in event_data:
                carb.log_error(f"Ended event already exists for {node_data.keys()}")
                return
            event_data["end_time_us"] = event.event_timestamp

            duration = event.event_timestamp - event_data["start_time_us"]
            event_data["duration_us"] = duration
            node_data["total_duration_us"] = (
                node_data.get("total_duration_us", 0) + duration
            )
            # Not expected to have different size in the same node, so we can use the last one
            size = event.payload.get_dict().get("size", 0)
            if size != 0:
                node_data["size_bytes"] = size

    def _process_node(self, node: act.INode, parent_node_data: dict = None):
        # Create node data structure
        node_data = parent_node_data.get(node.name, {})

        # Process events for this node
        for event_id in range(node.event_count):
            event = node.get_event(event_id)
            self._process_event(event, node_data)

        # Process child nodes recursively
        for node_id in range(node.child_count):
            child = node.get_child(node_id)
            self._process_node(child, node_data)

        parent_node_data[node.name] = node_data

    def _write_activity_report(self, identifier: str, failed: bool):
        """Write the collected activity data to a JSON file."""
        try:
            # Use current working directory (where Kit is launched from)
            output_dir = carb.settings.get_settings().get(
                "/exts/omni.dante/load_time_reporting_output_dir"
            )
            output_dir = carb.tokens.get_tokens_interface().resolve(output_dir)
            carb.log_info(f"Activity report output directory: {output_dir}")
            # Generate filename with timestamp
            timestamp = datetime.now().strftime("%Y%m%d_%H%M%S")
            filename = f"activity_report_{timestamp}_{identifier}.json"
            filepath = os.path.join(output_dir, filename)

            # Write to JSON file with custom serialization
            # ----------------------------
            # TODO(jshrake): This is a best effort to reduce the size of the data sent to the web-client
            # It may still be the case that the resulting data is too large to send to the web-client and
            # the send will fail silently.
            # ----------------------------
            # We can only send a maximum of ~6kb (I think) of data to the web-client in a single message
            # To reduce the size of the data sent to the web-client:
            # - Recursively walk through the data and remove the events key
            # - Rename the key total_duration_us to duration_us
            # - Rename the key size_bytes to bytes
            # - Delete the key finished_event_count
            def remove_events(data):
                if "events" in data:
                    del data["events"]
                if "total_duration_us" in data:
                    data["duration_us"] = data["total_duration_us"]
                    del data["total_duration_us"]
                if "size_bytes" in data:
                    data["bytes"] = data["size_bytes"]
                    del data["size_bytes"]
                if "finished_event_count" in data:
                    del data["finished_event_count"]
                for _, value in data.items():
                    if isinstance(value, dict):
                        remove_events(value)

            slim_activity_data = self.activity_data
            remove_events(slim_activity_data)
            try:
                with open(filepath, "w", encoding="utf-8") as f:
                    json.dump(slim_activity_data, f, indent=2, ensure_ascii=False)
                carb.log_info(f"Activity report written to: {filepath}")
            except Exception as e:
                carb.log_error(f"Error writing activity report: {e}")

            # Send the activity report to the web-client, if the debug app api is available

            # There are times when:
            # scene loading passes
            # no events are sent
            # As a fallback, if we succeed, send at least one message
            # failed == True makes any_sent == True right off the bat
            # We'll send a follow-up if any_sent is False
            any_sent = False or failed
            try:
                usd_data = slim_activity_data.get("USD", {})
                read_data = usd_data.get("Read", {})
                for key, value in read_data.items():
                    OmniverseAPI.sendToWebClient(
                        "activity_report", {"USD": {"Read": {key: value}}}
                    )
                    any_sent = True
                pass
            except Exception as e:
                carb.log_warn(f"Failed to send activity report to web client: {e}")
            if not any_sent:
                OmniverseAPI.sendToWebClient(
                    "activity_report", {"USD": {"Read": {"DUMMY-REPORT-TO-DANTE-TEAM": 0.0}}}
                )

        except Exception as e:
            carb.log_error(f"Error writing activity report: {e}")
