---
name: push-kit-session-api
description: Use this skill when the user invokes /push-kit-session-api or asks to push the kit-session-api Docker image to a registry.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Push the kit-session-api Docker image to a registry.

## Required behavior

### Step 1 — Ask for image tag

`Image tag to push? (must match what was built with /build-kit-session-api)`

### Step 2 — Verify the image exists locally

```bash
docker image inspect <image-tag>
```

If not found: `Image <image-tag> not found locally. Run /build-kit-session-api first.`

### Step 3 — Push

```bash
docker push <image-tag>
```

Stream output to the user.

### Step 4 — Return results

On success:
```
Pushed: <image-tag>
```

On failure, show the error and stop.

## Inputs

- `image-tag` — required, no default
