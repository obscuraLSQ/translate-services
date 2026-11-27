# Current State

Last verified: 2026-11-27

## Implemented

- Configuration requires `config.yaml` or `CONFIG_FILE`; missing files error. HTTP auth reads only `ACCESS_TOKEN`; YAML token values are ignored. Local `config.yaml` is Git-ignored.
- Local Compose exposes translation/Prometheus/Grafana on loopback 60024/9090/3000. File-provisioned Chinese dashboard has 24 queries; anonymous read-only home, optional scrape auth and monitoring volumes. Distinct scrape/datasource YAML filenames. Verified homepage and Grafana query pipeline. See `DOCKER_LOCAL.md`.

- Core contracts/dispatch live in `internal/translation` and `internal/service`.
- Baidu/DeepLX adapters live in `internal/provider/`; shared HTTP setup is in `internal/httpclient`. `internal/translator` retains aliases/forwarders.
- `internal/app` assembles providers/cache/fallback; main owns shutdown.
- `internal/server` exposes IDEA Translation 3.9.3 Google v1 text, KISS batch, health and metrics routes; optional Bearer auth follows CORS preflight. The old KISS `/translate_a/single` route and document/element-script routes are removed. Clients own webpage node extraction and restoration.
- Logs exclude content, IPs, URLs, cache keys and raw errors; request IDs correlate provider/cache/fallback events and timings.
- `internal/metrics`: global Registry, neutral `translation_` names, actual-service labels, HTTP/upstream/cache/fallback/probes. Restart resets uptime/counters. See `METRICS.md`.
- Batch dispatch uses neutral `BatchResult/Segment` through provider calls, fallback and cache. KISS bypasses Google `Response`; multi-node counts are strict and partial results are rejected.
- Batch HTTP code depends only on contracts/orchestration: optional BatchPreparer forwards through cache/fallback; Baidu owns cleaning/limits, while DeepLX keeps original nonblank texts.
- Baidu cleaning preserves English source hints and maps other hints to `auto`; adapters pace at 10 QPS and merge in-flight duplicate requests.
- Optional quota fallback advances text -> fixed `nmt` -> fixed `llm`. Text/NMT probe uncached next Beijing month; valid results restore priority. Transient failures use the next tier without tripping quota circuits.
- Redis wrappers cache/coalesce through bounded asynchronous writes. Neutral batches use `batch-v2-`; old entries expire normally. Circuit/in-flight state is process-local.
- KISS single/aggregate Hooks use `/translate/batch`, without splitting/retries.
- Baidu evaluation notes: `BAIDU_TEXT_EVALUATION.md`; sample size is limited.

## In Progress

- None.

## Planned Next

1. Multi-node evaluation and partial recovery remain deferred.

## Known Issues

- In-flight/circuit state is process-local. Count checks cannot prove semantics/order. Baidu batches exclude empty nodes and cap at 2,000 characters/6,000 bytes.
- Rate limiting remains a deployment concern.
- `go mod tidy` is blocked by a historical ignored report test importing the previous module path; application tests and vet pass.
- DeepLX is temporarily unmaintained. Its adapter now propagates unsuccessful or empty provider responses as errors; provider-specific retries/classification are not being expanded.
- Cache lifetimes/diagrams: [BAIDU_CACHE_LIFECYCLE.md](BAIDU_CACHE_LIFECYCLE.md).

## Active Entry Points

- Start-up: `main.go`, `config.example.yaml`, `compose.yaml`.
- HTTP wiring: `internal/server/server.go`.
- Contracts/dispatch: `internal/translation`, `internal/service`; providers: `internal/provider/`; composition/factory: `internal/app`.
- Checks: `go test ./...`; memory validation: `python scripts/validate.py .`.

Boundary: KISS accepts ordered batch text arrays; IDEA requires `query.text` <= 6000 characters and a target language other than `auto`. Default body limit: 131072 bytes. Bearer auth exempts /healthz and GET /idea/v1/translate.
