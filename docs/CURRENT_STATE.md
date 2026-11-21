# Current State

Last verified: 2026-11-20

## Implemented

- Configuration requires `config.yaml` or `CONFIG_FILE`; missing files error instead of falling back to the example. HTTP auth reads `server.access_token`, overridden by `ACCESS_TOKEN`; local `config.yaml` is Git-ignored.

- `main.go` starts Echo with graceful shutdown.
- Core contracts and batch orchestration live in `internal/translation` and `internal/service`.
- Baidu and DeepLX adapters/settings/tests live in `internal/provider/baidu` and `internal/provider/deeplx`. Shared HTTP client setup is in `internal/httpclient`; `internal/translator` retains compatibility aliases/forwarders.
- `internal/app` owns provider creation, per-tier cache wrapping and fallback assembly. `main` injects the ready service into HTTP and closes the shared cache after HTTP shutdown. Factory aliases preserve existing translator callers.
- `internal/server` exposes Google-compatible single-text and KISS batch routes, health and metrics endpoints; optional Bearer auth follows CORS preflight. Document and element-script routes plus simulated response builders have been removed; clients own webpage node extraction and restoration.
- Logs exclude content, IPs, URLs, cache keys and raw errors; request IDs correlate counts/timing, providers, cache and fallback.
- Batch dispatch uses neutral `BatchResult/Segment` through Baidu aggregation, DeepLX sequential calls, fallback and cache; built-in KISS paths bypass Google `Response`. Strict multi-node counts/no partial results remain. Legacy single-only providers retain an explicit compatibility adapter.
- Batch HTTP code depends only on contracts/orchestration: optional BatchPreparer forwards through cache/fallback; Baidu owns cleaning/limits, while DeepLX keeps original nonblank texts.
- Baidu cleaning preserves English source hints and maps other hints to `auto`; adapters pace at 10 QPS and merge in-flight duplicate requests.
- Optional quota fallback advances text -> fixed `nmt` -> fixed `llm`. Text/NMT probe uncached next Beijing month; valid results restore priority. Transient failures use the next tier without tripping quota circuits.
- Redis wrappers cache/coalesce through bounded asynchronous writes. Neutral batches use `batch-v2-`; old batch entries expire normally. Single caching is unchanged. Circuit/in-flight state is process-local.
- Documented dual KISS Hooks route aggregation by `useBatchFetch` to batch, and single mode to Google single; response parsing accepts both protocols. Hooks do not themselves split/retry failed batches.
- Offline and small real Baidu evaluations are recorded in `BAIDU_TEXT_EVALUATION.md`; sample sizes do not establish long-term stability or quality.

## In Progress

- None.

## Planned Next

1. Test multi-node aggregation; partial recovery and provider metrics remain deferred.

## Known Issues

- In-flight merging and monthly circuit state are process-local; restarts or multiple instances can retry exhausted tiers. Count checks cannot prove semantic completeness/order. Baidu batch cleaning excludes empty nodes and caps joined input at 2,000 characters/6,000 bytes.
- Rate limiting remains a deployment concern.
- DeepLX still returns original text on upstream failure. Generic batch dispatch cannot identify that as a provider error.
- Cache lifecycle and two-page diagrams: [BAIDU_CACHE_LIFECYCLE.md](BAIDU_CACHE_LIFECYCLE.md). In-flight records and Redis completed translations have separate lifetimes.

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Contracts/dispatch: `internal/translation`, `internal/service`; providers: `internal/provider/`; composition/factory: `internal/app`.
- Checks: `go test ./...`; memory validation: `python scripts/validate.py .`.

Boundary: q <= 6000 characters; required sl/tl, tl != auto. Default body limit: 131072 bytes. Optional access_token / ACCESS_TOKEN exempts /healthz.
