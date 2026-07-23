#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Script to serve mkdocs documentation using Python's built-in HTTP server
# Serves the public/ folder on port 8888

set -e  # Exit on any error

# Check if public/ directory exists
if [ ! -d "public" ]; then
    echo "Error: public/ directory not found!"
    echo "Please run './build.sh' first to generate the documentation."
    exit 1
fi

echo "=== Starting HTTP server ==="
echo "Serving documentation from: public/"
echo "URL: http://localhost:8888"
echo "Press Ctrl+C to stop the server"
echo ""

# Change to the public directory and start the server
cd public
python3 -m http.server 8888 