// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

type LogLevel = {
    color: string;
    level: number | undefined;
}

export type LogLevelName = "DEBUG" | "NOTICE" | "INFO" | "WARN" | "ERROR" | "ALL"

const LogLevels: Record<LogLevelName | "ALL", LogLevel> = {
  "DEBUG": { color: "secondary", level: 10 },
  "NOTICE": { color: "primary", level: 5 },
  "INFO": { color: "success", level: 4 },
  "WARN": { color: "warning", level: -4 },
  "ERROR": { color: "danger", level: -10 },

  // A special log level that displays all levels
  "ALL": { color: "success", level: undefined},
};

export { LogLevels };
