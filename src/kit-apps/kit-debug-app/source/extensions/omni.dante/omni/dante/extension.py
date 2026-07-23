# SPDX-FileCopyrightText: Copyright (c) 2024 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import os
import math
import asyncio
import random as rand
import hashlib
from urllib import request

import omni.ext
import omni.usd
import omni.timeline
import omni.kit.app
import omni.kit.viewport.utility
import omni.client

import carb
import carb.events
from carb.eventdispatcher import get_eventdispatcher
from pxr import Usd, UsdLux, UsdGeom, Gf, Sdf

from .load_time_reporting import LoadTimeReportingExtension, ENABLE_LOADTIME_REPORTING_SETTING, ENABLE_DETAILED_LOADTIME_REPORTING_SETTING
from .webrtc_api import WebrtcApiExtension, OmniverseAPI, should_use_event2
from .api.command_macro_proxy import CommandMacroProxy, set_command_macro_proxy

EXTENSION_NAME = "omni.dante"

class WaitForRtx:
    """
    Helper class to wait for RTX to load
    """

    def __init__(self):
        self._wait = asyncio.Event()
        self._sub = (
            omni.usd.get_context()
            .get_rendering_event_stream()
            .create_subscription_to_push_by_type(
                int(omni.usd.StageRenderingEventType.NEW_FRAME), self._set_ready
            )
        )

    async def wait(self):
        await self._wait.wait()

    def _set_ready(self, _):
        self._wait.set()
        self._sub.unsubscribe()
        self._sub = None


class OmniDebugAppSetup(omni.ext.IExt):
    """
    Extension responsible for initializing the USD stage on application startup
    """

    def on_startup(self, _ext_id):
        self.__use_event2 = should_use_event2()
        self.setup_s3_credentials()
        self.setup_kit_ui_layout()
        self.setup_fps_reporting()
        # Command Macro Proxy
        self.command_macro_proxy = CommandMacroProxy()
        self.command_macro_proxy.startup()
        set_command_macro_proxy(self.command_macro_proxy)

        # Webrtc API Extension
        self.api_extension = WebrtcApiExtension()
        self.api_extension.on_startup(_ext_id)
        asyncio.ensure_future(self.delayed_startup())

    async def delayed_startup(self):
        await WaitForRtx().wait()
        # Load Time Reporting Extension, wait for first frame, so it does not measure time of initial empty stage already
        if carb.settings.get_settings().get(
            ENABLE_LOADTIME_REPORTING_SETTING
        ) or carb.settings.get_settings().get(
            ENABLE_DETAILED_LOADTIME_REPORTING_SETTING
        ):
            self.load_time_extension = LoadTimeReportingExtension()
            self.load_time_extension.on_startup()
        self.setup_usd_stage()

    def on_shutdown(self):
        if hasattr(self, "_report_fps_sub") and self._report_fps_sub:
            self._report_fps_sub.unsubscribe()
            self._report_fps_sub = None
        if hasattr(self, "command_macro_proxy") and self.command_macro_proxy:
            self.command_macro_proxy.shutdown()
            set_command_macro_proxy(None)
        if hasattr(self, "load_time_extension") and self.load_time_extension:
            self.load_time_extension.on_shutdown()
        self.api_extension.on_shutdown()

    def setup_usd_stage(self):
        auto_load_usd_path = carb.settings.get_settings().get(
            "/exts/omni.dante/usd_url"
        ) or carb.settings.get_settings().get("/app/auto_load_usd")
        should_load_user_specified_stage = (
            auto_load_usd_path is not None and auto_load_usd_path != ""
        )
        if should_load_user_specified_stage and (
            carb.settings.get_settings().get("/exts/omni.dante/enable_usd_hash_check")
            or carb.settings.get_settings().get("/app/check_auto_load_usd_hash")
        ):
            h = hash_of_url(auto_load_usd_path)
            carb.log_info(f"Hash of URL: {h}")

        usd_ctx = omni.usd.get_context()
        if should_load_user_specified_stage:
            carb.log_info(f"Opening USD stage from {auto_load_usd_path}")
            usd_ctx.open_stage(auto_load_usd_path)
        else:  # Load the default animated cubes stage
            carb.log_info("Loading default animated cubes stage")
            stage = usd_ctx.get_stage()
            populate_usd_stage_with_animated_cubes(stage=stage)
            omni.timeline.get_timeline_interface().play()
        return

    def setup_kit_ui_layout(self):
        # Put the app in fullscreen mode if the setting is present
        enable_fullscreen_viewport = carb.settings.get_settings().get(
            "/exts/omni.dante/enable_fullscreen_viewport"
        ) or carb.settings.get_settings().get("/app/fullscreen_viewport")
        if enable_fullscreen_viewport:
            app_window = omni.appwindow.get_default_app_window()
            carb.settings.get_settings().set("/app/window/hideUi", True)
            app_window.set_fullscreen(True)
        return


    def setup_fps_reporting(self):
        def report_fps(_):
            viewport = omni.kit.viewport.utility.get_active_viewport()
            if viewport is None:
                return
            fps = viewport.fps
            try:
                OmniverseAPI.sendToWebClient("fps", {"fps": fps})
            except Exception as e:
                carb.log_warn(f"Failed to send fps to web client: {e}")

        enable_fps_reporting = carb.settings.get_settings().get(
            "/exts/omni.dante/enable_fps_reporting"
        ) or carb.settings.get_settings().get("/app/report_fps")
        if enable_fps_reporting:
            if self.__use_event2:
                self._report_fps_sub = get_eventdispatcher().observe_event(
                    observer_name="Report FPS",
                    event_name=omni.kit.app.GLOBAL_EVENT_UPDATE,
                    on_event=report_fps,
                )
            else:
                update_stream = omni.kit.app.get_app().get_update_event_stream()
                self._report_fps_sub = update_stream.create_subscription_to_pop(
                    report_fps, name="report fps"
                )
        return

    def setup_s3_credentials(self):
        bucket = os.environ.get("AWS_S3_BUCKET")
        if not bucket:
            carb.log_info("Environment variable \"AWS_S3_BUCKET\" is not set, skipping S3 configuration")
            return

        region = os.environ.get("AWS_REGION")
        if not region:
            carb.log_error("Environment variable \"AWS_REGION\" is not set, skipping S3 configuration")
            return

        access_key = os.environ.get("AWS_ACCESS_KEY_ID")
        if not access_key:
            carb.log_error("Environment variable \"AWS_ACCESS_KEY_ID\" is not set, skipping S3 configuration")
            return

        secret_key = os.environ.get("AWS_SECRET_ACCESS_KEY")
        if not secret_key:
            carb.log_error("Environment variable \"AWS_SECRET_ACCESS_KEY\" is not set, skipping S3 configuration")
            return

        session_token = os.environ.get("AWS_SESSION_TOKEN")
        if not session_token:
            carb.log_warn("Environment variable \"AWS_SESSION_TOKEN\" is not set, but is optional, continuing with S3 configuration")

        cloudfront_url = os.environ.get("CLOUDFRONT_URL")
        # Allow custom endpoint URL for S3-compatible storage (MinIO, etc.)
        aws_url = os.environ.get("AWS_S3_URL")
        if not aws_url:
            aws_url = f"https://{bucket}.s3.{region}.amazonaws.com"

        carb.log_info(f"Setting up S3 configuration for bucket: {bucket}, region: {region}, url: {aws_url}")
        try:
            omni.client.set_s3_configuration(
                url=aws_url,
                bucket=bucket,
                region=region,
                accessKeyId=access_key,
                secretAccessKey=secret_key,
                sessionToken=session_token,
                cloudfrontUrl=cloudfront_url,
                cloudfrontForList=False,
                writeConfig=False,
            )
        except Exception as exc:
            carb.log_error(f"Failed to configure S3 client: {exc}")


