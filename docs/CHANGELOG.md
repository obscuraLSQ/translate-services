# Changelog

This file records concise, meaningful changes. It is not a session transcript.

## Unreleased

### Changed

- Stop tracking local indexes, Baidu live diagnostics and helper scripts while retaining local copies. Keep reports ignored; remove local-tool dependencies from public CI and update verification/evaluation guidance. CI now runs Go build, vet and full race tests.

- Restructure Baidu evaluation documentation as methodology and reproduction guidance, retaining contextual historical metrics. Move single-node splitting evidence and compatibility history into ADR-007; clarify model overrides and distinguish normalized endpoint counts from upstream counts. No runtime behavior changes.

- Use repository-root image references in the core architecture document to avoid document-directory ambiguity in Markdown previews; OpenIDEA visual confirmation remains pending.

- Reframe architecture documentation around design rationale, request flow and trade-offs instead of implementation status and review findings. No runtime behavior changes.

- Rewrite README around local setup, protocol-neutral architecture, batch boundaries, quota/transient failover, cache-flight synchronization and operational trade-offs. Add a reliability index linking claims to offline regression tests; distinguish implemented behavior from CI/licensing/provider plans. No runtime behavior changes.

- Remove DeepLX and its configuration/factory/environment aliases. Require neutral batch translation across providers, cache and fallback; remove generic sequential/Google single-response conversion and flattened single-cache paths. Keep Baidu aggregation/one-node normalization in its provider package, preserve KISS/IDEA HTTP protocols and quota probes, and update local regression coverage and architecture/cache documentation.

- Bundle Redis in local Compose, enable translation caching through existing environment overrides, and wait for Redis health before translator startup. Persist AOF/everysec data in a named volume, use 128-MB allkeys-lru eviction, and publish no Redis port. Preserve native YAML defaults, provider behavior and monthly uncached probes. Verify cache-enabled metrics and persisted values/TTL across Redis container replacement using expiring test keys, without provider calls.

- Rename Grafana's datasource provisioning file to `grafana-datasources.yml`, distinguishing it from Prometheus's scrape config and avoiding filename-based schema confusion. Preserve datasource UID and mounts; document which service reads each YAML.

- Replace hardcoded DeepLX HTTP instrumentation with a global `internal/metrics` Registry using neutral `translation_` names and actual-provider/model-tier labels. Add upstream attempts/characters/timings, Redis/shared-result counters, quota circuit/probe state, fallback reasons and invalid-result counts. Share process uptime with health checks; reset monitoring on restart. Local regressions cover routing, first-result probe validation, cache accounting and fresh subprocesses; no paid API calls.

- Add local-only Docker deployment: multi-stage build, loopback port publishing, read-only runtime config, optional environment token, automatic restart and bounded logs. Keep IDEA enabled; no additional IP/auth system or Redis container.

- Remove KISS's legacy `/translate_a/single` route; KISS single and aggregate Hook calls use `/translate/batch`, with single input represented as one text. Keep `/idea/v1/translate` as the sole Google v1 HTTP adapter for IDEA Translation 3.9.3. DeepLX now returns provider unsuccessful/empty results as errors instead of silently returning source text; no further DeepLX maintenance is included.

- Configure HTTP Bearer auth only from `ACCESS_TOKEN`; ignore YAML `server.access_token` and compare the supplied Bearer value directly with the environment value.

- Require a runtime config file instead of automatically loading `config.example.yaml`; document environment-driven Bearer authentication and ignore local `config.yaml`.

- Remove translation content and sensitive request details from logs at all levels. Add request correlation, completion counts/timing, per-provider responses, cache hit/miss and fallback/probe events; log error categories/numeric codes instead of raw upstream errors. Local regressions cover single/batch success, invalid counts, errors, panic, cache and quota fallback without paid API calls.

- Remove Baidu imports/policy from the KISS batch Handler. Optional BatchPreparer lets providers own cleaning/limits; cache and Baidu fallback forward the capability, preserving original empty-node positions. DeepLX receives original nonblank text without Baidu's aggregate caps. Direct Baidu batch calls also normalize/validate before upstream. Local regressions cover limits, cache/fallback, empty-node mapping and protocol stability.

