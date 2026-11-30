package crm_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	crm "github.com/fastygo/market-crm"
)

func newApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	return app
}

func TestJournalRecordsSentAndFailed(t *testing.T) {
	app := newApp(t)
	j := crm.Journal{App: app}
	ctx := context.Background()
	id := j.Queued(ctx, crm.MailEvent{To: "Buyer@Example.com", Topic: "purchase", RefType: "order", RefID: "o1", Provider: "smtp", IdempotencyKey: "k1"})
	if id == "" {
		t.Fatal("not queued")
	}
	r, _ := app.FindRecordById("mail_events", id)
	if r.GetString("status") != crm.StatusQueued || r.GetString("to") != "buyer@example.com" || r.GetString("channel") != "email" {
		t.Fatalf("queued row %v", r.FieldsData())
	}
	j.Done(ctx, id, crm.MailResult{MessageID: "<abc@example.com>", Response: "250 ok"})
	r, _ = app.FindRecordById("mail_events", id)
	if r.GetString("status") != crm.StatusSent || r.GetString("message_id") != "<abc@example.com>" || r.GetDateTime("sent_at").IsZero() {
		t.Fatalf("sent row %v", r.FieldsData())
	}
	id2 := j.Queued(ctx, crm.MailEvent{To: "b@example.com", Topic: "signin"})
	j.Done(ctx, id2, crm.MailResult{Err: errors.New("550 rejected")})
	r, _ = app.FindRecordById("mail_events", id2)
	if r.GetString("status") != crm.StatusFailed || r.GetString("response") != "550 rejected" {
		t.Fatalf("failed row %v", r.FieldsData())
	}
	j.Done(ctx, "", crm.MailResult{}) // a lost queue write is a no-op
}

func TestAllowed(t *testing.T) {
	c := crm.Config{Roles: []string{"chief_editor"}}
	if !c.Allowed(crm.Viewer{Super: true}) || !c.Allowed(crm.Viewer{Roles: []string{"editor", "chief_editor"}}) || c.Allowed(crm.Viewer{Roles: []string{"editor"}}) {
		t.Fatal("role check")
	}
}
