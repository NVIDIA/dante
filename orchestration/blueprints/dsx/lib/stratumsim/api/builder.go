// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"
)

const draftsPath = "/api/v1/datacenter-drafts"

type builderDraft struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type BuilderRevision struct {
	DraftID       uuid.UUID `json:"draft_id"`
	Revision      int       `json:"revision"`
	ContentSHA256 string    `json:"content_sha256"`
	YAML          string    `json:"yaml"`
}

// InitialBuilderRevision reads revision one of a named design, creating it only on first use.
func (c *Client) InitialBuilderRevision(ctx context.Context, name string, seed []byte) (BuilderRevision, error) {
	var revision BuilderRevision
	if c.options.DryRun {
		return revision, fmt.Errorf("a live StratumSIM Builder is required to read a revision")
	}
	draft, err := c.findBuilderDraft(ctx, name)
	if err != nil {
		return revision, err
	}
	if draft.ID == uuid.Nil {
		payload, err := json.Marshal(map[string]string{"name": name, "yaml": string(seed)})
		if err != nil {
			return revision, err
		}
		if err := c.request(ctx, http.MethodPost, draftsPath, payload, &draft); err != nil {
			// A concurrent create or lost response may already have saved revision one.
			saved, readErr := c.findBuilderDraft(ctx, name)
			if readErr != nil || saved.ID == uuid.Nil {
				return revision, fmt.Errorf("create Builder design: %w", err)
			}
			draft = saved
		}
	}
	if draft.Name != name || draft.ID == uuid.Nil {
		return revision, fmt.Errorf("unexpected Builder design identity")
	}
	path := fmt.Sprintf("%s/%s/revisions/1", draftsPath, draft.ID)
	if err := c.request(ctx, http.MethodGet, path, nil, &revision); err != nil {
		return revision, err
	}
	normalized := bytes.ReplaceAll([]byte(revision.YAML), []byte("\r\n"), []byte("\n"))
	if revision.DraftID != draft.ID || revision.Revision != 1 ||
		revision.ContentSHA256 != fmt.Sprintf("%x", sha256.Sum256(normalized)) ||
		!bytes.Equal(normalized, bytes.ReplaceAll(seed, []byte("\r\n"), []byte("\n"))) {
		return revision, fmt.Errorf("Builder revision identity or content differs from the selected initial design")
	}
	return revision, nil
}

func (c *Client) findBuilderDraft(ctx context.Context, name string) (builderDraft, error) {
	for offset := 0; ; {
		var page struct {
			Drafts []builderDraft `json:"drafts"`
			Total  int            `json:"total"`
		}
		path := fmt.Sprintf("%s?limit=100&offset=%d", draftsPath, offset)
		if err := c.request(ctx, http.MethodGet, path, nil, &page); err != nil {
			return builderDraft{}, err
		}
		for _, draft := range page.Drafts {
			if draft.Name == name {
				return draft, nil
			}
		}
		offset += len(page.Drafts)
		if offset >= page.Total {
			return builderDraft{}, nil
		}
		if len(page.Drafts) == 0 {
			return builderDraft{}, fmt.Errorf("incomplete Builder draft listing")
		}
	}
}
