# Current State

Last verified: 2026-11-06

## Implemented

- `main.go` loads YAML/environment configuration, validates it, starts Echo, and performs signal-driven graceful shutdown.
- `internal/server` exposes Google-compatible single-text (GET query and POST JSON/form, including KISS Translator's Google custom endpoint) and HTML document routes, `/translate_a/element.js`, `/healthz`, and Prometheus `/metrics`; configured `server.access_token` requires `Authorization: Bearer <token>` on protected routes, with CORS preflight handled before authentication.
- Failed single-text translation logs now include `requested_tl` and a whitespace-normalized, 120-rune `orig_summary`.
- `internal/translator` defines the provider interface and factory with DeepLX and Baidu implementations; provider calls use contexts and HTTP timeouts.
- The Baidu adapters clean tags/entities and whitespace, merge compatible in-flight requests, enforce size limits, and serialize upstream requests. Redis caches cleaned text and language aliases with semantic cache event logs.
- Baidu general text and LLM translation use independent adapters. `BaiduAPIError` preserves business codes; `54004` triggers fallback from general translation to LLM when `translation.baidu_fallback_enabled` is true. The LLM has no circuit breaker.
- After a general-translation quota error, the first real request in the next Beijing calendar month probes the uncached general endpoint. Valid translation data (with optional `52000`) restores it; a failed probe defers until the following month.
- The general Baidu endpoint is fixed to the official `fanyi-api.baidu.com` default in the adapter; only the independent LLM endpoint remains configurable via `translation.baidu_llm.base_url`.
- Baidu adapters normalize Google `zh-CN` to the Baidu `zh` language code, including the Baidu LLM endpoint.
- `internal/cache` provides an optional Redis decorator with TTL-based keys, asynchronous writes, and graceful degradation when Redis is unavailable.
- `internal/translation` builds compatible response and document structures.

## In Progress

- No implementation task is currently recorded.

## Planned Next

1. Add stable node IDs and partial-node recovery for merged translation requests.
2. Add provider-specific fallback and quality metrics.

## Known Issues

- In-flight request merging is process-local; it is not shared across multiple service instances. Completed duplicate results use the configured Redis cache when enabled. In-flight requests with incompatible explicit source languages are kept separate.
- The monthly fallback state is process-local; restart or multiple instances can cause an additional general-translation attempt in the same month.
- Optional Bearer-token authentication is implemented; rate limiting remains a deployment concern.
- DeepLX, Baidu, and Redis integration tests use mocks or local test doubles; live upstream availability is not verified by the unit suite.

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Provider contract/factory: `internal/translator/interface.go`, `internal/translator/factory.go`.
- Baidu cleaning, quota fallback, and deduplication: `internal/translator/baidu.go`, `baidu_fallback.go`, `baidu_text.go`, `baidu_recent_cache.go`.
- Verification: `go test ./...`; memory validation: `python scripts/validate.py .`.

Request boundary: q is required and limited to 6000 Unicode characters; sl/tl are required and tl cannot be auto. server.max_body_bytes defaults to 131072 bytes. Optional server.access_token / ACCESS_TOKEN protects all routes except /healthz.