- Move provider factory, Redis setup/cache decorators and Baidu fallback-chain assembly into `internal/app`. Main injects the assembled service into HTTP and closes the shared cache after HTTP shutdown. Server requires a supplied service; translator factory/config names remain compatibility aliases. Preserve protocols, independent tier caches and uncached monthly probes; local composition/lifecycle and HTTP regressions verify the boundary.

- Decouple built-in KISS batch translation from Google response objects using neutral `BatchResult/Segment` across Baidu/DeepLX, tier validation, monthly probes, in-flight sharing and Redis. Preserve Google single routes and legacy single-only provider compatibility. Batch cache schema moves to `batch-v2-`; old entries expire normally. Document one pair of KISS Hooks routing by `useBatchFetch` and parsing either protocol; Hooks do not add automatic split/retry.

### Removed

- Remove simulated HTML document translation (`POST /translate_a/t`), its element script (`GET /translate_a/element.js`), and unused mock response builders/tests from `internal/server/googlecompat`. Retain Google single-text and KISS batch routes for webpage text nodes. Local route regressions verify retained translations and 404 responses without provider calls for removed endpoints.

### Added

- Add GitHub Actions CI for push, pull requests and manual runs: build, vet, full race tests, Python evaluation-tool tests and project-memory validation. Use Go from go.mod, Python 3.13, pinned official Actions, read-only contents permission and stale-run cancellation; no provider credentials or Redis service are required.

- Add a three-page editable Draw.io architecture diagram with PNG views and source-linked explanations of protocol decoupling, nested Baidu fallback/cache/provider wiring, and independent Text/NMT monthly circuit state machines. Runtime behavior is unchanged.

- Add loopback-only Grafana with an automatically provisioned Prometheus datasource and Chinese monitoring homepage: 24 queries cover online/uptime, HTTP, actual upstream services, characters, Redis/shared results, fallback, quota/probes and invalid results. Use anonymous read-only access, distinguish inactive/disabled states, and verify every panel through Grafana's query API without translation calls. Persist Grafana data separately; keep existing services running.

- Bundle local-only Prometheus in Compose with a pinned image, 15-second authenticated-capable scraping, persistent 7-day/512-MB history settings and loopback port 9090. Verify the running UI/ready endpoints, target UP and live online/uptime queries without calling paid translation APIs. Document the query page and shared environment-token setup; existing translation container is not restarted.

- Add a dedicated unauthenticated `GET /idea/v1/translate` text adapter for IDEA Translation 3.9.3. Reuse single-text validation/providers/cache/fallback, adapt Google v1 fields, and retain Bearer auth on KISS and metrics routes. Local HTTP/privacy tests cover isolation, validation and upstream errors.
- Complete optional batch dispatch: explicit Baidu text/NMT/LLM aggregation preserves strict count validation; providers without batch support translate nodes sequentially with ordered results and per-node sentence joining. Failures stop without partial results. Local regressions cover native dispatch, cancellation, validation, failed-batch cache exclusion, and real DeepLX adapter success through batch/cache/Google routes; no paid upstream calls. HTTP cleaning/limits and DeepLX failure semantics remain unchanged.
- Recorded 18 initial local Baidu cache/concurrency review cases that reproduced an asynchronous-write duplicate-call window and lost notifications with multiple flight waiters; retained historical diagnostic evidence separately from repair regressions.
- Documented Baidu in-flight request deduplication separately from Redis translation caching, including normal cleanup, TTL, shutdown behavior and memory considerations; added editable two-page Draw.io diagrams and Markdown images. Runtime behavior unchanged.
- Accept upstream sentence splitting for one submitted batch node by joining nonempty translations in order with newlines before caching/fallback/monthly recovery; keep exact counts for multiple nodes and preserve other providers' Google single-route responses. One recaptured LLM failure contained three normal sentence parts; offline replay and regression tests confirm the new handling. No full corpus rerun.
- Apply the same Baidu one-q sentence join to Google-compatible single routes and cached hits through an optional normalizer; non-Baidu providers and multi-node batch validation remain unchanged.
- Replayed the same 78 single-node captures against uncached Baidu LLM without fallback or retries: 68 passed and 10 count mismatches returned 502 (all in `3.json`). Saved Markdown/JSON/JSONL only and documented the rejected results; multi-node stability and semantic quality remain unmeasured.
- Added a local KISS capture replay tool with incremental JSONL records and JSON/Markdown/HTML reports. Ran 78 captured single-node requests against uncached Baidu general text without fallback: all passed count/nonempty validation. Counts distinguish locally preserved nodes and unknown upstream counts; multi-node and model-tier evaluation remains separate.
- Added Markdown-only report output. Replayed the same 78 single-node requests against Baidu LLM NMT with fallback/cache disabled; all passed count/nonempty validation, with no HTML generated. Multi-node stability remains untested.
- Added KISS default aggregate `POST /translate/batch`, preserving Google-compatible routes and sharing the existing Baidu quota circuits. Each tier validates segment counts/nonempty translations before accepting results; mismatches advance the whole batch without exhausting quota. Monthly probes clear circuits only after the first valid matching result. Batch Redis entries preserve segments and isolate single caches. Tests cover protocol, cache, HTTP tier fallback, and monthly first-result validation.
- Added typed Baidu business errors and optional quota fallback with uncached monthly probes.
- Isolated Baidu fallback caches by provider and model.

