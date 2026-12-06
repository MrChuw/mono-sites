# uploadserver

Go file-hosting API: authenticated uploads, metadata cleaning (exiftool, vips,
ffmpeg), dedup, TTL + trash, deletion tokens, API keys/roles, Umami events;
SQLite via bun; files served through Caddy `X-Accel-Redirect`. The module is
named `uploadserver`, matching the directory.

## Gates

```bash
go build ./...
go vet ./...
go test ./... -count=1
```

## Tests

Anything that adds, changes, or fixes uploadserver behavior ships with tests
covering it, in the same change — tests are part of the change, not a
follow-up. Stdlib `testing` only (no test framework), throwaway temp-dir SQLite
and temp config dirs, never the live DB, `uploads/`, or running services. New
endpoints get handler tests through the real middleware chain; new stats
counters get before/after delta assertions. Bug fixes land with a test that
reproduces the bug. Extra coverage for existing, untouched code is added only
when the user explicitly asks.

## Config and local state

- `.env-example` documents the env knobs (fake values only). The real `.env`
  with live keys stays out of the tree and out of commits.
- Two local sqlite DBs (`db/` and `.db/`) are gitignored leftovers of different
  deployment schemes — leave them alone.
- `uploads/` (including previews and trash) and `files_tests/` are local test
  and live data; never commit them.

## Quirks — document, don't silently "fix"

- READMEs are the only documentation and the user writes them casually — when
  you change endpoints, config keys, or defaults, update `README.md` to match
  reality, but don't rewrite its voice.
