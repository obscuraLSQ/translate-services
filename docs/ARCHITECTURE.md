# Architecture

Last verified: 2026-11-27

## System Overview

The executable loads `config.Config`, creates a structured logger and `server.Server`, then starts an Echo HTTP server. `app.New` selects a `translation.TranslationService`, applies per-provider Redis caching and Baidu fallback, then main injects the assembled service into the HTTP server.

Local Docker uses nonroot Alpine with HTTPS roots. Compose publishes translation on loopback 60024, mounts config read-only, supplies optional `ACCESS_TOKEN` and rotates logs. Private Redis health gates translator startup; environment enables caching at `redis:6379`. Build excludes runtime config; native defaults are unchanged. See `DOCKER_LOCAL.md`.

Compose runs pinned Prometheus/Grafana on loopback 9090/3000. Prometheus scrapes `translator:60024` every 15 seconds with the optional token and private runtime credentials, retaining 7-day/512-MB history in a volume. Read-only `monitoring/grafana` files provision a Prometheus datasource and 24-query Chinese dashboard as the anonymous Viewer homepage; Grafana has its own volume. Application counters/uptime still reset on process restart.

## Components

| Component | Responsibility | Primary Files | Status |
|---|---|---|---|
| Application | Load config, log startup, handle signals/shutdown | `main.go` | Implemented |
| Configuration | YAML file, environment overrides, validation/defaults | `internal/config` | Implemented |
| HTTP server | Echo routes, middleware, request validation, error mapping | `internal/server` | Implemented |
| Translation contracts | Service/capability interfaces, response types, structural validation | `internal/translation` | Implemented |
| Generic batch dispatch | Native batch or sequential single calls | `internal/service/batch.go` | Implemented |
| App composition | Create providers/cache, assemble fallback and own cache lifecycle | `internal/app` | Implemented |
| DeepLX adapter | JSON HTTP translation with retries and model support | `internal/provider/deeplx` | Implemented |
| Baidu adapters | Signed form and API-key JSON requests, language mapping, throttling/limits | `internal/provider/baidu` | Implemented |
| Baidu fallback | Nested general -> nmt -> llm routing, independent monthly machine-tier probes | `internal/provider/baidu/baidu_fallback.go` | Implemented |
| Cache decorator | Redis lookup/write around provider calls | `internal/cache` | Implemented |
| Metrics | Process singleton Registry, neutral metrics and HTTP exposition | `internal/metrics` | Implemented |

## Data Flow

1. `main` loads `config.yaml` (or `CONFIG_FILE`) and applies environment overrides. A missing/unreadable file is an error; `config.example.yaml` is never loaded automatically. HTTP Bearer auth is configured only through `ACCESS_TOKEN`; YAML does not load a token.
2. `app.New` creates the selected provider and shared Redis connection. With `baidu_fallback_enabled`, it nests two `BaiduFallbackService` instances: general text -> nmt -> llm. General, nmt and llm use separate adapter instances and cache decorators. Both machine-tier probes bypass Redis. Model-layer calls are pinned to `nmt` and `llm` even when request/configuration specifies another model; direct provider mode preserves model selection.
3. Echo middleware applies recovery, request IDs, a 2 MB body limit, timeout, request logging, and Prometheus instrumentation.
4. `GET /idea/v1/translate` accepts IDEA Translation 3.9.3 Google v1 query fields and adapts a one-segment neutral result to the plugin response. `POST /translate/batch` accepts KISS's ordered text array and returns neutral `{text,src}` objects. Both call the same batch orchestration and provider/fallback/cache chain; only the IDEA adapter emits Google v1 response fields.
5. Baidu adapters map upstream results into neutral segments and construct Google response objects only for single-route calls. `54004` trips the current machine tier and advances to the next tier. General text and nmt each track their own quota state. The first eligible real request next Beijing calendar month probes the exhausted tier without Redis; only valid translation results restore priority. A healthy higher tier prevents lower tiers from being called or probed until needed. Transient transport errors, provider timeouts and upstream 408/502/503/504 advance only the current request without changing quota state. Transient probes remain eligible for the next real request; quota and permanent probe failures defer another month. Request cancellation/deadline and other errors return directly. Final llm errors return without another circuit breaker.
6. `POST /translate/batch` accepts KISS default aggregate JSON (`texts`, `from`, `to`) and returns ordered `{text,src}` objects. The handler applies optional BatchPreparer policy through generic orchestration, preserves original blank/prepared-empty nodes locally and maps nonempty results back by position. Baidu owns tag/entity cleaning, whitespace folding and its joined 2,000-rune/6,000-byte limit. DeepLX receives original nonblank nodes without these Baidu restrictions. The HTTP body limit applies to all providers. There is no automatic splitting or partial recovery.
7. `TranslateBatch` dispatches to optional `BatchTranslationService` implementations, returning neutral BatchResult/Segment with one nonempty segment per input in order. Baidu text/NMT/LLM explicitly implement newline aggregation, joining multiple sentences only for one submitted node; native multi-node results require exact counts and never retry as singles. Providers without native batch support use TextTranslationService sequentially with the requested languages/model; each node's segments are joined within that node. Baidu and DeepLX both expose neutral text results. Legacy providers exposing only Google single methods retain an internal compatibility adapter. Any failure stops the batch and returns no partial result. Mixed detected sources use the requested source (or `auto` when absent), since the response has one common `SourceLang`. Fallback/cache decorators forward batch calls, preserving validation before caching/monthly recovery. `ErrBatchResult` advances only the current batch; invalid monthly probes stay eligible, and final invalid results return 502.

