# chatterino-proxy

Go reverse proxy for Chatterino services: Recent Messages + Link Resolver,
multi-upstream racing, health monitoring, `chatterino-proxy-*` query params
(upstream/bypass/replace/fallback); scratch runtime image. The module is named
`proxy`, not `chatterino-proxy` — imports, Dockerfiles, and image names key off
it, so never rename it to "clean it up".

## Gates

```bash
go build ./...
go vet ./...
```

There is no test suite yet — don't invent one unasked.

## Config

`config.json` is tracked in full on purpose (public info: upstreams,
maintainer, no secrets). Moving values between tracked and real config layers
is a user decision.

## Quirks — document, don't silently "fix"

- The default User-Agent in `internal/config/config.go` hardcodes
  `chatterino-proxy/1.1.4` while the latest tag is `v1.1.5` — known drift.
  Bump that string only when the user asks for a release that warrants it, and
  note it in the commit.
- Dockerfile `EXPOSE` says 8080, but the service listens on `PORT` (default
  8000). `EXPOSE` is cosmetic here — don't mass-correct it.
- READMEs are the only documentation and the user writes them casually — keep
  `README.md` honest when endpoints or defaults change, but don't rewrite its
  voice.
