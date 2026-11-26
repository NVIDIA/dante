// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function publishNICoMock(root, factory) {
  "use strict";
  const api = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  }
  if (root) {
    root.DanteNicoMock = api;
  }
})(typeof window !== "undefined" ? window : globalThis, function createNICoMockAPI() {
  "use strict";

  function clone(value) {
    return value === undefined ? undefined : JSON.parse(JSON.stringify(value));
  }

  function toPlain(value) {
    if (value && typeof value.toJS === "function") {
      return value.toJS();
    }
    return value;
  }

  function mergeFixtureDocuments(baseline, overrides) {
    const merged = clone(baseline);
    const overrideFixtures = (overrides && overrides.fixtures) || {};
    Object.keys(overrideFixtures).sort().forEach((operationId) => {
      if (!merged.fixtures[operationId]) {
        throw new Error(`Curated fixture references unknown operationId: ${operationId}`);
      }
      const original = merged.fixtures[operationId];
      const override = overrideFixtures[operationId];
      merged.fixtures[operationId] = {
        ...original,
        ...clone(override),
        headers: {
          ...original.headers,
          ...(override.headers || {}),
        },
      };
    });
    return merged;
  }

  function selectFixture(document, operationId, method, pathName) {
    if (operationId && document.fixtures[operationId]) {
      return clone(document.fixtures[operationId]);
    }
    const methodPath = `${String(method || "").toUpperCase()} ${pathName}`;
    const fixtureKey = document.byMethodPath[methodPath];
    return fixtureKey && document.fixtures[fixtureKey]
      ? clone(document.fixtures[fixtureKey])
      : null;
  }

  function recursiveValueForKey(value, wantedKey) {
    const plain = toPlain(value);
    if (!plain || typeof plain !== "object") {
      return undefined;
    }
    if (Object.prototype.hasOwnProperty.call(plain, wantedKey)) {
      const found = toPlain(plain[wantedKey]);
      if (found && typeof found === "object" && Object.prototype.hasOwnProperty.call(found, "value")) {
        return toPlain(found.value);
      }
      return found;
    }
    for (const child of Object.values(plain)) {
      const found = recursiveValueForKey(child, wantedKey);
      if (found !== undefined) {
        return found;
      }
    }
    return undefined;
  }

  function operationObject(args) {
    return toPlain(args.operation) || {};
  }

  function pathValues(args) {
    const operation = operationObject(args);
    const definitions = Array.isArray(operation.parameters) ? operation.parameters : [];
    const names = definitions
      .filter((parameter) => parameter && parameter.in === "path")
      .map((parameter) => parameter.name);
    const placeholders = String(args.pathName || "").match(/\{[^}]+\}/g) || [];
    placeholders.forEach((placeholder) => names.push(placeholder.slice(1, -1)));

    const result = {};
    [...new Set(names)].sort().forEach((name) => {
      const value = recursiveValueForKey(args.parameters, name);
      if (value !== undefined && value !== "") {
        result[name] = value;
      }
    });
    return result;
  }

  function requestBody(args, system) {
    if (args.requestBody !== undefined) {
      return unwrapRequestBody(args.requestBody);
    }
    const selectors = system.oas3Selectors;
    if (!selectors || typeof selectors.requestBodyValue !== "function") {
      return undefined;
    }
    return unwrapRequestBody(selectors.requestBodyValue(args.pathName, args.method));
  }

  function unwrapRequestBody(raw) {
    const plain = toPlain(raw);
    if (!plain || typeof plain !== "object" || Array.isArray(plain)) {
      return plain;
    }
    const values = Object.values(plain);
    if (values.length > 0 && values.every((value) => value && typeof value === "object" && "value" in value)) {
      const selected = values.find((value) => value.value !== undefined && value.value !== "");
      return selected ? toPlain(selected.value) : undefined;
    }
    return plain;
  }

  function mergeMatchingRequestFields(target, request) {
    if (!target || !request || typeof target !== "object" || typeof request !== "object") {
      return;
    }
    Object.keys(request).sort().forEach((key) => {
      if (!Object.prototype.hasOwnProperty.call(target, key)) {
        return;
      }
      const requestValue = request[key];
      const targetValue = target[key];
      if (
        requestValue && targetValue &&
        typeof requestValue === "object" && typeof targetValue === "object" &&
        !Array.isArray(requestValue) && !Array.isArray(targetValue)
      ) {
        mergeMatchingRequestFields(targetValue, requestValue);
      } else {
        target[key] = clone(requestValue);
      }
    });
  }

  function primaryPathValue(pathName, values) {
    const placeholders = String(pathName || "").match(/\{[^}]+\}/g) || [];
    for (let index = placeholders.length - 1; index >= 0; index -= 1) {
      const name = placeholders[index].slice(1, -1);
      if (name !== "org" && Object.prototype.hasOwnProperty.call(values, name)) {
        return values[name];
      }
    }
    return undefined;
  }

  function applyPathValues(value, values, atRoot, primaryIdentifier) {
    if (Array.isArray(value)) {
      value.forEach((child) => applyPathValues(child, values, false, primaryIdentifier));
      return;
    }
    if (!value || typeof value !== "object") {
      return;
    }
    Object.keys(value).forEach((key) => {
      if (Object.prototype.hasOwnProperty.call(values, key)) {
        value[key] = clone(values[key]);
      } else if (atRoot && key === "id" && primaryIdentifier !== undefined) {
        value[key] = clone(primaryIdentifier);
      } else {
        applyPathValues(value[key], values, false, primaryIdentifier);
      }
    });
  }

  function personalizeFixture(fixture, args, system) {
    const result = clone(fixture);
    const identifiers = pathValues(args);
    applyPathValues(result.body, identifiers, true, primaryPathValue(args.pathName, identifiers));
    const body = requestBody(args, system);
    if (Array.isArray(result.body) && result.body.length > 0) {
      mergeMatchingRequestFields(result.body[0], body);
    } else {
      mergeMatchingRequestFields(result.body, body);
    }
    return { fixture: result, identifiers, requestBody: body };
  }

  function resolvedPath(pathName, identifiers) {
    return String(pathName || "").replace(/\{([^}]+)\}/g, (_match, name) => {
      const value = identifiers[name];
      return encodeURIComponent(value === undefined ? `mock-${name}` : String(value));
    });
  }

  function createMockRequest(args, identifiers, body, contentType) {
    const headers = {
      Accept: contentType || "application/json",
      Authorization: "Bearer mock-token",
    };
    if (body !== undefined) {
      headers["Content-Type"] = args.requestContentType || "application/json";
    }
    return {
      url: `mock://nico${resolvedPath(args.pathName, identifiers)}`,
      method: String(args.method || "GET").toUpperCase(),
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    };
  }

  function createMockResponse(fixture, requestURL) {
    const hasBody = fixture.status !== 204 && fixture.body !== null && fixture.body !== undefined;
    const text = hasBody ? JSON.stringify(fixture.body, null, 2) : "";
    return {
      status: fixture.status,
      statusText: fixture.statusText,
      ok: fixture.status >= 200 && fixture.status < 300,
      url: requestURL,
      headers: clone(fixture.headers),
      text,
      data: text,
      body: text,
      obj: clone(fixture.body),
      duration: 0,
    };
  }

  function missingFixture(args) {
    const operation = operationObject(args);
    const operationId = operation.operationId || "unknown-operation";
    return {
      operationId,
      method: String(args.method || "GET").toUpperCase(),
      path: args.pathName || "unknown-path",
      status: 501,
      statusText: "Mock Fixture Missing",
      headers: {
        "Content-Type": "application/json",
        "X-DANTE-Mock": "true",
      },
      contentType: "application/json",
      body: {
        error: "Mock fixture missing",
        operationId,
        message: "The request was blocked; no network request was sent.",
      },
    };
  }

  function executeMock(system, document, args) {
    const operation = operationObject(args);
    const operationId = operation.operationId || args.operationId;
    const selected = selectFixture(document, operationId, args.method, args.pathName) || missingFixture(args);
    const personalized = personalizeFixture(selected, args, system);
    const request = createMockRequest(
      args,
      personalized.identifiers,
      personalized.requestBody,
      personalized.fixture.contentType,
    );
    system.specActions.setRequest(args.pathName, args.method, request);
    system.specActions.setMutatedRequest(args.pathName, args.method, request);
    const response = createMockResponse(personalized.fixture, request.url);
    system.specActions.setResponse(args.pathName, args.method, response);
    return Promise.resolve(response);
  }

  function createSwaggerPlugin(document) {
    return function DanteNicoMockPlugin() {
      return {
        statePlugins: {
          spec: {
            wrapActions: {
              executeRequest: (_originalExecuteRequest, system) => (args = {}) =>
                executeMock(system, document, args),
            },
          },
        },
      };
    };
  }

  function createBlockedRequestInterceptor(pageURL) {
    const page = new URL(pageURL);
    const allowedSpecPath = new URL("./spec.yaml", page).pathname;
    return async function blockRealAPIRequest(request) {
      const target = new URL(request.url, page);
      if (target.origin === page.origin && target.pathname === allowedSpecPath) {
        request.headers = request.headers || {};
        if (!request.headers.Authorization) {
          request.headers.Authorization = "Bearer mock-token";
        }
        return request;
      }
      throw new Error(`Mock Mode blocked network request to ${target.href}`);
    };
  }

  return {
    createBlockedRequestInterceptor,
    createMockResponse,
    createSwaggerPlugin,
    executeMock,
    mergeFixtureDocuments,
    personalizeFixture,
    selectFixture,
  };
});
