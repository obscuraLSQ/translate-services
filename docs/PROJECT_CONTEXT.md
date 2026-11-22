# Project Context

## Purpose

Translate Services is a Go HTTP gateway for webpage text-node translation. Browser clients extract nodes and restore translated text; the backend translates ordered batches using configured providers. It exposes KISS batch translation, the IDEA Translation 3.9.3 Google v1 text adapter, health information and Prometheus metrics.

## Primary Users

- Operators running a self-hosted translation gateway.
- IDEA Translation 3.9.3 users through its dedicated Google v1 text adapter.
- IDEA Translation 3.9.3 users via a dedicated Google v1 text endpoint.
- Developers adding or testing translation providers.

## Goals

- Translate webpage text nodes through ordered batch requests, including one-element batches.
- Support KISS's custom aggregate POST protocol and IDEA Translation's Google v1 text protocol.
- Keep provider-specific behavior behind the `TranslationService` interface.
- Support structured logs, request timeouts, graceful shutdown, metrics, and optional Redis-backed translation caching.

## Non-Goals

- Uploading or translating complete HTML documents/files, serving Google element scripts, or managing browser DOM nodes.
- Implementing every translation provider; the factory currently supports DeepLX and Baidu only.
- Persisting application data locally; Redis is an optional external cache.
- Providing rate limiting or TLS termination in this service.

## Constraints

- Requires Go 1.25 or newer.
- Configuration is loaded from YAML and environment overrides; credentials must be supplied at runtime rather than committed to the repository.
- Provider calls use neutral `BatchResult/Segment`; KISS returns ordered `{text,src}` arrays and IDEA adapts one segment to its Google v1 response.
- Baidu requests are limited to 2,000 Unicode characters/6,000 bytes and serialized with a 100 ms interval per adapter instance for both general and LLM translation.

## Success Criteria

- `go test ./...` passes.
- A valid configuration starts an HTTP server on the configured port and serves `/idea/v1/translate`, `/translate/batch`, `/healthz`, and `/metrics`.
- Provider failures become bounded HTTP errors, and optional cache failures degrade to direct provider calls.

Request boundary: KISS requires nonempty `texts`, `to` and a string array; IDEA requires nonempty `query.text` (up to 6000 Unicode characters) and a non-auto target language. server.max_body_bytes defaults to 131072 bytes. Optional server.access_token / ACCESS_TOKEN protects all routes except /healthz and the dedicated GET /idea/v1/translate text adapter.
