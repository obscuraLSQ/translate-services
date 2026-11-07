# Current State

Last verified: 2026-11-07

## Implemented

- `main.go` loads YAML/environment configuration, validates it, starts Echo, and performs signal-driven graceful shutdown.
- `internal/server` exposes Google-compatible single-text (GET query and POST JSON/form, including KISS Translator's Google custom endpoint) and HTML document routes, `/translate_a/element.js`, `/healthz`, and Prometheus `/metrics`; configured `server.access_token` requires `Authorization: Bearer <token>` on protected routes, with CORS preflight handled before authentication.
- Failed single-text translation logs now include `requested_tl` and a whitespace-normalized, 120-rune `orig_summary`.
- `internal/translator` defines the provider interface and factory with DeepLX and Baidu implementations; provider calls use contexts and HTTP timeouts.
- Baidu adapters clean text, merge compatible in-flight requests and serialize upstream requests; both general and LLM translation use a 100 ms interval per instance. Redis caches cleaned text and language aliases.
- With `translation.baidu_fallback_enabled`, `54004` advances general text -> fixed `nmt` -> fixed `llm`. Each tier has its own adapter and model-aware cache. Request/configured model overrides do not change this order; direct provider mode remains unchanged.
- General text and nmt independently probe uncached providers on their first eligible request next Beijing month. Valid translations restore priority; failed non-context probes defer another month. Cancellation, deadline and panic permit retry. Final llm errors return directly.
- Fallback routes convert synchronous provider panics into explicit errors with nil responses; panicking probes release their in-progress state.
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
- Monthly circuit state is process-local; restarts or multiple instances can retry exhausted tiers in the same month.
- Optional Bearer-token authentication is implemented; rate limiting remains a deployment concern.
- DeepLX, Baidu, and Redis integration tests use mocks or local test doubles; live upstream availability is not verified by the unit suite.

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Provider contract/factory: `internal/translator/interface.go`, `internal/translator/factory.go`.
- Baidu cleaning, quota fallback, and deduplication: `internal/translator/baidu.go`, `baidu_fallback.go`, `baidu_text.go`, `baidu_recent_cache.go`.
- Verification: `go test ./...`; memory validation: `python scripts/validate.py .`.

Request boundary: q is required and limited to 6000 Unicode characters; sl/tl are required and tl cannot be auto. server.max_body_bytes defaults to 131072 bytes. Optional server.access_token / ACCESS_TOKEN protects all routes except /healthz.
