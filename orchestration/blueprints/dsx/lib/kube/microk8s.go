// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// MicroK8sAbsent identifies a host with no MicroK8s snap installation or data
// directories. It is only for an explicitly selected MicroK8s lab lifecycle;
// it says nothing about other clusters. Partial/dangling installation entries
// count as present. Permission and transport failures cannot establish absence.
// Dry-run returns false so callers still record the normal Kubernetes cleanup.
func (c *Client) MicroK8sAbsent(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if c.DryRun {
		return false, nil
	}
	if c.runner == nil {
		return false, fmt.Errorf("MicroK8s absence probe requires a remote runner")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	traversable, err := c.pathTest(ctx, "-x", "/")
	if err != nil {
		return false, err
	}
	if !traversable {
		return false, fmt.Errorf("cannot verify MicroK8s absence: filesystem root is not traversable")
	}
	for _, chain := range [][]string{{"/snap", "/snap/microk8s"}, {"/var", "/var/snap", "/var/snap/microk8s"}} {
		for i, name := range chain {
			present, err := c.pathTest(ctx, "-e", name)
			if err != nil {
				return false, err
			}
			if !present {
				present, err = c.pathTest(ctx, "-L", name)
				if err != nil {
					return false, err
				}
			}
			if !present {
				break
			}
			if i == len(chain)-1 {
				return false, nil
			}
			// test -e alone reports false for inaccessible descendants. Verify
			// each existing ancestor before interpreting a child's exit 1.
			for _, predicate := range []string{"-d", "-x"} {
				ok, err := c.pathTest(ctx, predicate, name)
				if err != nil {
					return false, err
				}
				if !ok {
					return false, fmt.Errorf("cannot verify MicroK8s absence: ancestor %s is not a traversable directory", name)
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Client) pathTest(ctx context.Context, predicate, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	// Bypass command(): test must not receive the cluster's kubeconfig flag.
	_, err := c.runner.Run(ctx, nil, "test", predicate, name)
	if err == nil {
		return true, nil
	}
	var exit interface{ ExitStatus() int }
	if errors.As(err, &exit) && exit.ExitStatus() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("verify MicroK8s installation state: %w", err)
}
