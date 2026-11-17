# Current State

Last verified: 2026-11-17

## Implemented

- `main.go` starts Echo with graceful shutdown.
- Core contracts and batch orchestration live in `internal/translation` and `internal/service`.
- Baidu and DeepLX adapters/settings/tests live in `internal/provider/baidu` and `internal/provider/deeplx`. Shared HTTP client setup is in `internal/httpclient`; `internal/translator` retains the factory and compatibility aliases.
- `internal/server` exposes Google-compatible single-text and KISS batch routes, health and metrics endpoints; optional Bearer auth follows CORS preflight. Document and element-script routes plus simulated response builders have been removed; clients own webpage node extraction and restoration.
- Batch dispatch uses native Baidu aggregation or sequential single calls, with strict multi-node counts and no partial results. Batch cleaning and size limits remain Baidu-specific.
- Baidu cleaning preserves English source hints and maps other hints to `auto`; adapters pace at 10 QPS and merge in-flight duplicate requests.
- Optional quota fallback advances text -> fixed `nmt` -> fixed `llm`. Text/NMT probe uncached next Beijing month; valid results restore priority. Transient failures use the next tier without tripping quota circuits.
- Redis wrappers cache and coalesce single/batch requests through bounded asynchronous writes. Circuit and in-flight state are process-local.
- Offline and small real Baidu evaluations are recorded in `BAIDU_TEXT_EVALUATION.md`; sample sizes do not establish long-term stability or quality.

## In Progress

- None.

## Planned Next

1. Test multi-node aggregation; partial recovery and provider metrics remain deferred.

## Known Issues

- In-flight merging and monthly circuit state are process-local; restarts or multiple instances can retry exhausted tiers. Count checks cannot prove semantic completeness/order. Batch cleaning excludes empty nodes and caps joined input at 2,000 characters/6,000 bytes.
- Rate limiting remains a deployment concern.
- Batch HTTP cleaning/limits remain Baidu-oriented; DeepLX still returns original text on upstream failure. Generic batch dispatch cannot identify that as a provider error.
- Cache lifecycle and two-page diagrams: [BAIDU_CACHE_LIFECYCLE.md](BAIDU_CACHE_LIFECYCLE.md). In-flight records and Redis completed translations have separate lifetimes.

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Contracts/dispatch: `internal/translation`, `internal/service`; providers: `internal/provider/`; factory: `internal/translator`.
- Checks: `go test ./...`; memory validation: `python scripts/validate.py .`.

Boundary: q <= 6000 characters; required sl/tl, tl != auto. Default body limit: 131072 bytes. Optional access_token / ACCESS_TOKEN exempts /healthz.
