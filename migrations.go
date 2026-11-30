package crm

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// MailStatuses of mail_events.
var MailStatuses = []string{StatusQueued, StatusSent, StatusFailed}

// Mail event statuses.
const (
	StatusQueued = "queued"
	StatusSent   = "sent"
	StatusFailed = "failed"
)

func init() {
	m.Register(upMailEvents, downMailEvents, "1764100001_crm_mail_events.go")
}

// upMailEvents creates mail_events (ADR-0001). Idempotent.
func upMailEvents(app core.App) error {
	if _, err := app.FindCollectionByNameOrId("mail_events"); err == nil {
		return nil
	}
	c := core.NewBaseCollection("mail_events")
	text := func(name string, required bool, max int) *core.TextField {
		return &core.TextField{Name: name, Required: required, Max: max}
	}
	c.Fields.Add(text("to", true, 320), text("topic", false, 60), text("subject", false, 300),
		text("ref_type", false, 40), text("ref_id", false, 40), text("channel", true, 20), text("provider", false, 40),
		&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: MailStatuses},
		text("message_id", false, 300), text("response", false, 1000), text("idempotency_key", false, 200),
		&core.DateField{Name: "sent_at"},
		&core.AutodateField{Name: "created", OnCreate: true}, &core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true})
	c.AddIndex("idx_mail_events_to", false, "`to`, created", "")
	c.AddIndex("idx_mail_events_ref", false, "ref_type, ref_id", "")
	c.AddIndex("idx_mail_events_status", false, "status, created", "")
	return app.Save(c)
}

func downMailEvents(app core.App) error {
	c, err := app.FindCollectionByNameOrId("mail_events")
	if err != nil {
		return nil
	}
	return app.Delete(c)
}
