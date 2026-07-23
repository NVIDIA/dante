// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useState } from "react";
import { ThemeProvider } from "@nvidia/foundations-react-core";

import App from "./App.tsx";
import { fetchVisualizerConfig } from "./theme.ts";
import type { VisualizerTheme } from "./theme.ts";

function VisualizerRoot() {
  const [theme, setTheme] = useState<VisualizerTheme>("light");

  useEffect(() => {
    fetchVisualizerConfig(setTheme);
  }, []);

  return (
    <ThemeProvider density="standard" theme={theme}>
      <App theme={theme} setTheme={setTheme} />
    </ThemeProvider>
  );
}

export default VisualizerRoot;
