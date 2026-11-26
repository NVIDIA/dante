#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

# Configuration (passed via environment variables or defaults)
CLUSTER_ENDPOINT="${CLUSTER_ENDPOINT}"
CLUSTER_NAME="${CLUSTER_NAME}"
AWS_REGION="${AWS_REGION}"
MAX_RETRIES="${MAX_RETRIES:-30}"       # 30 attempts
RETRY_INTERVAL="${RETRY_INTERVAL:-10}" # 10 seconds = 5 min max

echo "[Cluster Readiness] Waiting for EKS cluster to be ready..."
echo "[Cluster Readiness] Cluster: ${CLUSTER_NAME}"
echo "[Cluster Readiness] Region: ${AWS_REGION}"
echo "[Cluster Readiness] Endpoint: ${CLUSTER_ENDPOINT}"
echo "[Cluster Readiness] Max wait: ${MAX_RETRIES} x ${RETRY_INTERVAL}s = $((MAX_RETRIES * RETRY_INTERVAL))s"

# Strategy:
# 1. Check if cluster status is ACTIVE via AWS API (authoritative source)
# 2. Try to reach Kubernetes API endpoint with curl (tests DNS + connectivity together)
# This is more reliable than nslookup which may not work in CI environments

HOSTNAME=$(echo "${CLUSTER_ENDPOINT}" | sed -e 's|https://||' -e 's|/.*||')

for attempt in $(seq 1 ${MAX_RETRIES}); do
    elapsed=$((attempt * RETRY_INTERVAL))
    echo ""
    echo "[Cluster Readiness] Attempt ${attempt}/${MAX_RETRIES} (${elapsed}s elapsed)..."
    
    # Step 1: Check cluster status via AWS CLI (most reliable)
    echo -n "  [1/2] Checking cluster status via AWS API... "
    CLUSTER_STATUS=$(aws eks describe-cluster --name "${CLUSTER_NAME}" --region "${AWS_REGION}" --query 'cluster.status' --output text 2>/dev/null || echo "UNKNOWN")
    echo "${CLUSTER_STATUS}"
    
    if [ "${CLUSTER_STATUS}" != "ACTIVE" ]; then
        echo "  ✗ Cluster not ACTIVE yet, waiting ${RETRY_INTERVAL}s"
        sleep ${RETRY_INTERVAL}
        continue
    fi
    
    # Step 2: Try to reach the Kubernetes API using curl (more reliable than nslookup + TCP)
    # We're not authenticating, just checking if the endpoint responds
    echo -n "  [2/2] Checking Kubernetes API endpoint... "
    
    # Try curl with a short timeout - if it responds at all (even with auth error), the endpoint is reachable
    HTTP_CODE=$(curl -k -s -o /dev/null -w "%{http_code}" --connect-timeout 5 --max-time 10 "${CLUSTER_ENDPOINT}/version" 2>/dev/null || echo "000")
    
    if [ "${HTTP_CODE}" != "000" ]; then
        # Any HTTP response (even 401/403) means the endpoint is accessible
        echo "✓ Reachable (HTTP ${HTTP_CODE})"
        echo ""
        echo "[Cluster Readiness] ✓ Cluster is ready! (${elapsed}s total)"
        echo "[Cluster Readiness] Note: If nodes aren't joining, check DNS propagation in node subnet"
        exit 0
    else
        echo "✗ Not reachable yet (DNS or network issue)"
        
        # Optional: Show DNS diagnostic every 5 attempts
        if [ $((attempt % 5)) -eq 0 ]; then
            echo "  [Diagnostic] Testing DNS resolution..."
            if nslookup "${HOSTNAME}" > /dev/null 2>&1; then
                echo "  [Diagnostic] DNS resolves OK - possible network/firewall issue"
            else
                echo "  [Diagnostic] DNS not resolved yet - waiting for propagation"
            fi
        fi
        
        sleep ${RETRY_INTERVAL}
        continue
    fi
done

# If we get here, cluster isn't ready after max retries
total_wait=$((MAX_RETRIES * RETRY_INTERVAL))
echo ""
echo "[Cluster Readiness] ✗ ERROR: Cluster not ready after ${total_wait}s"
echo "[Cluster Readiness] Last status: ${CLUSTER_STATUS}"
echo "[Cluster Readiness] This indicates a problem with cluster creation or DNS propagation"
echo ""
echo "Troubleshooting:"
echo "  1. Check cluster status: aws eks describe-cluster --name ${CLUSTER_NAME} --region ${AWS_REGION}"
echo "  2. Check DNS: nslookup ${HOSTNAME}"
echo "  3. Check connectivity: curl -k ${CLUSTER_ENDPOINT}/healthz"
exit 1

