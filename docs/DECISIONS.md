# Architecture Decisions

Add new records at the top. Keep old records and mark replaced decisions as `Superseded`.

## ADR-002: Probe Baidu General Translation On The Next Calendar Month

- Date: 2026-11-06
- Status: Accepted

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
