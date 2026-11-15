# Current State

Last verified: 2026-11-16

## Implemented

- `main.go` starts Echo with graceful shutdown.
- `internal/server` exposes Google-compatible single-text (GET query and POST JSON/form, including KISS Translator's Google custom endpoint) and HTML document routes, `/translate_a/element.js`, `/healthz`, and Prometheus `/metrics`; configured `server.access_token` requires `Authorization: Bearer <token>` on protected routes, with CORS preflight handled before authentication.
- `POST /translate/batch` implements KISS default aggregate `texts/from/to` JSON and ordered `{text,src}` array responses without Hooks. It shares the single-route provider and quota circuits. Baidu single Google routes also merge multiple nonempty sentences from one q into one sentence; other providers keep their existing response shape.
- Optional batch dispatch is explicit: Baidu text/NMT/LLM aggregate with newlines; providers without batch support run sequential single calls, joining sentences only within each node. Native multi-node counts stay strict; failures stop without partial results or caching.
- Providers implement DeepLX and Baidu with context deadlines.
- Baidu adapters clean text and pace requests at 100 ms per instance. English stays `en`; other source hints become `auto`, including single-cache keys and in-flight merging. Targets stay unchanged.
- With `translation.baidu_fallback_enabled`, `54004` advances general text -> fixed `nmt` -> fixed `llm`. Each tier has its own adapter and model-aware cache. Request/configured model overrides do not change this order; direct provider mode remains unchanged.
- General and nmt each probe uncached on the first eligible request next Beijing month. Success restores priority; quota/permanent errors defer a month. Transient errors use the next tier for this request and leave probing eligible.
- Batch leaves join multiple nonempty translations with newlines for one submitted node; multiple nodes require exact counts. Baidu single responses use the same join rule before/after cache access. Validation precedes batch caching and monthly recovery. Invalid results advance only this batch; invalid probes stay eligible. Final invalid llm results return 502.
- Transient transport/timeout/HTTP 408/502/503/504 errors use the next tier without tripping quota circuits. Cancellation and other errors return directly. Panics return explicit errors and free probe state; llm errors return directly.
- Text/NMT passed 78/78; LLM passed 68/78. One failed LLM sample was recaptured; its three source parts exactly reproduced the input and offline replay joins it. No full rerun; details: BAIDU_TEXT_EVALUATION.md.

- Baidu flights broadcast to all waiters. Enabled Redis wrappers merge identical single/batch requests through bounded asynchronous writes, immediately sharing deep-copied results. Write success/failure/timeout removes records; waiter cancellation is independent. Local tests cover text/nmt/llm with caching enabled/disabled, delayed writes, errors and cleanup.

## In Progress

- None.

## Planned Next

1. Test multi-node aggregation. Partial recovery remains deferred.
2. Add provider-specific fallback and quality metrics.

## Known Issues

- In-flight merging and monthly circuit state are process-local; restarts or multiple instances can retry exhausted tiers.
- Count checks cannot prove semantic completeness or order. Batch input uses existing Baidu cleaning, folds node whitespace, and excludes empty cleaned nodes; joined input is capped at 2,000 characters/6,000 bytes.
- Rate limiting remains a deployment concern.
- Batch HTTP cleaning/limits remain Baidu-oriented; DeepLX still returns original text on upstream failure. Generic batch dispatch cannot identify that as a provider error.

- Cache lifecycle and two-page diagrams: [BAIDU_CACHE_LIFECYCLE.md](BAIDU_CACHE_LIFECYCLE.md). In-flight records and Redis completed translations have separate lifetimes.

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Provider contract/factory: `internal/translator/interface.go`, `internal/translator/factory.go`.
- Batch protocol/validation/cache: `internal/server/batch.go`, `internal/translator/batch.go`, `internal/cache/batch.go`.
- Verification: `go test ./...`; memory validation: `python scripts/validate.py .`.

Request boundary: q is required and limited to 6000 Unicode characters; sl/tl are required and tl cannot be auto. server.max_body_bytes defaults to 131072 bytes. Optional server.access_token / ACCESS_TOKEN protects all routes except /healthz.
