# ADR-0001: Module boundary and the mail journal

- Status: Accepted (2026-11-30). Host decision: fastygo/market ADR-0039.

## Context

The market needs a CRM-shaped view (sales per item, customer card,
mail history) that other fastygo projects can reuse. It must not import
the market, and it must not break the market's build rules (UI8Kit
components, a Tailwind stylesheet compiled from the market's own
sources).

## Decision

- Public module `github.com/fastygo/market-crm`, Apache-2.0, Go 1.27,
  depends only on PocketBase and templ.
- `crm.Register(app, cfg)` adds the module's migrations and routes. The
  host gives: the section path, the allowed roles (superusers always
  pass), a session lookup returning the user email and roles, a
  dictionary function, and a `UI` implementation. The module's templ
  screens compose only `UI` components, so the host renders them with its
  UI8Kit primitives and its stylesheet keeps covering every class.
- Mail journal: collection `mail_events` (`to`, `topic`, `ref_type`,
  `ref_id`, `channel`, `provider`, `status` queued|sent|failed,
  `message_id`, `response`, `idempotency_key`). `Journal.Queued` writes
  the row before a send, `Journal.Done` records the result. A failed
  journal write never blocks a send. Bodies are not stored.
- The host consumes tagged versions with `go get`; a `replace` is for
  local development only and is never committed.
