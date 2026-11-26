// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useRef, useState } from "react";
import "./App.css";
import "./Stream.css";
import {
  AppStreamer,
  DirectConfig,
  LogLevel,
  StreamEvent,
  StreamStatus,
  StreamType,
  eStatus,
} from "@nvidia/omniverse-webrtc-streaming-library";
import { OVAS_DEFAULT_SERVER, OVAS_DEFAULT_SIGNALING_PORT } from "./config";
import { handleEvent, isDanteAvailable } from "./dante";

export const defaultVideoElementId = "remote-video";
export const defaultAudioElementId = "remote-audio";
export const defaultMessageElementId = "message-display";

type StreamConfig = DirectConfig & {
  useNVCF: boolean;
  logLevel: LogLevel;
  lockAspectRatio: boolean;
};

function parseLogLevel(value: string): LogLevel {
  switch (value.toLowerCase()) {
    case "debug": return LogLevel.DEBUG;
    case "info": return LogLevel.INFO;
    case "warn": return LogLevel.WARN;
    case "error": return LogLevel.ERROR;
    default: return LogLevel.DEBUG;
  }
}

const streamStatusToString = (status: StreamStatus): string => {
  switch (status) {
    case StreamStatus.none: return "Disconnected";
    case StreamStatus.connecting: return "Connecting";
    case StreamStatus.connected: return "Connected";
    case StreamStatus.cancelled: return "Cancelled";
    case StreamStatus.error: return "Error";
    default: return "Unknown";
  }
};

function loadInt(s: string): undefined | number {
  if (s === "") {
    return undefined;
  }
  return parseInt(s);
}

interface StreamVideoProps {
  lockAspectRatio: boolean;
}

function StreamVideo({ lockAspectRatio }: StreamVideoProps) {
  return (
    <div id={"video-group"}>
      <video
        id={defaultVideoElementId}
        style={{
          width: "100%",
          height: "100%",
          aspectRatio: "auto",
          objectFit: lockAspectRatio ? "contain" : "fill",
          padding: 0,
          margin: 0,
        }}
        tabIndex={-1}
        playsInline
        muted
        autoPlay
      />
      <audio id={defaultAudioElementId} muted></audio>
      <h3
        style={{
          position: "absolute",
          left: 0,
          top: 0,
          visibility: "hidden",
          width: "0",
          height: "0",
        }}
        id={defaultMessageElementId}
      />
    </div>
  );
}

interface StreamControlsFormProps {
  config: StreamConfig;
  setConfig: (config: StreamConfig) => void;
  onSubmit: (config: StreamConfig) => void;
  advancedOptionsOpen: boolean;
  onAdvancedOptionsToggle: (open: boolean) => void;
}

