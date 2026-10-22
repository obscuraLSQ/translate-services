# Changelog

This file records concise, meaningful changes. It is not a session transcript.

## Unreleased

### Added

- Initialized verified project memory for the Go translation gateway, providers, optional Redis cache, HTTP routes, and extension.
- Added Baidu-specific upstream text cleaning for HTML tags and HTML entities.

### Changed

- Replaced template context, state, and architecture statements with facts verified from the current source and tests.
- Kept cleaning inside the Baidu adapter so other providers and the Google-compatible response contract are unchanged.

### Fixed

- Removed placeholder dates and example components from project memory.
