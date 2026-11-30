# market-crm

Sales view, customer card and mail journal for a PocketBase market
([fastygo/market](https://github.com/fastygo/market)), as a Go module.

- `mail_events`: a journal of every transactional email (queued, sent,
  failed; channel, provider, Message-ID, provider answer). The host wraps
  its one mail sender with `crm.Journal`, so every send path is logged.
- `/editor/sales` (planned in the next steps): orders per item with paid,
  license and download state, the mails of each order, price freezes,
  filters, a customer card with a timeline and CSV export.

The module has no import of the host: the host passes a session lookup,
roles, a dictionary and its UI components in `crm.Config`.

```go
crm.Register(app, crm.Config{Path: "/editor/sales", Roles: []string{"chief_editor"}, ...})
```

Decisions: [.project/adr](.project/adr). License: Apache-2.0.
