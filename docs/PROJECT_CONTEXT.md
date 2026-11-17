# Project Context

## Purpose

Translate Services is a Go HTTP gateway for webpage text-node translation. Browser clients extract nodes and restore translated text; the backend translates single texts or ordered batches using configured providers. It exposes a Google-compatible single-text API, a KISS aggregate API, health information and Prometheus metrics.

## Primary Users

- Operators running a self-hosted translation gateway.
- Clients that already speak the Google Translate-compatible HTTP protocol.
- Developers adding or testing translation providers.

## Goals

- Translate webpage text nodes through single-text and ordered batch endpoints.
- Support KISS Translator's default custom aggregate POST protocol alongside existing Google-compatible routes.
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
- Google single responses retain `translation.Response`; KISS batches use neutral `BatchResult/Segment` internally and ordered `{text,src}` HTTP arrays.
- Baidu requests are limited to 2,000 Unicode characters/6,000 bytes and serialized with a 100 ms interval per adapter instance for both general and LLM translation.

## Success Criteria

- `go test ./...` passes.
- A valid configuration starts an HTTP server on the configured port and serves `/translate_a/single`, `/translate/batch`, `/healthz`, and `/metrics`.
- Provider failures become bounded HTTP errors, and optional cache failures degrade to direct provider calls.

Request boundary: q is required and limited to 6000 Unicode characters; sl/tl are required and tl cannot be auto. server.max_body_bytes defaults to 131072 bytes. Optional server.access_token / ACCESS_TOKEN protects all routes except /healthz.
