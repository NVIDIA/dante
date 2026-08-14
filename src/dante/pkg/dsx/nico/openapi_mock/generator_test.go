// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package openapi_mock

import (
	"testing"

	"gotest.tools/v3/assert"
)

const fixtureTestSpec = `
openapi: 3.1.0
paths:
  /sites:
    get:
      operationId: get-sites
      responses:
        "202":
          description: accepted
          content:
            application/json:
              schema:
                type: object
                properties:
                  ignored:
                    type: boolean
        "200":
          description: ok
          headers:
            X-Request-ID:
              schema:
                type: string
                format: uuid
          content:
            application/json:
              examples:
                primary:
                  value:
                    sites:
                      - id: example-site
  /sites/{siteId}:
    post:
      operationId: create-site
      responses:
        "201":
          $ref: '#/components/responses/SiteResponse'
    patch:
      operationId: update-site
      responses:
        "206":
          description: partial success
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Site'
    delete:
      operationId: delete-site
      responses:
        "204":
          description: deleted
components:
  responses:
    SiteResponse:
      description: created
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/Site'
  schemas:
    Resource:
      type: object
      properties:
        id:
          type: string
          format: uuid
        state:
          type: string
          enum: [READY, PENDING]
    Site:
      allOf:
        - $ref: '#/components/schemas/Resource'
        - type: object
          properties:
            createdAt:
              type: [string, "null"]
              format: date-time
            labels:
              type: object
              additionalProperties:
                type: string
                default: demo
            networks:
              type: array
              items:
                type: object
                properties:
                  cidr:
                    type: string
                    example: 192.0.2.0/24
`

func TestGenerateFixturesPrefersExamplesAndPrimarySuccess(t *testing.T) {
	document, err := GenerateFixtures([]byte(fixtureTestSpec), "spec.yaml")
	assert.NilError(t, err)
	assert.Equal(t, document.Source.OperationCount, 4)
	fixture := document.Fixtures["get-sites"]
	assert.Equal(t, fixture.Status, 200)
	assert.Equal(t, fixture.ContentType, "application/json")
	assert.Equal(t, fixture.Headers["X-DANTE-Mock"], "true")
	assert.Equal(t, fixture.Headers["X-Request-ID"], "00000000-0000-4000-8000-000000000001")
	body := fixture.Body.(map[string]any)
	sites := body["sites"].([]any)
	assert.Equal(t, sites[0].(map[string]any)["id"], "example-site")
}

func TestGenerateFixturesResolvesRefsAllOfArraysAndFormats(t *testing.T) {
	document, err := GenerateFixtures([]byte(fixtureTestSpec), "spec.yaml")
	assert.NilError(t, err)
	fixture := document.Fixtures["create-site"]
	assert.Equal(t, fixture.Status, 201)
	body := fixture.Body.(map[string]any)
	assert.Equal(t, body["id"], "00000000-0000-4000-8000-000000000001")
	assert.Equal(t, body["state"], "READY")
	assert.Equal(t, body["createdAt"], "2026-01-01T00:00:00Z")
	assert.Equal(t, body["labels"].(map[string]any)["key"], "demo")
	networks := body["networks"].([]any)
	assert.Equal(t, networks[0].(map[string]any)["cidr"], "192.0.2.0/24")
}

func TestGenerateFixturesSelectsLowestDocumentedSuccessAndNoContent(t *testing.T) {
	document, err := GenerateFixtures([]byte(fixtureTestSpec), "spec.yaml")
	assert.NilError(t, err)
	assert.Equal(t, document.Fixtures["update-site"].Status, 206)
	assert.Equal(t, document.Fixtures["delete-site"].Status, 204)
	assert.Assert(t, document.Fixtures["delete-site"].Body == nil)
	assert.Equal(t, document.ByMethodPath["PATCH /sites/{siteId}"], "update-site")
}

func TestMarshalFixturesIsDeterministic(t *testing.T) {
	document, err := GenerateFixtures([]byte(fixtureTestSpec), "spec.yaml")
	assert.NilError(t, err)
	first, err := MarshalFixtures(document)
	assert.NilError(t, err)
	second, err := MarshalFixtures(document)
	assert.NilError(t, err)
	assert.DeepEqual(t, first, second)
}
