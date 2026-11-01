# Current State

Last verified: 2026-10-24

## Implemented

- `main.go` loads YAML/environment configuration, validates it, starts Echo, and performs signal-driven graceful shutdown.
- `internal/server` exposes Google-compatible single-text and HTML document routes, `/translate_a/element.js`, `/healthz`, and Prometheus `/metrics`.
- Failed single-text translation logs now include `requested_tl` and a whitespace-normalized, 120-rune `orig_summary`.
- `internal/translator` defines the provider interface and factory with DeepLX and Baidu implementations; provider calls use contexts and HTTP timeouts.
- The Baidu adapter performs idempotent HTML/tag/entity removal and whitespace normalization, then merges compatible in-flight requests, including `auto` with a matching detected source language. The outer Redis cache now receives cleaned-text and `auto`/detected-source aliases, and logs lookup, hit/miss, and write events with cache keys and semantic `origin`, `cross`, `detected`, or `alias` variant labels.
- The Baidu adapter removes HTML tags (`<[^>]+>`) and named/numeric HTML entities (`&[a-zA-Z]+;|&#\\d+;`) before its size checks, signature, and upstream request.
- `internal/cache` provides an optional Redis decorator with TTL-based keys, asynchronous writes, and graceful degradation when Redis is unavailable.
- `internal/translation` builds compatible response/document structures; the `extension` directory contains a browser extension client.

## In Progress

- No implementation task is currently recorded.

## Planned Next

1. Re-run the test suite after the Go toolchain exposes a complete standard library.
2. Keep this state document synchronized after verified code or deployment changes.
3. Add a provider only through `TranslationService` and the factory when needed.

## Known Issues

- `go test ./...` cannot currently start because the configured Go SDK is missing standard-library packages (`testing`, `net/http/httptest`) under `D:\\plugins\\sdk\\go\\src`.
- In-flight request merging is process-local; it is not shared across multiple service instances. Completed duplicate results use the configured Redis cache when enabled. In-flight requests with incompatible explicit source languages are kept separate.
- Optional Bearer-token authentication is implemented; rate limiting remains a deployment concern.
- DeepLX, Baidu, and Redis integration tests use mocks or local test doubles; live upstream availability is not verified by the unit suite.

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Provider contract/factory: `internal/translator/interface.go`, `internal/translator/factory.go`.
- Baidu cleaning/deduplication: `internal/translator/baidu.go`, `internal/translator/baidu_text.go`, `internal/translator/baidu_recent_cache.go`, `internal/translator/baidu_test.go`.
- Verification: `go test ./...`; memory validation: `python scripts/validate.py .`.

Request boundary: q is required and limited to 6000 Unicode characters; sl/tl are required and tl cannot be auto. server.max_body_bytes defaults to 131072 bytes. Optional server.access_token / ACCESS_TOKEN protects all routes except /healthz.