- Added Google-compatible GET query support to `/translate_a/single` for KISS Translator's custom Google interface; missing source language defaults to `auto`.
- Documented the KISS Translator Request Hook with the backend's `Authorization: Bearer <token>` format.
- Added CORS preflight handling so browser requests carrying `Authorization` are not rejected before Bearer authentication.
- Fixed Baidu LLM translation for Google `zh-CN` requests by mapping the target language to Baidu's `zh` code.
- Initialized verified project memory for the Go translation gateway, providers, optional Redis cache, HTTP routes, and extension.
- Added Baidu-specific upstream text cleaning for HTML tags and HTML entities.
- Added target-language and bounded original-text summary fields to failed translation logs.
- Added compatible in-flight request merging and connected cleaned-text, `auto`, and detected-source aliases to the configured Redis translation cache.
- Added structured Redis cache lookup, hit/miss, and write logs with key and language-variant fields.
- Avoided duplicate Redis writes when detected-language variants produce the same key.
- Replaced numeric cache variant log indexes with semantic `origin`, `cross`, `detected`, and `alias` labels.

### Changed

- Move Baidu and DeepLX adapters, provider-owned settings, and their tests into `internal/provider/baidu` and `internal/provider/deeplx`. Keep factory compatibility in `internal/translator`; share HTTP client construction through `internal/httpclient`. Existing service configuration, routes, response shapes, cache behavior, and quota fallback remain unchanged.
- Extract provider-independent interfaces, response validation and shared types into stdlib-only `internal/translation`; move generic batch dispatch to `internal/service` and Google HTTP helpers to `internal/server/googlecompat`. Retain temporary translator compatibility aliases/forwarders. Cache production code no longer imports providers; routes, configuration and behavior are unchanged. Full local test suite passes.
- Route transient Baidu transport failures, provider timeouts and upstream 408/502/503/504 to the next tier for that request without monthly circuit changes; transient monthly probe failures remain eligible on the next request, while permanent errors return directly.
- Extended quota fallback to general text -> nmt -> llm. General and nmt independently probe uncached providers next Beijing month; final llm errors return directly. Fallback tiers pin their model types regardless of request/configuration overrides; direct provider mode retains model selection.
- Increased Baidu general and LLM translation pacing to 10 QPS per adapter instance using the shared runtime policy.
- Replaced template context, state, and architecture statements with facts verified from the current source and tests.
- Kept cleaning and short-term deduplication inside the Baidu adapter so other providers and the Google-compatible response contract are unchanged.

### Fixed

- Broadcast Baidu flight completion to every waiter and retain Redis-wrapper flights through bounded asynchronous writes, sharing ready results immediately. Deep-copy responses to isolate callers and writers. Local text/nmt/llm single/batch regressions cover overlapping requests, disabled caching, delayed/failed/timed-out writes, independent cancellation, and error cleanup; no real Baidu calls.
- Normalize non-English Baidu source hints to `auto` across general text, nmt and llm, preserving English aliases and target mappings. Align single-cache keys and in-flight requests with that policy; cover actual form/JSON requests and detected response languages using local HTTP tests.
- Returned explicit errors for synchronous provider panics on general, probe and fallback routes instead of swallowing or propagating the panic; verified probe state cleanup and retry after panic.
- Removed placeholder dates and example components from project memory.

- Added request validation, configurable body byte limits and optional static Bearer-token authentication.
