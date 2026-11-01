# Architecture

Last verified: 2026-10-24

## System Overview

The executable loads `config.Config`, creates a structured logger and `server.Server`, then starts an Echo HTTP server. The server selects one `translator.TranslationService` from the factory, optionally wraps it with the Redis cache decorator, and dispatches HTTP requests to translation or support handlers.

## Components

| Component | Responsibility | Primary Files | Status |
|---|---|---|---|
| Application | Load config, log startup, handle signals/shutdown | `main.go` | Implemented |
| Configuration | YAML file, environment overrides, validation/defaults | `internal/config` | Implemented |
| HTTP server | Echo routes, middleware, request validation, error mapping | `internal/server` | Implemented |
| Provider abstraction | Common interface and service factory | `internal/translator/interface.go`, `factory.go` | Implemented |
| DeepLX adapter | JSON HTTP translation with retries and model support | `internal/translator/translator.go`, `google_adapter.go` | Implemented |
| Baidu adapter | Signed form requests, language mapping, throttling/limits | `internal/translator/baidu.go` | Implemented |
| Cache decorator | Redis lookup/write around provider calls | `internal/cache` | Implemented |
| Response model | Google-compatible translation/document payloads | `internal/translation` | Implemented |
| Browser extension | Client UI, queueing, settings, content translation | `extension` | Implemented |

## Data Flow

1. `main` loads `config.yaml` (or `CONFIG_FILE`) and applies environment overrides.
2. `server.New` creates the selected provider; when enabled, Redis wraps it in `CachedTranslationService`.
3. Echo middleware applies recovery, request IDs, a 2 MB body limit, timeout, request logging, and Prometheus instrumentation.
4. `/translate_a/single` validates `q`/`tl`, applies the configured model when needed, invokes the provider with a bounded context, and returns a `translation.Response`.
5. The provider adapter calls its upstream API and maps the result into the shared response model. The optional Redis decorator handles long-lived translation caching; the Baidu adapter normalizes text and merges compatible in-flight requests; the outer cache stores cleaned-text and language aliases. Cache hits bypass the upstream call; misses are written asynchronously with a TTL.

## Interfaces And Contracts

`translator.TranslationService` requires `Translate`, `TranslateWithModel`, `GetName`, and `IsAvailable`. The HTTP compatibility contract is implemented by `POST /translate_a/single` and `POST /translate_a/t`; support routes are `GET /translate_a/element.js`, `/healthz`, and `/metrics`.

## Data And Storage

The service has no local application database. Redis is optional and stores serialized translation results under provider/model-aware keys with a default 72-hour TTL. Cache connection or write failures are logged and do not fail the translation response.

## External Dependencies

Echo handles HTTP, middleware, and routing; `echoprometheus` exposes metrics; Zerolog provides structured logs; go-redis connects to Redis; YAML parsing loads configuration. DeepLX and Baidu are remote translation APIs.

## Cross-Cutting Constraints

Provider calls honor request context and configured timeouts. Baidu enforces upstream size and one-second pacing limits. Secrets are configuration inputs and must not be stored in project memory or source control.

Request boundary: q is required and limited to 6000 Unicode characters; sl/tl are required and tl cannot be auto. server.max_body_bytes defaults to 131072 bytes. Optional server.access_token / ACCESS_TOKEN protects all routes except /healthz.