## Interfaces And Contracts

`translation.TranslationService` requires `Translate`, `TranslateWithModel`, `GetName`, and `IsAvailable`. Optional neutral text/batch, batch preparation, single-response normalization and cache-key-variant capabilities live alongside response types and structural validation in `internal/translation`, which imports only standard-library packages. `internal/service` depends only on these contracts; cache production code depends on contracts and generic orchestration, not provider implementations. `internal/provider/baidu` and `internal/provider/deeplx` each own their adapter implementation and settings. They depend on core contracts plus shared HTTP/language helpers; Baidu also uses generic batch orchestration. `internal/app` depends on providers, config and cache to assemble the service. `main` passes that service to `server.New`; missing service dependencies are errors, never implicit construction. The HTTP server does not import app, cache or provider implementations.

Temporary: `internal/translator` retains interface/type aliases and forwarding functions for source compatibility, including aliases/forwarders to the app factory; it contains no factory implementation. Public HTTP JSON, configuration, routes and fallback policy are preserved. The optional internal batch capability now returns neutral BatchResult; its implementations must adopt that signature.

The only Google v1 HTTP adapter is `GET /idea/v1/translate` for IDEA Translation 3.9.3. Only this exact GET route bypasses Bearer auth; KISS `POST /translate/batch` retains auth and does not use Google request/response types. The old KISS `/translate_a/single` endpoint is removed. Browser clients extract webpage nodes and restore translations. Full HTML/file translation is outside scope: simulated document builders, `/translate_a/t` and `/translate_a/element.js` were removed with `internal/server/googlecompat`. Built-in KISS batches and IDEA's one-text call use neutral segments through orchestration, fallback, in-flight sharing and caching; Google response adaptation occurs only at the IDEA HTTP boundary.

The `/translate/batch` route follows KISS's custom aggregate protocol, requiring no Hooks in aggregate mode. A one-node request is still a batch. The default KISS nonaggregate protocol is not accepted; clients can configure hooks to wrap a single text in a one-element `texts` array. Hooks do not add automatic splitting/retries. Array positions provide batch identity; IDs are not sent upstream. Count validation cannot establish semantic completeness or detect reordered translations. The backend never guesses boundaries by splitting translated newlines.

The optional batch interface is independent of the HTTP aggregation protocol: one HTTP batch can result in several upstream calls. Empty input arrays/blank nodes are rejected by the dispatcher before provider calls, and canceled contexts stop sequential dispatch. BatchPreparer preserves node count/order and returns prepared text without mutating original inputs or calling upstream. Cache decorators forward it; the Baidu fallback wrapper shares the vendor policy without touching circuit state. Direct Baidu batch methods also clean and check limits before upstream calls. DeepLX unsuccessful or empty provider results return errors; provider-specific retries/classification remain out of scope while it is unmaintained.

## Data And Storage

