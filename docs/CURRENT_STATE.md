# Current State

Last verified: 2026-11-28

## Implemented

- Configuration requires `config.yaml` or `CONFIG_FILE`; missing files fail. Bearer auth reads only `ACCESS_TOKEN`. Runtime config is Git-ignored.
- Only `baidu` and `baidu_llm` providers remain. DeepLX implementation, factory choices, generic API-key/base-URL/timeout fields and legacy environment aliases are removed.
- `TranslationService` requires neutral `TranslateBatch`; single input means one-element batch. Generic dispatch validates and delegates once, without sequential single fallback or Google `Response` conversion.
- Baidu owns cleaning/limits, newline aggregation, upstream parsing, single-node sentence merging and strict multi-node count/nonempty validation. Optional `BatchPreparer` forwards through cache/fallback.
- `internal/app` creates providers, wraps caches, assembles fallback and owns shared Redis. Main injects dependencies; server does no construction. `internal/translator` retains temporary aliases/forwarders.
- KISS `POST /translate/batch` returns ordered `{text,src}` arrays. Single/aggregate Hooks use this route without retries/splitting. IDEA Translation 3.9.3 `GET /idea/v1/translate` emits Google v1 only at the HTTP boundary. Old Google/document routes are absent.
- Text -> fixed nmt -> fixed llm fallback retains independent machine-tier monthly circuits. Probes bypass Redis; their first result must pass validation before recovery. Transient/invalid results advance only the current request.
- Both protocols use neutral `batch-v2-` Redis entries. Flattened single-cache paths are removed. Flights remain reusable until bounded asynchronous writes finish; Baidu also shares in-flight calls without Redis.
- Baidu preserves English source hints, maps others to auto and paces each adapter at 10 QPS.
- Metadata-only logs and global neutral `internal/metrics` cover HTTP/upstream/cache/fallback/probes; uptime/counters reset on restart.
- Compose bundles private Redis and loopback translation/Prometheus/Grafana (60024/9090/3000). Redis AOF/everysec persists with 128-MB allkeys-lru. See `DOCKER_LOCAL.md`.
- README covers setup; `ARCHITECTURE.md` explains rationale; `RELIABILITY.md` links tests. Licensing remains planned.
- GitHub Actions runs build/vet/race checks on push/PR/manual events using go.mod; no credentials/Redis or local helpers. Hosted execution awaits push.
- Local indexes, diagnostic examples and scripts are ignored and untracked; reports remain private local artifacts.
- Evaluation guide covers methodology/replay and historical baselines; ADR-007 records sentence-merge rationale/history.
- Core diagrams: `CORE_ARCHITECTURE.md` uses repository-root image paths; OpenIDEA preview confirmation is pending. Cache boundaries: `BAIDU_CACHE_LIFECYCLE.md`; evaluation: `BAIDU_TEXT_EVALUATION.md`.

## In Progress

- None.

## Planned Next

- Multi-node evaluation and partial recovery remain deferred.

## Known Issues

- Count checks cannot prove semantics/order. Baidu batches exclude prepared-empty nodes and cap at 2,000 characters/6,000 bytes.
- Circuit/in-flight state is process-local; rate limiting beyond per-adapter pacing remains a deployment concern.
- Legacy Redis entries are unused, not migrated; old permanent keys retain their original persistence.
- `go mod tidy` is blocked by a historical ignored report test importing the previous module path; application tests/vet are checked separately.

## Active Entry Points

- Startup/composition: `main.go`, `internal/app`, `config.example.yaml`, `compose.yaml`.
- HTTP: `internal/server/server.go`.
- Contracts/dispatch: `internal/translation`, `internal/service`; provider: `internal/provider/baidu`.
- Checks: `go build ./...`, `go vet ./...`, `go test -race -count=1 ./...`.

Boundary: default body limit 131072 bytes; Bearer auth exempts /healthz and only GET /idea/v1/translate.
