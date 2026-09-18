// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import App from "./App.tsx";
import { AppStreamer, ApplicationMessage } from "@nvidia/omniverse-webrtc-streaming-library";

declare global {
  interface Window {
    AppStreamer: typeof AppStreamer;
    sendMessageToKitAppWithID: (
      eventType: string,
      payload: ApplicationMessage["payload"],
      id: number,
    ) => void;
    sendMessageToKitApp: (eventType: string, payload: ApplicationMessage["payload"]) => void;
    loadUSDAScene: (usda: string) => void;
    beginLogSmuggling: () => void;
    endLogSmuggling: () => void;
  }
}

// Append AppStreamer and sendCommand to the window object so that they can used in a Playwright evaluation
// call from Golang! See src/dante/pkg/streamer/scrape.go
window.AppStreamer = AppStreamer;
window.sendMessageToKitAppWithID = (
  event_type: string,
  payload: ApplicationMessage["payload"],
  id: number,
) => {
  const message: ApplicationMessage = {
    event_type: `${event_type}_request`,
    payload: {
      id: id,
      ...payload,
    },
  };
  AppStreamer.sendMessage(message);
};

window.sendMessageToKitApp = (event_type: string, payload: ApplicationMessage["payload"]) => {
  window.sendMessageToKitAppWithID(event_type, payload, 0);
};

window.loadUSDAScene = (usda: string) => {
  const message: ApplicationMessage = {
    event_type: `open_usda_literal_request`,
    payload: {
      id: 0,
      usda_literal: usda,
    },
  };
  AppStreamer.sendMessage(message);
};

window.beginLogSmuggling = () => {
  const message: ApplicationMessage = {
    event_type: `begin_log_smuggling_request`,
    payload: {
      id: 1,
    },
  };
  AppStreamer.sendMessage(message);
};

window.endLogSmuggling = () => {
  const message: ApplicationMessage = {
    event_type: `end_log_smuggling_request`,
    payload: {
      id: 2,
    },
  };
  AppStreamer.sendMessage(message);
};

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
