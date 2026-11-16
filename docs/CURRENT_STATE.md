# Current State

Last verified: 2026-11-17

## Implemented

- `main.go` starts Echo with graceful shutdown.
- Step 1: stdlib-only `internal/translation` owns contracts/types/validation; `internal/service` owns batch dispatch; `server/googlecompat` owns HTTP helpers. Cache no longer imports providers. Temporary translator aliases preserve compatibility and behavior.
- `internal/server` exposes Google-compatible single-text and HTML document routes, KISS Google custom endpoint, `/translate/batch`, `/translate_a/element.js`, `/healthz`, and `/metrics`; optional Bearer auth protects routes after CORS preflight.
- `POST /translate/batch` implements KISS aggregate `texts/from/to` JSON and ordered `{text,src}` responses, sharing providers and quota circuits. Baidu single routes join split sentences; other providers retain their response shape.
- DeepLX/Baidu honor context deadlines.
- Baidu adapters clean text and pace requests at 100 ms per instance. English stays `en`; other source hints become `auto`, including single-cache keys and in-flight merging. Targets stay unchanged.
- With `translation.baidu_fallback_enabled`, `54004` advances text -> fixed `nmt` -> fixed `llm`, each with its own adapter/cache. Direct mode retains model selection.
- Text and nmt probe uncached next Beijing month. Success restores priority; quota/permanent errors defer a month; transient errors use the next tier and leave probing eligible.
- Optional batch dispatch is explicit: Baidu text/NMT/LLM aggregate with newlines; providers without batch support run sequential single calls, joining sentences only within each node. Native multi-node counts stay strict; failures stop without partial results or caching. Baidu single normalization, quota fallback and first-valid monthly recovery remain intact. Final invalid llm results return 502.
- Transient transport/timeout/HTTP 408/502/503/504 errors use the next tier without tripping circuits; cancellation and other errors return directly. Panics return errors and free probe state.
- Baidu flights broadcast results. Redis wrappers merge identical requests through bounded asynchronous writes, sharing deep copies until cleanup. Waiters cancel independently; local concurrency regressions pass.
- Text/NMT passed 78/78; LLM 68/78 before joining. One recaptured LLM failure joins correctly in offline replay; no full rerun. Details: BAIDU_TEXT_EVALUATION.md.

## In Progress

- None.

## Planned Next

1. Test multi-node aggregation; partial recovery remains deferred.
2. Planned: vendor packages/configuration extraction; then assembly separation. Provider metrics remain deferred.

## Known Issues

- In-flight merging and monthly circuit state are process-local; restarts or multiple instances can retry exhausted tiers. Count checks cannot prove semantic completeness/order. Batch cleaning excludes empty nodes and caps joined input at 2,000 characters/6,000 bytes.
- Rate limiting remains a deployment concern.
- Batch HTTP cleaning/limits remain Baidu-oriented; DeepLX still returns original text on upstream failure. Generic batch dispatch cannot identify that as a provider error.
- Cache lifecycle and two-page diagrams: [BAIDU_CACHE_LIFECYCLE.md](BAIDU_CACHE_LIFECYCLE.md). In-flight records and Redis completed translations have separate lifetimes.

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Contracts/dispatch: `internal/translation`, `internal/service`; providers: `internal/translator`.
- Checks: `go test ./...`; memory validation: `python scripts/validate.py .`.

Boundary: q <= 6000 characters; required sl/tl, tl != auto. Default body limit: 131072 bytes. Optional access_token / ACCESS_TOKEN exempts /healthz.
