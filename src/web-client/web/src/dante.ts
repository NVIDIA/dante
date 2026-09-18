// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

/**
 * DANTE Bridge - Provides functions to communicate with the DANTE controller.
 * 
 * When running under Playwright with DANTE, the controller registers
 * `window.DANTE_HandleEvent` and `window.DANTE_StreamReady` functions.
 * 
 * If these functions are not available (e.g., running standalone in a browser),
 * we fall back to console.log for compatibility.
 */

// Extend the Window interface to include DANTE functions
declare global {
  interface Window {
    DANTE_HandleEvent?: (eventType: string, payload: unknown) => void;
  }
}

/**
 * Check if DANTE event handlers are available.
 * Returns true if we're running under DANTE with registered handlers.
 */
export function isDanteAvailable(): boolean {
  return typeof window.DANTE_HandleEvent === "function";
}

/**
 * Send an event to DANTE if available, otherwise log to console.
 * 
 * @param eventType - The type of event (e.g., "fps", "load_event", "custom_event")
 * @param payload - The event payload (any JSON-serializable data)
 */
export function handleEvent(eventType: string, payload: unknown): void {
  if (typeof window.DANTE_HandleEvent === "function") {
    try {
      window.DANTE_HandleEvent(eventType, payload);
    } catch (error) {
      console.error("Error calling DANTE_HandleEvent:", error);
      // Fall back to console.log on error
      console.log(`${eventType}:${JSON.stringify(payload)}`);
    }
  } else {
    // Fallback: log to console for Playwright to capture via OnConsole handler
    console.log(`${eventType}:${JSON.stringify(payload)}`);
  }
}


/**
 * Log a message with appropriate method based on DANTE availability.
 * This is a convenience wrapper that routes through handleEvent for DANTE
 * or uses the specified console method as fallback.
 * 
 * @param level - Log level: "info", "warn", "error", "debug"
 * @param message - The message to log
 * @param data - Optional additional data
 */
export function danteLog(
  level: "info" | "warn" | "error" | "debug",
  message: string,
  data?: unknown
): void {
  const payload = {
    message,
    data,
    timestamp: new Date().toISOString(),
  };

  if (isDanteAvailable()) {
    handleEvent(`log_${level}`, payload);
  } else {
    // Fallback to appropriate console method
    const logMethod = console[level] || console.log;
    if (data !== undefined) {
      logMethod(message, data);
    } else {
      logMethod(message);
    }
  }
}