The service has no local application database. Redis is optional and stores provider/model-aware translations with a default 72-hour TTL. Cache failures degrade to direct calls. Fallback circuit state is process-local and is not persisted across restarts or instances. App owns the single shared cache connection: `Services.Close` closes it once, and main invokes it after HTTP shutdown or HTTP startup failure. Cache decorators and the HTTP server do not close this connection. Redis initialization failures continue without caching.

Compose persists AOF/everysec in `redis_data` with 128-MB allkeys-lru; TTL continues offline.

Baidu `recentBaiduCache` is a per-adapter in-flight request map, not a completed-result TTL cache. `beginFlight` registers or finds compatible calls; `finishFlight` publishes the result, closes a notification channel for all waiters, and deletes the current entry after normal success/error returns. Each caller receives a deep response copy.

Each enabled Redis decorator also coalesces identical requests from lookup through asynchronous write completion. Its request identity separates single/batch calls and includes original texts, languages, model, and single-call `dt`. Results are broadcast immediately; a ready flight remains reusable until the bounded write succeeds, fails, or times out, closing the previous duplicate-call window. Failed loads release waiters and records; a waiting caller can cancel independently. These maps are per-instance/process-local, require no TTL sweeper, and are released on process exit. Redis translations have their own TTL. See [cache lifecycle and diagrams](BAIDU_CACHE_LIFECYCLE.md).

Single cache values retain their existing flattened format. Batch values serialize neutral SourceLang/Segments in `batch-v2-<provider>` namespaces, keyed by the JSON text sequence, source/target languages and model. Reads validate structure, and only valid results are written asynchronously with the configured TTL. Old batch-v1 Google-shaped values are ignored and expire under their existing TTL. Uncached monthly probes bypass both formats. Batch caching uses the explicitly requested language/model rather than single-route alias expansion.

## External Dependencies

Echo handles HTTP, middleware and routing; Prometheus client_golang exposes metrics through `internal/metrics`; Zerolog provides logs; go-redis connects to Redis; YAML parsing loads configuration. DeepLX and Baidu are remote APIs.

## Cross-Cutting Constraints

HTTP, app, cache and providers depend one-way on `internal/metrics`, which imports no business packages. Its process singleton owns an independent Registry, start time and collectors. Business names use `translation_`; providers resolve fixed actual-service labels through optional `MetricsService(model)`, forwarded by cache. HTTP counters exclude scrapes/health; upstream attempts exclude queue cancellations/cache/shared results. Circuit gauges follow locked owner state and validated probe results. Uptime/counters reset on restart; scrape `up` detects offline processes. See [metric definitions](METRICS.md).

Provider calls honor request context and configured timeouts. Baidu enforces upstream size limits and serializes requests per adapter instance, with a shared 100 ms minimum interval policy for both general and LLM translation. Provider credentials are configuration inputs; HTTP Bearer auth uses only the `ACCESS_TOKEN` environment variable. Secrets must not be stored in project memory or source control.

Translation logs contain metadata only, at DEBUG as well as INFO/WARN/ERROR: no original/translated text, summaries, IPs, cache keys, full URLs/query strings, raw errors or panic values/stacks. HTTP request IDs propagate via context to provider/cache/fallback events. Handler completion records languages, input characters, duration/status and batch original/submitted/returned counts; upstream events identify the actual provider/model and raw returned segment count before batch normalization/validation. Cache events report hit/miss (shared-flight reuse is a separate DEBUG event); fallback events record typed failure reason, probe flag and whether the request advances. Error logging extracts categories/numeric codes/status without formatting messages. HTTP translation responses and cache values are unchanged. See [logging fields](LOGGING.md).

All Baidu adapters preserve English source hints (`en`, including existing `en-US`/`en-GB` aliases) and replace other source hints with `auto` before upstream calls and in-flight merging. Single-cache lookup keys use the same source policy; batch cache keys continue to isolate the requested source. Target mapping and upstream-detected response languages remain unchanged. This mitigates incorrect client language hints without adding retries or changing fallback error classification.

Request boundary: KISS accepts ordered text arrays; IDEA `query.text` is limited to 6000 Unicode characters and requires a target language other than `auto`. server.max_body_bytes defaults to 131072 bytes. Nonempty `ACCESS_TOKEN` protects all routes except /healthz and GET /idea/v1/translate.
