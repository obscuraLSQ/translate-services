# Architecture Decisions

Add new records at the top. Keep old records and mark replaced decisions as `Superseded`.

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
