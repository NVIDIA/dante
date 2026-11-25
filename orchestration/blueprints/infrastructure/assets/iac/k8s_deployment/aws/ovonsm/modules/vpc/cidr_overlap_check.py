#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import sys
import json
import ipaddress
import traceback

def main():
    try:
        # Read input from stdin
        input_data = sys.stdin.read()
        
        # Debug: Print what we received
        print(f"DEBUG: Received input: {input_data}", file=sys.stderr)
        
        args = json.loads(input_data)
        
        # Validate required fields
        if "new_cidr" not in args:
            raise ValueError("Missing 'new_cidr' in input")
        if "existing_cidrs" not in args:
            raise ValueError("Missing 'existing_cidrs' in input")
        
        # Handle existing_cidrs - it might be a JSON string or already a list
        existing_cidrs_raw = args["existing_cidrs"]
        if isinstance(existing_cidrs_raw, str):
            # If it's a string, try to parse it as JSON
            try:
                existing_cidrs_list = json.loads(existing_cidrs_raw)
            except json.JSONDecodeError:
                raise ValueError(f"Invalid JSON in existing_cidrs: {existing_cidrs_raw}")
        else:
            existing_cidrs_list = existing_cidrs_raw
        
        # Debug: Print parsed existing_cidrs
        print(f"DEBUG: Parsed existing_cidrs: {existing_cidrs_list}", file=sys.stderr)
        
        new_cidr = ipaddress.ip_network(args["new_cidr"])
        existing_cidrs = [ipaddress.ip_network(c) for c in existing_cidrs_list]
        
        # Check for overlaps
        overlaps = []
        for existing_cidr in existing_cidrs:
            if new_cidr.overlaps(existing_cidr):
                overlaps.append(str(existing_cidr))
        
        # Terraform external data source expects all values to be strings
        result = {
            "overlap": str(len(overlaps) > 0).lower(),
            "overlapping_cidrs": json.dumps(overlaps),
            "new_cidr": str(new_cidr),
            "total_existing": str(len(existing_cidrs))
        }
        
        # Debug: Print what we're returning
        print(f"DEBUG: Returning result: {json.dumps(result)}", file=sys.stderr)
        
        print(json.dumps(result))
        
    except Exception as e:
        # Return error information - all values must be strings
        error_result = {
            "error": str(e),
            "traceback": traceback.format_exc(),
            "overlap": "false",
            "overlapping_cidrs": "[]",
            "new_cidr": args.get("new_cidr", "unknown") if 'args' in locals() else "unknown",
            "total_existing": "0"
        }
        print(json.dumps(error_result))
        sys.exit(1)

if __name__ == "__main__":
    main() 