function StreamControls({
  config,
  setConfig,
  onSubmit,
  advancedOptionsOpen,
  onAdvancedOptionsToggle,
}: StreamControlsFormProps) {
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit(config);
      }}
    >
      <div>
        <label className="stream-control-label">signaling server</label>
        <input
          className="stream-control-input"
          type="text"
          value={config.signalingServer}
          onChange={(e) =>
            setConfig({ ...config, signalingServer: e.target.value })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      {!config.useNVCF && (
        <div>
          <label className="stream-control-label">media server</label>
          <input
            className="stream-control-input"
            type="text"
            placeholder={config.signalingServer}
            value={config.mediaServer}
            onChange={(e) =>
              setConfig({ ...config, mediaServer: e.target.value })
            }
            onFocus={(e) => e.target.select()}
            onMouseUp={() => {
              return false;
            }}
            title="Leave blank to use the same value as the signaling server."
          />
        </div>
      )}
      <div>
        <label className="stream-control-label">signaling port (TCP)</label>
        <input
          className="stream-control-input"
          type="number"
          value={config.signalingPort}
          onChange={(e) =>
            setConfig({ ...config, signalingPort: loadInt(e.target.value) })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div>
        <label className="stream-control-label">media port (UDP)</label>
        <input
          className="stream-control-input"
          type="number"
          value={config.mediaPort}
          onChange={(e) =>
            setConfig({ ...config, mediaPort: loadInt(e.target.value) })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div>
        <label className="stream-control-label">stream width (px)</label>
        <input
          className="stream-control-input"
          type="number"
          value={config.width}
          onChange={(e) =>
            setConfig({ ...config, width: loadInt(e.target.value) })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div>
        <label className="stream-control-label">stream height (px)</label>
        <input
          className="stream-control-input"
          type="number"
          value={config.height}
          onChange={(e) =>
            setConfig({ ...config, height: loadInt(e.target.value) })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div>
        <label className="stream-control-label">stream fps</label>
        <input
          className="stream-control-input"
          type="number"
          value={config.fps}
          onChange={(e) =>
            setConfig({ ...config, fps: loadInt(e.target.value) })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div>
        <label className="stream-control-label">max reconnects</label>
        <input
          className="stream-control-input"
          type="number"
          value={config.maxReconnects}
          onChange={(e) =>
            setConfig({ ...config, maxReconnects: loadInt(e.target.value) })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div>
        <label className="stream-control-label">
          connectivity timeout (ms)
        </label>
        <input
          className="stream-control-input"
          type="number"
          value={config.connectivityTimeout}
          onChange={(e) =>
            setConfig({
              ...config,
              connectivityTimeout: loadInt(e.target.value),
            })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div className="stream-control-checkbox-container">
        <label className="stream-control-label">authenticate</label>
        <input
          className="stream-control-input"
          type="checkbox"
          checked={config.authenticate}
          onChange={(e) =>
            setConfig({ ...config, authenticate: e.target.checked })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div className="stream-control-checkbox-container">
        <label className="stream-control-label">native touch events</label>
        <input
          className="stream-control-input"
          type="checkbox"
          checked={config.nativeTouchEvents}
          onChange={(e) =>
            setConfig({ ...config, nativeTouchEvents: e.target.checked })
          }
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <div className="stream-control-checkbox-container">
        <label className="stream-control-label">Use NVCF</label>
        <input
          className="stream-control-input"
          type="checkbox"
          checked={config.useNVCF}
          onChange={(e) => setConfig({ ...config, useNVCF: e.target.checked })}
          onFocus={(e) => e.target.select()}
          onMouseUp={() => {
            return false;
          }}
        />
      </div>
      <details
        open={advancedOptionsOpen}
        onToggle={(e) =>
          onAdvancedOptionsToggle((e.currentTarget as HTMLDetailsElement).open)
        }
      >
        <summary>advanced options</summary>
        <div className="stream-control-checkbox-container">
          <label className="stream-control-label">Force WSS</label>
          <input
            className="stream-control-input"
            type="checkbox"
            checked={config.forceWSS ?? false}
            onChange={(e) => setConfig({ ...config, forceWSS: e.target.checked })}
            onFocus={(e) => e.target.select()}
            onMouseUp={() => {
              return false;
            }}
          />
        </div>
        <div className="stream-control-checkbox-container">
          <label className="stream-control-label">Fit Stream Resolution</label>
          <input
            className="stream-control-input"
            type="checkbox"
            checked={config.fitStreamResolution ?? false}
            onChange={(e) =>
              setConfig({ ...config, fitStreamResolution: e.target.checked })
            }
            onFocus={(e) => e.target.select()}
            onMouseUp={() => {
              return false;
            }}
          />
        </div>
        <div className="stream-control-checkbox-container">
          <label className="stream-control-label">Lock Aspect Ratio</label>
          <input
            className="stream-control-input"
            type="checkbox"
            checked={config.lockAspectRatio}
            onChange={(e) =>
              setConfig({ ...config, lockAspectRatio: e.target.checked })
            }
            onFocus={(e) => e.target.select()}
            onMouseUp={() => {
              return false;
            }}
          />
        </div>
      </details>
      <input type="submit" style={{ display: "none" }} />
    </form>
  );
}

const streamConnect = async (streamConfig: StreamConfig) => {
  let mediaServer = streamConfig.mediaServer;
  let streamSource: StreamType = StreamType.DIRECT;

  if (streamConfig.useNVCF) {
    streamSource = StreamType.NVCF;
    // If we are using NVCF, there are 2 main situations:
    // 1. the kit application will let us know its public address via STUN - mediaServer should be undefined
    // 2. We are using an azure private endpoint, and cannot trust kit. We should allow both via the query params.
    if (mediaServer == "") {
      mediaServer = undefined;
    }
  } else {
    // If we are not using NVCF,
    // For UX convenience, if the media server is not set, use the signaling server.
    // This allows the user to only input a single server endpoint when it's the same for both.
    if (streamConfig.mediaServer == "") {
      mediaServer = streamConfig.signalingServer;
    }
  }

  const configWithMediaServer = {
    ...streamConfig,
    mediaServer: mediaServer,
    signalingPath: streamConfig.useNVCF ? "/" : streamConfig.signalingPath,
  };
  try {
    await AppStreamer.connect({
      streamSource: streamSource,
      logLevel: streamConfig.logLevel,
      streamConfig: configWithMediaServer,
    });
  } catch (error) {
    console.error(error);
  }
};
const streamTerminate = async () => {
  await AppStreamer.terminate(false);
};
const streamReconnect = async (config: StreamConfig) => {
  await streamTerminate();
  await new Promise((resolve) => setTimeout(resolve, 1000));
  await streamConnect(config);
};

function Stream() {
  const [streamState, setStreamState] = useState(StreamStatus.none);

  // Poll AppStreamer.streamStatus for the current stream state
  useEffect(() => {
    const interval = setInterval(() => {
      setStreamState(AppStreamer.streamStatus);
    }, 100);
    return () => clearInterval(interval);
  }, []);

  useEffect(() => {
    if (streamState === StreamStatus.connected) {
      const videoElement = document.getElementById(defaultVideoElementId);
      if (videoElement instanceof HTMLVideoElement) {
        videoElement.focus();
      }
    }
  }, [streamState]);

  const onStart = (message: StreamEvent) => {
    // Handle stream start event based on status
    if (message.status === eStatus.success) {
      // The stream is connected and ready.
      handleEvent("stream_start", { status: "success", event: message });
    } else if (message.status === eStatus.warning) {
      // There may be an issue with the stream connection.
      handleEvent("stream_start", { status: "warning", message: "Stream connection warning", event: message });
    } else if (message.status === eStatus.error) {
      // The connection has failed.
      handleEvent("stream_start", { status: "error", message: "Stream connection error", event: message });
    }
  };
  const onUpdate = (message: StreamEvent) => {
    // Event callback for stream updates
    handleEvent("stream_update", message);
  };
  const onStop = (message: StreamEvent) => {
    // Event callback when stream stops
    handleEvent("stream_stop", message);
  };
  const onTerminate = (message: StreamEvent) => {
    // Event callback when stream terminates
    handleEvent("stream_terminate", message);
  };
  const onStreamStats = (message: StreamEvent) => {
    if (isDanteAvailable()) {
      handleEvent("stream_stats", message.stats);
    } else {
      console.debug(message.stats);
    }
  };
  const onCustomEvent = (message: unknown) => {
    // Kit 108 streaming library changes the structure of the message object.
    // In Kit 107 (omni.kit.livestream.webrtc), we can assume message.event_type is defined
    // In Kit 108 (omni.kit.livestream.app), we need to parse the JSON data at message.data and then access event_type.
    const isRecord = (value: unknown): value is Record<string, unknown> =>
      typeof value === "object" && value !== null;
    if (!isRecord(message)) {
      handleEvent("unknown", message);
      return;
    }
    let parsedMessage: unknown = { event_type: "unknown" };
    if (typeof message.data === "string" && message.data) {
      try {
        parsedMessage = JSON.parse(message.data);
      } catch {
        // Keep the unknown event fallback for malformed JSON.
      }
    }
    const parsedEventType = isRecord(parsedMessage) ? parsedMessage.event_type : undefined;
    const eventType =
      typeof message.event_type === "string" && message.event_type
        ? message.event_type
        : typeof parsedEventType === "string" && parsedEventType
          ? parsedEventType
          : "unknown";
    const payload = message.data ? parsedMessage : message;
    handleEvent(eventType, payload);
  };

  /*
    NOTE: Where do the port values come from? They come from the following kit settings defined in the omni.kit.livestream extension:
    /app/livestream/port (defaults to 49100, this is the 'signaling' port)
    /app/livestream/fixedHostPort (defaults to 1024, this is the 'media' port)
    */
  const [initialSettings] = useState(() => {
    const queryParams = new URLSearchParams(window.location.search);
    const queryParamOrDefault = (
      params: URLSearchParams,
      name: string,
      defaultVal: string,
    ): string => {
      if (!params.has(name)) {
        params.set(name, defaultVal);
      }
      return params.get(name)!;
    };
    const autoConnectFromQueryParam = queryParamOrDefault(
      queryParams,
      "autoconnect",
      "true",
    );
    const shouldAutoConnect = autoConnectFromQueryParam == "true";
    const showControls =
      queryParamOrDefault(queryParams, "showControls", "true") == "true";
    const advancedOptionsDefaultOpen =
      queryParamOrDefault(queryParams, "advancedOptions", "false") == "true";
    const config: StreamConfig = {
      // Server is intentionally left blank. It must be an empty string when specifying signalingserver and mediaserver.
      server: queryParamOrDefault(queryParams, "server", ""),
      signalingServer: queryParamOrDefault(
        queryParams,
        "signalingserver",
        OVAS_DEFAULT_SERVER,
      ),
      mediaServer: queryParamOrDefault(queryParams, "mediaserver", ""),
      signalingPort: loadInt(
        queryParamOrDefault(
          queryParams,
          "signalingport",
          OVAS_DEFAULT_SIGNALING_PORT.toString(),
        ),
      ),
      mediaPort: loadInt(queryParamOrDefault(queryParams, "mediaport", "")),
      width: loadInt(queryParamOrDefault(queryParams, "width", "1920")),
      height: loadInt(queryParamOrDefault(queryParams, "height", "1080")),
      fps: loadInt(queryParamOrDefault(queryParams, "fps", "60")),
      sessionId: queryParamOrDefault(queryParams, "sessionId", ""),
      authenticate:
        queryParamOrDefault(queryParams, "authenticate", "false") == "true",
      nativeTouchEvents:
        queryParamOrDefault(queryParams, "nativeTouchEvents", "true") == "true",
      maxReconnects: loadInt(
        queryParamOrDefault(queryParams, "maxReconnects", "0"),
      ),
      connectivityTimeout: loadInt(
        queryParamOrDefault(queryParams, "connectivityTimeout", "10000"),
      ),
      fitStreamResolution:
        queryParamOrDefault(queryParams, "fitStreamResolution", "false") == "true",
      lockAspectRatio:
        queryParamOrDefault(queryParams, "lockAspectRatio", "false") == "true",
      forceWSS: queryParams.has("forceWSS") ? queryParams.get("forceWSS") == "true" : undefined,
      onStart,
      onUpdate,
      onCustomEvent,
      onStop,
      onTerminate,
      onStreamStats,

      // custom fields
      useNVCF: queryParamOrDefault(queryParams, "useNVCF", "false") == "true",
      logLevel: parseLogLevel(queryParamOrDefault(queryParams, "logLevel", "info")),
    };
    return {
      queryParams,
      shouldAutoConnect,
      showControls,
      advancedOptionsDefaultOpen,
      config,
    };
  });
  const { queryParams, shouldAutoConnect, showControls } = initialSettings;
  const [advancedOptionsOpen, setAdvancedOptionsOpen] = useState(
    initialSettings.advancedOptionsDefaultOpen,
  );
  const [config, setConfig] = useState(initialSettings.config);
  useEffect(() => {
    const url = new URL(window.location.href);
    if (url.searchParams.toString() !== queryParams.toString()) {
      url.search = queryParams.toString();
      window.history.replaceState(window.history.state, "", url);
    }
  }, [queryParams]);

  const didStreamAutoconnect = useRef(false);
  useEffect(() => {
    if (!didStreamAutoconnect.current && shouldAutoConnect) {
      didStreamAutoconnect.current = true;
      streamConnect(config);
    }
  }, [config, shouldAutoConnect]);

  const showReconnect =
    streamState === StreamStatus.connecting ||
    streamState === StreamStatus.connected;
  const terminateButtonDisabled = !showReconnect;
  // Any time the user changes the config input, update the query params and the url.
  // This makes it possible to share the exact config with someone else by sharing the url.
  const setConfigAndQueryParams = (newConfig: StreamConfig) => {
    setConfig(newConfig);
    const queryParams = new URLSearchParams(window.location.search);
    queryParams.set("signalingserver", newConfig.signalingServer ?? "");
    queryParams.set("mediaserver", newConfig.mediaServer ?? "");
    queryParams.set("signalingport", newConfig.signalingPort?.toString() ?? "");
    queryParams.set("mediaport", newConfig.mediaPort?.toString() ?? "");
    queryParams.set("width", newConfig.width?.toString() ?? "");
    queryParams.set("height", newConfig.height?.toString() ?? "");
    queryParams.set("fps", newConfig.fps?.toString() ?? "");
    queryParams.set("authenticate", newConfig.authenticate?.toString() ?? "");
    queryParams.set("useNVCF", newConfig.useNVCF.toString() ?? "");
    queryParams.set(
      "nativeTouchEvents",
      newConfig.nativeTouchEvents?.toString() ?? "",
    );
    queryParams.set("maxReconnects", newConfig.maxReconnects?.toString() ?? "");
    queryParams.set(
      "connectivityTimeout",
      newConfig.connectivityTimeout?.toString() ?? "",
    );
    queryParams.set(
      "fitStreamResolution",
      newConfig.fitStreamResolution?.toString() ?? "",
    );
    queryParams.set(
      "lockAspectRatio",
      newConfig.lockAspectRatio?.toString() ?? "",
    );
    if (newConfig.forceWSS !== undefined) {
      queryParams.set("forceWSS", newConfig.forceWSS.toString());
    }
    queryParams.set("logLevel", LogLevel[newConfig.logLevel].toLowerCase());
    const newurl =
      window.location.protocol +
      "//" +
      window.location.host +
      window.location.pathname +
      "?" +
      queryParams.toString();
    window.history.pushState({ path: newurl }, "", newurl);
  };
  const setAdvancedOptionsOpenAndQueryParams = (newValue: boolean) => {
    setAdvancedOptionsOpen(newValue);
    const queryParams = new URLSearchParams(window.location.search);
    queryParams.set("advancedOptions", newValue.toString());
    const newurl =
      window.location.protocol +
      "//" +
      window.location.host +
      window.location.pathname +
      "?" +
      queryParams.toString();
    window.history.pushState({ path: newurl }, "", newurl);
  };

  const onStreamControlsSubmit = (config: StreamConfig) => {
    if (showReconnect) {
      streamReconnect(config);
    } else {
      streamConnect(config);
    }
  };

  // AppStreamer.resize() is rejected while fitStreamResolution=true.
  // Reconnect on toggle so the streamer re-initializes fit behavior safely.
  const previousFitStreamResolution = useRef(config.fitStreamResolution);
  useEffect(() => {
    const fitStreamResolutionChanged =
      previousFitStreamResolution.current !== config.fitStreamResolution;
    previousFitStreamResolution.current = config.fitStreamResolution;
    if (!fitStreamResolutionChanged) {
      return;
    }
    if (streamState === StreamStatus.connected) {
      streamReconnect(config);
    }
  }, [streamState, config]);

  return (
    <>
      <div id="stream-container">
        {showControls && (
          <div id="stream-controls-container">
            <div id="stream-control-inputs">
              <StreamControls
                config={config}
                setConfig={setConfigAndQueryParams}
                onSubmit={onStreamControlsSubmit}
                advancedOptionsOpen={advancedOptionsOpen}
                onAdvancedOptionsToggle={setAdvancedOptionsOpenAndQueryParams}
              />
            </div>
            <div id="stream-control-buttons-container">
              <div id="stream-control-status"></div>
              <div id="stream-control-buttons">
                {/* If the stream is not connected, show the connect button. */}
                {!showReconnect && (
                  <button onClick={() => streamConnect(config)}>Connect</button>
                )}
                {/* If the stream is connected, show the reconnect button. */}
                {showReconnect && (
                  <button onClick={() => streamReconnect(config)}>
                    Reconnect
                  </button>
                )}
                <button
                  onClick={() => streamTerminate()}
                  disabled={terminateButtonDisabled}
                >
                  Terminate
                </button>
              </div>
              <p>{streamStatusToString(streamState)}</p>
            </div>
          </div>
        )}
        <div id="stream-video-container">
          <StreamVideo lockAspectRatio={config.lockAspectRatio} />
        </div>
      </div>
    </>
  );
}

export default Stream;
