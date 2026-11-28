# Architecture Decisions

Add new records at the top. Keep old records and mark replaced decisions as `Superseded`.

## ADR-007: Merge Baidu Sentence Splits Only Within One Submitted Node

- Date: 2026-11-28 (recorded; evidence from 2026-11-13)
- Status: Accepted; documents an existing rule. ADR-006 governs its current placement.

### Context

The original LLM replay used 78 one-node batches and rejected every count mismatch. `1.json` passed 29/29, `2.json` passed 32/32, and `3.json` passed 7/17. In `3.json`, batch 2 returned three segments for one submitted node; batches 1, 6, 7, 8, 11, 13, 14, 15 and 16 each returned two. The endpoint retained count errors, not the rejected translations, so those records alone cannot establish translation quality or justify accepting every mismatch.

A direct LLM sample of `3.json#2`, preserving cleaning, languages and reference, returned HTTP 200 in 1,721.936 ms with three upstream segments. Concatenating their `src` values in order exactly reproduced submitted `q`; manual inspection found normal sentence splitting rather than repetition or added commentary. This supports handling a known one-node split, not arbitrary multi-node recovery.

### Decision

For exactly one submitted node, merge multiple nonempty upstream translations in order with newlines before caching or recording probe success. For multiple nodes, retain exact-count and nonempty validation; two input nodes producing three segments still fail. Do not infer translated boundaries or split failed batches into single-node retries.

### Rationale And Alternatives

One submitted node has an unambiguous output owner even when the upstream splits sentences. Rejecting all such splits wastes usable results and may trigger unnecessary fallback. Extending the merge to multiple nodes would hide lost boundaries; retrying each node would add calls, latency and quota consumption. Neither alternative is needed for the one-node case.

### Compatibility History

The initial rule covered single-node batch requests and the then-existing Google-compatible single route; the cache wrapper also normalized single results. ADR-006 subsequently consolidated normalization in the Baidu provider and restricted Google encoding to the HTTP boundary. KISS now uses `/translate/batch`; IDEA uses `/idea/v1/translate`. Both reach the same neutral batch chain, so route-specific sentence merging is unnecessary.

### Consequences And Evidence

The historical 68/78 (87.18%) LLM pass rate belongs to the pre-normalization rule. The focused sample and offline replay do not replace a complete corpus rerun. Accepted endpoint counts describe normalized results, not raw upstream sentence counts, and cannot prove semantics or detect all reorderings.

Local evidence remains under `reports/baidu-text/20261113-llm-single-node/`: `single_node_review.md` explains the sample, `raw_sample.json` holds the sanitized request and upstream response, and `replay_result.json` holds offline checks. Reports are private local artifacts, excluded from Git. Current implementation: [Baidu batch normalization](../internal/provider/baidu/baidu_batch.go); regression coverage: [batch tests](../internal/provider/baidu/batch_test.go). Measurement methodology and contextual baseline: [evaluation guide](BAIDU_TEXT_EVALUATION.md).

## ADR-006: Require Neutral Batches and Keep Vendor Policy in Provider Packages

- Date: 2026-11-28
- Status: Accepted

### Context

Both KISS and IDEA already use neutral batches. DeepLX is no longer needed; the legacy Google-shaped single interface forces unused conversions, sequential orchestration and parallel cache formats.

### Decision

Require `TranslateBatch`, `GetName` and `IsAvailable` on the common service. Represent single input as a one-element batch. Remove DeepLX, unused provider placeholders, Google `translation.Response`, generic single/sequential fallbacks and flattened single caching. Keep optional deterministic preparation and common count/nonempty validation. Providers own aggregation, upstream requests and normalization; Baidu's one-node sentence merge is private to its package.

### Consequences

KISS and IDEA keep their routes/formats; only IDEA's HTTP output emits Google v1 fields. New providers must return complete ordered neutral batches and implement any upstream sequencing internally. Existing batch-v2 Redis data remains valid; legacy entries are unused and expire normally. Baidu's tier order, quota/probe state and bounded asynchronous cache-flight lifecycle remain unchanged. Runtime configuration accepts only baidu/baidu_llm and no longer reads generic DeepLX settings or environment aliases.

## ADR-005: Share Neutral Process Metrics Without Business Dependencies

- Date: 2026-11-26
- Status: Accepted

### Context

Hardcoded DeepLX HTTP metrics cannot distinguish actual Baidu fallback tiers or report cache/probe behavior consistently across packages.

### Decision

