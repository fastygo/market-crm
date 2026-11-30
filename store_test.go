package crm_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	crm "github.com/fastygo/market-crm"
)

// hostSchema is the part of the fastygo/market schema the store reads.
var hostSchema = []string{
	"CREATE TABLE products (id TEXT PRIMARY KEY, slug TEXT, title TEXT)",
	"CREATE TABLE orders (id TEXT PRIMARY KEY, number TEXT, buyer_email TEXT, status TEXT, created TEXT, paid_at TEXT)",
	"CREATE TABLE order_items (id TEXT PRIMARY KEY, `order` TEXT, product TEXT, title_snapshot TEXT, license_type TEXT, line_minor INTEGER, currency TEXT)",
	"CREATE TABLE entitlements (id TEXT PRIMARY KEY, order_item TEXT, status TEXT)",
	"CREATE TABLE downloads (id TEXT PRIMARY KEY, entitlement TEXT, at TEXT)",
	"CREATE TABLE consents (id TEXT PRIMARY KEY, document TEXT, email TEXT)",
	"CREATE TABLE price_freezes (id TEXT PRIMARY KEY, email TEXT, status TEXT, marketing_consent BOOLEAN, created TEXT, confirmed_at TEXT, used_at TEXT)",
	"CREATE TABLE price_freeze_items (id TEXT PRIMARY KEY, freeze TEXT, product TEXT, price_minor INTEGER, currency TEXT)",
	"INSERT INTO products VALUES ('p1', 'kit', 'Kit'), ('p2', 'theme', '=Theme')",
	"INSERT INTO orders VALUES ('o1', 'M-1', 'Ann@example.com', 'paid', '2026-11-01 10:00:00.000Z', '2026-11-01 10:05:00.000Z')",
	"INSERT INTO orders VALUES ('o2', 'M-2', 'bob@example.com', 'awaiting_payment', '2026-11-02 10:00:00.000Z', '')",
	"INSERT INTO orders VALUES ('o3', 'M-3', 'ann@example.com', 'paid', '2026-11-03 10:00:00.000Z', '2026-11-03 10:01:00.000Z')",
	"INSERT INTO order_items VALUES ('i1', 'o1', 'p1', 'Kit', 'regular', 2900, 'RUB'), ('i2', 'o2', 'p1', 'Kit', 'regular', 2900, 'RUB'), ('i3', 'o3', 'p2', '=Theme', 'regular', 4900, 'RUB')",
	"INSERT INTO entitlements VALUES ('e1', 'i1', 'active'), ('e3', 'i3', 'active')",
	"INSERT INTO downloads VALUES ('d1', 'e1', '2026-11-01 11:00:00.000Z')",
	"INSERT INTO consents VALUES ('c1', 'marketing', 'ann@example.com')",
	"INSERT INTO price_freezes VALUES ('f1', 'bob@example.com', 'active', FALSE, '2026-10-30 09:00:00.000Z', '2026-10-30 09:10:00.000Z', '')",
	"INSERT INTO price_freeze_items VALUES ('fi1', 'f1', 'p1', 2500, 'RUB')",
}

func hostApp(t *testing.T) core.App {
	t.Helper()
	app := newApp(t)
	for _, q := range hostSchema {
		if _, err := app.DB().NewQuery(q).Execute(); err != nil {
			t.Fatal(q, err)
		}
	}
	return app
}

func TestSalesFiltersCustomerAndCSV(t *testing.T) {
	app := hostApp(t)
	ctx := context.Background()
	j := crm.Journal{App: app}
	j.Done(ctx, j.Queued(ctx, crm.MailEvent{To: "ann@example.com", Topic: "purchase", RefType: "order", RefID: "o1"}), crm.MailResult{MessageID: "<m1@example.com>"})
	s := crm.Store{App: app}

	items, err := s.Items(ctx)
	if err != nil || len(items) != 2 || items[0].ID != "p1" || items[0].Orders != 2 || items[0].Paid != 1 || items[0].Freezes != 1 {
		t.Fatalf("items %+v %v", items, err)
	}
	all, _ := s.Sales(ctx, crm.Filter{Product: "p1"})
	if len(all) != 2 || all[1].Number != "M-1" || !all[1].Licensed || all[1].Downloads != 1 || !all[1].Marketing || len(all[1].Mails) != 1 {
		t.Fatalf("sales %+v", all)
	}
	for f, want := range map[crm.Filter][]string{
		{State: crm.StatePaid}:          {"M-3", "M-1"},
		{State: crm.StateUnpaid}:        {"M-2"},
		{State: crm.StateNotDownloaded}: {"M-3"},
		{Consent: true}:                 {"M-3", "M-1"},
	} {
		got, err := s.Sales(ctx, f)
		var nums []string
		for _, g := range got {
			nums = append(nums, g.Number)
		}
		if err != nil || strings.Join(nums, ",") != strings.Join(want, ",") {
			t.Fatalf("filter %+v: %v %v", f, nums, err)
		}
	}
	fz, _ := s.Freezes(ctx, "p1", "")
	if len(fz) != 1 || fz[0].Email != "bob@example.com" || fz[0].Price != 2500 {
		t.Fatalf("freezes %+v", fz)
	}

	c, err := s.Customer(ctx, " ANN@example.com ")
	if err != nil || len(c.Sales) != 2 || !c.Marketing || len(c.Mails) != 1 || len(c.Timeline) != 6 || c.Timeline[0].Kind != "mail" || c.Timeline[1].Kind != "paid" {
		t.Fatalf("customer %+v %v", c, err)
	}
	b, _ := s.Customer(ctx, "bob@example.com")
	if len(b.Freezes) != 1 || b.Marketing || len(b.Timeline) != 3 {
		t.Fatalf("bob %+v", b)
	}

	var buf bytes.Buffer
	paid, _ := s.Sales(ctx, crm.Filter{State: crm.StatePaid})
	if err := crm.WriteCSV(&buf, paid); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasPrefix(out, "\ufefforder,email,") || !strings.Contains(out, "M-3,ann@example.com,paid,'=Theme,") {
		t.Fatalf("csv %q", out)
	}
}
