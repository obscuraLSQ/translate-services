# Project Context

## Purpose

Translate Services is a Go HTTP service that exposes Google Translate-compatible endpoints while routing requests to configured translation providers. It also serves the document-translation helper script, health information, and Prometheus metrics for clients such as browser extensions and IDE plugins.

## Primary Users

- Operators running a self-hosted translation gateway.
- Clients that already speak the Google Translate-compatible HTTP protocol.
- Developers adding or testing translation providers.

## Goals

- Provide reliable single-text and HTML document translation endpoints.
- Support KISS Translator's default custom aggregate POST protocol alongside existing Google-compatible routes.
- Keep provider-specific behavior behind the `TranslationService` interface.
- Support structured logs, request timeouts, graceful shutdown, metrics, and optional Redis-backed translation caching.

## Non-Goals

- Implementing every translation provider; the factory currently supports DeepLX and Baidu only.
- Persisting application data locally; Redis is an optional external cache.
- Providing rate limiting or TLS termination in this service.

## Constraints

- Requires Go 1.25 or newer.
- Configuration is loaded from YAML and environment overrides; credentials must be supplied at runtime rather than committed to the repository.
- The public translation response follows the structures in `internal/translation` for compatibility with existing clients.
- Baidu requests are limited to 2,000 Unicode characters/6,000 bytes and serialized with a 100 ms interval per adapter instance for both general and LLM translation.

## Success Criteria

- `go test ./...` passes.
- A valid configuration starts an HTTP server on the configured port and serves `/translate_a/single`, `/translate_a/t`, `/healthz`, and `/metrics`.
- Provider failures become bounded HTTP errors, and optional cache failures degrade to direct provider calls.

Request boundary: q is required and limited to 6000 Unicode characters; sl/tl are required and tl cannot be auto. server.max_body_bytes defaults to 131072 bytes. Optional server.access_token / ACCESS_TOKEN protects all routes except /healthz.
