# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import omni.kit.livestream.messaging as messaging
import omni.kit.app
import carb.events
import carb
from carb.eventdispatcher import get_eventdispatcher
import omni

ALL_OMNIVERSE_API_OBJECTS = []

def get_kit_version_short(app) -> tuple[int, int] | None:
    try:
        kit_version = app.get_kit_version_short()
        tokens = list(map(int, kit_version.split(".")))
        return tuple(tokens[:2])
    except Exception as e:
        carb.log_error(f"Error getting kit version: {e}")
        return None

def should_use_event2():
    app = omni.kit.app.get_app()
    kit_version = get_kit_version_short(app)
    return kit_version and kit_version >= (109, 0)

class WebrtcApiExtension:
    def on_startup(self, _ext_id: str):
        pass

    def on_shutdown(self):
        for api in ALL_OMNIVERSE_API_OBJECTS:
            api.cleanup()


class OmniverseAPI:
    """'
    OmniverseAPI makes it easy to add API request handlers to your Kit applications

    ## Kit Python Code

    from ovapi import OmniverseAPI

    app = OmniverseAPI()

    @app.request
    def hello_world(name: str): str:
        return f"hello {name}"


    ## Web Client Code

    const api = new OmniverseAPI(
        streamConfig,
    );
    const response = await api?.request("hello_world", {name: "Bob"});
    console.log(`${JSON.stringify(response)}`);
    """

    __subscriptions = {}
    __update_event_sub = None
    __signal_handlers = {}

    def __init__(self):
        ALL_OMNIVERSE_API_OBJECTS.append(self)
        self.__use_event2 = should_use_event2()
        if self.__use_event2:
            self.__update_event_sub = get_eventdispatcher().observe_event(
                observer_name=f"OvAPIUpdateSub{len(ALL_OMNIVERSE_API_OBJECTS)}",
                event_name=omni.kit.app.GLOBAL_EVENT_UPDATE,
                on_event=self.__on_update2,
            )
        else:
            update_stream = omni.kit.app.get_app().get_update_event_stream()
            self.__update_event_sub = update_stream.create_subscription_to_pop(
                self.__on_update, name=f"OvAPIUpdateSub{len(ALL_OMNIVERSE_API_OBJECTS)}"
            )

    def __del__(self):
        self.cleanup()

    def __on_update2(self, e: carb.eventdispatcher.Event):
        for handler in self.__signal_handlers.values():
            handler(e)
        return

    def __on_update(self, e: carb.events.IEvent):
        for handler in self.__signal_handlers.values():
            handler(e)
        return

    def cleanup(self):
        for _, sub in self.__subscriptions.items():
            sub.unsubscribe()
        self.__subscriptions = {}
        self.__update_event_sub.unsubscribe()
        self.__update_event_sub = None

    def request(self, func, name: str = None):
        name = name or func.__name__
        request_name = f"{name}_request"
        response_name = f"{name}_response"
        # Register request handler
        if self.__use_event2:
            def on_event2(ev: carb.eventdispatcher.Event):
                # Get the payload as a Python dict and remove the `id` and `sender_id` keys
                # We need to remove these keys so we can splat the arguments into the decorated function, see func(**args)
                # - `id` is populated by our web-client and the web-client uses the value to associate a response with a request
                # - `sender_id` is populated by omni.kit.livestream.messaging, and can be safely ignored by our code.
                args = ev.payload
                request_id = args.pop("id", None)
                args.pop("sender_id", None)
                try:
                    response = func(**args)
                    payload = {"response": response, "id": request_id}
                    get_eventdispatcher().dispatch_event(response_name, payload)
                except Exception as e:
                    payload = {"error": str(e), "id": request_id}
                    get_eventdispatcher().dispatch_event(response_name, payload)
            sub = get_eventdispatcher().observe_event(
                observer_name=request_name,
                event_name=request_name,
                on_event=on_event2,
            )
        else:
            request_event_type = carb.events.type_from_string(request_name)
            response_event_type = carb.events.type_from_string(response_name)
            app = omni.kit.app.get_app()
            stream = app.get_message_bus_event_stream()
            def on_event(e: carb.events.IEvent):
                # Get the payload as a Python dict and remove the `id` and `sender_id` keys
                # We need to remove these keys so we can splat the arguments into the decorated function, see func(**args)
                # - `id` is populated by our web-client and the web-client uses the value to associate a response with a request
                # - `sender_id` is populated by omni.kit.livestream.messaging, and can be safely ignored by our code.
                args = dict(e.payload.get_dict())
                request_id = args.pop("id", None)
                args.pop("sender_id", None)
                try:
                    response = func(**args)
                    payload = {"response": response, "id": request_id}
                    stream.dispatch(response_event_type, payload=payload)
                except Exception as e:
                    payload = {"error": str(e), "id": request_id}
                    stream.dispatch(response_event_type, payload=payload)
            sub = stream.create_subscription_to_pop_by_type(
                request_event_type, on_event, name=request_name
            )
        self.__subscriptions[request_name] = sub
        # Register response type
        messaging.register_event_type_to_send(response_name)
        return func

    def signal(self, func, name: str = None):
        name = name or func.__name__
        signal_name = f"{name}_signal"
        messaging.register_event_type_to_send(signal_name)
        # Register request handler
        if self.__use_event2:
            def on_signal2(e: carb.eventdispatcher.Event):
                args = dict(e.get_dict())
                carb.log_warn(f"[OmniverseAPI] signal.on_signal2: name: {name} args: {args}")
                try:
                    response = func(**args)
                    payload = {"signal": response}
                    get_eventdispatcher().dispatch_event(signal_name, payload)
                except Exception as e:
                    payload = {"error": str(e)}
            self.__signal_handlers[signal_name] = on_signal2
            carb.log_warn(f"[OmniverseAPI] signal.observe_event2: {signal_name}")
        else:
            app = omni.kit.app.get_app()
            stream = app.get_message_bus_event_stream()
            signal_event_type = carb.events.type_from_string(signal_name)
            def on_signal(e: carb.events.IEvent):
                # Get the payload as a Python dict and remove the `id` key
                # This enables us to unpack the dict into function arguments for func, see func(**args)
                args = dict(e.payload.get_dict())
                try:
                    response = func(**args)
                    payload = {"signal": response}
                    stream.dispatch(signal_event_type, payload=payload)
                except Exception as e:
                    payload = {"error": str(e)}
                    stream.dispatch(signal_event_type, payload=payload)

            self.__signal_handlers[signal_event_type] = on_signal
        # Register response type
        return func

    def sendToWebClient(name: str, payload: dict):
        messaging.register_event_type_to_send(name)
        app = omni.kit.app.get_app()
        use_event2 = should_use_event2()
        if use_event2:
            get_eventdispatcher().dispatch_event(name, payload)
        else:
            signal_event_type = carb.events.type_from_string(name)
            stream = app.get_message_bus_event_stream()
            stream.dispatch(signal_event_type, payload=payload)
        return
