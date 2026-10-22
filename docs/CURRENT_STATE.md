# Current State

Last verified: 2026-10-22

## Implemented

- `main.go` loads YAML/environment configuration, validates it, starts Echo, and performs signal-driven graceful shutdown.
- `internal/server` exposes Google-compatible single-text and HTML document routes, `/translate_a/element.js`, `/healthz`, and Prometheus `/metrics`.
- `internal/translator` defines the provider interface and factory with DeepLX and Baidu implementations; provider calls use contexts and HTTP timeouts.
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
- Authentication and rate limiting are deployment concerns and are not built in.
- DeepLX, Baidu, and Redis integration tests use mocks or local test doubles; live upstream availability is not verified by the unit suite.

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Provider contract/factory: `internal/translator/interface.go`, `internal/translator/factory.go`.
- Baidu cleaning: `internal/translator/baidu.go`, `internal/translator/baidu_test.go`.
- Verification: `go test ./...`; memory validation: `python scripts/validate.py .`.
