// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import App from "./App.tsx";
import { AppStreamer, ApplicationMessage } from "@nvidia/omniverse-webrtc-streaming-library";

// Append AppStreamer and sendCommand to the window object so that they can used in a Playwright evaluation
// call from Golang! See src/dante/pkg/streamer/scrape.go
(window as any).AppStreamer = AppStreamer;
(window as any).sendMessageToKitAppWithID = (
  event_type: string,
  payload: any,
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

(window as any).sendMessageToKitApp = (event_type: string, payload: any) => {
  (window as any).sendMessageToKitAppWithID(event_type, payload, 0);
};

(window as any).loadUSDAScene = (usda: string) => {
  const message: ApplicationMessage = {
    event_type: `open_usda_literal_request`,
    payload: {
      id: 0,
      usda_literal: usda,
    },
  };
  AppStreamer.sendMessage(message);
};

(window as any).beginLogSmuggling = () => {
  const message: ApplicationMessage = {
    event_type: `begin_log_smuggling_request`,
    payload: {
      id: 1,
    },
  };
  AppStreamer.sendMessage(message);
};

(window as any).endLogSmuggling = () => {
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
