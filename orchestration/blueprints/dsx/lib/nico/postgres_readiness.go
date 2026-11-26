// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	defaultPostgreSQLReadinessTimeoutSeconds = 300
	defaultPostgreSQLPollIntervalSeconds     = 5
)

var (
	kubernetesNamePattern = regexp.MustCompile(`^[a-z0-9](?:[-a-z0-9]*[a-z0-9])?$`)
	postgresNamePattern   = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// WaitForPostgreSQLWritable blocks until the NICo PostgreSQL primary is the
// endpoint behind its primary Service and accepts a writable session against
// the requested database. This closes the gap between Kubernetes pod
// readiness and Patroni promotion before NICo Core starts.
func (c Client) WaitForPostgreSQLWritable(req PostgreSQLReadinessRequest) error {
	req, err := normalizePostgreSQLReadinessRequest(req)
	if err != nil {
		return err
	}

	script := buildPostgreSQLReadinessScript(req)
	if err := c.runBash("", script); err != nil {
		return fmt.Errorf("wait for NICo PostgreSQL writable primary: %w", err)
	}
	return nil
}

func normalizePostgreSQLReadinessRequest(req PostgreSQLReadinessRequest) (PostgreSQLReadinessRequest, error) {
	if req.Namespace == "" {
		req.Namespace = "postgres"
	}
	if req.ClusterName == "" {
		req.ClusterName = "nico-pg-cluster"
	}
	if req.ServiceName == "" {
		req.ServiceName = req.ClusterName
	}
	if req.Database == "" {
		req.Database = "nico_system_nico"
	}
	if req.Container == "" {
		req.Container = "postgres"
	}
	if req.TimeoutSeconds <= 0 {
		req.TimeoutSeconds = defaultPostgreSQLReadinessTimeoutSeconds
	}
	if req.PollIntervalSeconds <= 0 {
		req.PollIntervalSeconds = defaultPostgreSQLPollIntervalSeconds
	}
	if req.PollIntervalSeconds > req.TimeoutSeconds {
		return PostgreSQLReadinessRequest{}, fmt.Errorf("PostgreSQL poll interval must not exceed timeout")
	}

	for name, value := range map[string]string{
		"namespace":    req.Namespace,
		"cluster_name": req.ClusterName,
		"service_name": req.ServiceName,
		"container":    req.Container,
	} {
		if len(value) > 63 || !kubernetesNamePattern.MatchString(value) {
			return PostgreSQLReadinessRequest{}, fmt.Errorf("invalid PostgreSQL %s %q", name, value)
		}
	}
	if !postgresNamePattern.MatchString(req.Database) {
		return PostgreSQLReadinessRequest{}, fmt.Errorf("invalid PostgreSQL database %q", req.Database)
	}
	return req, nil
}

func buildPostgreSQLReadinessScript(req PostgreSQLReadinessRequest) string {
	attempts := (req.TimeoutSeconds + req.PollIntervalSeconds - 1) / req.PollIntervalSeconds
	selector := "application=spilo,cluster-name=" + req.ClusterName + ",spilo-role=master"
	query := `SELECT CASE WHEN NOT pg_is_in_recovery()
  AND current_setting('transaction_read_only') = 'off'
  AND current_setting('default_transaction_read_only') = 'off'
THEN 'writable' ELSE 'read-only' END;`
	psql := fmt.Sprintf("psql -X -d %s -v ON_ERROR_STOP=1 -qAt -c %s", shellQuote(req.Database), shellQuote(query))

	var script strings.Builder
	fmt.Fprintf(&script, `
echo %s
last_status=%s
for attempt in $(seq 1 %d); do
	primary_name=""
	primary_ip=""
	endpoint_ips="$(kubectl get endpoints %s -n %s -o jsonpath='{.subsets[*].addresses[*].ip}' 2>/dev/null || true)"
	while read -r candidate_name candidate_ip; do
		[ -n "${candidate_name}" ] || continue
		case " ${endpoint_ips} " in
			*" ${candidate_ip} "*)
				primary_name="${candidate_name}"
				primary_ip="${candidate_ip}"
				break
				;;
		esac
	done < <(kubectl get pods -n %s -l %s \
		--field-selector=status.phase=Running \
		-o go-template='{{range .items}}{{.metadata.name}} {{.status.podIP}}{{"\n"}}{{end}}' \
		2>/dev/null || true)

	if [ -z "${primary_name}" ]; then
		last_status="no running Patroni master is routed by service/%s"
	else
		probe="$(kubectl exec -n %s -c %s "${primary_name}" -- \
			su postgres -c %s 2>/dev/null || true)"
		probe="$(printf '%%s' "${probe}" | tr -d '[:space:]')"
		if [ "${probe}" = "writable" ]; then
			echo "NICo PostgreSQL is writable (pod=${primary_name}, database=%s)"
			exit 0
		fi
		last_status="pod=${primary_name} database=%s probe=${probe:-unavailable}"
	fi

	if [ "${attempt}" -lt %d ]; then
		echo "Waiting for NICo PostgreSQL writable primary (${attempt}/%d): ${last_status}"
		sleep %d
	fi
done

echo "ERROR: NICo PostgreSQL did not become writable within %ds: ${last_status}" >&2
kubectl get pods -n %s -l %s -o wide >&2 || true
kubectl get endpoints %s -n %s -o wide >&2 || true
exit 1
`,
		shellQuote("Waiting for NICo PostgreSQL primary to become writable..."),
		shellQuote("PostgreSQL readiness has not been checked"),
		attempts,
		shellQuote(req.ServiceName), shellQuote(req.Namespace),
		shellQuote(req.Namespace), shellQuote(selector),
		req.ServiceName,
		shellQuote(req.Namespace), shellQuote(req.Container), shellQuote(psql),
		req.Database,
		req.Database,
		attempts, attempts, req.PollIntervalSeconds,
		req.TimeoutSeconds,
		shellQuote(req.Namespace), shellQuote(selector),
		shellQuote(req.ServiceName), shellQuote(req.Namespace),
	)
	return script.String()
}
