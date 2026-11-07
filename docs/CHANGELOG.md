# Changelog

This file records concise, meaningful changes. It is not a session transcript.

## Unreleased

### Added

- Added typed Baidu business errors and optional general-to-LLM fallback on `54004`; the first real request next Beijing calendar month probes the uncached general endpoint. LLM quota errors remain direct errors without a circuit breaker.
- Isolated general and LLM translation caches during fallback and used the configured LLM model in cache keys.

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

- Replaced template context, state, and architecture statements with facts verified from the current source and tests.
- Kept cleaning and short-term deduplication inside the Baidu adapter so other providers and the Google-compatible response contract are unchanged.

### Fixed

- Removed placeholder dates and example components from project memory.

- Added request validation, configurable body byte limits and optional static Bearer-token authentication.