Use a global process singleton in `internal/metrics` with its own Prometheus Registry. Only standard-library and Prometheus imports are allowed there. HTTP, app, cache and provider packages call its functions; monitoring never imports them. Use neutral `translation_` metric names and fixed actual-service labels resolved by providers, not raw request/model values.

### Consequences

All servers in a process share counters and a monotonic uptime clock; restarting resets in-memory monitoring. HTTP requests, sent attempts, Redis hits and shared results have distinct counters. Circuit gauges update under their owner's lock; only validated probes count as successful recovery. Monitoring performs no active translation probes and introduces no scheduler or persistence. Removing the old `deeplx_` HTTP metrics requires dashboard query migration; service availability while offline is determined by Prometheus scrape `up`.

## ADR-004: Keep Transient Failover Separate From Monthly Quota Circuits

- Date: 2026-11-08
- Status: Accepted; extends ADR-003

### Context

Brief network failures can interrupt personal webpage translation. The existing quota circuit is appropriate for monthly exhaustion, not for a transient outage.

### Decision

For general and nmt tiers, advance only the current request on temporary transport failures, provider timeouts and upstream HTTP 408/502/503/504. Do not trip or extend the monthly circuit. A transient monthly probe remains eligible on the next real request. Other errors, request cancellation and an expired request deadline return directly. Do not retry the same tier within one request; llm remains the final tier.

### Rationale

Reuse the existing cascade without a new timer or circuit. A quick failure can reach a working tier within the request budget; a canceled or expired request cannot benefit from another attempt.

### Consequences

Repeated page requests can each try a temporarily unavailable tier. Provider timeouts only reach another tier while the parent request context still has time; current default request timeout is shorter than the Baidu HTTP client timeout.

## ADR-003: Cascade General Translation Through NMT Before LLM

- Date: 2026-11-07
- Status: Accepted; supersedes ADR-002

### Context

The model endpoint also supports machine translation via `model_type=nmt`. The required quota fallback order is general text, then nmt, then llm.

### Decision

Nest the existing monthly fallback service twice. General text and nmt each trip only on `54004`, keep independent process-local state and use their first eligible real request next Beijing calendar month as an uncached probe. Restore priority only on valid translation data. Final llm errors return directly.

Use independent adapter instances and caches for the three tiers. Pin the second and third tiers to nmt and llm so request/configuration overrides cannot collapse the chain. Direct provider mode keeps its existing model selection.

### Rationale

Reusing the state machine preserves single-probe concurrency and cancellation behavior without duplicating monthly scheduling. Independent adapters prevent cross-model request merging; model-aware keys prevent cross-model cache hits.

### Consequences

Both exhausted tiers may be probed sequentially on a request after the month boundary. Lower tiers are probed only when routing reaches them. State remains process-local; each adapter retains the shared 10 QPS policy.

## ADR-002: Probe Baidu General Translation On The Next Calendar Month

- Date: 2026-11-06
- Status: Superseded by ADR-003

### Context

Both Baidu general text and LLM translation can return `54004` when their respective quotas are exhausted. General text translation has a monthly allowance; the LLM's test allowance is separate.

### Decision

Use a typed Baidu error and trip a circuit only for general text translation. After `54004`, route requests to the LLM until the next Beijing calendar month. Use that month's first real request as the single uncached probe. Restore general translation only after a valid translated response; `52000` may be present but is not required. Do not add a circuit breaker to the LLM.

### Rationale

A real request avoids spending quota on a synthetic short translation. Checking the translated result prevents a bare success code or cached response from falsely closing the circuit.

### Alternatives

- Send a dedicated short probe on a timer.
- Require every successful response to contain `52000`.
- Add a second circuit breaker for the LLM.

### Consequences

The first request after the month boundary may incur a failed general call before LLM fallback. State is process-local, so restarts or multiple instances may each probe once. LLM quota errors are returned directly.

## ADR-001: Keep Explicit Project Memory

- Date: 2026-10-22
- Status: Accepted

### Context

Long-running agent sessions need a small, reviewable description of the repository's purpose, current implementation, architecture, and durable choices.

### Decision

Maintain separate version-controlled Markdown files for project context, current state, architecture, decisions, and concise change history. Validate their headings and size with `scripts/validate.py`.

### Rationale

Separate load policies keep routine work inexpensive while preserving verified details for architecture or historical investigations.

### Alternatives

- Put all project knowledge in `AGENTS.md`.
- Store context in an external memory service.

### Consequences

Memory must be updated after meaningful verified changes and must not contain secrets or machine-specific details. Git remains the source for exhaustive history.
