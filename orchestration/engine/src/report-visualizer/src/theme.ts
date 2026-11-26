// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

export type VisualizerTheme = "light" | "dark";

export type VisualizerConfig = {
  theme: VisualizerTheme;
};

export function normalizeTheme(theme: string | undefined): VisualizerTheme {
  return theme === "dark" ? "dark" : "light";
}

export function fetchVisualizerConfig(setTheme: (theme: VisualizerTheme) => void) {
  fetch("/visualizer-config.json")
    .then((response) => response.json())
    .then((config: Partial<VisualizerConfig>) => {
      setTheme(normalizeTheme(config.theme));
    })
    .catch(() => {
      setTheme("light");
    });
}