def populate_usd_stage_with_animated_cubes(stage: Usd.Stage):
    rand.seed(42)
    cube_count = 10
    animation_count = 300
    circle_radius = 10
    cube_size = 3
    # Set stage animation range
    stage.SetStartTimeCode(0)
    stage.SetEndTimeCode(animation_count - 1)
    # Create cubes
    for i in range(cube_count):
        try:
            stage.RemovePrim(f"/World/Cube_{i}")
        except:
            pass
        cube: UsdGeom.Cube = UsdGeom.Cube.Define(stage, f"/World/Cube_{i}")
        translate_op = cube.AddTranslateOp()
        rotate_op = cube.AddRotateXYZOp()
        cube.GetSizeAttr().Set(cube_size)
        random_x_rot = rand.uniform(0, 360)
        random_y_rot = rand.uniform(0, 360)
        for t in range(animation_count):
            x_pos = (
                math.sin(
                    i * math.tau / cube_count + t * math.tau / (animation_count - 1)
                )
                * circle_radius
            )
            y_pos = (
                math.cos(
                    i * math.tau / cube_count + t * math.tau / (animation_count - 1)
                )
                * circle_radius
            )
            z_pos = 0
            z_rot = (
                math.sin(
                    i * math.tau / cube_count + t * math.tau / (animation_count - 1)
                )
                * 360
            )
            translate_op.Set(Gf.Vec3f(x_pos, y_pos, z_pos), t)
            rotate_op.Set(Gf.Vec3f(random_x_rot, z_rot, random_y_rot), t)
    # Create a light
    try:
        stage.RemovePrim("/World/Domelight")
    except:
        pass
    domelight: UsdLux.DomeLight = UsdLux.DomeLight.Define(stage, "/World/Domelight")
    domelight.GetIntensityAttr().Set(1_000)
    # Set the session layer camera position
    edit_target = stage.GetEditTarget()
    current_layer = edit_target.GetLayer()
    session_layer = stage.GetSessionLayer()
    try:
        stage.SetEditTarget(session_layer)
        camera_prim = stage.GetPrimAtPath("/OmniverseKit_Persp")
        camera_translate = camera_prim.GetAttribute("xformOp:translate")
        camera_translate.Set(Gf.Vec3f(0.0, 0.0, 50.0))
        camera_rotate = camera_prim.GetAttribute("xformOp:rotateXYZ")
        camera_rotate.Set(Gf.Vec3f(0.0, 0.0, 0.0))
    except Exception as e:
        carb.log_error(f"Error setting up animated cubes stage: {e}")
    finally:
        stage.SetEditTarget(current_layer)


def hash_of_url(url):
    sha256 = hashlib.sha256()
    with request.urlopen(url) as response:
        while True:
            chunk = response.read(8192)  # 8KB chunks
            if not chunk:
                break
            sha256.update(chunk)
    return sha256.hexdigest()
