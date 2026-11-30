# market-crm

Sales view, customer card and mail journal for a PocketBase market
([fastygo/market](https://github.com/fastygo/market)), as a Go module.

- `mail_events`: a journal of every transactional email (queued, sent,
  failed; channel, provider, Message-ID, provider answer). The host wraps
  its one mail sender with `crm.Journal`, so every send path is logged.
- `/editor/sales`: items with order and freeze counters; orders per item
  with paid, license and download state and the mails of each order;
  freezes of the item; filters paid, unpaid, not downloaded, marketing
  consent; a customer card (purchases, freezes, mails, timeline, copy
  email, mailto) and CSV export (UTF-8 with BOM, formula-safe cells).

The module has no import of the host: the host passes a session lookup,
roles, a dictionary and its UI components in `crm.Config`.

```go
cfg := &crm.Config{Path: "/editor/sales", Roles: []string{"chief_editor"},
	Viewer: viewer, T: translate, UI: hostUI{}}
crm.Mount(mux, app, cfg) // routes: cfg.Patterns()
journal := crm.Journal{App: app} // Queued before a send, Done after it
```

`crm.Keys` lists the dictionary keys the module uses. A UI that also
implements `crm.Denier` renders the 403 page itself. Importing the
package registers the `mail_events` migration.

Decisions: [.project/adr](.project/adr). License: Apache-2.0.
